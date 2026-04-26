package httpserver

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/houzi/grok2api-go-text-mvp/internal/config"
)

func requireAPIKey(route string, cfg config.Config, logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := bearerToken(r.Header.Get("Authorization"))
		if !cfg.IsAllowedAPIKey(key) {
			auditAuthFailure(logger, r, route, "api")
			requestCounter.WithLabelValues(route, "401").Inc()
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":      map[string]any{"message": "invalid api key"},
				"request_id": requestIDFromContext(r.Context()),
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireAdminAPIKey(route string, cfg config.Config, logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := bearerToken(r.Header.Get("Authorization"))
		if key != cfg.AdminAPIKey {
			auditAuthFailure(logger, r, route, "admin")
			requestCounter.WithLabelValues(route, "401").Inc()
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":      "invalid admin api key",
				"request_id": requestIDFromContext(r.Context()),
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func auditAuthFailure(logger *slog.Logger, r *http.Request, route string, authType string) {
	logger.Warn("认证失败",
		"audit_event", "auth_failed",
		"request_id", requestIDFromContext(r.Context()),
		"route", route,
		"auth_type", authType,
		"method", r.Method,
		"path", r.URL.Path,
		"remote_addr", r.RemoteAddr,
	)
}

func bearerToken(header string) string {
	if strings.HasPrefix(strings.ToLower(header), "bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return strings.TrimSpace(header)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}
