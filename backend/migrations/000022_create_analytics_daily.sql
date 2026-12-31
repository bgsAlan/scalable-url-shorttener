-- Pre-aggregated daily click metrics for fast long-range analytics queries (6.4 Performance Optimization).
CREATE TABLE IF NOT EXISTS link_analytics_daily (
    short_url_id UUID NOT NULL REFERENCES short_urls (id) ON DELETE CASCADE,
    owner_id UUID REFERENCES users (id) ON DELETE SET NULL,
    day DATE NOT NULL,
    human_clicks BIGINT NOT NULL DEFAULT 0,
    bot_clicks BIGINT NOT NULL DEFAULT 0,
    unique_visitors BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (short_url_id, day),
    CONSTRAINT link_analytics_daily_human_check CHECK (human_clicks >= 0),
    CONSTRAINT link_analytics_daily_bot_check CHECK (bot_clicks >= 0),
    CONSTRAINT link_analytics_daily_unique_check CHECK (unique_visitors >= 0)
);

CREATE INDEX IF NOT EXISTS idx_link_analytics_daily_owner_day
    ON link_analytics_daily (owner_id, day DESC)
    WHERE owner_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_link_analytics_daily_day
    ON link_analytics_daily (day DESC);
