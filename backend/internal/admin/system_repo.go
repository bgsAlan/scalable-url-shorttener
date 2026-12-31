package admin

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DBPoolStats captures database pool telemetry independent of pgxpool types.
type DBPoolStats struct {
	OpenConns int32
	IdleConns int32
	MaxConns  int32
}

// AuditLogFilter defines query filters for listing audit logs.
type AuditLogFilter struct {
	Action     string
	TargetType string
	Search     string
	Limit      int
}

// SystemRepository isolates SQL/database access for system monitoring and audit logs.
type SystemRepository interface {
	FindActorEmail(ctx context.Context, actorID string) (string, error)
	InsertAuditLog(ctx context.Context, actorID *string, actorEmail *string, actorRole string, action, targetType string, targetID *string, detailsJSON []byte, ipAddress *string) error
	GetOverview(ctx context.Context) (SystemOverview, error)
	GetTrafficClicks(ctx context.Context, truncUnit, format, interval string) (map[string]*TrafficPoint, error)
	GetTrafficAPIRequests(ctx context.Context, truncUnit, format, interval string) (map[string]int64, error)
	ListAuditLogs(ctx context.Context, filter AuditLogFilter) ([]AuditLog, error)
	Ping(ctx context.Context) error
	PoolStats() DBPoolStats
}

// PostgresSystemRepository is the PostgreSQL-backed SystemRepository implementation.
type PostgresSystemRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresSystemRepository(pool *pgxpool.Pool) *PostgresSystemRepository {
	return &PostgresSystemRepository{pool: pool}
}

func (r *PostgresSystemRepository) FindActorEmail(ctx context.Context, actorID string) (string, error) {
	var email string
	if err := r.pool.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, actorID).Scan(&email); err != nil {
		return "", err
	}
	return email, nil
}

func (r *PostgresSystemRepository) InsertAuditLog(
	ctx context.Context,
	actorID *string,
	actorEmail *string,
	actorRole string,
	action, targetType string,
	targetID *string,
	detailsJSON []byte,
	ipAddress *string,
) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO audit_logs (actor_id, actor_email, actor_role, action, target_type, target_id, details, ip_address)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, actorID, actorEmail, actorRole, action, targetType, targetID, detailsJSON, ipAddress)
	return err
}

