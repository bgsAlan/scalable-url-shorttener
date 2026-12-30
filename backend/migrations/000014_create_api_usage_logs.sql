CREATE TABLE IF NOT EXISTS api_usage_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    api_key_id UUID NOT NULL REFERENCES api_keys (id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    method VARCHAR(10) NOT NULL,
    path VARCHAR(255) NOT NULL,
    status_code SMALLINT NOT NULL,
    latency_ms INT NOT NULL DEFAULT 0,
    ip_address VARCHAR(64),
    requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_api_usage_logs_user_time
    ON api_usage_logs (user_id, requested_at DESC);

CREATE INDEX IF NOT EXISTS idx_api_usage_logs_key_time
    ON api_usage_logs (api_key_id, requested_at DESC);

CREATE INDEX IF NOT EXISTS idx_api_usage_logs_requested_at
    ON api_usage_logs (requested_at DESC);
