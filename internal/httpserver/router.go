package httpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/houzi/grok2api-go-text-mvp/internal/accounts"
	"github.com/houzi/grok2api-go-text-mvp/internal/config"
	"github.com/houzi/grok2api-go-text-mvp/internal/grokweb"
	"github.com/houzi/grok2api-go-text-mvp/internal/upstream"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

type Router struct {
	cfg      config.Config
	logger   *slog.Logger
	repo     *accounts.Repository
	redis    *redis.Client
	service  *accounts.Service
	upstream *upstream.Client
}

func NewRouter(cfg config.Config, logger *slog.Logger, repo *accounts.Repository, redisClient *redis.Client, service *accounts.Service, upstreamClient *upstream.Client) http.Handler {
	r := &Router{cfg: cfg, logger: logger, repo: repo, redis: redisClient, service: service, upstream: upstreamClient}
	mux := http.NewServeMux()
	mux.HandleFunc("/", r.handleIndex)
	mux.HandleFunc("/console", r.handleConsoleIndex)
	mux.HandleFunc("/console/", r.handleConsoleIndex)
	mux.Handle("/console/assets/", http.StripPrefix("/console/assets/", http.FileServer(http.FS(mustConsoleAssetsSubtree()))))
	mux.HandleFunc("/healthz", r.handleHealthz)
	mux.HandleFunc("/readyz", r.handleReadyz)
	mux.Handle("/metrics", promhttp.Handler())

	mux.Handle("/v1/models", requireAPIKey("models", cfg, logger, redisClient, http.HandlerFunc(r.handleModels)))
	mux.Handle("/v1/chat/completions", requireAPIKey("chat_completions", cfg, logger, redisClient, http.HandlerFunc(r.handleChatCompletions)))
	mux.Handle("/v1/responses", requireAPIKey("responses", cfg, logger, redisClient, http.HandlerFunc(r.handleResponses)))
	mux.Handle("/v1/images/generations", requireAPIKey("images_generations", cfg, logger, redisClient, http.HandlerFunc(r.handleImagesGenerations)))
	mux.Handle("/v1/videos", requireAPIKey("videos", cfg, logger, redisClient, http.HandlerFunc(r.handleVideos)))
	mux.Handle("/v1/admin/accounts", requireAdminAPIKey("admin_accounts", cfg, logger, http.HandlerFunc(r.handleAccounts)))
	mux.Handle("/v1/admin/accounts/", requireAdminAPIKey("admin_accounts", cfg, logger, http.HandlerFunc(r.handleAccountByID)))

	return requestIDMiddleware(loggingMiddleware(logger, mux))
}

func (r *Router) handleIndex(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path != "/" {
		http.NotFound(w, req)
		return
	}
	requestCounter.WithLabelValues("index", "200").Inc()
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "grok2api-go-text-mvp",
		"status":  "ok",
		"message": "当前是 Go 文本 MVP，仅开放文本接口与本机号池控制台",
		"listen": map[string]any{
			"host": r.cfg.ServerHost,
			"port": r.cfg.ServerPort,
		},
		"endpoints": []string{
			"/console",
			"/healthz",
			"/readyz",
			"/metrics",
			"/v1/models",
			"/v1/chat/completions",
			"/v1/responses",
			"/v1/images/generations",
			"/v1/videos",
			"/v1/admin/accounts",
		},
	})
}

func (r *Router) handleHealthz(w http.ResponseWriter, req *http.Request) {
	requestCounter.WithLabelValues("healthz", "200").Inc()
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now().Format(time.RFC3339)})
}

