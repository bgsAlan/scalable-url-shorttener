package analytics

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository interface {
	InsertEvent(ctx context.Context, event ClickEvent) (ClickEvent, error)
	GetSummary(ctx context.Context, filter Filter) (Summary, error)
	GetTrends(ctx context.Context, filter Filter) ([]TimeSeriesPoint, error)
	GetBreakdown(ctx context.Context, filter Filter, dimension string, limit int) ([]BreakdownItem, error)
	GetTopLinks(ctx context.Context, filter Filter, limit int) ([]TopLinkItem, error)
	GetRecentActivity(ctx context.Context, filter Filter, limit int) ([]ClickEvent, error)
	ListEventsForCSV(ctx context.Context, filter Filter, limit int) ([]ClickEvent, error)
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func nullableStr(s string) *string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func buildWhere(filter Filter, includeBotClause bool) (string, []any) {
	conds := make([]string, 0, 5)
	args := make([]any, 0, 5)

	if strings.TrimSpace(filter.OwnerID) != "" {
		args = append(args, strings.TrimSpace(filter.OwnerID))
		conds = append(conds, fmt.Sprintf("c.owner_id = $%d", len(args)))
	}
	if strings.TrimSpace(filter.ShortURLID) != "" {
		args = append(args, strings.TrimSpace(filter.ShortURLID))
		conds = append(conds, fmt.Sprintf("c.short_url_id = $%d", len(args)))
	}
	if filter.From != nil {
		args = append(args, filter.From.UTC())
		conds = append(conds, fmt.Sprintf("c.clicked_at >= $%d", len(args)))
	}
	if filter.To != nil {
		args = append(args, filter.To.UTC())
		conds = append(conds, fmt.Sprintf("c.clicked_at <= $%d", len(args)))
	}
	if includeBotClause && !filter.IncludeBots {
		conds = append(conds, "c.is_bot = FALSE")
	}

	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func (r *PostgresRepository) InsertEvent(ctx context.Context, e ClickEvent) (ClickEvent, error) {
	const query = `
		INSERT INTO click_events (
			short_url_id, owner_id, code, visitor_hash, is_bot, bot_name,
			country, city, device_type, browser, os,
			referrer_url, referrer_host, traffic_source,
			utm_source, utm_medium, utm_campaign, utm_term, utm_content,
			redirect_status, clicked_at
		)
		VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11,
			$12, $13, $14,
			$15, $16, $17, $18, $19,
			$20, $21
		)
		RETURNING id
	`
	err := r.pool.QueryRow(
		ctx,
		query,
		e.ShortURLID,
		e.OwnerID,
		e.Code,
		e.VisitorHash,
		e.IsBot,
		nullableStr(e.BotName),
		e.Country,
		nullableStr(e.City),
		e.DeviceType,
		e.Browser,
		e.OS,
		nullableStr(e.ReferrerURL),
		nullableStr(e.ReferrerHost),
		e.TrafficSource,
		nullableStr(e.UTMSource),
		nullableStr(e.UTMMedium),
		nullableStr(e.UTMCampaign),
		nullableStr(e.UTMTerm),
		nullableStr(e.UTMContent),
		e.RedirectStatus,
		e.ClickedAt.UTC(),
	).Scan(&e.ID)
	if err != nil {
		return ClickEvent{}, fmt.Errorf("insert click event: %w", err)
	}
	return e, nil
}

func (r *PostgresRepository) GetSummary(ctx context.Context, filter Filter) (Summary, error) {
	where, args := buildWhere(filter, false)
	query := `
		SELECT
			COUNT(*)::bigint AS total_clicks,
			COUNT(*) FILTER (WHERE c.is_bot = FALSE)::bigint AS human_clicks,
			COUNT(*) FILTER (WHERE c.is_bot = TRUE)::bigint AS bot_clicks,
			COUNT(DISTINCT c.visitor_hash) FILTER (WHERE c.is_bot = FALSE)::bigint AS unique_visitors,
			COUNT(DISTINCT c.short_url_id)::bigint AS active_links
		FROM click_events c
	` + where

	var s Summary
	if err := r.pool.QueryRow(ctx, query, args...).Scan(
		&s.TotalClicks,
		&s.HumanClicks,
		&s.BotClicks,
		&s.UniqueVisitors,
		&s.ActiveLinks,
	); err != nil {
		return Summary{}, fmt.Errorf("get analytics summary: %w", err)
	}
	if s.TotalClicks > 0 {
		s.BotPercentage = float64(int((float64(s.BotClicks)/float64(s.TotalClicks))*10000+0.5)) / 100
	}
	return s, nil
}

func (r *PostgresRepository) GetTrends(ctx context.Context, filter Filter) ([]TimeSeriesPoint, error) {
	where, args := buildWhere(filter, false)
	truncUnit := "day"
	format := "YYYY-MM-DD"
	if filter.Bucket == "hour" {
		truncUnit = "hour"
		format = `YYYY-MM-DD"T"HH24:00"Z"`
	}

	clickExpr := "COUNT(*) FILTER (WHERE c.is_bot = FALSE)::bigint"
	if filter.IncludeBots {
		clickExpr = "COUNT(*)::bigint"
	}

	query := fmt.Sprintf(`
		SELECT
			TO_CHAR(DATE_TRUNC('%s', c.clicked_at AT TIME ZONE 'UTC'), '%s') AS bucket,
			%s AS clicks,
			COUNT(DISTINCT c.visitor_hash) FILTER (WHERE c.is_bot = FALSE)::bigint AS unique_visitors,
			COUNT(*) FILTER (WHERE c.is_bot = TRUE)::bigint AS bot_clicks
		FROM click_events c
		%s
		GROUP BY DATE_TRUNC('%s', c.clicked_at AT TIME ZONE 'UTC')
		ORDER BY DATE_TRUNC('%s', c.clicked_at AT TIME ZONE 'UTC') ASC
	`, truncUnit, format, clickExpr, where, truncUnit, truncUnit)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get analytics trends: %w", err)
	}
	defer rows.Close()

	points := make([]TimeSeriesPoint, 0)
	for rows.Next() {
		var p TimeSeriesPoint
		if err := rows.Scan(&p.Bucket, &p.Clicks, &p.UniqueVisitors, &p.BotClicks); err != nil {
			return nil, fmt.Errorf("scan trend point: %w", err)
		}
		points = append(points, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate trends: %w", err)
	}
	return points, nil
}

func dimensionExpr(dimension string) (string, bool) {
	switch dimension {
	case "device":
		return "COALESCE(NULLIF(c.device_type, ''), 'unknown')", true
	case "browser":
		return "COALESCE(NULLIF(c.browser, ''), 'Unknown')", true
	case "os":
		return "COALESCE(NULLIF(c.os, ''), 'Unknown')", true
	case "country":
		return "COALESCE(NULLIF(c.country, ''), 'XX')", true
	case "referrer":
		return "COALESCE(NULLIF(c.referrer_host, ''), 'Direct / None')", true
	case "traffic_source":
		return "COALESCE(NULLIF(c.traffic_source, ''), 'direct')", true
	case "utm_campaign":
		return "COALESCE(NULLIF(c.utm_campaign, ''), '')", false
	case "utm_source":
		return "COALESCE(NULLIF(c.utm_source, ''), '')", false
	case "utm_medium":
		return "COALESCE(NULLIF(c.utm_medium, ''), '')", false
	default:
		return "", false
	}
}

func (r *PostgresRepository) GetBreakdown(ctx context.Context, filter Filter, dimension string, limit int) ([]BreakdownItem, error) {
	expr, includeEmpty := dimensionExpr(dimension)
	if expr == "" {
		return []BreakdownItem{}, nil
	}
	if limit <= 0 {
		limit = DefaultBreakdownTop
	}

	where, args := buildWhere(filter, true)
	if !includeEmpty {
		if where == "" {
			where = fmt.Sprintf(" WHERE %s <> ''", expr)
		} else {
			where += fmt.Sprintf(" AND %s <> ''", expr)
		}
	}

	args = append(args, limit)
	query := fmt.Sprintf(`
		SELECT %s AS label, COUNT(*)::bigint AS cnt
		FROM click_events c
		%s
		GROUP BY label
		ORDER BY cnt DESC, label ASC
		LIMIT $%d
	`, expr, where, len(args))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get breakdown %s: %w", dimension, err)
	}
	defer rows.Close()

	items := make([]BreakdownItem, 0)
	var total int64
	for rows.Next() {
		var item BreakdownItem
		if err := rows.Scan(&item.Label, &item.Count); err != nil {
			return nil, fmt.Errorf("scan breakdown %s: %w", dimension, err)
		}
		total += item.Count
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate breakdown %s: %w", dimension, err)
	}
	if total > 0 {
		for i := range items {
			items[i].Percentage = float64(int((float64(items[i].Count)/float64(total))*1000+0.5)) / 10
		}
	}
	return items, nil
}

func (r *PostgresRepository) GetTopLinks(ctx context.Context, filter Filter, limit int) ([]TopLinkItem, error) {
	if limit <= 0 {
		limit = DefaultTopLinks
	}
	where, args := buildWhere(filter, true)
	args = append(args, limit)

	query := fmt.Sprintf(`
		SELECT
			c.short_url_id,
			s.code,
			s.original_url,
			COALESCE(d.domain, ''),
			COUNT(*)::bigint AS clicks,
			COUNT(DISTINCT c.visitor_hash) FILTER (WHERE c.is_bot = FALSE)::bigint AS unique_visitors,
			MAX(c.clicked_at) AS last_clicked_at
		FROM click_events c
		JOIN short_urls s ON s.id = c.short_url_id
		LEFT JOIN custom_domains d ON d.id = s.domain_id
		%s
		GROUP BY c.short_url_id, s.code, s.original_url, d.domain
		ORDER BY clicks DESC, last_clicked_at DESC
		LIMIT $%d
	`, where, len(args))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get top links: %w", err)
	}
	defer rows.Close()

	items := make([]TopLinkItem, 0)
	for rows.Next() {
		var item TopLinkItem
		if err := rows.Scan(
			&item.ShortURLID,
			&item.Code,
			&item.OriginalURL,
			&item.Domain,
			&item.Clicks,
			&item.UniqueVisitors,
			&item.LastClickedAt,
		); err != nil {
			return nil, fmt.Errorf("scan top link: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate top links: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) GetRecentActivity(ctx context.Context, filter Filter, limit int) ([]ClickEvent, error) {
	if limit <= 0 || limit > MaxActivitySize {
		limit = DefaultActivitySize
	}
	return r.listEvents(ctx, filter, limit)
}

func (r *PostgresRepository) ListEventsForCSV(ctx context.Context, filter Filter, limit int) ([]ClickEvent, error) {
	if limit <= 0 || limit > MaxExportRows {
		limit = MaxExportRows
	}
	return r.listEvents(ctx, filter, limit)
}

func (r *PostgresRepository) listEvents(ctx context.Context, filter Filter, limit int) ([]ClickEvent, error) {
	where, args := buildWhere(filter, true)
	args = append(args, limit)

	query := fmt.Sprintf(`
		SELECT
			c.id, c.short_url_id, c.owner_id, c.code, c.is_bot, c.bot_name,
			c.country, c.city, c.device_type, c.browser, c.os,
			c.referrer_url, c.referrer_host, c.traffic_source,
			c.utm_source, c.utm_medium, c.utm_campaign, c.utm_term, c.utm_content,
			c.redirect_status, c.clicked_at
		FROM click_events c
		%s
		ORDER BY c.clicked_at DESC
		LIMIT $%d
	`, where, len(args))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list click events: %w", err)
	}
	defer rows.Close()

	events := make([]ClickEvent, 0)
	for rows.Next() {
		var (
			e                                                                    ClickEvent
			botName, city, refURL, refHost, utmSrc, utmMed, utmCamp, utmT, utmC *string
		)
		if err := rows.Scan(
			&e.ID, &e.ShortURLID, &e.OwnerID, &e.Code, &e.IsBot, &botName,
			&e.Country, &city, &e.DeviceType, &e.Browser, &e.OS,
			&refURL, &refHost, &e.TrafficSource,
			&utmSrc, &utmMed, &utmCamp, &utmT, &utmC,
			&e.RedirectStatus, &e.ClickedAt,
		); err != nil {
			return nil, fmt.Errorf("scan click event: %w", err)
		}
		e.BotName = derefStr(botName)
		e.City = derefStr(city)
		e.ReferrerURL = derefStr(refURL)
		e.ReferrerHost = derefStr(refHost)
		e.UTMSource = derefStr(utmSrc)
		e.UTMMedium = derefStr(utmMed)
		e.UTMCampaign = derefStr(utmCamp)
		e.UTMTerm = derefStr(utmT)
		e.UTMContent = derefStr(utmC)
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate click events: %w", err)
	}
	return events, nil
}
