package accounts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool *pgxpool.Pool
}

type SchedulerSummary struct {
	TotalAccounts   int64 `json:"total_accounts"`
	ActiveAccounts  int64 `json:"active_accounts"`
	CheckedAccounts int64 `json:"checked_accounts"`
	TotalChecks     int64 `json:"total_checks"`
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// resolveVideoAllowedAccountNames 解析视频账号 allowlist。
//
// 视频生成必须按已验证账号名白名单调度；传入空列表时保持 fail closed，
// 让 SQL 的 ANY('{}') 不匹配任何账号，避免误把普通 ssoSuper 账号拉入视频链路。
func resolveVideoAllowedAccountNames(values ...[]string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values[0]))
	result := make([]string, 0, len(values[0]))
	for _, value := range values[0] {
		name := strings.TrimSpace(value)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		result = append(result, name)
	}
	return result
}

func (r *Repository) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}

func (r *Repository) EnsureSchema(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, initSchemaSQL)
	return err
}

func (r *Repository) List(ctx context.Context) ([]Account, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, name, access_token, pool, proxy_url, status, isolated, fail_count,
		       checked_count, success_count, request_count, in_flight, last_error,
		       last_checked_at, last_used_at, video_capable, video_suspect, video_remark_hint,
		       video_checked_at, video_last_error, video_success_count, video_fail_count,
		       created_at, updated_at
		FROM accounts
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAccounts(rows)
}

