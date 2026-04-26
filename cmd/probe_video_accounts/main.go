package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/houzi/grok2api-go-text-mvp/internal/accounts"
	"github.com/houzi/grok2api-go-text-mvp/internal/config"
	"github.com/houzi/grok2api-go-text-mvp/internal/grokweb"
	"github.com/houzi/grok2api-go-text-mvp/internal/platform"
	"github.com/houzi/grok2api-go-text-mvp/internal/upstream"
)

type probeOutput struct {
	GeneratedAt string              `json:"generated_at"`
	Apply       bool                `json:"apply"`
	Pool        string              `json:"pool"`
	Limit       int                 `json:"limit"`
	Concurrency int                 `json:"concurrency"`
	AuthMode    string              `json:"auth_mode"`
	ProbeMethod string              `json:"probe_method"`
	Summary     map[string]int      `json:"summary"`
	Results     []probeOutputResult `json:"results"`
}

type probeOutputResult struct {
	AccountID          string `json:"account_id"`
	Name               string `json:"name"`
	Pool               string `json:"pool"`
	RequestID          string `json:"request_id"`
	HTTPStatus         int    `json:"http_status"`
	VideoCapable       bool   `json:"video_capable"`
	VideoSuspect       bool   `json:"video_suspect"`
	VideoRemarkHint    bool   `json:"video_remark_hint"`
	CapabilityFailure  bool   `json:"capability_failure"`
	ProbeMethod        string `json:"probe_method"`
	ProbeMethodError   bool   `json:"probe_method_error"`
	ApplySkippedReason string `json:"apply_skipped_reason,omitempty"`
	VideoURLPresent    bool   `json:"video_url_present"`
	StreamLineCount    int    `json:"stream_line_count"`
	Applied            bool   `json:"applied"`
	ErrorSummary       string `json:"error_summary,omitempty"`
}

