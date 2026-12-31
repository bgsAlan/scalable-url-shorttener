-- Database constraints & targeted indexes for 6.2 Database Management.
-- Guards are idempotent so repeated runs / fresh migrations succeed cleanly.

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'api_usage_logs_method_check') THEN
        ALTER TABLE api_usage_logs
            ADD CONSTRAINT api_usage_logs_method_check
            CHECK (method IN ('GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'));
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'api_usage_logs_status_code_check') THEN
        ALTER TABLE api_usage_logs
            ADD CONSTRAINT api_usage_logs_status_code_check
            CHECK (status_code >= 100 AND status_code <= 599);
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'api_usage_logs_latency_check') THEN
        ALTER TABLE api_usage_logs
            ADD CONSTRAINT api_usage_logs_latency_check
            CHECK (latency_ms >= 0);
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'webhooks_name_not_empty') THEN
        ALTER TABLE webhooks
            ADD CONSTRAINT webhooks_name_not_empty
            CHECK (char_length(btrim(name)) >= 1);
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'webhooks_url_not_empty') THEN
        ALTER TABLE webhooks
            ADD CONSTRAINT webhooks_url_not_empty
            CHECK (char_length(btrim(url)) >= 8);
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'webhook_deliveries_status_code_check') THEN
        ALTER TABLE webhook_deliveries
            ADD CONSTRAINT webhook_deliveries_status_code_check
            CHECK (status_code IS NULL OR (status_code >= 100 AND status_code <= 599));
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'webhook_deliveries_response_time_check') THEN
        ALTER TABLE webhook_deliveries
            ADD CONSTRAINT webhook_deliveries_response_time_check
            CHECK (response_time_ms >= 0);
    END IF;
END $$;

-- Targeted composite/partial indexes for admin & developer queries
CREATE INDEX IF NOT EXISTS idx_audit_logs_target
    ON audit_logs (target_type, target_id, created_at DESC)
    WHERE target_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_abuse_reports_short_url_id
    ON abuse_reports (short_url_id)
    WHERE short_url_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_api_usage_logs_key_status_time
    ON api_usage_logs (api_key_id, status_code, requested_at DESC);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_failed
    ON webhook_deliveries (webhook_id, delivered_at DESC)
    WHERE success = FALSE;