func (r *Repository) SchedulerSummary(ctx context.Context) (SchedulerSummary, error) {
	var summary SchedulerSummary
	err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) AS total_accounts,
			COUNT(*) FILTER (WHERE status = 'active' AND isolated = false) AS active_accounts,
			COUNT(*) FILTER (WHERE checked_count > 0) AS checked_accounts,
			COALESCE(SUM(checked_count), 0) AS total_checks
		FROM accounts
	`).Scan(
		&summary.TotalAccounts,
		&summary.ActiveAccounts,
		&summary.CheckedAccounts,
		&summary.TotalChecks,
	)
	return summary, err
}

func (r *Repository) Create(ctx context.Context, input Account) (Account, error) {
	if input.ID == "" {
		input.ID = uuid.NewString()
	}
	if input.Status == "" {
		input.Status = StatusActive
	}
	row := r.pool.QueryRow(ctx, `
		INSERT INTO accounts (id, name, access_token, pool, proxy_url, status, isolated, video_remark_hint)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, name, access_token, pool, proxy_url, status, isolated, fail_count,
		          checked_count, success_count, request_count, in_flight, last_error,
		          last_checked_at, last_used_at, video_capable, video_suspect, video_remark_hint,
		          video_checked_at, video_last_error, video_success_count, video_fail_count,
		          created_at, updated_at
	`, input.ID, input.Name, input.AccessToken, input.Pool, input.ProxyURL, input.Status, input.Isolated, input.VideoRemarkHint)
	return scanAccount(row)
}

func (r *Repository) ReplaceAll(ctx context.Context, items []Account) error {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM accounts`); err != nil {
		return err
	}

	for _, item := range items {
		if item.ID == "" {
			item.ID = uuid.NewString()
		}
		if item.Status == "" {
			item.Status = StatusActive
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO accounts (id, name, access_token, pool, proxy_url, status, isolated, video_remark_hint)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, item.ID, item.Name, item.AccessToken, item.Pool, item.ProxyURL, item.Status, item.Isolated, item.VideoRemarkHint); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

func (r *Repository) Update(ctx context.Context, accountID string, input AccountUpdate) (Account, error) {
	if input.Status == "" {
		input.Status = StatusActive
	}
	row := r.pool.QueryRow(ctx, `
		UPDATE accounts
		SET name = $2,
		    pool = $3,
		    proxy_url = $4,
		    status = $5,
		    isolated = $6,
		    access_token = CASE WHEN $7 <> '' THEN $7 ELSE access_token END,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, name, access_token, pool, proxy_url, status, isolated, fail_count,
		          checked_count, success_count, request_count, in_flight, last_error,
		          last_checked_at, last_used_at, video_capable, video_suspect, video_remark_hint,
		          video_checked_at, video_last_error, video_success_count, video_fail_count,
		          created_at, updated_at
	`, accountID, input.Name, input.Pool, input.ProxyURL, input.Status, input.Isolated, input.AccessToken)
	return scanAccount(row)
}

func (r *Repository) AcquireForRequest(ctx context.Context, purpose RequestPurpose, videoAllowedAccountNames ...[]string) (Account, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Account{}, err
	}
	defer tx.Rollback(ctx)

	query := `
		WITH picked AS (
			SELECT id
			FROM accounts
			WHERE status = 'active' AND isolated = false
			ORDER BY in_flight ASC, last_used_at NULLS FIRST, last_checked_at DESC NULLS LAST, created_at ASC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE accounts a
		SET in_flight = a.in_flight + 1,
		    request_count = a.request_count + 1,
		    last_used_at = NOW(),
		    updated_at = NOW()
		FROM picked
		WHERE a.id = picked.id
		RETURNING a.id, a.name, a.access_token, a.pool, a.proxy_url, a.status, a.isolated, a.fail_count,
		          a.checked_count, a.success_count, a.request_count, a.in_flight, a.last_error,
		          a.last_checked_at, a.last_used_at, a.video_capable, a.video_suspect, a.video_remark_hint,
		          a.video_checked_at, a.video_last_error, a.video_success_count, a.video_fail_count,
		          a.created_at, a.updated_at
	`
	args := []any{}
	if purpose.RequiresPaidPool() {
		allowedNames := resolveVideoAllowedAccountNames(videoAllowedAccountNames...)
		// 视频运行时必须严格 fail-closed，只信任白名单 + probe 真值；
		// remark hint 仅用于探测候选排序，不得进入 /v1/videos 选号条件。
		query = `
			WITH picked AS (
				SELECT id
				FROM accounts
				WHERE status = 'active'
				  AND isolated = false
				  AND name = ANY($1::text[])
				  AND POSITION('basic' IN LOWER(COALESCE(pool, ''))) = 0
				  AND POSITION('free' IN LOWER(COALESCE(pool, ''))) = 0
				  AND (
					LOWER(COALESCE(pool, '')) = 'ssosuper'
					OR LOWER(COALESCE(pool, '')) = 'supergrok'
					OR POSITION('super' IN LOWER(COALESCE(pool, ''))) > 0
					OR POSITION('paid' IN LOWER(COALESCE(pool, ''))) > 0
				  )
				  AND video_capable = true
				  AND video_suspect = false
				ORDER BY in_flight ASC, last_used_at NULLS FIRST, last_checked_at DESC NULLS LAST, created_at ASC
				LIMIT 1
				FOR UPDATE SKIP LOCKED
			)
			UPDATE accounts a
			SET in_flight = a.in_flight + 1,
			    request_count = a.request_count + 1,
			    last_used_at = NOW(),
			    updated_at = NOW()
			FROM picked
			WHERE a.id = picked.id
			RETURNING a.id, a.name, a.access_token, a.pool, a.proxy_url, a.status, a.isolated, a.fail_count,
			          a.checked_count, a.success_count, a.request_count, a.in_flight, a.last_error,
			          a.last_checked_at, a.last_used_at, a.video_capable, a.video_suspect, a.video_remark_hint,
			          a.video_checked_at, a.video_last_error, a.video_success_count, a.video_fail_count,
			          a.created_at, a.updated_at
		`
		args = append(args, allowedNames)
	}
	row := tx.QueryRow(ctx, query, args...)
	account, err := scanAccount(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Account{}, err
		}
		return Account{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Account{}, err
	}
	return account, nil
}

