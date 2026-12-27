ALTER TABLE short_urls
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;

-- Partial index keeps expiration lookups and future cleanup jobs fast
-- while ignoring permanent links (expires_at IS NULL).
CREATE INDEX IF NOT EXISTS idx_short_urls_expires_at
    ON short_urls (expires_at)
    WHERE expires_at IS NOT NULL;
