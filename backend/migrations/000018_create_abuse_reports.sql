CREATE TABLE IF NOT EXISTS abuse_reports (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    short_url_id UUID REFERENCES short_urls (id) ON DELETE SET NULL,
    code VARCHAR(64) NOT NULL,
    reporter_email VARCHAR(255),
    reporter_ip VARCHAR(64),
    reason VARCHAR(40) NOT NULL,
    details TEXT,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    resolution_note TEXT,
    reviewed_by UUID REFERENCES users (id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    resolved_by UUID REFERENCES users (id) ON DELETE SET NULL,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT abuse_reports_reason_check CHECK (
        reason IN ('phishing', 'malware', 'spam', 'scam', 'copyright', 'other')
    ),
    CONSTRAINT abuse_reports_status_check CHECK (
        status IN ('pending', 'reviewing', 'resolved', 'dismissed')
    )
);

CREATE INDEX IF NOT EXISTS idx_abuse_reports_status_created
    ON abuse_reports (status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_abuse_reports_code
    ON abuse_reports (LOWER(code));
