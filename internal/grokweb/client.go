package grokweb

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	defaultBaseURL        = "https://grok.com"
	mediaPostCreatePath   = "/rest/media/post/create"
	newConversationPath   = "/rest/app-chat/conversations/new"
	defaultUserAgent      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36"
	mediaPostTypeVideo    = "MEDIA_POST_TYPE_VIDEO"
	appChatVideoModelName = "grok-3"
)

// Client 直接调用 Grok Web reverse 接口。
//
// 这个客户端只用于账号级能力探测：必须使用账号自己的 SSO token 和账号绑定代理，
// 禁止使用 OpenAI-compatible 网关的统一 API key 来替代单账号实测。
type Client struct {
	baseURL string
	timeout time.Duration
	logger  *slog.Logger
}

// VideoProbeResponse 是一次账号级视频探测的最小结果。
type VideoProbeResponse struct {
	MediaPostStatus int
	ChatStatus      int
	VideoURL        string
	Error           string
	MethodError     bool
}

// StatusCode 返回最能代表本次探测结果的 HTTP 状态码。
func (r VideoProbeResponse) StatusCode() int {
	if r.ChatStatus != 0 {
		return r.ChatStatus
	}
	return r.MediaPostStatus
}

// NewClient 创建 Grok Web 探测客户端。
func NewClient(timeout time.Duration, logger *slog.Logger) *Client {
	if timeout <= 0 {
		timeout = 140 * time.Second
	}
	return &Client{baseURL: defaultBaseURL, timeout: timeout, logger: logger}
}

// ProbeVideo 使用账号 token + proxy 真实探测 Grok Web 视频生成链路。
func (c *Client) ProbeVideo(ctx context.Context, accountID string, accessToken string, proxyURL *string, requestID string, prompt string) VideoProbeResponse {
	accessToken = normalizeSSOToken(accessToken)
	if accessToken == "" {
		return VideoProbeResponse{Error: "账号 access_token 为空", MethodError: true}
	}
	client, err := c.clientForProxy(proxyURL)
	if err != nil {
		return VideoProbeResponse{Error: "解析账号代理失败: " + err.Error(), MethodError: true}
	}

	postID, mediaStatus, mediaBody, err := c.createMediaPost(ctx, client, accountID, accessToken, requestID, prompt)
	if err != nil {
		return VideoProbeResponse{
			MediaPostStatus: mediaStatus,
			Error:           summarizeError(err, mediaBody),
			MethodError:     isMethodError(mediaStatus, mediaBody, err),
		}
	}

	videoURL, chatStatus, chatBody, err := c.createVideoConversation(ctx, client, accountID, accessToken, requestID, prompt, postID)
	if err != nil {
		return VideoProbeResponse{
			MediaPostStatus: mediaStatus,
			ChatStatus:      chatStatus,
			Error:           summarizeError(err, chatBody),
			MethodError:     isMethodError(chatStatus, chatBody, err),
		}
	}
	return VideoProbeResponse{MediaPostStatus: mediaStatus, ChatStatus: chatStatus, VideoURL: videoURL}
}

func (c *Client) createMediaPost(ctx context.Context, client *http.Client, accountID string, token string, requestID string, prompt string) (string, int, []byte, error) {
	payload := map[string]any{
		"mediaType": mediaPostTypeVideo,
		"prompt":    prompt,
	}
	body, _ := json.Marshal(payload)
	resp, err := c.doJSON(ctx, client, accountID, token, requestID, http.MethodPost, mediaPostCreatePath, body)
	if err != nil {
		return "", 0, nil, err
	}
	defer resp.Body.Close()
	respBody, readErr := readResponseBody(resp)
	if readErr != nil {
		return "", resp.StatusCode, respBody, readErr
	}
	if resp.StatusCode != http.StatusOK {
		return "", resp.StatusCode, respBody, fmt.Errorf("media post create failed: %s", resp.Status)
	}

	var payloadResp struct {
		Post struct {
			ID string `json:"id"`
		} `json:"post"`
	}
	if err := json.Unmarshal(respBody, &payloadResp); err != nil {
		return "", resp.StatusCode, respBody, fmt.Errorf("解析 media post 响应失败: %w", err)
	}
	postID := strings.TrimSpace(payloadResp.Post.ID)
	if postID == "" {
		return "", resp.StatusCode, respBody, errors.New("media post 响应缺少 post.id")
	}
	return postID, resp.StatusCode, respBody, nil
}

