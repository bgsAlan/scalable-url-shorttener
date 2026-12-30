package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

type AuditLog struct {
	ID         string          `json:"id"`
	ActorID    *string         `json:"actorId,omitempty"`
	ActorEmail string          `json:"actorEmail,omitempty"`
	ActorRole  string          `json:"actorRole"`
	Action     string          `json:"action"`
	TargetType string          `json:"targetType"`
	TargetID   string          `json:"targetId,omitempty"`
	Details    json.RawMessage `json:"details,omitempty"`
	IPAddress  string          `json:"ipAddress,omitempty"`
	CreatedAt  time.Time       `json:"createdAt"`
}

type SystemOverview struct {
	TotalUsers        int64 `json:"totalUsers"`
	SuspendedUsers    int64 `json:"suspendedUsers"`
	AdminUsers        int64 `json:"adminUsers"`
	TotalLinks        int64 `json:"totalLinks"`
	ActiveLinks       int64 `json:"activeLinks"`
	BlockedLinks      int64 `json:"blockedLinks"`
	ExpiredLinks      int64 `json:"expiredLinks"`
	TotalClicks       int64 `json:"totalClicks"`
	Clicks24h         int64 `json:"clicks24h"`
	BotClicks24h      int64 `json:"botClicks24h"`
	ActiveAPIKeys     int64 `json:"activeApiKeys"`
	APIRequests24h    int64 `json:"apiRequests24h"`
	ActiveWebhooks    int64 `json:"activeWebhooks"`
	PendingAbuseCount int64 `json:"pendingAbuseCount"`
}

type TrafficPoint struct {
	Bucket         string `json:"bucket"`
	Clicks         int64  `json:"clicks"`
	UniqueVisitors int64  `json:"uniqueVisitors"`
	BotClicks      int64  `json:"botClicks"`
	APIRequests    int64  `json:"apiRequests"`
}

type SystemHealth struct {
	Status          string    `json:"status"`
	DatabaseStatus  string    `json:"databaseStatus"`
	DatabaseLatency int64     `json:"databaseLatencyMs"`
	UptimeSeconds   int64     `json:"uptimeSeconds"`
	GoVersion       string    `json:"goVersion"`
	Goroutines      int       `json:"goroutines"`
	MemoryAllocMB   float64   `json:"memoryAllocMb"`
	MemorySysMB     float64   `json:"memorySysMb"`
	NumCPU          int       `json:"numCpu"`
	DBOpenConns     int32     `json:"dbOpenConns"`
	DBIdleConns     int32     `json:"dbIdleConns"`
	DBMaxConns      int32     `json:"dbMaxConns"`
	SSESubscribers  int       `json:"sseSubscribers"`
	CheckedAt       time.Time `json:"checkedAt"`
}

type SystemService struct {
	pool      *pgxpool.Pool
	startedAt time.Time
	sseCount  func() int
	logger    *slog.Logger
}

func NewSystemService(pool *pgxpool.Pool, logger *slog.Logger) *SystemService {
	return &SystemService{
		pool:      pool,
		startedAt: time.Now().UTC(),
		logger:    logger,
	}
}

func (s *SystemService) SetSSESubscriberCounter(fn func() int) {
	s.sseCount = fn
}

// RecordAudit writes an audit log entry asynchronously so admin operations never fail due to audit lag.
func (s *SystemService) RecordAudit(_ context.Context, actorID string, actorRole auth.Role, action, targetType, targetID string, details map[string]any, ip string) {
	detailsJSON, _ := json.Marshal(details)
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		var actorPtr *string
		var actorEmail *string
		if strings.TrimSpace(actorID) != "" {
			actorPtr = &actorID
			var email string
			if err := s.pool.QueryRow(bg, `SELECT email FROM users WHERE id = $1`, actorID).Scan(&email); err == nil {
				actorEmail = &email
			}
		}
		var targetPtr, ipPtr *string
		if t := strings.TrimSpace(targetID); t != "" {
			targetPtr = &t
		}
		if t := strings.TrimSpace(ip); t != "" {
			ipPtr = &t
		}
		if _, err := s.pool.Exec(bg, `
			INSERT INTO audit_logs (actor_id, actor_email, actor_role, action, target_type, target_id, details, ip_address)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, actorPtr, actorEmail, string(actorRole), action, targetType, targetPtr, detailsJSON, ipPtr); err != nil && s.logger != nil {
			s.logger.Warn("failed to record audit log", "action", action, "error", err)
		}
	}()
}

func (s *SystemService) GetOverview(ctx context.Context) (SystemOverview, error) {
	var o SystemOverview
	if err := s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE is_suspended = TRUE)::bigint,
			COUNT(*) FILTER (WHERE role = 'admin')::bigint
		FROM users
	`).Scan(&o.TotalUsers, &o.SuspendedUsers, &o.AdminUsers); err != nil {
		return SystemOverview{}, fmt.Errorf("overview users: %w", err)
	}

	if err := s.pool.QueryRow(ctx, `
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

	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE is_bot = TRUE)::bigint
		FROM click_events
		WHERE clicked_at >= NOW() - INTERVAL '24 hours'
	`).Scan(&o.Clicks24h, &o.BotClicks24h)

	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint FROM api_keys
		WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > NOW())
	`).Scan(&o.ActiveAPIKeys)

	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::bigint FROM api_usage_logs
		WHERE requested_at >= NOW() - INTERVAL '24 hours'
	`).Scan(&o.APIRequests24h)

	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM webhooks WHERE is_active = TRUE`).Scan(&o.ActiveWebhooks)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM abuse_reports WHERE status IN ('pending', 'reviewing')`).Scan(&o.PendingAbuseCount)

	return o, nil
}

