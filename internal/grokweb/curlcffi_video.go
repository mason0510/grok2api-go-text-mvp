package grokweb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"
)

// CurlCFFIVideoRequest 是业务 /v1/videos 调用 curl_cffi helper 的输入。
//
// 这里必须使用账号自己的 access_token 与 proxy_url 走 Grok Web reverse；
// 禁止把账号 token 当 OpenAI-compatible Bearer，也禁止用网关统一 API key 冒充单账号实测。
type CurlCFFIVideoRequest struct {
	AccountID   string
	AccountName string
	AccessToken string
	ProxyURL    string
	RequestID   string
	Prompt      string
	Model       string
	Size        string
	Quality     string
	Seconds     int
	RunnerPath  string
	HelperPath  string
	Timeout     time.Duration
}

// CurlCFFIVideoResponse 是 curl_cffi Grok Web 视频生成结果。
type CurlCFFIVideoResponse struct {
	HTTPStatus       int
	MediaStatus      int
	ChatStatus       int
	VideoURL         string
	VideoURLPresent  bool
	ProbeMethodError bool
	Error            string
}

type curlCFFIHelperResponse struct {
	ProbeMethod      string `json:"probe_method"`
	AccountID        string `json:"account_id"`
	Name             string `json:"name"`
	RequestID        string `json:"request_id"`
	HTTPStatus       int    `json:"http_status"`
	MediaStatus      int    `json:"media_status"`
	ChatStatus       int    `json:"chat_status"`
	VideoURL         string `json:"video_url"`
	VideoCapable     bool   `json:"video_capable"`
	ProbeMethodError bool   `json:"probe_method_error"`
	VideoURLPresent  bool   `json:"video_url_present"`
	StreamLineCount  int    `json:"stream_line_count"`
	Error            string `json:"error"`
}

