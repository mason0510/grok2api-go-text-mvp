package config

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

type ProjectAPIKey struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Remark   string `json:"remark"`
	Enabled  bool   `json:"enabled"`
	RPMLimit int    `json:"rpm_limit"`
}

type APIKeyIdentity struct {
	Name     string
	Source   string
	Remark   string
	RPMLimit int
}

type Config struct {
	AppEnv                   string
	ServerHost               string
	ServerPort               int
	LogLevel                 string
	DatabaseURL              string
	RedisURL                 string
	APIKeys                  []string
	ProjectAPIKeys           []ProjectAPIKey
	ProjectAPIKeyDefaultRPM  int
	AdminAPIKey              string
	UpstreamBaseURL          string
	UpstreamAPIKey           string
	UpstreamAuthMode         string
	UpstreamModelsPath       string
	UpstreamChatPath         string
	UpstreamResponsesPath    string
	UpstreamImagesPath       string
	UpstreamVideosPath       string
	UpstreamHealthPath       string
	GrokWebVideoRunner       string
	GrokWebVideoHelper       string
	VideoAllowedAccountNames []string
	UpstreamTimeout          time.Duration
	AllowedTextModels        []string
	SchedulerEnabled         bool
	SchedulerInterval        time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		AppEnv:                   getenv("APP_ENV", "development"),
		ServerHost:               getenv("SERVER_HOST", "127.0.0.1"),
		ServerPort:               getenvInt("SERVER_PORT", 18035),
		LogLevel:                 strings.ToLower(getenv("LOG_LEVEL", "info")),
		DatabaseURL:              strings.TrimSpace(os.Getenv("DATABASE_URL")),
		RedisURL:                 strings.TrimSpace(os.Getenv("REDIS_URL")),
		APIKeys:                  splitCSV(getenv("API_KEYS", getenv("API_KEY", ""))),
		ProjectAPIKeys:           nil,
		ProjectAPIKeyDefaultRPM:  getenvInt("PROJECT_API_KEY_DEFAULT_RPM", 60),
		AdminAPIKey:              strings.TrimSpace(os.Getenv("ADMIN_API_KEY")),
		UpstreamBaseURL:          strings.TrimRight(strings.TrimSpace(os.Getenv("UPSTREAM_BASE_URL")), "/"),
		UpstreamAPIKey:           strings.TrimSpace(os.Getenv("UPSTREAM_API_KEY")),
		UpstreamAuthMode:         strings.ToLower(getenv("UPSTREAM_AUTH_MODE", "account")),
		UpstreamModelsPath:       getenv("UPSTREAM_MODELS_PATH", "/v1/models"),
		UpstreamChatPath:         getenv("UPSTREAM_CHAT_COMPLETIONS_PATH", "/v1/chat/completions"),
		UpstreamResponsesPath:    getenv("UPSTREAM_RESPONSES_PATH", "/v1/responses"),
		UpstreamImagesPath:       getenv("UPSTREAM_IMAGES_GENERATIONS_PATH", "/v1/images/generations"),
		UpstreamVideosPath:       getenv("UPSTREAM_VIDEOS_PATH", "/v1/videos"),
		UpstreamHealthPath:       getenv("UPSTREAM_HEALTH_PATH", "/v1/models"),
		GrokWebVideoRunner:       getenv("GROK_WEB_VIDEO_HELPER_RUNNER", "scripts/run_curlcffi_helper_in_grok2api_container.sh"),
		GrokWebVideoHelper:       getenv("GROK_WEB_VIDEO_HELPER_SCRIPT", "scripts/probe_grok_web_video_curlcffi.py"),
		VideoAllowedAccountNames: splitCSV(getenv("VIDEO_ALLOWED_ACCOUNT_NAMES", "ssosuper-01-arshtierardi83,ssosuper-05-gravoi.rokel62")),
		UpstreamTimeout:          getenvDuration("UPSTREAM_TIMEOUT", 90*time.Second),
		AllowedTextModels:        splitCSV(getenv("ALLOWED_TEXT_MODELS", "")),
		SchedulerEnabled:         getenvBool("SCHEDULER_ENABLED", true),
		SchedulerInterval:        getenvDuration("SCHEDULER_INTERVAL", 2*time.Minute),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("缺少 DATABASE_URL")
	}
	if cfg.RedisURL == "" {
		return Config{}, errors.New("缺少 REDIS_URL")
	}
	if cfg.UpstreamBaseURL == "" {
		return Config{}, errors.New("缺少 UPSTREAM_BASE_URL")
	}
	projectAPIKeys, err := parseProjectAPIKeys(os.Getenv("PROJECT_API_KEYS"))
	if err != nil {
		return Config{}, err
	}
	cfg.ProjectAPIKeys = projectAPIKeys
	switch cfg.UpstreamAuthMode {
	case "account", "config":
	default:
		return Config{}, errors.New("UPSTREAM_AUTH_MODE 只能是 account 或 config")
	}
	if cfg.UpstreamAuthMode == "config" && cfg.UpstreamAPIKey == "" {
		return Config{}, errors.New("UPSTREAM_AUTH_MODE=config 时必须配置 UPSTREAM_API_KEY")
	}
	if len(cfg.VideoAllowedAccountNames) == 0 {
		return Config{}, errors.New("缺少 VIDEO_ALLOWED_ACCOUNT_NAMES，视频账号调度必须显式限定 allowlist")
	}
	if len(cfg.APIKeys) == 0 && len(cfg.ProjectAPIKeys) == 0 {
		return Config{}, errors.New("缺少 API_KEY/API_KEYS 或 PROJECT_API_KEYS")
	}
	if cfg.ProjectAPIKeyDefaultRPM < 0 {
		return Config{}, errors.New("PROJECT_API_KEY_DEFAULT_RPM 不能为负数")
	}
	if err := validateProjectAPIKeys(cfg.ProjectAPIKeys); err != nil {
		return Config{}, err
	}
	if cfg.AdminAPIKey == "" {
		return Config{}, errors.New("缺少 ADMIN_API_KEY")
	}
	return cfg, nil
}