func (s *SystemService) GetTraffic(ctx context.Context, rangePreset string) ([]TrafficPoint, string, error) {
	truncUnit := "hour"
	format := `YYYY-MM-DD"T"HH24:00"Z"`
	interval := "24 hours"
	switch strings.ToLower(strings.TrimSpace(rangePreset)) {
	case "7d":
		truncUnit = "day"
		format = "YYYY-MM-DD"
		interval = "7 days"
	case "30d":
		truncUnit = "day"
		format = "YYYY-MM-DD"
		interval = "30 days"
	default:
		rangePreset = "24h"
	}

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
	rows, err := s.pool.Query(ctx, clickQuery, interval)
	if err == nil {
		for rows.Next() {
			var b string
			var c, u, bot int64
			if rows.Scan(&b, &c, &u, &bot) == nil {
				merged[b] = &TrafficPoint{Bucket: b, Clicks: c, UniqueVisitors: u, BotClicks: bot}
			}
		}
		rows.Close()
	}

	apiQuery := fmt.Sprintf(`
		SELECT
			TO_CHAR(DATE_TRUNC('%s', requested_at AT TIME ZONE 'UTC'), '%s') AS bucket,
			COUNT(*)::bigint
		FROM api_usage_logs
		WHERE requested_at >= NOW() - $1::interval
		GROUP BY DATE_TRUNC('%s', requested_at AT TIME ZONE 'UTC')
	`, truncUnit, format, truncUnit)
	apiRows, err := s.pool.Query(ctx, apiQuery, interval)
	if err == nil {
		for apiRows.Next() {
			var b string
			var reqs int64
			if apiRows.Scan(&b, &reqs) == nil {
				if pt, ok := merged[b]; ok {
					pt.APIRequests = reqs
				} else {
					merged[b] = &TrafficPoint{Bucket: b, APIRequests: reqs}
				}
			}
		}
		apiRows.Close()
	}

	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sortStrings(keys)

	points := make([]TrafficPoint, 0, len(keys))
	for _, k := range keys {
		points = append(points, *merged[k])
	}
	return points, truncUnit, nil
}

func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func (s *SystemService) GetHealth(ctx context.Context) SystemHealth {
	now := time.Now().UTC()
	pingStart := time.Now()
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	dbStatus := "ok"
	overall := "healthy"
	if err := s.pool.Ping(pingCtx); err != nil {
		dbStatus = "down"
		overall = "degraded"
	}
	dbLatency := time.Since(pingStart).Milliseconds()

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	stat := s.pool.Stat()
	sse := 0
	if s.sseCount != nil {
		sse = s.sseCount()
	}

	return SystemHealth{
		Status:          overall,
		DatabaseStatus:  dbStatus,
		DatabaseLatency: dbLatency,
		UptimeSeconds:   int64(now.Sub(s.startedAt).Seconds()),
		GoVersion:       runtime.Version(),
		Goroutines:      runtime.NumGoroutine(),
		MemoryAllocMB:   float64(int((float64(mem.Alloc)/1024/1024)*100+0.5)) / 100,
		MemorySysMB:     float64(int((float64(mem.Sys)/1024/1024)*100+0.5)) / 100,
		NumCPU:          runtime.NumCPU(),
		DBOpenConns:     stat.TotalConns(),
		DBIdleConns:     stat.IdleConns(),
		DBMaxConns:      stat.MaxConns(),
		SSESubscribers:  sse,
		CheckedAt:       now,
	}
}

func (s *SystemService) ListAuditLogs(ctx context.Context, action, targetType, search string, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	conds := make([]string, 0, 3)
	args := make([]any, 0, 4)

	if t := strings.TrimSpace(action); t != "" {
		args = append(args, t)
		conds = append(conds, fmt.Sprintf("action = $%d", len(args)))
	}
	if t := strings.TrimSpace(targetType); t != "" {
		args = append(args, t)
		conds = append(conds, fmt.Sprintf("target_type = $%d", len(args)))
	}
	if t := strings.TrimSpace(search); t != "" {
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

	rows, err := s.pool.Query(ctx, query, args...)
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

type SystemHandler struct {
	service *SystemService
	logger  *slog.Logger
}

func NewSystemHandler(service *SystemService, logger *slog.Logger) *SystemHandler {
	return &SystemHandler{service: service, logger: logger}
}

func (h *SystemHandler) Overview(w http.ResponseWriter, r *http.Request) {
	overview, err := h.service.GetOverview(r.Context())
	if err != nil {
		h.logger.Error("system overview failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, overview)
}

func (h *SystemHandler) Traffic(w http.ResponseWriter, r *http.Request) {
	rangePreset := r.URL.Query().Get("range")
	points, bucket, err := h.service.GetTraffic(r.Context(), rangePreset)
	if err != nil {
		h.logger.Error("system traffic failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"bucket": bucket,
		"points": points,
	})
}

func (h *SystemHandler) Health(w http.ResponseWriter, r *http.Request) {
	health := h.service.GetHealth(r.Context())
	status := http.StatusOK
	if health.Status != "healthy" {
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, health)
}

func (h *SystemHandler) AuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	logs, err := h.service.ListAuditLogs(r.Context(), q.Get("action"), q.Get("targetType"), q.Get("search"), limit)
	if err != nil {
		h.logger.Error("list audit logs failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"logs": logs})
}
