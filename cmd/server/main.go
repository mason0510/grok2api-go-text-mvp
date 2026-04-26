package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/houzi/grok2api-go-text-mvp/internal/accounts"
	"github.com/houzi/grok2api-go-text-mvp/internal/config"
	httpserver "github.com/houzi/grok2api-go-text-mvp/internal/httpserver"
	"github.com/houzi/grok2api-go-text-mvp/internal/logging"
	"github.com/houzi/grok2api-go-text-mvp/internal/platform"
	"github.com/houzi/grok2api-go-text-mvp/internal/upstream"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("加载配置失败", "error", err)
		os.Exit(1)
	}

	logger := logging.New(cfg)
	slog.SetDefault(logger)

	ctx := context.Background()
	pg, err := platform.NewPostgres(ctx, cfg)
	if err != nil {
		logger.Error("连接 PostgreSQL 失败", "error", err)
		os.Exit(1)
	}
	defer pg.Close()

	redisClient, err := platform.NewRedis(ctx, cfg)
	if err != nil {
		logger.Error("连接 Redis 失败", "error", err)
		os.Exit(1)
	}
	defer redisClient.Close()

	repo := accounts.NewRepository(pg)
	if err := repo.Ping(ctx); err != nil {
		logger.Error("PostgreSQL 健康检查失败", "error", err)
		os.Exit(1)
	}
	if err := repo.EnsureSchema(ctx); err != nil {
		logger.Error("初始化 PostgreSQL schema 失败", "error", err)
		os.Exit(1)
	}

	upstreamClient := upstream.NewClient(cfg, logger)
	accountService := accounts.NewService(cfg, logger, repo, redisClient, upstreamClient)
	router := httpserver.NewRouter(cfg, logger, repo, redisClient, accountService, upstreamClient)
	runtimeCtx, cancelRuntime := context.WithCancel(context.Background())
	defer cancelRuntime()

	httpSrv := &http.Server{
		Addr:              cfg.ListenAddress(),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	if cfg.SchedulerEnabled {
		go accountService.RunScheduler(runtimeCtx)
		logger.Info("token scheduler 已启动", "interval", cfg.SchedulerInterval.String())
	}

	go func() {
		logger.Info("Go 文本 MVP 启动", "addr", cfg.ListenAddress(), "host", cfg.ServerHost, "port", cfg.ServerPort)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("HTTP 服务异常退出", "error", err)
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	logger.Info("收到退出信号，开始优雅关闭")
	cancelRuntime()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP 服务关闭失败", "error", err)
	}
}