func (c Config) ListenAddress() string {
	return c.ServerHost + ":" + strconv.Itoa(c.ServerPort)
}

func (c Config) IsAllowedAPIKey(key string) bool {
	_, ok := c.ResolveAPIKey(key)
	return ok
}

func (c Config) ResolveAPIKey(key string) (APIKeyIdentity, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return APIKeyIdentity{}, false
	}
	for _, item := range c.APIKeys {
		if item == key {
			return APIKeyIdentity{
				Name:     "legacy",
				Source:   "legacy",
				Remark:   "兼容旧 API_KEY/API_KEYS",
				RPMLimit: 0,
			}, true
		}
	}
	for _, item := range c.ProjectAPIKeys {
		if !item.Enabled {
			continue
		}
		if item.Key == key {
			rpmLimit := item.RPMLimit
			if rpmLimit <= 0 {
				rpmLimit = c.ProjectAPIKeyDefaultRPM
			}
			return APIKeyIdentity{
				Name:     item.Name,
				Source:   "project",
				Remark:   item.Remark,
				RPMLimit: rpmLimit,
			}, true
		}
	}
	return APIKeyIdentity{}, false
}

func getenv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func splitCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, item := range parts {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func parseProjectAPIKeys(raw string) ([]ProjectAPIKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var items []ProjectAPIKey
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, errors.New("PROJECT_API_KEYS 不是合法 JSON: " + err.Error())
	}
	for i := range items {
		items[i].Key = strings.TrimSpace(items[i].Key)
		items[i].Name = strings.TrimSpace(items[i].Name)
		items[i].Remark = strings.TrimSpace(items[i].Remark)
	}
	return items, nil
}

func validateProjectAPIKeys(items []ProjectAPIKey) error {
	seenName := map[string]struct{}{}
	seenKey := map[string]struct{}{}
	for _, item := range items {
		item.Key = strings.TrimSpace(item.Key)
		item.Name = strings.TrimSpace(item.Name)
		if item.Key == "" {
			return errors.New("PROJECT_API_KEYS 存在空 key")
		}
		if item.Name == "" {
			return errors.New("PROJECT_API_KEYS 存在空 name")
		}
		if item.RPMLimit < 0 {
			return errors.New("PROJECT_API_KEYS 的 rpm_limit 不能为负数")
		}
		if _, ok := seenKey[item.Key]; ok {
			return errors.New("PROJECT_API_KEYS 存在重复 key")
		}
		if _, ok := seenName[item.Name]; ok {
			return errors.New("PROJECT_API_KEYS 存在重复 name")
		}
		seenKey[item.Key] = struct{}{}
		seenName[item.Name] = struct{}{}
	}
	return nil
}