func (r *Router) handleReadyz(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	checks := map[string]any{}
	overall := http.StatusOK

	if err := r.repo.Ping(ctx); err != nil {
		overall = http.StatusServiceUnavailable
		checks["postgres"] = map[string]any{"status": "fail", "error": err.Error()}
	} else {
		summary, err := r.repo.SchedulerSummary(ctx)
		if err != nil {
			overall = http.StatusServiceUnavailable
			checks["postgres"] = map[string]any{"status": "fail", "error": err.Error()}
		} else {
			checks["postgres"] = map[string]any{
				"status":  "ok",
				"summary": summary,
			}
			schedulerStatus := "ok"
			schedulerChecks := map[string]any{
				"checked_accounts": summary.CheckedAccounts,
				"active_accounts":  summary.ActiveAccounts,
				"total_accounts":   summary.TotalAccounts,
				"total_checks":     summary.TotalChecks,
			}
			if summary.TotalAccounts == 0 {
				schedulerStatus = "fail"
				schedulerChecks["error"] = "当前没有可用账号"
				overall = http.StatusServiceUnavailable
			} else if summary.CheckedAccounts == 0 {
				schedulerStatus = "fail"
				schedulerChecks["error"] = "scheduler 尚未成功检查任何账号"
				overall = http.StatusServiceUnavailable
			} else if summary.ActiveAccounts == 0 {
				schedulerStatus = "fail"
				schedulerChecks["error"] = "当前没有 active 且未隔离账号"
				overall = http.StatusServiceUnavailable
			}
			schedulerChecks["status"] = schedulerStatus
			checks["scheduler"] = schedulerChecks
		}
	}
	if err := r.redis.Ping(ctx).Err(); err != nil {
		overall = http.StatusServiceUnavailable
		checks["redis"] = map[string]any{"status": "fail", "error": err.Error()}
	} else {
		checks["redis"] = map[string]any{"status": "ok"}
	}
	probe := r.upstream.Probe(ctx, "", "", nil)
	if probe.StatusCode >= 200 && probe.StatusCode < 300 {
		checks["upstream"] = map[string]any{"status": "ok", "http_status": probe.StatusCode}
	} else {
		overall = http.StatusServiceUnavailable
		checks["upstream"] = map[string]any{"status": "fail", "http_status": probe.StatusCode, "error": probe.Error}
	}
	status := "ok"
	if overall != http.StatusOK {
		status = "fail"
	}
	requestCounter.WithLabelValues("readyz", httpStatusLabel(overall)).Inc()
	writeJSON(w, overall, map[string]any{"status": status, "checks": checks, "time": time.Now().Format(time.RFC3339)})
}

func (r *Router) handleModels(w http.ResponseWriter, req *http.Request) {
	requestID := requestIDFromContext(req.Context())
	account, ok := r.acquireAccount(req, "models", accounts.RequestPurposeText, "no active accounts")
	if !ok {
		requestCounter.WithLabelValues("models", "503").Inc()
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "no active accounts", "request_id": requestID})
		return
	}
	resp, err := r.upstream.Models(req.Context(), account.ID, account.AccessToken, account.ProxyURL, requestID)
	if err != nil {
		r.logger.Warn("models 代理失败",
			"audit_event", "proxy_failed",
			"request_id", requestID,
			"endpoint", "models",
			"account_id", account.ID,
			"error", err.Error(),
		)
		r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeText, false, 502, err.Error())
		accountErrorCounter.WithLabelValues(account.ID, "5xx").Inc()
		requestCounter.WithLabelValues("models", "502").Inc()
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "request_id": requestID})
		return
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		r.logger.Error("读取上游模型响应失败",
			"audit_event", "upstream_body_read_failed",
			"request_id", requestID,
			"endpoint", "models",
			"account_id", account.ID,
			"error", readErr,
		)
		r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeText, false, 502, readErr.Error())
		accountErrorCounter.WithLabelValues(account.ID, "5xx").Inc()
		requestCounter.WithLabelValues("models", "502").Inc()
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": readErr.Error(), "request_id": requestID})
		return
	}
	body = upstream.FilterTextModels(body, r.cfg.AllowedTextModels)
	copyUpstreamHeaders(w.Header(), resp.Header)
	traceID := upstream.TraceIDFromHeaders(resp.Header)
	if traceID != "" {
		w.Header().Set("X-Upstream-Trace-Id", traceID)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Upstream-Status", httpStatusLabel(resp.StatusCode))
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
	success := resp.StatusCode >= 200 && resp.StatusCode < 300
	lastError := ""
	if !success {
		lastError = strings.TrimSpace(resp.Status)
		accountErrorCounter.WithLabelValues(account.ID, statusClass(resp.StatusCode)).Inc()
	}
	r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeText, success, resp.StatusCode, lastError)
	r.logger.Info("models 代理完成",
		"audit_event", "proxy_completed",
		"request_id", requestID,
		"account_id", account.ID,
		"upstream_status", resp.StatusCode,
		"upstream_trace_id", traceID,
	)
	upstreamCounter.WithLabelValues("models", statusClass(resp.StatusCode)).Inc()
	requestCounter.WithLabelValues("models", httpStatusLabel(resp.StatusCode)).Inc()
}