func main() {
	var (
		apply            = flag.Bool("apply", false, "是否把探测结果写入 accounts.video_capable/video_suspect")
		poolName         = flag.String("pool", "ssoSuper", "只探测指定账号池；传空字符串表示全部 paid/super 候选")
		limit            = flag.Int("limit", 0, "最多探测多少个账号；0 表示不限制")
		concurrency      = flag.Int("concurrency", 1, "视频账号探测批并发；建议 1-2，避免同时过多撞上游")
		sleepDur         = flag.Duration("sleep", 5*time.Second, "每个账号探测后的串行等待时间，避免连续撞上游限流")
		timeout          = flag.Duration("timeout", 140*time.Second, "单个视频探测请求超时时间")
		authMode         = flag.String("auth-mode", "", "探测上游鉴权模式：留空使用 UPSTREAM_AUTH_MODE；可选 account/config")
		probeMethod      = flag.String("probe-method", "auto", "探测方式：auto/grok-web-curl-cffi/grok-web-token/upstream-compatible；auto 下 account 使用 curl_cffi token+proxy，config 使用上游兼容网关")
		curlCFFIPython   = flag.String("curl-cffi-python", getenvDefault("PROBE_CURL_CFFI_PYTHON", "python3"), "运行 curl_cffi helper 的 Python 解释器路径")
		curlCFFIHelper   = flag.String("curl-cffi-helper", "scripts/probe_grok_web_video_curlcffi.py", "curl_cffi 账号视频探测 helper 路径，仅 probe-method=grok-web-curl-cffi 使用")
		resetInvalidAuth = flag.Bool("reset-invalid-auth", false, "撤销旧错误探测写入的 invalid_api_key 视频状态；不执行真实探测")
	)
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fatalJSON("加载配置失败", err)
	}
	selectedAuthMode := strings.ToLower(strings.TrimSpace(*authMode))
	if selectedAuthMode == "" {
		selectedAuthMode = cfg.UpstreamAuthMode
	}
	if selectedAuthMode != "account" && selectedAuthMode != "config" {
		fatalJSON("-auth-mode 只能是 account 或 config", nil)
	}
	selectedProbeMethod := resolveProbeMethod(*probeMethod, selectedAuthMode)
	if selectedProbeMethod == "" {
		fatalJSON("-probe-method 只能是 auto、grok-web-curl-cffi、grok-web-token 或 upstream-compatible", nil)
	}

	logger := newCLIJSONLogger(cfg.LogLevel)
	slog.SetDefault(logger)
	log.SetOutput(os.Stderr)

	ctx := context.Background()
	connectCtx, cancelConnect := context.WithTimeout(ctx, 30*time.Second)
	defer cancelConnect()

	pg, err := platform.NewPostgres(connectCtx, cfg)
	if err != nil {
		fatalJSON("连接 PostgreSQL 失败", err)
	}
	defer pg.Close()

	repo := accounts.NewRepository(pg)
	if err := repo.EnsureSchema(ctx); err != nil {
		fatalJSON("初始化 schema 失败", err)
	}

	if *resetInvalidAuth {
		resetCount, err := repo.ResetInvalidAuthVideoProbe(ctx, strings.TrimSpace(*poolName))
		if err != nil {
			fatalJSON("撤销 invalid_api_key 视频探测状态失败", err)
		}
		out := map[string]any{
			"generated_at": time.Now().Format(time.RFC3339),
			"action":       "reset_invalid_auth_video_probe",
			"pool":         strings.TrimSpace(*poolName),
			"reset_count":  resetCount,
		}
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(out); err != nil {
			fatalJSON("输出 JSON 失败", err)
		}
		return
	}

	candidates, err := repo.ListVideoProbeCandidates(ctx, strings.TrimSpace(*poolName), *limit)
	if err != nil {
		fatalJSON("查询视频候选账号失败", err)
	}

	upstreamClient := upstream.NewClient(cfg, logger)
	grokWebClient := grokweb.NewClient(*timeout, logger)
	results := make([]probeOutputResult, 0, len(candidates))
	selectedConcurrency := normalizeProbeConcurrency(*concurrency)
	summary := map[string]int{
		"total":          len(candidates),
		"capable":        0,
		"suspect":        0,
		"failed_unknown": 0,
		"method_error":   0,
		"skipped_apply":  0,
		"applied":        0,
	}

	logger.Info("视频账号探测开始",
		"audit_event", "video_account_probe_started",
		"pool", strings.TrimSpace(*poolName),
		"total_candidates", len(candidates),
		"concurrency", selectedConcurrency,
		"sleep_ms", (*sleepDur).Milliseconds(),
		"auth_mode", selectedAuthMode,
		"probe_method", selectedProbeMethod,
	)

	for batchStart := 0; batchStart < len(candidates); batchStart += selectedConcurrency {
		batchEnd := minInt(batchStart+selectedConcurrency, len(candidates))
		batch := slices.Clone(candidates[batchStart:batchEnd])
		batchResults := runProbeBatch(ctx, upstreamClient, grokWebClient, batch, selectedAuthMode, selectedProbeMethod, *curlCFFIPython, *curlCFFIHelper, *timeout)
		for index, account := range batch {
			result := batchResults[index]
			result.VideoRemarkHint = account.VideoRemarkHint
			if *apply {
				if !canApplyResult(result) {
					if result.ApplySkippedReason == "" {
						result.ApplySkippedReason = "探测结果不能安全反写单账号视频能力"
					}
					summary["skipped_apply"]++
				} else if err := repo.UpdateVideoProbeResult(ctx, account.ID, accounts.VideoProbeResult{
					HTTPStatus: result.HTTPStatus,
					Capable:    result.VideoCapable,
					Suspect:    result.VideoSuspect,
					Error:      result.ErrorSummary,
				}); err != nil {
					result.ErrorSummary = appendSummary(result.ErrorSummary, "写入探测结果失败: "+err.Error())
				} else {
					result.Applied = true
					summary["applied"]++
				}
			}
			if result.ProbeMethodError {
				summary["method_error"]++
			}
			if result.VideoCapable {
				summary["capable"]++
			} else if result.VideoSuspect {
				summary["suspect"]++
			} else {
				summary["failed_unknown"]++
			}
			results = append(results, result)
			logger.Info("视频账号探测完成",
				"audit_event", "video_account_probe_completed",
				"account_id", result.AccountID,
				"account_name", result.Name,
				"account_pool", result.Pool,
				"request_id", result.RequestID,
				"auth_mode", selectedAuthMode,
				"probe_method", result.ProbeMethod,
				"probe_method_error", result.ProbeMethodError,
				"http_status", result.HTTPStatus,
				"video_capable", result.VideoCapable,
				"video_suspect", result.VideoSuspect,
				"video_remark_hint", result.VideoRemarkHint,
				"capability_failure", result.CapabilityFailure,
				"video_url_present", result.VideoURLPresent,
				"stream_line_count", result.StreamLineCount,
				"applied", result.Applied,
				"error_summary", result.ErrorSummary,
			)
		}
		if batchEnd < len(candidates) && *sleepDur > 0 {
			time.Sleep(*sleepDur)
		}
	}

	out := probeOutput{
		GeneratedAt: time.Now().Format(time.RFC3339),
		Apply:       *apply,
		Pool:        strings.TrimSpace(*poolName),
		Limit:       *limit,
		Concurrency: selectedConcurrency,
		AuthMode:    selectedAuthMode,
		ProbeMethod: selectedProbeMethod,
		Summary:     summary,
		Results:     results,
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(out); err != nil {
		fatalJSON("输出 JSON 失败", err)
	}
}

