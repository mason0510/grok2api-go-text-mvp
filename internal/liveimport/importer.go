package liveimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/houzi/grok2api-go-text-mvp/internal/accounts"
)

var nameSanitizer = regexp.MustCompile(`[^a-z0-9._-]+`)

type SourceOptions struct {
	BaseURL    string
	AdminKey   string
	TokensFile string
	ConfigFile string
	HTTPClient *http.Client
}

type TokensResponse struct {
	Tokens     map[string][]LiveToken `json:"tokens"`
	PoolActive map[string]bool        `json:"pool_active"`
}

type LiveToken struct {
	Token  string `json:"token"`
	Note   string `json:"note"`
	Status string `json:"status"`
}

type ConfigResponse struct {
	Proxy ProxyConfig `json:"proxy"`
}

type ProxyConfig struct {
	BaseProxyURL       []string `json:"base_proxy_url"`
	AssetProxyURL      []string `json:"asset_proxy_url"`
	SkipProxySSLVerify bool     `json:"skip_proxy_ssl_verify"`
}

type ImportedAccount struct {
	Account accounts.Account
	Pool    string
	Label   string
}

type Summary struct {
	Source             string         `json:"source"`
	TotalAccounts      int            `json:"total_accounts"`
	PoolCounts         map[string]int `json:"pool_counts"`
	StatusCounts       map[string]int `json:"status_counts"`
	ProxyCount         int            `json:"proxy_count"`
	SkipProxySSLVerify bool           `json:"skip_proxy_ssl_verify"`
}

func Load(ctx context.Context, options SourceOptions) (TokensResponse, ConfigResponse, error) {
	var tokens TokensResponse
	var cfg ConfigResponse

	switch {
	case strings.TrimSpace(options.TokensFile) != "":
		if err := readJSONFile(options.TokensFile, &tokens); err != nil {
			return TokensResponse{}, ConfigResponse{}, err
		}
	default:
		if err := fetchJSON(ctx, options, "/v1/admin/tokens", &tokens); err != nil {
			return TokensResponse{}, ConfigResponse{}, err
		}
	}

	switch {
	case strings.TrimSpace(options.ConfigFile) != "":
		if err := readJSONFile(options.ConfigFile, &cfg); err != nil {
			return TokensResponse{}, ConfigResponse{}, err
		}
	default:
		if err := fetchJSON(ctx, options, "/v1/admin/config", &cfg); err != nil {
			return TokensResponse{}, ConfigResponse{}, err
		}
	}

	if len(tokens.Tokens) == 0 {
		return TokensResponse{}, ConfigResponse{}, errors.New("live token 返回为空")
	}

	return tokens, cfg, nil
}

func BuildAccounts(tokens TokensResponse, cfg ConfigResponse) ([]ImportedAccount, Summary, error) {
	proxies := slices.Clone(cfg.Proxy.BaseProxyURL)
	if len(proxies) == 0 {
		proxies = slices.Clone(cfg.Proxy.AssetProxyURL)
	}
	if len(proxies) == 0 {
		return nil, Summary{}, errors.New("live proxy 列表为空")
	}

	orderedPools := orderedPools(tokens.Tokens)
	nameSeen := map[string]int{}
	imported := make([]ImportedAccount, 0)
	summary := Summary{
		PoolCounts:         map[string]int{},
		StatusCounts:       map[string]int{},
		ProxyCount:         len(proxies),
		SkipProxySSLVerify: cfg.Proxy.SkipProxySSLVerify,
	}

	globalIndex := 0
	for _, pool := range orderedPools {
		items := tokens.Tokens[pool]
		poolEnabled := tokens.PoolActive[pool]
		for index, item := range items {
			label := buildSafeLabel(item.Note, globalIndex+1)
			name := dedupeName(fmt.Sprintf("%s-%02d-%s", strings.ToLower(pool), index+1, label), nameSeen)
			proxy := proxies[globalIndex%len(proxies)]
			status, isolated := mapStatus(poolEnabled, item.Status)
			imported = append(imported, ImportedAccount{
				Pool:  pool,
				Label: label,
				Account: accounts.Account{
					ID:              uuid.NewString(),
					Name:            name,
					AccessToken:     strings.TrimSpace(item.Token),
					Pool:            pool,
					ProxyURL:        ptr(proxy),
					Status:          status,
					Isolated:        isolated,
					VideoRemarkHint: accounts.HasVideoRemarkHint(item.Note),
				},
			})
			summary.TotalAccounts++
			summary.PoolCounts[pool]++
			summary.StatusCounts[string(status)]++
			globalIndex++
		}
	}

	if summary.TotalAccounts == 0 {
		return nil, Summary{}, errors.New("没有可导入的账号")
	}

	return imported, summary, nil
}

