ALTER TABLE short_urls
    ADD COLUMN IF NOT EXISTS redirect_code SMALLINT NOT NULL DEFAULT 302,
    ADD COLUMN IF NOT EXISTS last_accessed_at TIMESTAMPTZ;

ALTER TABLE short_urls
    DROP CONSTRAINT IF EXISTS short_urls_redirect_code_check;

ALTER TABLE short_urls
    ADD CONSTRAINT short_urls_redirect_code_check
    CHECK (redirect_code IN (301, 302, 307));
