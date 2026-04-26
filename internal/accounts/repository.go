package accounts

import (
	"context"
	"errors"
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
		       last_checked_at, last_used_at, created_at, updated_at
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
		INSERT INTO accounts (id, name, access_token, pool, proxy_url, status, isolated)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, name, access_token, pool, proxy_url, status, isolated, fail_count,
		          checked_count, success_count, request_count, in_flight, last_error,
		          last_checked_at, last_used_at, created_at, updated_at
	`, input.ID, input.Name, input.AccessToken, input.Pool, input.ProxyURL, input.Status, input.Isolated)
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
			INSERT INTO accounts (id, name, access_token, pool, proxy_url, status, isolated)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, item.ID, item.Name, item.AccessToken, item.Pool, item.ProxyURL, item.Status, item.Isolated); err != nil {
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
		          last_checked_at, last_used_at, created_at, updated_at
	`, accountID, input.Name, input.Pool, input.ProxyURL, input.Status, input.Isolated, input.AccessToken)
	return scanAccount(row)
}

func (r *Repository) AcquireForRequest(ctx context.Context, purpose RequestPurpose) (Account, error) {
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
		          a.last_checked_at, a.last_used_at, a.created_at, a.updated_at
	`
	if purpose.RequiresPaidPool() {
		query = `
			WITH picked AS (
				SELECT id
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
			          a.last_checked_at, a.last_used_at, a.created_at, a.updated_at
		`
	}
	row := tx.QueryRow(ctx, query)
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

func (r *Repository) ReleaseAfterRequest(ctx context.Context, id string, success bool, upstreamStatus int, lastError string) error {
	status := StatusActive
	isolated := false
	failDelta := 0
	if upstreamStatus == 401 || upstreamStatus == 403 {
		status = StatusIsolated
		isolated = true
		failDelta = 1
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
			    status = 'active', isolated = false, fail_count = 0, last_error = NULL, updated_at = NOW()
			WHERE id = $1
		`, id)
		return err
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE accounts
		SET in_flight = GREATEST(in_flight - 1, 0),
		    status = $2,
		    isolated = $3,
		    fail_count = fail_count + $4,
		    last_error = NULLIF($5, ''),
		    updated_at = NOW()
		WHERE id = $1
	`, id, status, isolated, failDelta, lastError)
	return err
}

func (r *Repository) ListForScheduler(ctx context.Context) ([]Account, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, name, access_token, pool, proxy_url, status, isolated, fail_count,
		       checked_count, success_count, request_count, in_flight, last_error,
		       last_checked_at, last_used_at, created_at, updated_at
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
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status, isolated);
CREATE INDEX IF NOT EXISTS idx_accounts_last_used ON accounts(last_used_at);
`