func (r *Repository) ReleaseAfterRequest(ctx context.Context, id string, purpose RequestPurpose, success bool, upstreamStatus int, lastError string) error {
	status := StatusActive
	isolated := false
	failDelta := 0
	videoCapabilityFailure := purpose == RequestPurposeVideo && IsVideoCapabilityFailure(upstreamStatus, lastError)
	if upstreamStatus == 401 || upstreamStatus == 403 {
		status = StatusIsolated
		isolated = true
		failDelta = 1
	} else if videoCapabilityFailure {
		status = StatusActive
		isolated = false
		failDelta = 0
	} else if upstreamStatus == 429 {
		status = StatusLimited
		failDelta = 1
	} else if upstreamStatus >= 500 {
		status = StatusCooling
		failDelta = 1
	}
	if success {
		_, err := r.pool.Exec(ctx, `
			UPDATE accounts
			SET in_flight = GREATEST(in_flight - 1, 0), success_count = success_count + 1,
			    status = 'active', isolated = false, fail_count = 0, last_error = NULL,
			    video_capable = CASE WHEN $2 = 'video' THEN true ELSE video_capable END,
			    video_suspect = CASE WHEN $2 = 'video' THEN false ELSE video_suspect END,
			    video_checked_at = CASE WHEN $2 = 'video' THEN NOW() ELSE video_checked_at END,
			    video_last_error = CASE WHEN $2 = 'video' THEN NULL ELSE video_last_error END,
			    video_success_count = video_success_count + CASE WHEN $2 = 'video' THEN 1 ELSE 0 END,
			    updated_at = NOW()
			WHERE id = $1
		`, id, string(purpose))
		return err
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE accounts
		SET in_flight = GREATEST(in_flight - 1, 0),
		    status = $2,
		    isolated = $3,
		    fail_count = fail_count + $4,
		    last_error = CASE WHEN $6 = true THEN last_error ELSE NULLIF($5, '') END,
		    video_capable = CASE WHEN $6 = true THEN false ELSE video_capable END,
		    video_suspect = CASE WHEN $6 = true THEN true ELSE video_suspect END,
		    video_checked_at = CASE WHEN $7 = 'video' THEN NOW() ELSE video_checked_at END,
		    video_last_error = CASE WHEN $7 = 'video' THEN NULLIF($5, '') ELSE video_last_error END,
		    video_fail_count = video_fail_count + CASE WHEN $7 = 'video' THEN 1 ELSE 0 END,
		    updated_at = NOW()
		WHERE id = $1
	`, id, status, isolated, failDelta, lastError, videoCapabilityFailure, string(purpose))
	return err
}

func (r *Repository) ListForScheduler(ctx context.Context) ([]Account, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, name, access_token, pool, proxy_url, status, isolated, fail_count,
		       checked_count, success_count, request_count, in_flight, last_error,
		       last_checked_at, last_used_at, video_capable, video_suspect, video_remark_hint,
		       video_checked_at, video_last_error, video_success_count, video_fail_count,
		       created_at, updated_at
		FROM accounts
		WHERE status <> 'disabled'
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAccounts(rows)
}

func (r *Repository) ListVideoProbeCandidates(ctx context.Context, poolFilter string, limit int) ([]Account, error) {
	query := `
		SELECT id, name, access_token, pool, proxy_url, status, isolated, fail_count,
		       checked_count, success_count, request_count, in_flight, last_error,
		       last_checked_at, last_used_at, video_capable, video_suspect, video_remark_hint,
		       video_checked_at, video_last_error, video_success_count, video_fail_count,
		       created_at, updated_at
		FROM accounts
		WHERE status = 'active'
		  AND isolated = false
		  AND POSITION('basic' IN LOWER(COALESCE(pool, ''))) = 0
		  AND POSITION('free' IN LOWER(COALESCE(pool, ''))) = 0
		  AND (
			LOWER(COALESCE(pool, '')) = 'ssosuper'
			OR LOWER(COALESCE(pool, '')) = 'supergrok'
			OR POSITION('super' IN LOWER(COALESCE(pool, ''))) > 0
			OR POSITION('paid' IN LOWER(COALESCE(pool, ''))) > 0
		  )
		  AND ($1 = '' OR LOWER(COALESCE(pool, '')) = LOWER($1))
		ORDER BY CASE
			WHEN video_capable = true AND video_suspect = false THEN 0
			WHEN video_remark_hint = true THEN 1
			ELSE 2
		END ASC,
		video_checked_at NULLS FIRST,
		created_at ASC
	`
	args := []any{poolFilter}
	if limit > 0 {
		query += ` LIMIT $2`
		args = append(args, limit)
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAccounts(rows)
}

func (r *Repository) UpdateVideoProbeResult(ctx context.Context, accountID string, result VideoProbeResult) error {
	if result.Capable {
		_, err := r.pool.Exec(ctx, `
			UPDATE accounts
			SET video_capable = true,
			    video_suspect = false,
			    video_checked_at = NOW(),
			    video_last_error = NULL,
			    video_success_count = video_success_count + 1,
			    fail_count = 0,
			    last_error = NULL,
			    updated_at = NOW()
			WHERE id = $1
		`, accountID)
		return err
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE accounts
		SET video_capable = false,
		    video_suspect = $2,
		    video_checked_at = NOW(),
		    video_last_error = NULLIF($3, ''),
		    video_fail_count = video_fail_count + 1,
		    updated_at = NOW()
		WHERE id = $1
	`, accountID, result.Suspect, result.Error)
	return err
}