func (c *Client) createVideoConversation(ctx context.Context, client *http.Client, accountID string, token string, requestID string, prompt string, postID string) (string, int, []byte, error) {
	payload := buildAppChatPayload(prompt, postID)
	body, _ := json.Marshal(payload)
	resp, err := c.doJSON(ctx, client, accountID, token, requestID, http.MethodPost, newConversationPath, body)
	if err != nil {
		return "", 0, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		respBody, readErr := readResponseBody(resp)
		if readErr != nil {
			return "", resp.StatusCode, respBody, readErr
		}
		return "", resp.StatusCode, respBody, fmt.Errorf("app chat video failed: %s", resp.Status)
	}

	videoURL, tail, err := extractVideoURLFromStream(resp.Body)
	if err != nil {
		return "", resp.StatusCode, tail, err
	}
	return videoURL, resp.StatusCode, nil, nil
}

func (c *Client) doJSON(ctx context.Context, client *http.Client, accountID string, token string, requestID string, method string, path string, body []byte) (*http.Response, error) {
	endpoint := strings.TrimRight(c.baseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	setGrokHeaders(req, token, requestID)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		c.logger.Error("Grok Web 探测请求失败",
			"audit_event", "grok_web_probe_request_failed",
			"request_id", requestID,
			"account_id", accountID,
			"method", method,
			"path", path,
			"latency_ms", time.Since(start).Milliseconds(),
			"error", err,
		)
		return nil, err
	}
	c.logger.Info("Grok Web 探测请求完成",
		"audit_event", "grok_web_probe_request_completed",
		"request_id", requestID,
		"account_id", accountID,
		"method", method,
		"path", path,
		"status", resp.StatusCode,
		"latency_ms", time.Since(start).Milliseconds(),
		"cf_ray", resp.Header.Get("Cf-Ray"),
	)
	return resp, nil
}

func (c *Client) clientForProxy(proxyURL *string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 20
	transport.MaxIdleConnsPerHost = 10
	transport.ResponseHeaderTimeout = c.timeout
	if proxyURL != nil && strings.TrimSpace(*proxyURL) != "" {
		parsedProxyURL, err := url.Parse(strings.TrimSpace(*proxyURL))
		if err != nil {
			return nil, err
		}
		transport.Proxy = http.ProxyURL(parsedProxyURL)
	}
	return &http.Client{Timeout: c.timeout + 10*time.Second, Transport: transport}, nil
}

func setGrokHeaders(req *http.Request, token string, requestID string) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Origin", "https://grok.com")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("Priority", "u=1, i")
	req.Header.Set("Referer", "https://grok.com/")
	req.Header.Set("Sec-Fetch-Dest", "empty")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Cookie", buildSSOCookie(token))
	req.Header.Set("x-xai-request-id", requestID)
	if requestID == "" {
		req.Header.Set("x-xai-request-id", uuid.NewString())
	}
}

func buildSSOCookie(token string) string {
	token = normalizeSSOToken(token)
	return "sso=" + token + "; sso-rw=" + token
}

func normalizeSSOToken(token string) string {
	trimmed := strings.TrimSpace(token)
	trimmed = strings.TrimPrefix(trimmed, "sso=")
	return strings.Join(strings.Fields(trimmed), "")
}

