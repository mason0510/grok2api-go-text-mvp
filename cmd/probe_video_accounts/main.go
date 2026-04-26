package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/houzi/grok2api-go-text-mvp/internal/accounts"
	"github.com/houzi/grok2api-go-text-mvp/internal/config"
	"github.com/houzi/grok2api-go-text-mvp/internal/platform"
	"github.com/houzi/grok2api-go-text-mvp/internal/upstream"
)

type probeOutput struct {
	GeneratedAt string              `json:"generated_at"`
	Apply       bool                `json:"apply"`
	Pool        string              `json:"pool"`
	Limit       int                 `json:"limit"`
	AuthMode    string              `json:"auth_mode"`
	Summary     map[string]int      `json:"summary"`
	Results     []probeOutputResult `json:"results"`
}

type probeOutputResult struct {
	AccountID         string `json:"account_id"`
	Name              string `json:"name"`
	Pool              string `json:"pool"`
	RequestID         string `json:"request_id"`
	HTTPStatus        int    `json:"http_status"`
	VideoCapable      bool   `json:"video_capable"`
	VideoSuspect      bool   `json:"video_suspect"`
	CapabilityFailure bool   `json:"capability_failure"`
	Applied           bool   `json:"applied"`
	ErrorSummary      string `json:"error_summary,omitempty"`
}

func main() {
	var (
		apply    = flag.Bool("apply", false, "是否把探测结果写入 accounts.video_capable/video_suspect")
		poolName = flag.String("pool", "ssoSuper", "只探测指定账号池；传空字符串表示全部 paid/super 候选")
		limit    = flag.Int("limit", 0, "最多探测多少个账号；0 表示不限制")
		sleepDur = flag.Duration("sleep", 5*time.Second, "每个账号探测后的串行等待时间，避免连续撞上游限流")
		timeout  = flag.Duration("timeout", 140*time.Second, "单个视频探测请求超时时间")
		authMode = flag.String("auth-mode", "", "探测上游鉴权模式：留空使用 UPSTREAM_AUTH_MODE；可选 account/config")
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

	candidates, err := repo.ListVideoProbeCandidates(ctx, strings.TrimSpace(*poolName), *limit)
	if err != nil {
		fatalJSON("查询视频候选账号失败", err)
	}

	client := upstream.NewClient(cfg, logger)
	results := make([]probeOutputResult, 0, len(candidates))
	summary := map[string]int{
		"total":          len(candidates),
		"capable":        0,
		"suspect":        0,
		"failed_unknown": 0,
		"applied":        0,
	}

	for index, account := range candidates {
		result := runProbe(ctx, client, account, selectedAuthMode, *timeout)
		if *apply {
			if err := repo.UpdateVideoProbeResult(ctx, account.ID, accounts.VideoProbeResult{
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
			"account_pool", result.Pool,
			"request_id", result.RequestID,
			"auth_mode", selectedAuthMode,
			"http_status", result.HTTPStatus,
			"video_capable", result.VideoCapable,
			"video_suspect", result.VideoSuspect,
			"capability_failure", result.CapabilityFailure,
			"applied", result.Applied,
			"error_summary", result.ErrorSummary,
		)
		if index < len(candidates)-1 && *sleepDur > 0 {
			time.Sleep(*sleepDur)
		}
	}

	out := probeOutput{
		GeneratedAt: time.Now().Format(time.RFC3339),
		Apply:       *apply,
		Pool:        strings.TrimSpace(*poolName),
		Limit:       *limit,
		AuthMode:    selectedAuthMode,
		Summary:     summary,
		Results:     results,
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(out); err != nil {
		fatalJSON("输出 JSON 失败", err)
	}
}

func runProbe(parent context.Context, client *upstream.Client, account accounts.Account, authMode string, timeout time.Duration) probeOutputResult {
	requestID := "video-probe-" + uuid.NewString()
	body := []byte(`{"model":"grok-imagine-1.0-video","prompt":"video capability probe: a red ball rolling on a desk, cinematic, 6 seconds","seconds":6,"quality":"standard"}`)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	resp, err := client.VideosWithAuthMode(ctx, account.ID, account.AccessToken, account.ProxyURL, body, requestID, authMode)
	if err != nil {
		summary := truncate(err.Error(), 1000)
		return probeOutputResult{
			AccountID:         account.ID,
			Name:              account.Name,
			Pool:              account.Pool,
			RequestID:         requestID,
			HTTPStatus:        0,
			VideoCapable:      false,
			VideoSuspect:      accounts.IsVideoCapabilityFailure(0, summary),
			CapabilityFailure: accounts.IsVideoCapabilityFailure(0, summary),
			ErrorSummary:      summary,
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
		AccountID:         account.ID,
		Name:              account.Name,
		Pool:              account.Pool,
		RequestID:         requestID,
		HTTPStatus:        resp.StatusCode,
		VideoCapable:      capable,
		VideoSuspect:      !capable && capabilityFailure,
		CapabilityFailure: capabilityFailure,
		ErrorSummary:      nonSuccessSummary(capable, summary),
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
		fmt.Fprintf(flag.CommandLine.Output(), "用法：probe-video-accounts [--apply] [--pool ssoSuper] [--limit N] [--auth-mode account|config]\n\n")
		flag.PrintDefaults()
	}
}
