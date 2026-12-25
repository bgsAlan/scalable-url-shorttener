CREATE TABLE IF NOT EXISTS guest_usage (
    guest_key VARCHAR(128) PRIMARY KEY,
    generated_count INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT guest_usage_count_check CHECK (generated_count >= 0)
);