func (r *Router) acquireAccount(req *http.Request, endpoint string, purpose accounts.RequestPurpose, publicError string) (accounts.Account, bool) {
	requestID := requestIDFromContext(req.Context())
	account, err := r.service.AcquireAccount(req.Context(), purpose)
	if err != nil {
		r.logger.Warn("账号调度失败",
			"audit_event", "account_acquire_failed",
			"request_id", requestID,
			"endpoint", endpoint,
			"purpose", purpose,
			"public_error", publicError,
			"error", err.Error(),
		)
		return accounts.Account{}, false
	}
	r.logger.Info("账号调度成功",
		"audit_event", "account_acquired",
		"request_id", requestID,
		"endpoint", endpoint,
		"purpose", purpose,
		"account_id", account.ID,
		"account_name", account.Name,
		"account_pool", account.Pool,
		"account_status", account.Status,
		"video_capable", account.VideoCapable,
		"video_suspect", account.VideoSuspect,
		"video_remark_hint", account.VideoRemarkHint,
		"in_flight", account.InFlight,
	)
	return account, true
}

func (r *Router) handleChatCompletions(w http.ResponseWriter, req *http.Request) {
	r.proxyTextRequest(w, req, "chat_completions")
}

func (r *Router) handleResponses(w http.ResponseWriter, req *http.Request) {
	r.proxyTextRequest(w, req, "responses")
}

func (r *Router) handleImagesGenerations(w http.ResponseWriter, req *http.Request) {
	r.proxyImageRequest(w, req)
}

func (r *Router) handleVideos(w http.ResponseWriter, req *http.Request) {
	r.proxyVideoRequest(w, req)
}

func (r *Router) proxyTextRequest(w http.ResponseWriter, req *http.Request, endpoint string) {
	requestID := requestIDFromContext(req.Context())
	body, err := io.ReadAll(req.Body)
	if err != nil {
		r.logger.Warn("读取文本请求体失败",
			"audit_event", "request_body_read_failed",
			"request_id", requestID,
			"endpoint", endpoint,
			"error", err,
		)
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败", "request_id": requestID})
		return
	}
	if err := rejectMediaPayload(body); err != nil {
		r.logger.Warn("文本请求被拒绝",
			"audit_event", "request_rejected",
			"request_id", requestID,
			"endpoint", endpoint,
			"reason", err.Error(),
		)
		requestCounter.WithLabelValues(endpoint, "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "request_id": requestID})
		return
	}
	account, ok := r.acquireAccount(req, endpoint, accounts.RequestPurposeText, "no active accounts")
	if !ok {
		requestCounter.WithLabelValues(endpoint, "503").Inc()
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "no active accounts", "request_id": requestID})
		return
	}

	var resp *http.Response
	if endpoint == "chat_completions" {
		resp, err = r.upstream.ChatCompletions(req.Context(), account.ID, account.AccessToken, account.ProxyURL, body, requestID)
	} else {
		resp, err = r.upstream.Responses(req.Context(), account.ID, account.AccessToken, account.ProxyURL, body, requestID)
	}
	if err != nil {
		r.logger.Warn("文本代理失败",
			"audit_event", "proxy_failed",
			"request_id", requestID,
			"endpoint", endpoint,
			"account_id", account.ID,
			"error", err.Error(),
		)
		r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeText, false, 502, err.Error())
		accountErrorCounter.WithLabelValues(account.ID, "5xx").Inc()
		requestCounter.WithLabelValues(endpoint, "502").Inc()
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "request_id": requestID})
		return
	}
	defer resp.Body.Close()
	copyUpstreamHeaders(w.Header(), resp.Header)
	traceID := upstream.TraceIDFromHeaders(resp.Header)
	if traceID != "" {
		w.Header().Set("X-Upstream-Trace-Id", traceID)
	}
	w.Header().Set("X-Upstream-Status", httpStatusLabel(resp.StatusCode))
	w.Header().Set("X-Upstream-Account-Id", account.ID)
	w.WriteHeader(resp.StatusCode)
	_, copyErr := io.Copy(w, resp.Body)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	success := resp.StatusCode >= 200 && resp.StatusCode < 300 && copyErr == nil
	lastError := ""
	if copyErr != nil {
		lastError = copyErr.Error()
		streamInterruptCounter.WithLabelValues(endpoint).Inc()
	}
	if !success && lastError == "" {
		lastError = strings.TrimSpace(resp.Status)
	}
	r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeText, success, resp.StatusCode, lastError)
	if !success {
		accountErrorCounter.WithLabelValues(account.ID, statusClass(resp.StatusCode)).Inc()
	}
	r.logger.Info("文本代理完成",
		"audit_event", "proxy_completed",
		"request_id", requestID,
		"endpoint", endpoint,
		"account_id", account.ID,
		"upstream_status", resp.StatusCode,
		"upstream_trace_id", traceID,
		"stream_interrupted", copyErr != nil,
	)
	upstreamCounter.WithLabelValues(endpoint, statusClass(resp.StatusCode)).Inc()
	requestCounter.WithLabelValues(endpoint, httpStatusLabel(resp.StatusCode)).Inc()
}

