ALTER TABLE short_urls
    ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT TRUE;

CREATE INDEX IF NOT EXISTS idx_short_urls_is_active
    ON short_urls (is_active);
