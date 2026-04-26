package platform

import (
	"context"

	"github.com/houzi/grok2api-go-text-mvp/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

func NewPostgres(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	poolConfig.MaxConns = 20
	return pgxpool.NewWithConfig(ctx, poolConfig)
}
