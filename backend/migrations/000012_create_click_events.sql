CREATE TABLE IF NOT EXISTS click_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    short_url_id UUID NOT NULL REFERENCES short_urls (id) ON DELETE CASCADE,
    owner_id UUID REFERENCES users (id) ON DELETE SET NULL,
    code VARCHAR(32) NOT NULL,
    visitor_hash VARCHAR(64) NOT NULL,
    is_bot BOOLEAN NOT NULL DEFAULT FALSE,
    bot_name VARCHAR(64),
    country VARCHAR(8) NOT NULL DEFAULT 'XX',
    city VARCHAR(100),
    device_type VARCHAR(20) NOT NULL DEFAULT 'unknown',
    browser VARCHAR(40) NOT NULL DEFAULT 'Unknown',
    os VARCHAR(40) NOT NULL DEFAULT 'Unknown',
    referrer_url TEXT,
    referrer_host VARCHAR(255),
    traffic_source VARCHAR(40) NOT NULL DEFAULT 'direct',
    utm_source VARCHAR(100),
    utm_medium VARCHAR(100),
    utm_campaign VARCHAR(100),
    utm_term VARCHAR(100),
    utm_content VARCHAR(100),
    redirect_status SMALLINT NOT NULL DEFAULT 302,
    clicked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT click_events_device_type_check CHECK (
        device_type IN ('desktop', 'mobile', 'tablet', 'bot', 'unknown')
    ),
    CONSTRAINT click_events_traffic_source_check CHECK (
        traffic_source IN ('direct', 'search', 'social', 'email', 'referral', 'campaign')
    )
);

CREATE INDEX IF NOT EXISTS idx_click_events_short_url_time
    ON click_events (short_url_id, clicked_at DESC);

CREATE INDEX IF NOT EXISTS idx_click_events_owner_time
    ON click_events (owner_id, clicked_at DESC);

CREATE INDEX IF NOT EXISTS idx_click_events_clicked_at
    ON click_events (clicked_at DESC);

CREATE INDEX IF NOT EXISTS idx_click_events_human_short_url_time
    ON click_events (short_url_id, clicked_at DESC)
    WHERE is_bot = FALSE;

CREATE INDEX IF NOT EXISTS idx_click_events_human_visitor
    ON click_events (owner_id, visitor_hash, clicked_at DESC)
    WHERE is_bot = FALSE;