func (r *PostgresSystemRepository) GetOverview(ctx context.Context) (SystemOverview, error) {
	var o SystemOverview
	if err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE is_suspended = TRUE)::bigint,
			COUNT(*) FILTER (WHERE role = 'admin')::bigint
		FROM users
	`).Scan(&o.TotalUsers, &o.SuspendedUsers, &o.AdminUsers); err != nil {
		return SystemOverview{}, fmt.Errorf("overview users: %w", err)
	}

	if err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE is_blocked = FALSE AND is_active = TRUE AND (expires_at IS NULL OR expires_at > NOW()))::bigint,
			COUNT(*) FILTER (WHERE is_blocked = TRUE)::bigint,
			COUNT(*) FILTER (WHERE expires_at IS NOT NULL AND expires_at <= NOW())::bigint,
			COALESCE(SUM(clicks), 0)::bigint
		FROM short_urls
	`).Scan(&o.TotalLinks, &o.ActiveLinks, &o.BlockedLinks, &o.ExpiredLinks, &o.TotalClicks); err != nil {
		return SystemOverview{}, fmt.Errorf("overview links: %w", err)
	}

	_ = r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE is_bot = TRUE)::bigint
		FROM click_events
		WHERE clicked_at >= NOW() - INTERVAL '24 hours'
	`).Scan(&o.Clicks24h, &o.BotClicks24h)

	_ = r.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint FROM api_keys
		WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > NOW())
	`).Scan(&o.ActiveAPIKeys)

	_ = r.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint FROM api_usage_logs
		WHERE requested_at >= NOW() - INTERVAL '24 hours'
	`).Scan(&o.APIRequests24h)

	_ = r.pool.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM webhooks WHERE is_active = TRUE`).Scan(&o.ActiveWebhooks)
	_ = r.pool.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM abuse_reports WHERE status IN ('pending', 'reviewing')`).Scan(&o.PendingAbuseCount)

	return o, nil
}

func (r *PostgresSystemRepository) GetTrafficClicks(ctx context.Context, truncUnit, format, interval string) (map[string]*TrafficPoint, error) {
	merged := make(map[string]*TrafficPoint)
	clickQuery := fmt.Sprintf(`
		SELECT
			TO_CHAR(DATE_TRUNC('%s', clicked_at AT TIME ZONE 'UTC'), '%s') AS bucket,
			COUNT(*) FILTER (WHERE is_bot = FALSE)::bigint,
			COUNT(DISTINCT visitor_hash) FILTER (WHERE is_bot = FALSE)::bigint,
			COUNT(*) FILTER (WHERE is_bot = TRUE)::bigint
		FROM click_events
		WHERE clicked_at >= NOW() - $1::interval
		GROUP BY DATE_TRUNC('%s', clicked_at AT TIME ZONE 'UTC')
	`, truncUnit, format, truncUnit)
	rows, err := r.pool.Query(ctx, clickQuery, interval)
	if err != nil {
		return merged, fmt.Errorf("traffic clicks: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var b string
		var c, u, bot int64
		if rows.Scan(&b, &c, &u, &bot) == nil {
			merged[b] = &TrafficPoint{Bucket: b, Clicks: c, UniqueVisitors: u, BotClicks: bot}
		}
	}
	return merged, rows.Err()
}

func (r *PostgresSystemRepository) GetTrafficAPIRequests(ctx context.Context, truncUnit, format, interval string) (map[string]int64, error) {
	counts := make(map[string]int64)
	apiQuery := fmt.Sprintf(`
		SELECT
			TO_CHAR(DATE_TRUNC('%s', requested_at AT TIME ZONE 'UTC'), '%s') AS bucket,
			COUNT(*)::bigint
		FROM api_usage_logs
		WHERE requested_at >= NOW() - $1::interval
		GROUP BY DATE_TRUNC('%s', requested_at AT TIME ZONE 'UTC')
	`, truncUnit, format, truncUnit)
	rows, err := r.pool.Query(ctx, apiQuery, interval)
	if err != nil {
		return counts, fmt.Errorf("traffic api requests: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var b string
		var reqs int64
		if rows.Scan(&b, &reqs) == nil {
			counts[b] = reqs
		}
	}
	return counts, rows.Err()
}

func (r *PostgresSystemRepository) ListAuditLogs(ctx context.Context, filter AuditLogFilter) ([]AuditLog, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	conds := make([]string, 0, 3)
	args := make([]any, 0, 4)

	if t := strings.TrimSpace(filter.Action); t != "" {
		args = append(args, t)
		conds = append(conds, fmt.Sprintf("action = $%d", len(args)))
	}
	if t := strings.TrimSpace(filter.TargetType); t != "" {
		args = append(args, t)
		conds = append(conds, fmt.Sprintf("target_type = $%d", len(args)))
	}
	if t := strings.TrimSpace(filter.Search); t != "" {
		args = append(args, "%"+strings.ToLower(t)+"%")
		i := len(args)
		conds = append(conds, fmt.Sprintf("(LOWER(COALESCE(actor_email, '')) LIKE $%d OR LOWER(action) LIKE $%d OR LOWER(COALESCE(target_id, '')) LIKE $%d)", i, i, i))
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, limit)
	query := fmt.Sprintf(`
		SELECT id, actor_id, COALESCE(actor_email, ''), actor_role, action, target_type,
		       COALESCE(target_id, ''), details, COALESCE(ip_address, ''), created_at
		FROM audit_logs
		%s
		ORDER BY created_at DESC
		LIMIT $%d
	`, where, len(args))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()

	out := make([]AuditLog, 0)
	for rows.Next() {
		var l AuditLog
		if err := rows.Scan(
			&l.ID, &l.ActorID, &l.ActorEmail, &l.ActorRole, &l.Action, &l.TargetType,
			&l.TargetID, &l.Details, &l.IPAddress, &l.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan audit log: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *PostgresSystemRepository) Ping(ctx context.Context) error {
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return r.pool.Ping(pingCtx)
}

func (r *PostgresSystemRepository) PoolStats() DBPoolStats {
	stat := r.pool.Stat()
	return DBPoolStats{
		OpenConns: stat.TotalConns(),
		IdleConns: stat.IdleConns(),
		MaxConns:  stat.MaxConns(),
	}
}