func (r *Repository) ResetInvalidAuthVideoProbe(ctx context.Context, poolFilter string) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE accounts
		SET video_capable = false,
		    video_suspect = false,
		    video_checked_at = NULL,
		    video_last_error = NULL,
		    video_success_count = 0,
		    video_fail_count = 0,
		    updated_at = NOW()
		WHERE ($1 = '' OR LOWER(COALESCE(pool, '')) = LOWER($1))
		  AND LOWER(COALESCE(video_last_error, '')) LIKE '%invalid_api_key%'
	`, strings.TrimSpace(poolFilter))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (r *Repository) UpdateProbeResult(ctx context.Context, accountID string, result ProbeResult) error {
	status := StatusActive
	isolated := false
	failCountExpr := 0
	if result.HTTPStatus >= 200 && result.HTTPStatus < 300 {
		_, err := r.pool.Exec(ctx, `
			UPDATE accounts
			SET checked_count = checked_count + 1,
			    last_checked_at = NOW(),
			    status = 'active',
			    isolated = false,
			    fail_count = 0,
			    last_error = NULL,
			    updated_at = NOW()
			WHERE id = $1
		`, accountID)
		return err
	}
	if result.HTTPStatus == 401 || result.HTTPStatus == 403 {
		status = StatusIsolated
		isolated = true
		failCountExpr = 1
	} else if result.HTTPStatus == 429 {
		status = StatusLimited
		failCountExpr = 1
	} else {
		status = StatusCooling
		failCountExpr = 1
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE accounts
		SET checked_count = checked_count + 1,
		    last_checked_at = NOW(),
		    status = $2,
		    isolated = $3,
		    fail_count = fail_count + $4,
		    last_error = NULLIF($5, ''),
		    updated_at = NOW()
		WHERE id = $1
	`, accountID, status, isolated, failCountExpr, result.Error)
	return err
}

func scanAccounts(rows pgx.Rows) ([]Account, error) {
	items := make([]Account, 0)
	for rows.Next() {
		item, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanAccount(row interface{ Scan(dest ...any) error }) (Account, error) {
	var item Account
	var proxyURL *string
	var lastError *string
	var lastCheckedAt *time.Time
	var lastUsedAt *time.Time
	var videoCheckedAt *time.Time
	var videoLastError *string
	err := row.Scan(
		&item.ID,
		&item.Name,
		&item.AccessToken,
		&item.Pool,
		&proxyURL,
		&item.Status,
		&item.Isolated,
		&item.FailCount,
		&item.CheckedCount,
		&item.SuccessCount,
		&item.RequestCount,
		&item.InFlight,
		&lastError,
		&lastCheckedAt,
		&lastUsedAt,
		&item.VideoCapable,
		&item.VideoSuspect,
		&item.VideoRemarkHint,
		&videoCheckedAt,
		&videoLastError,
		&item.VideoSuccessCount,
		&item.VideoFailCount,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		return Account{}, err
	}
	item.ProxyURL = proxyURL
	item.LastError = lastError
	item.LastCheckedAt = lastCheckedAt
	item.LastUsedAt = lastUsedAt
	item.VideoCheckedAt = videoCheckedAt
	item.VideoLastError = videoLastError
	return item, nil
}

const initSchemaSQL = `
CREATE TABLE IF NOT EXISTS accounts (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    access_token TEXT NOT NULL,
    pool TEXT NOT NULL DEFAULT 'default',
    proxy_url TEXT,
    status TEXT NOT NULL DEFAULT 'active',
    isolated BOOLEAN NOT NULL DEFAULT FALSE,
    fail_count INTEGER NOT NULL DEFAULT 0,
    checked_count BIGINT NOT NULL DEFAULT 0,
    success_count BIGINT NOT NULL DEFAULT 0,
    request_count BIGINT NOT NULL DEFAULT 0,
    in_flight INTEGER NOT NULL DEFAULT 0,
    last_error TEXT,
    last_checked_at TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ,
    video_capable BOOLEAN NOT NULL DEFAULT FALSE,
    video_suspect BOOLEAN NOT NULL DEFAULT FALSE,
    video_remark_hint BOOLEAN NOT NULL DEFAULT FALSE,
    video_checked_at TIMESTAMPTZ,
    video_last_error TEXT,
    video_success_count BIGINT NOT NULL DEFAULT 0,
    video_fail_count BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_capable BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_suspect BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_remark_hint BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_checked_at TIMESTAMPTZ;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_last_error TEXT;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_success_count BIGINT NOT NULL DEFAULT 0;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_fail_count BIGINT NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status, isolated);
CREATE INDEX IF NOT EXISTS idx_accounts_last_used ON accounts(last_used_at);
CREATE INDEX IF NOT EXISTS idx_accounts_video_capable ON accounts(video_capable, video_suspect, status, isolated);
`