func runProbe(parent context.Context, upstreamClient *upstream.Client, grokWebClient *grokweb.Client, account accounts.Account, authMode string, probeMethod string, curlCFFIPython string, curlCFFIHelper string, timeout time.Duration) probeOutputResult {
	switch probeMethod {
	case "grok-web-curl-cffi":
		return runGrokWebCurlCFFIProbe(parent, account, curlCFFIPython, curlCFFIHelper, timeout)
	case "grok-web-token":
		return runGrokWebProbe(parent, grokWebClient, account, timeout)
	case "upstream-compatible":
		return runUpstreamCompatibleProbe(parent, upstreamClient, account, authMode, timeout)
	default:
		return probeOutputResult{
			AccountID:          account.ID,
			Name:               account.Name,
			Pool:               account.Pool,
			RequestID:          "video-probe-" + uuid.NewString(),
			ProbeMethod:        probeMethod,
			ProbeMethodError:   true,
			ApplySkippedReason: "未知探测方式",
			ErrorSummary:       "未知探测方式: " + probeMethod,
		}
	}
}

func runProbeBatch(parent context.Context, upstreamClient *upstream.Client, grokWebClient *grokweb.Client, batch []accounts.Account, authMode string, probeMethod string, curlCFFIPython string, curlCFFIHelper string, timeout time.Duration) []probeOutputResult {
	return runProbeBatchWithRunner(batch, func(account accounts.Account) probeOutputResult {
		return runProbe(parent, upstreamClient, grokWebClient, account, authMode, probeMethod, curlCFFIPython, curlCFFIHelper, timeout)
	})
}

func runProbeBatchWithRunner(batch []accounts.Account, runner func(account accounts.Account) probeOutputResult) []probeOutputResult {
	results := make([]probeOutputResult, len(batch))
	var waitGroup sync.WaitGroup
	for index, account := range batch {
		waitGroup.Add(1)
		go func(index int, account accounts.Account) {
			defer waitGroup.Done()
			results[index] = runner(account)
		}(index, account)
	}
	waitGroup.Wait()
	return results
}

func normalizeProbeConcurrency(value int) int {
	if value <= 0 {
		return 1
	}
	if value > 2 {
		return 2
	}
	return value
}

func minInt(left int, right int) int {
	if left < right {
		return left
	}
	return right
}

type curlCFFIProbeResponse struct {
	ProbeMethod      string `json:"probe_method"`
	AccountID        string `json:"account_id"`
	Name             string `json:"name"`
	RequestID        string `json:"request_id"`
	HTTPStatus       int    `json:"http_status"`
	MediaStatus      int    `json:"media_status"`
	ChatStatus       int    `json:"chat_status"`
	VideoCapable     bool   `json:"video_capable"`
	ProbeMethodError bool   `json:"probe_method_error"`
	VideoURLPresent  bool   `json:"video_url_present"`
	StreamLineCount  int    `json:"stream_line_count"`
	Error            string `json:"error"`
}

