package analytics

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RefreshDailyRollup idempotently aggregates click_events from `since` onward into link_analytics_daily.
func RefreshDailyRollup(ctx context.Context, pool *pgxpool.Pool, since time.Time) (int64, error) {
	sinceDay := time.Date(since.UTC().Year(), since.UTC().Month(), since.UTC().Day(), 0, 0, 0, 0, time.UTC)
	tag, err := pool.Exec(ctx, `
		INSERT INTO link_analytics_daily (short_url_id, owner_id, day, human_clicks, bot_clicks, unique_visitors, updated_at)
		SELECT
			short_url_id,
			owner_id,
			DATE(clicked_at AT TIME ZONE 'UTC') AS day,
			COUNT(*) FILTER (WHERE is_bot = FALSE)::bigint AS human_clicks,
			COUNT(*) FILTER (WHERE is_bot = TRUE)::bigint AS bot_clicks,
			COUNT(DISTINCT visitor_hash) FILTER (WHERE is_bot = FALSE)::bigint AS unique_visitors,
			NOW()
		FROM click_events
		WHERE clicked_at >= $1
		GROUP BY short_url_id, owner_id, DATE(clicked_at AT TIME ZONE 'UTC')
		ON CONFLICT (short_url_id, day) DO UPDATE SET
			owner_id = EXCLUDED.owner_id,
			human_clicks = EXCLUDED.human_clicks,
			bot_clicks = EXCLUDED.bot_clicks,
			unique_visitors = EXCLUDED.unique_visitors,
			updated_at = NOW()
	`, sinceDay)
	if err != nil {
		return 0, fmt.Errorf("refresh link_analytics_daily: %w", err)
	}
	return tag.RowsAffected(), nil
}

// StartRollupWorker refreshes the trailing 2 days of daily rollups periodically until ctx is cancelled.
func StartRollupWorker(ctx context.Context, pool *pgxpool.Pool, interval time.Duration, logger *slog.Logger) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	go func() {
		// Initial warm refresh shortly after boot (non-blocking)
		run := func() {
			rCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			if _, err := RefreshDailyRollup(rCtx, pool, time.Now().UTC().AddDate(0, 0, -2)); err != nil && logger != nil && ctx.Err() == nil {
				logger.Warn("analytics rollup refresh failed", "error", err)
			}
		}
		run()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}