func (r *Router) proxyImageRequest(w http.ResponseWriter, req *http.Request) {
	requestID := requestIDFromContext(req.Context())
	body, err := io.ReadAll(req.Body)
	if err != nil {
		r.logger.Warn("读取图片请求体失败",
			"audit_event", "request_body_read_failed",
			"request_id", requestID,
			"endpoint", "images_generations",
			"error", err,
		)
		requestCounter.WithLabelValues("images_generations", "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败", "request_id": requestID})
		return
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		r.logger.Warn("图片请求被拒绝",
			"audit_event", "request_rejected",
			"request_id", requestID,
			"endpoint", "images_generations",
			"reason", "empty_body",
		)
		requestCounter.WithLabelValues("images_generations", "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "图片请求体不能为空", "request_id": requestID})
		return
	}
	account, ok := r.acquireAccount(req, "images_generations", accounts.RequestPurposeText, "no active accounts")
	if !ok {
		requestCounter.WithLabelValues("images_generations", "503").Inc()
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "no active accounts", "request_id": requestID})
		return
	}
	resp, err := r.upstream.Images(req.Context(), account.ID, account.AccessToken, account.ProxyURL, body, requestID)
	if err != nil {
		r.logger.Warn("图片代理失败",
			"audit_event", "proxy_failed",
			"request_id", requestID,
			"endpoint", "images_generations",
			"account_id", account.ID,
			"error", err.Error(),
		)
		r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeText, false, 502, err.Error())
		accountErrorCounter.WithLabelValues(account.ID, "5xx").Inc()
		requestCounter.WithLabelValues("images_generations", "502").Inc()
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "request_id": requestID})
		return
	}
	defer resp.Body.Close()
	copyUpstreamHeaders(w.Header(), resp.Header)
	traceID := upstream.TraceIDFromHeaders(resp.Header)
	if traceID != "" {
		w.Header().Set("X-Upstream-Trace-Id", traceID)
	}
	w.Header().Set("X-Upstream-Status", httpStatusLabel(resp.StatusCode))
	w.Header().Set("X-Upstream-Account-Id", account.ID)
	w.WriteHeader(resp.StatusCode)
	_, copyErr := io.Copy(w, resp.Body)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	success := resp.StatusCode >= 200 && resp.StatusCode < 300 && copyErr == nil
	lastError := ""
	if copyErr != nil {
		lastError = copyErr.Error()
		streamInterruptCounter.WithLabelValues("images_generations").Inc()
	}
	if !success && lastError == "" {
		lastError = strings.TrimSpace(resp.Status)
	}
	r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeText, success, resp.StatusCode, lastError)
	if !success {
		accountErrorCounter.WithLabelValues(account.ID, statusClass(resp.StatusCode)).Inc()
	}
	r.logger.Info("图片代理完成",
		"audit_event", "proxy_completed",
		"request_id", requestID,
		"endpoint", "images_generations",
		"account_id", account.ID,
		"upstream_status", resp.StatusCode,
		"upstream_trace_id", traceID,
		"stream_interrupted", copyErr != nil,
	)
	upstreamCounter.WithLabelValues("images_generations", statusClass(resp.StatusCode)).Inc()
	requestCounter.WithLabelValues("images_generations", httpStatusLabel(resp.StatusCode)).Inc()
}

type openAIVideoRequest struct {
	Prompt  string `json:"prompt"`
	Model   string `json:"model"`
	Size    string `json:"size"`
	Quality string `json:"quality"`
	Seconds int    `json:"seconds"`
}

