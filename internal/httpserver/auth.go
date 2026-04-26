package httpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/houzi/grok2api-go-text-mvp/internal/config"
	"github.com/redis/go-redis/v9"
)

func requireAPIKey(route string, cfg config.Config, logger *slog.Logger, redisClient *redis.Client, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := bearerToken(r.Header.Get("Authorization"))
		identity, ok := cfg.ResolveAPIKey(key)
		if !ok {
			auditAuthFailure(logger, r, route, "api")
			requestCounter.WithLabelValues(route, "401").Inc()
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":      map[string]any{"message": "invalid api key"},
				"request_id": requestIDFromContext(r.Context()),
			})
			return
		}
		ctx := withAuthKeyRemark(withAuthKeySource(withAuthKeyName(r.Context(), identity.Name), identity.Source), identity.Remark)
		if limited, remaining, resetAt, err := enforceProjectAPIKeyRateLimit(ctx, redisClient, identity); err != nil {
			logger.Warn("项目 API key 限流检查失败，当前按放行处理",
				"audit_event", "project_api_key_rate_limit_check_failed",
				"request_id", requestIDFromContext(ctx),
				"route", route,
				"auth_key_name", identity.Name,
				"auth_key_source", identity.Source,
				"error", err.Error(),
			)
		} else if identity.Source == "project" && identity.RPMLimit > 0 {
			w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", identity.RPMLimit))
			w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", remaining))
			w.Header().Set("X-RateLimit-Reset", fmt.Sprintf("%d", resetAt.Unix()))
			if limited {
				logger.Warn("项目 API key 触发限流",
					"audit_event", "project_api_key_rate_limited",
					"request_id", requestIDFromContext(ctx),
					"route", route,
					"auth_key_name", identity.Name,
					"auth_key_source", identity.Source,
					"rate_limit_rpm", identity.RPMLimit,
				)
				requestCounter.WithLabelValues(route, "429").Inc()
				writeJSON(w, http.StatusTooManyRequests, map[string]any{
					"error": map[string]any{
						"message": "project api key rate limit exceeded",
						"type":    "rate_limit_error",
						"param":   nil,
						"code":    "rate_limit_exceeded",
					},
					"request_id": requestIDFromContext(ctx),
				})
				return
			}
		}
		logger.Info("认证成功",
			"audit_event", "auth_succeeded",
			"request_id", requestIDFromContext(ctx),
			"route", route,
			"auth_key_name", identity.Name,
			"auth_key_source", identity.Source,
			"auth_key_remark", identity.Remark,
		)
		next.ServeHTTP(w, r.WithContext(ctx))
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

func enforceProjectAPIKeyRateLimit(ctx context.Context, redisClient *redis.Client, identity config.APIKeyIdentity) (limited bool, remaining int, resetAt time.Time, err error) {
	if redisClient == nil || identity.Source != "project" || identity.RPMLimit <= 0 {
		return false, 0, time.Time{}, nil
	}
	now := time.Now().UTC()
	windowStart := now.Truncate(time.Minute)
	resetAt = windowStart.Add(time.Minute)
	bucketKey := fmt.Sprintf("project_api_key_rate_limit:%s:%s", identity.Name, windowStart.Format("200601021504"))
	count, err := redisClient.Incr(ctx, bucketKey).Result()
	if err != nil {
		return false, 0, resetAt, err
	}
	if count == 1 {
		if expireErr := redisClient.Expire(ctx, bucketKey, time.Until(resetAt)+10*time.Second).Err(); expireErr != nil {
			return false, 0, resetAt, expireErr
		}
	}
	remaining = identity.RPMLimit - int(count)
	if remaining < 0 {
		remaining = 0
	}
	return count > int64(identity.RPMLimit), remaining, resetAt, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}
