package liveimport

import (
	"testing"

	"github.com/houzi/grok2api-go-text-mvp/internal/accounts"
)

func TestBuildAccounts_MapsOrderedPoolsAndDisabledBasic(t *testing.T) {
	tokens := TokensResponse{
		Tokens: map[string][]LiveToken{
			"ssoSuper": {
				{Token: "super-1", Note: "alpha@example.com|Secret123", Status: "active"},
				{Token: "super-2", Note: "beta@example.com|Secret123", Status: "active"},
			},
			"ssoBasic": {
				{Token: "basic-1", Note: "gamma@example.com|Secret123", Status: "active"},
				{Token: "basic-2", Note: "delta@example.com|Secret123", Status: "active"},
			},
		},
		PoolActive: map[string]bool{
			"ssoBasic": false,
			"ssoSuper": true,
		},
	}
	cfg := ConfigResponse{
		Proxy: ProxyConfig{
			BaseProxyURL: []string{
				"https://proxy-1.example.com:443",
				"https://proxy-2.example.com:443",
				"https://proxy-3.example.com:443",
			},
		},
	}

	imported, summary, err := BuildAccounts(tokens, cfg)
	if err != nil {
		t.Fatalf("BuildAccounts 返回错误: %v", err)
	}
	if summary.TotalAccounts != 4 {
		t.Fatalf("TotalAccounts = %d, want 4", summary.TotalAccounts)
	}

	tests := []struct {
		index    int
		name     string
		pool     string
		status   accounts.Status
		proxyURL string
	}{
		{0, "ssobasic-01-gamma", "ssoBasic", accounts.StatusDisabled, "https://proxy-1.example.com:443"},
		{1, "ssobasic-02-delta", "ssoBasic", accounts.StatusDisabled, "https://proxy-2.example.com:443"},
		{2, "ssosuper-01-alpha", "ssoSuper", accounts.StatusActive, "https://proxy-3.example.com:443"},
		{3, "ssosuper-02-beta", "ssoSuper", accounts.StatusActive, "https://proxy-1.example.com:443"},
	}

	for _, tt := range tests {
		got := imported[tt.index].Account
		if got.Name != tt.name {
			t.Fatalf("imported[%d].Name = %q, want %q", tt.index, got.Name, tt.name)
		}
		if got.Pool != tt.pool {
			t.Fatalf("imported[%d].Pool = %q, want %q", tt.index, got.Pool, tt.pool)
		}
		if got.Status != tt.status {
			t.Fatalf("imported[%d].Status = %q, want %q", tt.index, got.Status, tt.status)
		}
		if got.ProxyURL == nil || *got.ProxyURL != tt.proxyURL {
			t.Fatalf("imported[%d].ProxyURL = %v, want %q", tt.index, got.ProxyURL, tt.proxyURL)
		}
	}
}
