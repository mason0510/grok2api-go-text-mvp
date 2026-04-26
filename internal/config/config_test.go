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

func TestLoadDefaultsVideoAllowedAccountNames(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@127.0.0.1:5432/db")
	t.Setenv("REDIS_URL", "redis://127.0.0.1:6379/0")
	t.Setenv("API_KEY", "client-key")
	t.Setenv("ADMIN_API_KEY", "admin-key")
	t.Setenv("UPSTREAM_BASE_URL", "https://grok.tap365.org")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []string{"ssosuper-01-arshtierardi83", "ssosuper-05-gravoi.rokel62"}
	if len(cfg.VideoAllowedAccountNames) != len(want) {
		t.Fatalf("VideoAllowedAccountNames length = %d, want %d: %#v", len(cfg.VideoAllowedAccountNames), len(want), cfg.VideoAllowedAccountNames)
	}
	for i := range want {
		if cfg.VideoAllowedAccountNames[i] != want[i] {
			t.Fatalf("VideoAllowedAccountNames[%d] = %q, want %q", i, cfg.VideoAllowedAccountNames[i], want[i])
		}
	}
}

func TestLoadOverridesVideoAllowedAccountNames(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@127.0.0.1:5432/db")
	t.Setenv("REDIS_URL", "redis://127.0.0.1:6379/0")
	t.Setenv("API_KEY", "client-key")
	t.Setenv("ADMIN_API_KEY", "admin-key")
	t.Setenv("UPSTREAM_BASE_URL", "https://grok.tap365.org")
	t.Setenv("VIDEO_ALLOWED_ACCOUNT_NAMES", "alpha, beta")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.VideoAllowedAccountNames) != 2 || cfg.VideoAllowedAccountNames[0] != "alpha" || cfg.VideoAllowedAccountNames[1] != "beta" {
		t.Fatalf("unexpected VideoAllowedAccountNames: %#v", cfg.VideoAllowedAccountNames)
	}
}

func TestLoadProjectAPIKeys(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@127.0.0.1:5432/db")
	t.Setenv("REDIS_URL", "redis://127.0.0.1:6379/0")
	t.Setenv("API_KEY", "client-key")
	t.Setenv("ADMIN_API_KEY", "admin-key")
	t.Setenv("UPSTREAM_BASE_URL", "https://grok.tap365.org")
	t.Setenv("PROJECT_API_KEYS", `[{"key":"sk-proj-a","name":"img-prod","remark":"图片项目","enabled":true,"rpm_limit":12}]`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.ProjectAPIKeys) != 1 {
		t.Fatalf("ProjectAPIKeys length = %d, want 1", len(cfg.ProjectAPIKeys))
	}
	got := cfg.ProjectAPIKeys[0]
	if got.Key != "sk-proj-a" || got.Name != "img-prod" || got.Remark != "图片项目" || !got.Enabled || got.RPMLimit != 12 {
		t.Fatalf("unexpected ProjectAPIKey: %#v", got)
	}
	identity, ok := cfg.ResolveAPIKey("sk-proj-a")
	if !ok {
		t.Fatal("ResolveAPIKey(project) = false, want true")
	}
	if identity.Source != "project" || identity.Name != "img-prod" || identity.RPMLimit != 12 {
		t.Fatalf("unexpected identity: %#v", identity)
	}
}

func TestLoadAllowsProjectAPIKeysWithoutLegacyKey(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@127.0.0.1:5432/db")
	t.Setenv("REDIS_URL", "redis://127.0.0.1:6379/0")
	t.Setenv("ADMIN_API_KEY", "admin-key")
	t.Setenv("UPSTREAM_BASE_URL", "https://grok.tap365.org")
	t.Setenv("PROJECT_API_KEYS", `[{"key":" sk-proj-a ","name":" img-prod ","remark":" 图片项目 ","enabled":true,"rpm_limit":12}]`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(cfg.APIKeys) != 0 {
		t.Fatalf("APIKeys length = %d, want 0", len(cfg.APIKeys))
	}
	if len(cfg.ProjectAPIKeys) != 1 {
		t.Fatalf("ProjectAPIKeys length = %d, want 1", len(cfg.ProjectAPIKeys))
	}
	got := cfg.ProjectAPIKeys[0]
	if got.Key != "sk-proj-a" || got.Name != "img-prod" || got.Remark != "图片项目" {
		t.Fatalf("unexpected normalized ProjectAPIKey: %#v", got)
	}
	if _, ok := cfg.ResolveAPIKey("sk-proj-a"); !ok {
		t.Fatal("ResolveAPIKey(project) = false, want true")
	}
}

func TestLoadRejectsInvalidProjectAPIKeysJSON(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@127.0.0.1:5432/db")
	t.Setenv("REDIS_URL", "redis://127.0.0.1:6379/0")
	t.Setenv("API_KEY", "client-key")
	t.Setenv("ADMIN_API_KEY", "admin-key")
	t.Setenv("UPSTREAM_BASE_URL", "https://grok.tap365.org")
	t.Setenv("PROJECT_API_KEYS", `{bad json}`)

	if _, err := Load(); err == nil {
		t.Fatal("Load() 未拒绝非法 PROJECT_API_KEYS JSON")
	}
}