func buildAppChatPayload(prompt string, postID string) map[string]any {
	message := strings.TrimSpace(prompt + " --mode=normal")
	return map[string]any{
		"deviceEnvInfo": map[string]any{
			"darkModeEnabled":  false,
			"devicePixelRatio": 2,
			"screenHeight":     1329,
			"screenWidth":      2056,
			"viewportHeight":   1083,
			"viewportWidth":    2056,
		},
		"disableMemory":               false,
		"disableSearch":               false,
		"disableSelfHarmShortCircuit": false,
		"disableTextFollowUps":        false,
		"enableImageGeneration":       true,
		"enableImageStreaming":        true,
		"enableSideBySide":            true,
		"fileAttachments":             []string{},
		"forceConcise":                false,
		"forceSideBySide":             false,
		"imageAttachments":            []string{},
		"imageGenerationCount":        2,
		"isAsyncChat":                 false,
		"isReasoning":                 false,
		"message":                     message,
		"modelMode":                   nil,
		"modelName":                   appChatVideoModelName,
		"responseMetadata": map[string]any{
			"requestModelDetails": map[string]any{"modelId": appChatVideoModelName},
			"modelConfigOverride": map[string]any{
				"modelMap": map[string]any{
					"videoGenModelConfig": map[string]any{
						"aspectRatio":    "3:2",
						"parentPostId":   postID,
						"resolutionName": "480p",
						"videoLength":    6,
					},
				},
			},
		},
		"returnImageBytes":          false,
		"returnRawGrokInXaiRequest": false,
		"sendFinalMetadata":         true,
		"temporary":                 false,
		"toolOverrides":             map[string]any{"videoGen": true},
	}
}

func extractVideoURLFromStream(reader io.Reader) (string, []byte, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var tail []byte
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(line, "data:")
		line = strings.TrimSpace(line)
		if line == "" || line == "[DONE]" {
			continue
		}
		appendTail(&tail, []byte(line))
		videoURL := extractVideoURLFromJSONLine([]byte(line))
		if videoURL != "" {
			return videoURL, tail, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", tail, fmt.Errorf("读取 app-chat 视频流失败: %w", err)
	}
	return "", tail, errors.New("app-chat 视频流未返回 videoUrl")
}

func extractVideoURLFromJSONLine(line []byte) string {
	var payload map[string]any
	if err := json.Unmarshal(line, &payload); err != nil {
		return ""
	}
	result, _ := payload["result"].(map[string]any)
	response, _ := result["response"].(map[string]any)
	videoResp, _ := response["streamingVideoGenerationResponse"].(map[string]any)
	if value, ok := videoResp["videoUrl"].(string); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return ""
}

func readResponseBody(resp *http.Response) ([]byte, error) {
	var reader io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		reader = gz
	}
	return io.ReadAll(io.LimitReader(reader, 64*1024))
}

func summarizeError(err error, body []byte) string {
	parts := []string{}
	if err != nil {
		parts = append(parts, strings.TrimSpace(err.Error()))
	}
	bodyText := strings.TrimSpace(string(body))
	if bodyText != "" {
		parts = append(parts, bodyText)
	}
	return truncate(strings.Join(parts, " | "), 1000)
}

func isMethodError(status int, body []byte, err error) bool {
	if status == 0 {
		return true
	}
	text := strings.ToLower(strings.TrimSpace(string(body) + " " + fmt.Sprint(err)))
	if status == http.StatusForbidden && (strings.Contains(text, "cloudflare") || strings.Contains(text, "cf-ray") || strings.Contains(text, "just a moment") || strings.Contains(text, "challenge")) {
		return true
	}
	if status == http.StatusForbidden && (strings.Contains(text, "anti-bot") || strings.Contains(text, "request rejected")) {
		return true
	}
	if strings.Contains(text, "app-chat 视频流未返回 videourl") || strings.Contains(text, "media post 响应缺少 post.id") || strings.Contains(text, "解析 media post 响应失败") {
		return true
	}
	return false
}

func appendTail(tail *[]byte, line []byte) {
	if len(line) == 0 {
		return
	}
	if len(*tail) > 0 {
		*tail = append(*tail, '\n')
	}
	*tail = append(*tail, line...)
	if len(*tail) > 4096 {
		*tail = (*tail)[len(*tail)-4096:]
	}
}

func truncate(value string, limit int) string {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) <= limit {
		return trimmed
	}
	return trimmed[:limit] + "..."
}
