package config

import "testing"

func TestSplitCSV(t *testing.T) {
	got := splitCSV("a, b , ,c")
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Fatalf("unexpected csv parse result: %#v", got)
	}
}

func TestLoadRejectsInvalidUpstreamAuthMode(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@127.0.0.1:5432/db")
	t.Setenv("REDIS_URL", "redis://127.0.0.1:6379/0")
	t.Setenv("API_KEY", "client-key")
	t.Setenv("ADMIN_API_KEY", "admin-key")
	t.Setenv("UPSTREAM_BASE_URL", "https://grok.tap365.org")
	t.Setenv("UPSTREAM_AUTH_MODE", "bad")

	if _, err := Load(); err == nil {
		t.Fatal("Load() 未拒绝非法 UPSTREAM_AUTH_MODE")
	}
}

func TestLoadConfigAuthModeRequiresUpstreamAPIKey(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@127.0.0.1:5432/db")
	t.Setenv("REDIS_URL", "redis://127.0.0.1:6379/0")
	t.Setenv("API_KEY", "client-key")
	t.Setenv("ADMIN_API_KEY", "admin-key")
	t.Setenv("UPSTREAM_BASE_URL", "https://grok.tap365.org")
	t.Setenv("UPSTREAM_AUTH_MODE", "config")

	if _, err := Load(); err == nil {
		t.Fatal("Load() 未要求 config 模式配置 UPSTREAM_API_KEY")
	}
}
