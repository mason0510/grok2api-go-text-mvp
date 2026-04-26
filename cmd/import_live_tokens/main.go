package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/houzi/grok2api-go-text-mvp/internal/accounts"
	"github.com/houzi/grok2api-go-text-mvp/internal/liveimport"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	var (
		databaseURL = flag.String("database-url", envOr("DATABASE_URL", ""), "目标 PostgreSQL DSN")
		sourceURL   = flag.String("source-url", envOr("LIVE_SOURCE_URL", ""), "线上 grok 管理后台 base url")
		adminKey    = flag.String("admin-key", envOr("LIVE_ADMIN_API_KEY", ""), "线上 grok 管理后台 key")
		tokensFile  = flag.String("tokens-file", envOr("LIVE_TOKENS_FILE", ""), "本地 tokens JSON 文件")
		configFile  = flag.String("config-file", envOr("LIVE_CONFIG_FILE", ""), "本地 config JSON 文件")
		apply       = flag.Bool("apply", false, "是否写入本地 PostgreSQL")
	)
	flag.Parse()

	if strings.TrimSpace(*databaseURL) == "" {
		log.Fatal("缺少 -database-url 或 DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	tokens, cfg, err := liveimport.Load(ctx, liveimport.SourceOptions{
		BaseURL:    *sourceURL,
		AdminKey:   *adminKey,
		TokensFile: *tokensFile,
		ConfigFile: *configFile,
	})
	if err != nil {
		log.Fatalf("加载 live 数据失败: %v", err)
	}

	imported, summary, err := liveimport.BuildAccounts(tokens, cfg)
	if err != nil {
		log.Fatalf("构建导入快照失败: %v", err)
	}
	summary.Source = sourceLabel(*sourceURL, *tokensFile, *configFile)

	output := map[string]any{
		"summary":  summary,
		"accounts": preview(imported),
		"apply":    *apply,
	}

	if *apply {
		pool, err := pgxpool.New(ctx, *databaseURL)
		if err != nil {
			log.Fatalf("连接 PostgreSQL 失败: %v", err)
		}
		defer pool.Close()

		repo := accounts.NewRepository(pool)
		if err := repo.EnsureSchema(ctx); err != nil {
			log.Fatalf("初始化 schema 失败: %v", err)
		}
		items := make([]accounts.Account, 0, len(imported))
		for _, item := range imported {
			items = append(items, item.Account)
		}
		if err := repo.ReplaceAll(ctx, items); err != nil {
			log.Fatalf("写入 PostgreSQL 失败: %v", err)
		}
		output["applied_count"] = len(items)
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		log.Fatalf("输出结果失败: %v", err)
	}
}

func sourceLabel(sourceURL, tokensFile, configFile string) string {
	if strings.TrimSpace(sourceURL) != "" {
		return strings.TrimSpace(sourceURL)
	}
	if strings.TrimSpace(tokensFile) != "" || strings.TrimSpace(configFile) != "" {
		return fmt.Sprintf("files:%s|%s", strings.TrimSpace(tokensFile), strings.TrimSpace(configFile))
	}
	return "unknown"
}

func preview(items []liveimport.ImportedAccount) []map[string]any {
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		proxyHost := "direct"
		if item.Account.ProxyURL != nil {
			proxyHost = maskProxy(*item.Account.ProxyURL)
		}
		result = append(result, map[string]any{
			"name":              item.Account.Name,
			"pool":              item.Account.Pool,
			"status":            item.Account.Status,
			"proxy_host":        proxyHost,
			"token_mask":        maskToken(item.Account.AccessToken),
			"video_remark_hint": item.Account.VideoRemarkHint,
		})
	}
	return result
}

func maskToken(token string) string {
	trimmed := strings.TrimSpace(token)
	if len(trimmed) <= 14 {
		return trimmed
	}
	return trimmed[:8] + "..." + trimmed[len(trimmed)-6:]
}

func maskProxy(proxy string) string {
	trimmed := strings.TrimSpace(proxy)
	if trimmed == "" {
		return "direct"
	}
	if idx := strings.LastIndex(trimmed, "@"); idx >= 0 && idx < len(trimmed)-1 {
		return trimmed[idx+1:]
	}
	return trimmed
}

func envOr(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value != "" {
		return value
	}
	return fallback
}
