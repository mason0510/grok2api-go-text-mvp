package httpserver

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/houzi/grok2api-go-text-mvp/internal/config"
	"github.com/redis/go-redis/v9"
)

func TestRequireAPIKeyAllowsLegacyKey(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		APIKeys: []string{"legacy-key"},
	}
	called := false
	handler := requireAPIKey("images_generations", cfg, logger, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if got := authKeySourceFromContext(r.Context()); got != "legacy" {
			t.Fatalf("authKeySourceFromContext() = %q, want legacy", got)
		}
		if got := authKeyNameFromContext(r.Context()); got != "legacy" {
			t.Fatalf("authKeyNameFromContext() = %q, want legacy", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	req.Header.Set("Authorization", "Bearer legacy-key")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !called {
		t.Fatal("next handler was not called")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRequireAPIKeyProjectRateLimit(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	miniRedis := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: miniRedis.Addr()})
	t.Cleanup(func() {
		_ = client.Close()
	})

	cfg := config.Config{
		APIKeys:                 []string{"legacy-key"},
		ProjectAPIKeyDefaultRPM: 1,
		ProjectAPIKeys: []config.ProjectAPIKey{
			{Key: "sk-proj-image-demo", Name: "image-demo", Remark: "图片项目", Enabled: true},
		},
	}

	handler := requireAPIKey("images_generations", cfg, logger, client, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := authKeySourceFromContext(r.Context()); got != "project" {
			t.Fatalf("authKeySourceFromContext() = %q, want project", got)
		}
		if got := authKeyNameFromContext(r.Context()); got != "image-demo" {
			t.Fatalf("authKeyNameFromContext() = %q, want image-demo", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	firstReq := httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	firstReq.Header.Set("Authorization", "Bearer sk-proj-image-demo")
	firstResp := httptest.NewRecorder()
	handler.ServeHTTP(firstResp, firstReq)

	if firstResp.Code != http.StatusNoContent {
		t.Fatalf("first status = %d, want %d", firstResp.Code, http.StatusNoContent)
	}
	if got := firstResp.Header().Get("X-RateLimit-Limit"); got != "1" {
		t.Fatalf("X-RateLimit-Limit = %q, want 1", got)
	}
	if got := firstResp.Header().Get("X-RateLimit-Remaining"); got != "0" {
		t.Fatalf("X-RateLimit-Remaining = %q, want 0", got)
	}

	secondReq := httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	secondReq.Header.Set("Authorization", "Bearer sk-proj-image-demo")
	secondResp := httptest.NewRecorder()
	handler.ServeHTTP(secondResp, secondReq)

	if secondResp.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want %d", secondResp.Code, http.StatusTooManyRequests)
	}
	if got := secondResp.Body.String(); got == "" {
		t.Fatal("second response body is empty")
	}
}

func TestRequestLoggingIncludesProjectAuthIdentity(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	cfg := config.Config{
		ProjectAPIKeyDefaultRPM: 10,
		ProjectAPIKeys: []config.ProjectAPIKey{
			{Key: "sk-proj-image-demo", Name: "image-demo", Remark: "图片项目", Enabled: true},
		},
	}

	handler := requestIDMiddleware(loggingMiddleware(logger, requireAPIKey("images_generations", cfg, logger, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))))

	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	req.Header.Set("Authorization", "Bearer sk-proj-image-demo")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	logs := logBuffer.String()
	if !strings.Contains(logs, "auth_key_name=image-demo") {
		t.Fatalf("logs missing auth_key_name: %s", logs)
	}
	if !strings.Contains(logs, "auth_key_source=project") {
		t.Fatalf("logs missing auth_key_source: %s", logs)
	}
}
