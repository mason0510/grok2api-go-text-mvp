-- 测试日期：2026-04-08
-- 文档版本：v1.0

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
    video_checked_at TIMESTAMPTZ,
    video_last_error TEXT,
    video_success_count BIGINT NOT NULL DEFAULT 0,
    video_fail_count BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_capable BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_suspect BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_checked_at TIMESTAMPTZ;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_last_error TEXT;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_success_count BIGINT NOT NULL DEFAULT 0;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS video_fail_count BIGINT NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status, isolated);
CREATE INDEX IF NOT EXISTS idx_accounts_last_used ON accounts(last_used_at);
CREATE INDEX IF NOT EXISTS idx_accounts_video_capable ON accounts(video_capable, video_suspect, status, isolated);
