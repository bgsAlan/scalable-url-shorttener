ALTER TABLE short_urls
    ADD COLUMN IF NOT EXISTS last_link_status VARCHAR(20),
    ADD COLUMN IF NOT EXISTS last_http_status INT,
    ADD COLUMN IF NOT EXISTS last_checked_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_status_error TEXT,
    ADD COLUMN IF NOT EXISTS last_response_time_ms INT;

ALTER TABLE short_urls
    DROP CONSTRAINT IF EXISTS short_urls_last_link_status_check;

ALTER TABLE short_urls
    ADD CONSTRAINT short_urls_last_link_status_check
    CHECK (
        last_link_status IS NULL
        OR last_link_status IN ('active', 'redirect', 'broken', 'timeout', 'unreachable', 'unsafe')
    );

ALTER TABLE short_urls
    DROP CONSTRAINT IF EXISTS short_urls_last_http_status_check;

ALTER TABLE short_urls
    ADD CONSTRAINT short_urls_last_http_status_check
    CHECK (
        last_http_status IS NULL
        OR (last_http_status >= 100 AND last_http_status <= 599)
    );

ALTER TABLE short_urls
    DROP CONSTRAINT IF EXISTS short_urls_last_response_time_check;

ALTER TABLE short_urls
    ADD CONSTRAINT short_urls_last_response_time_check
    CHECK (
        last_response_time_ms IS NULL
        OR last_response_time_ms >= 0
    );
