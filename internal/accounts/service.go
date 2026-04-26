package accounts

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/houzi/grok2api-go-text-mvp/internal/config"
	"github.com/houzi/grok2api-go-text-mvp/internal/upstream"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

type Service struct {
	cfg      config.Config
	logger   *slog.Logger
	repo     *Repository
	redis    *redis.Client
	upstream *upstream.Client
}

func NewService(cfg config.Config, logger *slog.Logger, repo *Repository, redisClient *redis.Client, upstreamClient *upstream.Client) *Service {
	return &Service{cfg: cfg, logger: logger, repo: repo, redis: redisClient, upstream: upstreamClient}
}

func (s *Service) AcquireAccount(ctx context.Context, purpose RequestPurpose) (Account, error) {
	account, err := s.repo.AcquireForRequest(ctx, purpose, s.videoAllowedAccountNamesForPurpose(purpose))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Account{}, err
		}
		return Account{}, err
	}
	return account, nil
}

// videoAllowedAccountNamesForPurpose 返回当前请求目的对应的账号白名单。
//
// 视频请求必须强制走已验证账号 allowlist；文本请求保持普通调度，不传任何账号名约束。
func (s *Service) videoAllowedAccountNamesForPurpose(purpose RequestPurpose) []string {
	if purpose != RequestPurposeVideo {
		return nil
	}
	return s.cfg.VideoAllowedAccountNames
}

func (s *Service) ReleaseAccount(ctx context.Context, account Account, purpose RequestPurpose, success bool, upstreamStatus int, lastError string) {
	if err := s.repo.ReleaseAfterRequest(ctx, account.ID, purpose, success, upstreamStatus, lastError); err != nil {
		s.logger.Error("释放账号失败",
			"audit_event", "account_release_failed",
			"account_id", account.ID,
			"purpose", purpose,
			"success", success,
			"upstream_status", upstreamStatus,
			"last_error", auditErrorSummary(lastError),
			"error", err,
		)
		return
	}
	s.logger.Info("账号释放完成",
		"audit_event", "account_released",
		"account_id", account.ID,
		"purpose", purpose,
		"success", success,
		"upstream_status", upstreamStatus,
		"last_error", auditErrorSummary(lastError),
	)
}

func auditErrorSummary(value string) string {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) <= 300 {
		return trimmed
	}
	return trimmed[:300] + "..."
}

func (s *Service) ListAccounts(ctx context.Context) ([]Account, error) {
	return s.repo.List(ctx)
}

func (s *Service) CreateAccount(ctx context.Context, input Account) (Account, error) {
	return s.repo.Create(ctx, input)
}

func (s *Service) UpdateAccount(ctx context.Context, accountID string, input AccountUpdate) (Account, error) {
	return s.repo.Update(ctx, accountID, input)
}

func (s *Service) RunScheduler(ctx context.Context) {
	if err := s.runOnePass(ctx); err != nil {
		s.logger.Error("scheduler 首轮执行失败", "audit_event", "scheduler_pass_failed", "phase", "initial", "error", err)
	}
	ticker := time.NewTicker(s.cfg.SchedulerInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.logger.Info("scheduler 已停止", "reason", ctx.Err())
			return
		case <-ticker.C:
			if err := s.runOnePass(ctx); err != nil {
				s.logger.Error("scheduler 执行失败", "audit_event", "scheduler_pass_failed", "phase", "periodic", "error", err)
			}
		}
	}
}

func (s *Service) runOnePass(ctx context.Context) error {
	startedAt := time.Now()
	s.logger.Info("scheduler 本轮开始", "audit_event", "scheduler_pass_started")
	lockKey := "grok2api:scheduler:probe"
	locked, err := s.redis.SetNX(ctx, lockKey, "1", s.cfg.SchedulerInterval).Result()
	if err != nil {
		return err
	}
	if !locked {
		s.logger.Info("scheduler 跳过：未拿到 Redis 锁", "audit_event", "scheduler_pass_skipped", "reason", "lock_not_acquired")
		return nil
	}
	defer s.redis.Del(ctx, lockKey)

	accounts, err := s.repo.ListForScheduler(ctx)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		s.logger.Warn("scheduler 未发现可检查账号", "audit_event", "scheduler_pass_no_accounts", "checked", 0)
		return nil
	}

	checked := 0
	for _, account := range accounts {
		result := s.upstream.Probe(ctx, account.ID, account.AccessToken, account.ProxyURL)
		if err := s.repo.UpdateProbeResult(ctx, account.ID, ProbeResult{HTTPStatus: result.StatusCode, Error: result.Error}); err != nil {
			s.logger.Error("更新账号探针结果失败",
				"audit_event", "scheduler_probe_update_failed",
				"account_id", account.ID,
				"status_code", result.StatusCode,
				"error", err,
			)
			continue
		}
		checked++
		s.logger.Info("scheduler 探针完成",
			"audit_event", "scheduler_probe_completed",
			"account_id", account.ID,
			"status_code", result.StatusCode,
			"probe_error", auditErrorSummary(result.Error),
		)
	}
	if checked == 0 {
		return errors.New("scheduler 本轮 checked=0")
	}
	s.logger.Info("scheduler 本轮结束",
		"audit_event", "scheduler_pass_completed",
		"checked", checked,
		"latency_ms", time.Since(startedAt).Milliseconds(),
	)
	return nil
}