func runGrokWebCurlCFFIProbe(parent context.Context, account accounts.Account, pythonPath string, helperPath string, timeout time.Duration) probeOutputResult {
	requestID := "video-probe-curlcffi-" + uuid.NewString()
	prompt := "token+proxy video probe: a red ball rolling on a desk, cinematic, 6 seconds"
	ctx, cancel := context.WithTimeout(parent, timeout+15*time.Second)
	defer cancel()

	input := map[string]any{
		"account_id":      account.ID,
		"name":            account.Name,
		"access_token":    account.AccessToken,
		"proxy_url":       derefString(account.ProxyURL),
		"request_id":      requestID,
		"prompt":          prompt,
		"timeout_seconds": int(timeout.Seconds()),
	}
	inputBytes, err := json.Marshal(input)
	if err != nil {
		return probeOutputResult{
			AccountID:          account.ID,
			Name:               account.Name,
			Pool:               account.Pool,
			RequestID:          requestID,
			ProbeMethod:        "grok-web-curl-cffi",
			ProbeMethodError:   true,
			ApplySkippedReason: "curl_cffi helper 输入构造失败",
			ErrorSummary:       truncate(err.Error(), 1000),
		}
	}

	cmd := exec.CommandContext(ctx, pythonPath, helperPath)
	cmd.Stdin = bytes.NewReader(inputBytes)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var probeResp curlCFFIProbeResponse
	decodeErr := json.Unmarshal(stdout.Bytes(), &probeResp)
	if decodeErr != nil {
		summary := "curl_cffi helper 输出不是合法 JSON"
		if runErr != nil {
			summary = appendSummary(summary, "执行失败: "+runErr.Error())
		}
		if strings.TrimSpace(stdout.String()) != "" {
			summary = appendSummary(summary, "stdout: "+truncate(stdout.String(), 500))
		}
		if strings.TrimSpace(stderr.String()) != "" {
			summary = appendSummary(summary, "stderr: "+truncate(stderr.String(), 500))
		}
		return probeOutputResult{
			AccountID:          account.ID,
			Name:               account.Name,
			Pool:               account.Pool,
			RequestID:          requestID,
			ProbeMethod:        "grok-web-curl-cffi",
			ProbeMethodError:   true,
			ApplySkippedReason: "curl_cffi helper 方法失败，禁止反写账号能力",
			ErrorSummary:       summary,
		}
	}

	status := probeResp.HTTPStatus
	if status == 0 {
		status = probeResp.ChatStatus
	}
	if status == 0 {
		status = probeResp.MediaStatus
	}
	capabilityFailure := accounts.IsVideoCapabilityFailure(status, probeResp.Error)
	result := probeOutputResult{
		AccountID:         account.ID,
		Name:              account.Name,
		Pool:              account.Pool,
		RequestID:         firstNonEmpty(probeResp.RequestID, requestID),
		HTTPStatus:        status,
		VideoCapable:      probeResp.VideoCapable && probeResp.VideoURLPresent && !probeResp.ProbeMethodError,
		VideoSuspect:      !probeResp.VideoCapable && capabilityFailure && !probeResp.ProbeMethodError,
		CapabilityFailure: capabilityFailure,
		ProbeMethod:       "grok-web-curl-cffi",
		ProbeMethodError:  probeResp.ProbeMethodError,
		VideoURLPresent:   probeResp.VideoURLPresent,
		StreamLineCount:   probeResp.StreamLineCount,
		ErrorSummary:      nonSuccessSummary(probeResp.VideoCapable && probeResp.VideoURLPresent && !probeResp.ProbeMethodError, probeResp.Error),
	}
	if runErr != nil && !result.ProbeMethodError {
		result.ErrorSummary = appendSummary(result.ErrorSummary, "curl_cffi helper 退出码异常: "+runErr.Error())
	}
	if strings.TrimSpace(stderr.String()) != "" {
		result.ErrorSummary = appendSummary(result.ErrorSummary, "helper stderr: "+truncate(stderr.String(), 500))
	}
	if result.ProbeMethodError {
		result.ApplySkippedReason = "curl_cffi token+proxy 探测未形成可靠账号能力结论"
	}
	return result
}

func runGrokWebProbe(parent context.Context, client *grokweb.Client, account accounts.Account, timeout time.Duration) probeOutputResult {
	requestID := "video-probe-" + uuid.NewString()
	prompt := "video capability probe: a red ball rolling on a desk, cinematic, 6 seconds"
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	probeResp := client.ProbeVideo(ctx, account.ID, account.AccessToken, account.ProxyURL, requestID, prompt)
	status := probeResp.StatusCode()
	capable := status >= 200 && status < 300 && strings.TrimSpace(probeResp.VideoURL) != ""
	capabilityFailure := accounts.IsVideoCapabilityFailure(status, probeResp.Error)
	result := probeOutputResult{
		AccountID:         account.ID,
		Name:              account.Name,
		Pool:              account.Pool,
		RequestID:         requestID,
		HTTPStatus:        status,
		VideoCapable:      capable,
		VideoSuspect:      !capable && capabilityFailure,
		CapabilityFailure: capabilityFailure,
		ProbeMethod:       "grok-web-token",
		ProbeMethodError:  probeResp.MethodError,
		VideoURLPresent:   strings.TrimSpace(probeResp.VideoURL) != "",
		ErrorSummary:      nonSuccessSummary(capable, probeResp.Error),
	}
	if result.ProbeMethodError {
		result.ApplySkippedReason = "Grok Web token+proxy 探测未形成可靠账号能力结论"
	}
	return result
}