func orderedPools(items map[string][]LiveToken) []string {
	if len(items) == 0 {
		return nil
	}
	order := []string{"ssoBasic", "ssoSuper"}
	seen := map[string]bool{}
	result := make([]string, 0, len(items))
	for _, pool := range order {
		if _, ok := items[pool]; ok {
			result = append(result, pool)
			seen[pool] = true
		}
	}
	rest := make([]string, 0, len(items))
	for pool := range items {
		if seen[pool] {
			continue
		}
		rest = append(rest, pool)
	}
	sort.Strings(rest)
	return append(result, rest...)
}

func mapStatus(poolEnabled bool, tokenStatus string) (accounts.Status, bool) {
	normalized := strings.ToLower(strings.TrimSpace(tokenStatus))
	switch normalized {
	case "isolated":
		return accounts.StatusIsolated, true
	case "limited":
		return accounts.StatusLimited, false
	case "cooling":
		return accounts.StatusCooling, false
	case "disabled":
		return accounts.StatusDisabled, false
	case "active":
		if !poolEnabled {
			return accounts.StatusDisabled, false
		}
		return accounts.StatusActive, false
	default:
		if !poolEnabled {
			return accounts.StatusDisabled, false
		}
		return accounts.StatusActive, false
	}
}

func buildSafeLabel(note string, fallbackIndex int) string {
	trimmed := strings.TrimSpace(note)
	if trimmed == "" {
		return fmt.Sprintf("token-%02d", fallbackIndex)
	}
	trimmed = strings.Split(trimmed, "|")[0]
	trimmed = strings.TrimSpace(trimmed)
	if strings.Contains(trimmed, "@") {
		trimmed = strings.Split(trimmed, "@")[0]
	}
	trimmed = strings.ToLower(trimmed)
	trimmed = nameSanitizer.ReplaceAllString(trimmed, "-")
	trimmed = strings.Trim(trimmed, "-.")
	if trimmed == "" {
		return fmt.Sprintf("token-%02d", fallbackIndex)
	}
	if len(trimmed) > 32 {
		trimmed = trimmed[:32]
		trimmed = strings.Trim(trimmed, "-.")
	}
	if trimmed == "" {
		return fmt.Sprintf("token-%02d", fallbackIndex)
	}
	return trimmed
}

func dedupeName(name string, seen map[string]int) string {
	if seen[name] == 0 {
		seen[name] = 1
		return name
	}
	seen[name]++
	return fmt.Sprintf("%s-%02d", name, seen[name])
}

func readJSONFile(path string, target any) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取文件失败 %s: %w", path, err)
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("解析 JSON 失败 %s: %w", path, err)
	}
	return nil
}

func fetchJSON(ctx context.Context, options SourceOptions, path string, target any) error {
	baseURL := strings.TrimRight(strings.TrimSpace(options.BaseURL), "/")
	if baseURL == "" {
		return errors.New("缺少 source base url")
	}
	adminKey := strings.TrimSpace(options.AdminKey)
	if adminKey == "" {
		return errors.New("缺少 source admin key")
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+adminKey)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("请求 %s 失败: http %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("解析 %s JSON 失败: %w", path, err)
	}
	return nil
}

func ptr(value string) *string {
	return &value
}