// GenerateVideoWithCurlCFFI 调用 curl_cffi helper 生成视频。
func GenerateVideoWithCurlCFFI(ctx context.Context, logger *slog.Logger, req CurlCFFIVideoRequest) CurlCFFIVideoResponse {
	if strings.TrimSpace(req.RunnerPath) == "" {
		return CurlCFFIVideoResponse{ProbeMethodError: true, Error: "缺少 GROK_WEB_VIDEO_HELPER_RUNNER"}
	}
	if strings.TrimSpace(req.HelperPath) == "" {
		return CurlCFFIVideoResponse{ProbeMethodError: true, Error: "缺少 GROK_WEB_VIDEO_HELPER_SCRIPT"}
	}
	if strings.TrimSpace(req.AccessToken) == "" {
		return CurlCFFIVideoResponse{ProbeMethodError: true, Error: "账号 access_token 为空"}
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return CurlCFFIVideoResponse{ProbeMethodError: true, Error: "视频 prompt 不能为空"}
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	helperCtx, cancel := context.WithTimeout(ctx, timeout+20*time.Second)
	defer cancel()

	input := map[string]any{
		"account_id":      req.AccountID,
		"name":            req.AccountName,
		"access_token":    req.AccessToken,
		"proxy_url":       req.ProxyURL,
		"request_id":      req.RequestID,
		"prompt":          req.Prompt,
		"model":           req.Model,
		"size":            req.Size,
		"quality":         req.Quality,
		"seconds":         req.Seconds,
		"timeout_seconds": int(timeout.Seconds()),
	}
	inputBytes, err := json.Marshal(input)
	if err != nil {
		return CurlCFFIVideoResponse{ProbeMethodError: true, Error: "构造 curl_cffi helper 输入失败: " + err.Error()}
	}

	start := time.Now()
	cmd := exec.CommandContext(helperCtx, req.RunnerPath, req.HelperPath)
	cmd.Stdin = bytes.NewReader(inputBytes)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var helperResp curlCFFIHelperResponse
	if err := json.Unmarshal(stdout.Bytes(), &helperResp); err != nil {
		summary := "curl_cffi helper 输出不是合法 JSON"
		if runErr != nil {
			summary = appendSummary(summary, "执行失败: "+runErr.Error())
		}
		if value := strings.TrimSpace(stdout.String()); value != "" {
			summary = appendSummary(summary, "stdout: "+truncate(value, 500))
		}
		if value := strings.TrimSpace(stderr.String()); value != "" {
			summary = appendSummary(summary, "stderr: "+truncate(value, 500))
		}
		logger.Error("Grok Web curl_cffi 视频生成失败",
			"audit_event", "grok_web_curlcffi_video_failed",
			"request_id", req.RequestID,
			"account_id", req.AccountID,
			"latency_ms", time.Since(start).Milliseconds(),
			"error", summary,
		)
		return CurlCFFIVideoResponse{ProbeMethodError: true, Error: summary}
	}

	status := helperResp.HTTPStatus
	if status == 0 {
		status = helperResp.ChatStatus
	}
	if status == 0 {
		status = helperResp.MediaStatus
	}
	result := CurlCFFIVideoResponse{
		HTTPStatus:       status,
		MediaStatus:      helperResp.MediaStatus,
		ChatStatus:       helperResp.ChatStatus,
		VideoURL:         strings.TrimSpace(helperResp.VideoURL),
		VideoURLPresent:  helperResp.VideoURLPresent || strings.TrimSpace(helperResp.VideoURL) != "",
		ProbeMethodError: helperResp.ProbeMethodError,
		Error:            strings.TrimSpace(helperResp.Error),
	}
	if runErr != nil && !result.ProbeMethodError && result.VideoURL == "" {
		result.Error = appendSummary(result.Error, "curl_cffi helper 退出码异常: "+runErr.Error())
	}
	if value := strings.TrimSpace(stderr.String()); value != "" {
		result.Error = appendSummary(result.Error, "helper stderr: "+truncate(value, 500))
	}
	if result.VideoURL == "" && result.Error == "" {
		result.Error = "curl_cffi helper 未返回 video_url"
	}
	logger.Info("Grok Web curl_cffi 视频生成完成",
		"audit_event", "grok_web_curlcffi_video_completed",
		"request_id", req.RequestID,
		"account_id", req.AccountID,
		"account_name", req.AccountName,
		"http_status", result.HTTPStatus,
		"media_status", result.MediaStatus,
		"chat_status", result.ChatStatus,
		"video_url_present", result.VideoURL != "",
		"probe_method_error", result.ProbeMethodError,
		"stream_line_count", helperResp.StreamLineCount,
		"latency_ms", time.Since(start).Milliseconds(),
	)
	return result
}

func appendSummary(current string, extra string) string {
	if strings.TrimSpace(current) == "" {
		return truncate(extra, 1000)
	}
	return truncate(current+" | "+extra, 1000)
}

func statusOrBadGateway(status int, methodError bool) int {
	if methodError || status == 0 {
		return 502
	}
	return status
}

// OpenAICompatibleVideoPayload 构造当前网关对外暴露的 OpenAI-compatible 视频响应。
func OpenAICompatibleVideoPayload(videoURL string, requestID string) (map[string]any, error) {
	videoURL = strings.TrimSpace(videoURL)
	if videoURL == "" {
		return nil, errors.New("video_url 不能为空")
	}
	return map[string]any{
		"created": time.Now().Unix(),
		"data": []map[string]any{
			{"url": videoURL},
		},
		"request_id": requestID,
	}, nil
}

// StatusForBusinessResponse 计算业务路由对外返回的 HTTP 状态码。
func StatusForBusinessResponse(status int, methodError bool) int {
	return statusOrBadGateway(status, methodError)
}

// OpenAICompatibleErrorPayload 构造 OpenAI-compatible 错误响应。
func OpenAICompatibleErrorPayload(message string, code string) map[string]any {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "Grok Web video generation failed"
	}
	if strings.TrimSpace(code) == "" {
		code = "upstream_error"
	}
	return map[string]any{
		"error": map[string]any{
			"message": message,
			"type":    "server_error",
			"param":   nil,
			"code":    code,
		},
	}
}

func ErrorCodeForVideoResult(status int, methodError bool) string {
	if methodError {
		return "grok_web_method_error"
	}
	if status == 429 {
		return "rate_limit_or_quota"
	}
	return "upstream_error"
}

func StringPtrValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func ValidateVideoPrompt(prompt string) error {
	if strings.TrimSpace(prompt) == "" {
		return fmt.Errorf("视频 prompt 不能为空")
	}
	return nil
}