func runUpstreamCompatibleProbe(parent context.Context, client *upstream.Client, account accounts.Account, authMode string, timeout time.Duration) probeOutputResult {
	requestID := "video-probe-" + uuid.NewString()
	body := []byte(`{"model":"grok-imagine-1.0-video","prompt":"video capability probe: a red ball rolling on a desk, cinematic, 6 seconds","seconds":6,"quality":"standard"}`)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	resp, err := client.VideosWithAuthMode(ctx, account.ID, account.AccessToken, account.ProxyURL, body, requestID, authMode)
	if err != nil {
		summary := truncate(err.Error(), 1000)
		return probeOutputResult{
			AccountID:          account.ID,
			Name:               account.Name,
			Pool:               account.Pool,
			RequestID:          requestID,
			HTTPStatus:         0,
			VideoCapable:       false,
			VideoSuspect:       accounts.IsVideoCapabilityFailure(0, summary),
			CapabilityFailure:  accounts.IsVideoCapabilityFailure(0, summary),
			ProbeMethod:        "upstream-compatible",
			ProbeMethodError:   true,
			ApplySkippedReason: "upstream-compatible 不能反写单账号视频能力",
			ErrorSummary:       summary,
		}
	}
	defer resp.Body.Close()
	respBody, readErr := io.ReadAll(resp.Body)
	summary := summarizeProbeBody(respBody, resp.Status)
	if readErr != nil {
		summary = appendSummary(summary, "读取响应失败: "+readErr.Error())
	}
	capable := resp.StatusCode >= 200 && resp.StatusCode < 300 && readErr == nil
	capabilityFailure := accounts.IsVideoCapabilityFailure(resp.StatusCode, summary)
	return probeOutputResult{
		AccountID:          account.ID,
		Name:               account.Name,
		Pool:               account.Pool,
		RequestID:          requestID,
		HTTPStatus:         resp.StatusCode,
		VideoCapable:       capable,
		VideoSuspect:       !capable && capabilityFailure,
		CapabilityFailure:  capabilityFailure,
		ProbeMethod:        "upstream-compatible",
		ProbeMethodError:   authMode == "account",
		ApplySkippedReason: "upstream-compatible 只能验证统一网关，不能反写单账号视频能力",
		ErrorSummary:       nonSuccessSummary(capable, summary),
	}
}

func resolveProbeMethod(value string, authMode string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "", "auto":
		if authMode == "config" {
			return "upstream-compatible"
		}
		return "grok-web-curl-cffi"
	case "grok-web-curl-cffi", "curl-cffi", "grok-web-curlcffi", "web-curl-cffi":
		return "grok-web-curl-cffi"
	case "grok-web-token", "grok-web", "web-token":
		return "grok-web-token"
	case "upstream-compatible", "upstream", "openai-compatible":
		return "upstream-compatible"
	default:
		return ""
	}
}

func canApplyResult(result probeOutputResult) bool {
	switch result.ProbeMethod {
	case "grok-web-curl-cffi", "grok-web-token":
		return !result.ProbeMethodError
	default:
		return false
	}
}

func summarizeProbeBody(body []byte, status string) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		trimmed = strings.TrimSpace(status)
	}
	return truncate(trimmed, 1000)
}

func nonSuccessSummary(capable bool, summary string) string {
	if capable {
		return ""
	}
	return summary
}

func appendSummary(current string, extra string) string {
	if strings.TrimSpace(current) == "" {
		return truncate(extra, 1000)
	}
	return truncate(current+" | "+extra, 1000)
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func getenvDefault(key string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func truncate(value string, limit int) string {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) <= limit {
		return trimmed
	}
	return trimmed[:limit] + "..."
}

func fatalJSON(message string, err error) {
	payload := map[string]any{"error": message}
	if err != nil {
		payload["detail"] = err.Error()
	}
	_ = json.NewEncoder(os.Stderr).Encode(payload)
	os.Exit(1)
}

// newCLIJSONLogger 创建 CLI 专用日志器。
//
// probe-video-accounts 的 stdout 是机器可读 JSON 结果，日志必须写到 stderr，
// 否则证据文件会混入审计日志，导致 jq / 自动验收解析失败。
func newCLIJSONLogger(logLevel string) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(strings.TrimSpace(logLevel)) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

func init() {
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "用法：probe-video-accounts [--apply] [--pool ssoSuper] [--limit N] [--auth-mode account|config] [--probe-method auto|grok-web-curl-cffi|grok-web-token|upstream-compatible]\n\n")
		flag.PrintDefaults()
	}
}
