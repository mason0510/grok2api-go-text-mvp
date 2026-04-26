package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/houzi/grok2api-go-text-mvp/internal/config"
)

type Client struct {
	cfg    config.Config
	logger *slog.Logger
}

type ProbeResponse struct {
	StatusCode int
	Error      string
}

func NewClient(cfg config.Config, logger *slog.Logger) *Client {
	return &Client{cfg: cfg, logger: logger}
}

func (c *Client) Probe(ctx context.Context, accountID, accessToken string, proxyURL *string) ProbeResponse {
	resp, err := c.do(ctx, accountID, accessToken, proxyURL, http.MethodGet, c.cfg.UpstreamHealthPath, nil, "application/json", "scheduler-probe")
	if err != nil {
		return ProbeResponse{StatusCode: 0, Error: err.Error()}
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return ProbeResponse{StatusCode: resp.StatusCode}
}

func (c *Client) Models(ctx context.Context, accountID, accessToken string, proxyURL *string, requestID string) (*http.Response, error) {
	return c.do(ctx, accountID, accessToken, proxyURL, http.MethodGet, c.cfg.UpstreamModelsPath, nil, "application/json", requestID)
}

func (c *Client) ChatCompletions(ctx context.Context, accountID, accessToken string, proxyURL *string, body []byte, requestID string) (*http.Response, error) {
	return c.do(ctx, accountID, accessToken, proxyURL, http.MethodPost, c.cfg.UpstreamChatPath, body, "application/json", requestID)
}

func (c *Client) Responses(ctx context.Context, accountID, accessToken string, proxyURL *string, body []byte, requestID string) (*http.Response, error) {
	return c.do(ctx, accountID, accessToken, proxyURL, http.MethodPost, c.cfg.UpstreamResponsesPath, body, "application/json", requestID)
}

func (c *Client) Images(ctx context.Context, accountID, accessToken string, proxyURL *string, body []byte, requestID string) (*http.Response, error) {
	return c.do(ctx, accountID, accessToken, proxyURL, http.MethodPost, c.cfg.UpstreamImagesPath, body, "application/json", requestID)
}

func (c *Client) Videos(ctx context.Context, accountID, accessToken string, proxyURL *string, body []byte, requestID string) (*http.Response, error) {
	return c.do(ctx, accountID, accessToken, proxyURL, http.MethodPost, c.cfg.UpstreamVideosPath, body, "application/json", requestID)
}

func (c *Client) VideosWithAuthMode(ctx context.Context, accountID, accessToken string, proxyURL *string, body []byte, requestID string, authMode string) (*http.Response, error) {
	return c.doWithAuthMode(ctx, accountID, accessToken, proxyURL, http.MethodPost, c.cfg.UpstreamVideosPath, body, "application/json", requestID, authMode)
}

func (c *Client) do(ctx context.Context, accountID, accessToken string, proxyURL *string, method, path string, body []byte, contentType, requestID string) (*http.Response, error) {
	return c.doWithAuthMode(ctx, accountID, accessToken, proxyURL, method, path, body, contentType, requestID, c.cfg.UpstreamAuthMode)
}

func (c *Client) doWithAuthMode(ctx context.Context, accountID, accessToken string, proxyURL *string, method, path string, body []byte, contentType, requestID string, authMode string) (*http.Response, error) {
	endpoint := c.cfg.UpstreamBaseURL + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	bearer := c.resolveBearer(accessToken, authMode)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("X-Request-Id", requestID)
	req.Header.Set("Accept", "application/json, text/event-stream")

	client, err := c.clientForProxy(proxyURL)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		c.logger.Error("上游请求失败",
			"audit_event", "upstream_request_failed",
			"request_id", requestID,
			"account_id", accountID,
			"method", method,
			"path", path,
			"latency_ms", time.Since(start).Milliseconds(),
			"error", err,
		)
		return nil, err
	}
	c.logger.Info("上游请求完成",
		"audit_event", "upstream_request_completed",
		"request_id", requestID,
		"account_id", accountID,
		"method", method,
		"path", path,
		"auth_mode", strings.ToLower(strings.TrimSpace(authMode)),
		"status", resp.StatusCode,
		"latency_ms", time.Since(start).Milliseconds(),
		"upstream_trace_id", TraceIDFromHeaders(resp.Header),
	)
	return resp, nil
}

func (c *Client) resolveBearer(accessToken string, authMode string) string {
	// 生产上游有两类：一类接受每个账号自己的 token，另一类接受统一 API key。
	// UPSTREAM_AUTH_MODE=config 用于代理到旧 Python/OpenAI-compatible 网关，避免把 Web token 误当 Bearer 发给网关导致 401。
	if strings.ToLower(strings.TrimSpace(authMode)) == "config" {
		return c.cfg.UpstreamAPIKey
	}
	if strings.TrimSpace(accessToken) != "" {
		return strings.TrimSpace(accessToken)
	}
	return c.cfg.UpstreamAPIKey
}

func (c *Client) clientForProxy(proxyURL *string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 50
	transport.MaxIdleConnsPerHost = 20
	transport.ResponseHeaderTimeout = c.cfg.UpstreamTimeout
	if proxyURL != nil && strings.TrimSpace(*proxyURL) != "" {
		parsedProxyURL, err := url.Parse(*proxyURL)
		if err != nil {
			return nil, fmt.Errorf("解析账号代理失败: %w", err)
		}
		transport.Proxy = http.ProxyURL(parsedProxyURL)
	}
	return &http.Client{Timeout: c.cfg.UpstreamTimeout + 10*time.Second, Transport: transport}, nil
}

func TraceIDFromHeaders(header http.Header) string {
	keys := []string{
		"X-Request-Id",
		"Openai-Request-Id",
		"X-Trace-Id",
		"Trace-Id",
		"X-Amzn-Trace-Id",
		"Cf-Ray",
	}
	for _, key := range keys {
		value := strings.TrimSpace(header.Get(key))
		if value != "" {
			return value
		}
	}
	return ""
}

func FilterTextModels(body []byte, allow []string) []byte {
	if len(body) == 0 || len(allow) == 0 {
		// 默认透传上游模型列表。Go MVP 已支持 /v1/videos，不能再把 grok-imagine-1.0-video 从 /v1/models 隐藏掉。
		return body
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return body
	}
	items, ok := payload["data"].([]any)
	if !ok {
		return body
	}
	filtered := make([]any, 0, len(items))
	allowSet := map[string]struct{}{}
	for _, item := range allow {
		allowSet[item] = struct{}{}
	}
	for _, item := range items {
		model, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := model["id"].(string)
		if _, exists := allowSet[id]; exists {
			filtered = append(filtered, item)
		}
	}
	payload["data"] = filtered
	encoded, err := json.Marshal(payload)
	if err != nil {
		return body
	}
	return encoded
}