func (r *Router) proxyVideoRequest(w http.ResponseWriter, req *http.Request) {
	requestID := requestIDFromContext(req.Context())
	body, err := io.ReadAll(req.Body)
	if err != nil {
		r.logger.Warn("读取视频请求体失败",
			"audit_event", "request_body_read_failed",
			"request_id", requestID,
			"endpoint", "videos",
			"error", err,
		)
		requestCounter.WithLabelValues("videos", "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败", "request_id": requestID})
		return
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		r.logger.Warn("视频请求被拒绝",
			"audit_event", "request_rejected",
			"request_id", requestID,
			"endpoint", "videos",
			"reason", "empty_body",
		)
		requestCounter.WithLabelValues("videos", "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "视频请求体不能为空", "request_id": requestID})
		return
	}
	var videoReq openAIVideoRequest
	if err := json.Unmarshal(body, &videoReq); err != nil {
		r.logger.Warn("视频请求被拒绝",
			"audit_event", "request_rejected",
			"request_id", requestID,
			"endpoint", "videos",
			"reason", "invalid_json",
			"error", err.Error(),
		)
		requestCounter.WithLabelValues("videos", "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "视频请求体必须是合法 JSON", "request_id": requestID})
		return
	}
	videoReq.Prompt = strings.TrimSpace(videoReq.Prompt)
	if err := grokweb.ValidateVideoPrompt(videoReq.Prompt); err != nil {
		r.logger.Warn("视频请求被拒绝",
			"audit_event", "request_rejected",
			"request_id", requestID,
			"endpoint", "videos",
			"reason", err.Error(),
		)
		requestCounter.WithLabelValues("videos", "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "request_id": requestID})
		return
	}
	account, ok := r.acquireAccount(req, "videos", accounts.RequestPurposeVideo, "no active video capable accounts")
	if !ok {
		requestCounter.WithLabelValues("videos", "503").Inc()
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "no active video capable accounts", "request_id": requestID})
		return
	}
	result := grokweb.GenerateVideoWithCurlCFFI(req.Context(), r.logger, grokweb.CurlCFFIVideoRequest{
		AccountID:   account.ID,
		AccountName: account.Name,
		AccessToken: account.AccessToken,
		ProxyURL:    grokweb.StringPtrValue(account.ProxyURL),
		RequestID:   requestID,
		Prompt:      videoReq.Prompt,
		Model:       firstNonEmpty(videoReq.Model, "grok-imagine-1.0-video"),
		Size:        videoReq.Size,
		Quality:     videoReq.Quality,
		Seconds:     videoReq.Seconds,
		RunnerPath:  r.cfg.GrokWebVideoRunner,
		HelperPath:  r.cfg.GrokWebVideoHelper,
		Timeout:     r.cfg.UpstreamTimeout,
	})
	statusCode := grokweb.StatusForBusinessResponse(result.HTTPStatus, result.ProbeMethodError)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Upstream-Status", httpStatusLabel(statusCode))
	w.Header().Set("X-Upstream-Account-Id", account.ID)
	if result.VideoURL != "" && !result.ProbeMethodError {
		payload, err := grokweb.OpenAICompatibleVideoPayload(result.VideoURL, requestID)
		if err != nil {
			statusCode = http.StatusBadGateway
			result.Error = appendVideoError(result.Error, err.Error())
		} else {
			w.WriteHeader(http.StatusOK)
			writeErr := json.NewEncoder(w).Encode(payload)
			success := writeErr == nil
			lastError := ""
			if writeErr != nil {
				lastError = writeErr.Error()
				streamInterruptCounter.WithLabelValues("videos").Inc()
			}
			r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeVideo, success, http.StatusOK, lastError)
			if !success {
				accountErrorCounter.WithLabelValues(account.ID, "5xx").Inc()
			}
			r.logger.Info("视频生成完成",
				"audit_event", "video_generation_completed",
				"request_id", requestID,
				"endpoint", "videos",
				"account_id", account.ID,
				"account_name", account.Name,
				"account_pool", account.Pool,
				"video_capable", account.VideoCapable,
				"video_suspect", account.VideoSuspect,
				"video_remark_hint", account.VideoRemarkHint,
				"upstream_status", result.HTTPStatus,
				"video_url_present", true,
				"stream_interrupted", writeErr != nil,
			)
			upstreamCounter.WithLabelValues("videos", "2xx").Inc()
			requestCounter.WithLabelValues("videos", "200").Inc()
			return
		}
	}
	lastError := strings.TrimSpace(result.Error)
	if lastError == "" {
		lastError = "Grok Web 视频生成失败"
	}
	r.service.ReleaseAccount(req.Context(), account, accounts.RequestPurposeVideo, false, statusCode, lastError)
	accountErrorCounter.WithLabelValues(account.ID, statusClass(statusCode)).Inc()
	r.logger.Warn("视频生成失败",
		"audit_event", "video_generation_failed",
		"request_id", requestID,
		"endpoint", "videos",
		"account_id", account.ID,
		"account_name", account.Name,
		"account_pool", account.Pool,
		"video_capable", account.VideoCapable,
		"video_suspect", account.VideoSuspect,
		"video_remark_hint", account.VideoRemarkHint,
		"upstream_status", result.HTTPStatus,
		"http_status", statusCode,
		"video_url_present", result.VideoURLPresent,
		"probe_method_error", result.ProbeMethodError,
		"video_failure_class", accounts.IsVideoCapabilityFailure(statusCode, lastError),
		"last_error", summarizeBodyOrStatus([]byte(lastError), ""),
	)
	requestCounter.WithLabelValues("videos", httpStatusLabel(statusCode)).Inc()
	upstreamCounter.WithLabelValues("videos", statusClass(statusCode)).Inc()
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(grokweb.OpenAICompatibleErrorPayload(lastError, grokweb.ErrorCodeForVideoResult(result.HTTPStatus, result.ProbeMethodError)))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func appendVideoError(current string, extra string) string {
	if strings.TrimSpace(current) == "" {
		return strings.TrimSpace(extra)
	}
	return strings.TrimSpace(current) + " | " + strings.TrimSpace(extra)
}
func (r *Router) handleAccounts(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		items, err := r.service.ListAccounts(req.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		requestCounter.WithLabelValues("admin_accounts", "200").Inc()
		writeJSON(w, http.StatusOK, map[string]any{"accounts": items})
	case http.MethodPost:
		var input struct {
			Name        string  `json:"name"`
			AccessToken string  `json:"access_token"`
			Pool        string  `json:"pool"`
			ProxyURL    *string `json:"proxy_url"`
		}
		if err := jsonNewDecoder(req.Body).Decode(&input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "非法 JSON"})
			return
		}
		item, err := r.service.CreateAccount(req.Context(), accounts.Account{
			Name:        strings.TrimSpace(input.Name),
			AccessToken: strings.TrimSpace(input.AccessToken),
			Pool:        strings.TrimSpace(input.Pool),
			ProxyURL:    normalizeOptionalString(input.ProxyURL),
			Status:      accounts.StatusActive,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		r.logger.Info("后台账号已创建",
			"audit_event", "admin_account_created",
			"request_id", requestIDFromContext(req.Context()),
			"account_id", item.ID,
			"pool", item.Pool,
			"status", item.Status,
			"isolated", item.Isolated,
		)
		requestCounter.WithLabelValues("admin_accounts", "201").Inc()
		writeJSON(w, http.StatusCreated, item)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (r *Router) handleAccountByID(w http.ResponseWriter, req *http.Request) {
	accountID := strings.TrimPrefix(req.URL.Path, "/v1/admin/accounts/")
	accountID = strings.TrimSpace(accountID)
	if accountID == "" || strings.Contains(accountID, "/") {
		http.NotFound(w, req)
		return
	}
	if req.Method != http.MethodPatch {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Name        string          `json:"name"`
		Pool        string          `json:"pool"`
		ProxyURL    *string         `json:"proxy_url"`
		Status      accounts.Status `json:"status"`
		Isolated    bool            `json:"isolated"`
		AccessToken string          `json:"access_token"`
	}
	if err := jsonNewDecoder(req.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "非法 JSON"})
		return
	}
	item, err := r.service.UpdateAccount(req.Context(), accountID, accounts.AccountUpdate{
		Name:        strings.TrimSpace(input.Name),
		Pool:        strings.TrimSpace(input.Pool),
		ProxyURL:    normalizeOptionalString(input.ProxyURL),
		Status:      input.Status,
		Isolated:    input.Isolated,
		AccessToken: strings.TrimSpace(input.AccessToken),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	r.logger.Info("后台账号已更新",
		"audit_event", "admin_account_updated",
		"request_id", requestIDFromContext(req.Context()),
		"account_id", item.ID,
		"pool", item.Pool,
		"status", item.Status,
		"isolated", item.Isolated,
	)
	requestCounter.WithLabelValues("admin_accounts", "200").Inc()
	writeJSON(w, http.StatusOK, item)
}

func normalizeOptionalString(input *string) *string {
	if input == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*input)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func summarizeBodyOrStatus(body []byte, status string) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return strings.TrimSpace(status)
	}
	if len(trimmed) > 1000 {
		return trimmed[:1000] + "..."
	}
	return trimmed
}
