CREATE TABLE IF NOT EXISTS api_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name VARCHAR(100) NOT NULL,
    key_prefix VARCHAR(24) NOT NULL,
    key_hash VARCHAR(64) NOT NULL UNIQUE,
    scopes TEXT[] NOT NULL DEFAULT ARRAY['links:read', 'links:write', 'analytics:read']::TEXT[],
    rate_limit_per_min INT NOT NULL DEFAULT 60,
    daily_quota INT NOT NULL DEFAULT 5000,
    requests_count BIGINT NOT NULL DEFAULT 0,
    last_used_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT api_keys_rate_limit_check CHECK (rate_limit_per_min > 0 AND rate_limit_per_min <= 10000),
    CONSTRAINT api_keys_daily_quota_check CHECK (daily_quota > 0 AND daily_quota <= 1000000)
);

CREATE INDEX IF NOT EXISTS idx_api_keys_user_id
    ON api_keys (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_api_keys_active_hash
    ON api_keys (key_hash)
    WHERE revoked_at IS NULL;
