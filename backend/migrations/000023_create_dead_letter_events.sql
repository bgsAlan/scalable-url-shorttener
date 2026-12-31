-- Dead-letter queue for failed asynchronous/webhook events (6.6 Reliability).
CREATE TABLE IF NOT EXISTS failed_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source VARCHAR(60) NOT NULL,
    event_type VARCHAR(80) NOT NULL,
    event_key VARCHAR(128),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message TEXT NOT NULL,
    attempts INT NOT NULL DEFAULT 1,
    max_attempts INT NOT NULL DEFAULT 3,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    next_retry_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT failed_events_status_check CHECK (
        status IN ('pending', 'retrying', 'resolved', 'exhausted')
    ),
    CONSTRAINT failed_events_attempts_check CHECK (attempts >= 0 AND max_attempts >= 1)
);

CREATE INDEX IF NOT EXISTS idx_failed_events_status_created
    ON failed_events (status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_failed_events_event_key
    ON failed_events (event_key)
    WHERE event_key IS NOT NULL;
