CREATE TABLE IF NOT EXISTS short_urls (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users (id) ON DELETE SET NULL,
    code VARCHAR(32) NOT NULL,
    original_url TEXT NOT NULL,
    normalized_url TEXT NOT NULL,
    mode VARCHAR(10) NOT NULL DEFAULT 'auto',
    collision_retries INT NOT NULL DEFAULT 0,
    clicks BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT short_urls_mode_check CHECK (mode IN ('auto', 'custom')),
    CONSTRAINT short_urls_code_length_check CHECK (char_length(code) >= 3 AND char_length(code) <= 32),
    CONSTRAINT short_urls_collision_retries_check CHECK (collision_retries >= 0),
    CONSTRAINT short_urls_clicks_check CHECK (clicks >= 0)
);

-- Uniqueness enforced case-insensitively so "Docs" and "docs" collide at the DB level
CREATE UNIQUE INDEX IF NOT EXISTS idx_short_urls_code_lower_unique
    ON short_urls (LOWER(code));

CREATE INDEX IF NOT EXISTS idx_short_urls_user_created
    ON short_urls (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_short_urls_created_at
    ON short_urls (created_at DESC);
