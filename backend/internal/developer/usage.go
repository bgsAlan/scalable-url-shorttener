package developer

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

type APIUsageLog struct {
	ID          string    `json:"id"`
	APIKeyID    string    `json:"apiKeyId"`
	KeyName     string    `json:"keyName,omitempty"`
	KeyPrefix   string    `json:"keyPrefix,omitempty"`
	UserID      string    `json:"userId"`
	Method      string    `json:"method"`
	Path        string    `json:"path"`
	StatusCode  int       `json:"statusCode"`
	LatencyMs   int       `json:"latencyMs"`
	IPAddress   string    `json:"ipAddress,omitempty"`
	RequestedAt time.Time `json:"requestedAt"`
}

type UsageSummary struct {
	TotalRequests    int64 `json:"totalRequests"`
	RequestsToday    int64 `json:"requestsToday"`
	RateLimitedCount int64 `json:"rateLimitedCount"`
	ErrorCount       int64 `json:"errorCount"`
	ActiveKeys       int   `json:"activeKeys"`
	AvgLatencyMs     int   `json:"avgLatencyMs"`
}

type UsageTrendPoint struct {
	Day      string `json:"day"`
	Requests int64  `json:"requests"`
	Errors   int64  `json:"errors"`
}

type KeyUsageBreakdown struct {
	APIKeyID        string     `json:"apiKeyId"`
	Name            string     `json:"name"`
	KeyPrefix       string     `json:"keyPrefix"`
	RequestsTotal   int64      `json:"requestsTotal"`
	RequestsToday   int64      `json:"requestsToday"`
	DailyQuota      int        `json:"dailyQuota"`
	RateLimitPerMin int        `json:"rateLimitPerMin"`
	QuotaUsedPct    float64    `json:"quotaUsedPct"`
	IsActive        bool       `json:"isActive"`
	LastUsedAt      *time.Time `json:"lastUsedAt,omitempty"`
}

type UsageReportResponse struct {
	Summary  UsageSummary        `json:"summary"`
	Trends   []UsageTrendPoint   `json:"trends"`
	PerKey   []KeyUsageBreakdown `json:"perKey"`
	History  []APIUsageLog       `json:"history"`
}

type UsageRepository interface {
	InsertLog(ctx context.Context, log APIUsageLog) error
	CountKeyRequestsSince(ctx context.Context, keyID string, since time.Time) (int, error)
	CountUserRequestsSince(ctx context.Context, userID string, since time.Time) (int, error)
	GetSummary(ctx context.Context, userID string, keyID string) (UsageSummary, error)
	GetTrends(ctx context.Context, userID string, keyID string, days int) ([]UsageTrendPoint, error)
	GetPerKeyBreakdown(ctx context.Context, userID string) ([]KeyUsageBreakdown, error)
	ListHistory(ctx context.Context, userID string, keyID string, limit int) ([]APIUsageLog, error)
}

type PostgresUsageRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresUsageRepository(pool *pgxpool.Pool) *PostgresUsageRepository {
	return &PostgresUsageRepository{pool: pool}
}

func (r *PostgresUsageRepository) InsertLog(ctx context.Context, l APIUsageLog) error {
	var ip *string
	if t := strings.TrimSpace(l.IPAddress); t != "" {
		ip = &t
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO api_usage_logs (api_key_id, user_id, method, path, status_code, latency_ms, ip_address, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, l.APIKeyID, l.UserID, l.Method, l.Path, l.StatusCode, l.LatencyMs, ip, l.RequestedAt.UTC())
	if err != nil {
		return fmt.Errorf("insert api usage log: %w", err)
	}
	return nil
}

func (r *PostgresUsageRepository) CountKeyRequestsSince(ctx context.Context, keyID string, since time.Time) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int FROM api_usage_logs
		WHERE api_key_id = $1 AND requested_at >= $2
	`, keyID, since.UTC()).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count key requests since: %w", err)
	}
	return count, nil
}

func (r *PostgresUsageRepository) CountUserRequestsSince(ctx context.Context, userID string, since time.Time) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int FROM api_usage_logs
		WHERE user_id = $1 AND requested_at >= $2
	`, userID, since.UTC()).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count user requests since: %w", err)
	}
	return count, nil
}

func usageWhere(userID, keyID string) (string, []any) {
	conds := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if strings.TrimSpace(userID) != "" {
		args = append(args, strings.TrimSpace(userID))
		conds = append(conds, fmt.Sprintf("l.user_id = $%d", len(args)))
	}
	if strings.TrimSpace(keyID) != "" {
		args = append(args, strings.TrimSpace(keyID))
		conds = append(conds, fmt.Sprintf("l.api_key_id = $%d", len(args)))
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func (r *PostgresUsageRepository) GetSummary(ctx context.Context, userID string, keyID string) (UsageSummary, error) {
	where, args := usageWhere(userID, keyID)
	query := `
		SELECT
			COUNT(*)::bigint AS total_requests,
			COUNT(*) FILTER (WHERE l.requested_at >= date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC')::bigint AS requests_today,
			COUNT(*) FILTER (WHERE l.status_code = 429)::bigint AS rate_limited,
			COUNT(*) FILTER (WHERE l.status_code >= 400)::bigint AS errors,
			COALESCE(ROUND(AVG(l.latency_ms))::int, 0) AS avg_latency
		FROM api_usage_logs l
	` + where

	var s UsageSummary
	if err := r.pool.QueryRow(ctx, query, args...).Scan(
		&s.TotalRequests, &s.RequestsToday, &s.RateLimitedCount, &s.ErrorCount, &s.AvgLatencyMs,
	); err != nil {
		return UsageSummary{}, fmt.Errorf("get usage summary: %w", err)
	}

	if strings.TrimSpace(userID) != "" {
		_ = r.pool.QueryRow(ctx, `
			SELECT COUNT(*)::int FROM api_keys
			WHERE user_id = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > NOW())
		`, userID).Scan(&s.ActiveKeys)
	} else {
		_ = r.pool.QueryRow(ctx, `
			SELECT COUNT(*)::int FROM api_keys
			WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > NOW())
		`).Scan(&s.ActiveKeys)
	}
	return s, nil
}

func (r *PostgresUsageRepository) GetTrends(ctx context.Context, userID string, keyID string, days int) ([]UsageTrendPoint, error) {
	if days <= 0 {
		days = 14
	}
	where, args := usageWhere(userID, keyID)
	args = append(args, fmt.Sprintf("%d days", days))
	sinceClause := fmt.Sprintf("l.requested_at >= NOW() - $%d::interval", len(args))
	if where == "" {
		where = " WHERE " + sinceClause
	} else {
		where += " AND " + sinceClause
	}

	query := `
		SELECT
			TO_CHAR(DATE_TRUNC('day', l.requested_at AT TIME ZONE 'UTC'), 'YYYY-MM-DD') AS day,
			COUNT(*)::bigint AS requests,
			COUNT(*) FILTER (WHERE l.status_code >= 400)::bigint AS errors
		FROM api_usage_logs l
	` + where + `
		GROUP BY DATE_TRUNC('day', l.requested_at AT TIME ZONE 'UTC')
		ORDER BY DATE_TRUNC('day', l.requested_at AT TIME ZONE 'UTC') ASC
	`
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get usage trends: %w", err)
	}
	defer rows.Close()

	points := make([]UsageTrendPoint, 0)
	for rows.Next() {
		var p UsageTrendPoint
		if err := rows.Scan(&p.Day, &p.Requests, &p.Errors); err != nil {
			return nil, fmt.Errorf("scan usage trend: %w", err)
		}
		points = append(points, p)
	}
	return points, rows.Err()
}

func (r *PostgresUsageRepository) GetPerKeyBreakdown(ctx context.Context, userID string) ([]KeyUsageBreakdown, error) {
	var where string
	var args []any
	if strings.TrimSpace(userID) != "" {
		where = " WHERE k.user_id = $1"
		args = append(args, strings.TrimSpace(userID))
	}
	query := `
		SELECT
			k.id, k.name, k.key_prefix, k.requests_count,
			COUNT(l.id) FILTER (WHERE l.requested_at >= date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC')::bigint AS today_count,
			k.daily_quota, k.rate_limit_per_min,
			(k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at > NOW())) AS is_active,
			k.last_used_at
		FROM api_keys k
		LEFT JOIN api_usage_logs l ON l.api_key_id = k.id
	` + where + `
		GROUP BY k.id
		ORDER BY today_count DESC, k.created_at DESC
	`
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get per-key breakdown: %w", err)
	}
	defer rows.Close()

	out := make([]KeyUsageBreakdown, 0)
	for rows.Next() {
		var item KeyUsageBreakdown
		if err := rows.Scan(
			&item.APIKeyID, &item.Name, &item.KeyPrefix, &item.RequestsTotal,
			&item.RequestsToday, &item.DailyQuota, &item.RateLimitPerMin,
			&item.IsActive, &item.LastUsedAt,
		); err != nil {
			return nil, fmt.Errorf("scan per-key breakdown: %w", err)
		}
		if item.DailyQuota > 0 {
			pct := (float64(item.RequestsToday) / float64(item.DailyQuota)) * 100
			if pct > 100 {
				pct = 100
			}
			item.QuotaUsedPct = float64(int(pct*10+0.5)) / 10
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *PostgresUsageRepository) ListHistory(ctx context.Context, userID string, keyID string, limit int) ([]APIUsageLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	where, args := usageWhere(userID, keyID)
	args = append(args, limit)

	query := `
		SELECT l.id, l.api_key_id, COALESCE(k.name, ''), COALESCE(k.key_prefix, ''),
		       l.user_id, l.method, l.path, l.status_code, l.latency_ms, COALESCE(l.ip_address, ''), l.requested_at
		FROM api_usage_logs l
		LEFT JOIN api_keys k ON k.id = l.api_key_id
	` + where + fmt.Sprintf(" ORDER BY l.requested_at DESC LIMIT $%d", len(args))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list api usage history: %w", err)
	}
	defer rows.Close()

	out := make([]APIUsageLog, 0)
	for rows.Next() {
		var l APIUsageLog
		if err := rows.Scan(
			&l.ID, &l.APIKeyID, &l.KeyName, &l.KeyPrefix,
			&l.UserID, &l.Method, &l.Path, &l.StatusCode, &l.LatencyMs, &l.IPAddress, &l.RequestedAt,
		); err != nil {
			return nil, fmt.Errorf("scan api usage log: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SlidingWindowLimiter enforces per-minute API key rate limits safely across goroutines.
type SlidingWindowLimiter struct {
	mu      sync.Mutex
	windows map[string][]time.Time
}

func NewSlidingWindowLimiter() *SlidingWindowLimiter {
	return &SlidingWindowLimiter{
		windows: make(map[string][]time.Time),
	}
}

func (l *SlidingWindowLimiter) pruneLocked(bucket string, cutoff time.Time) []time.Time {
	hits := l.windows[bucket]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	l.windows[bucket] = kept
	return kept
}

func retryAfterSeconds(oldest time.Time, now time.Time) int {
	wait := int(oldest.Add(time.Minute).Sub(now).Seconds()) + 1
	if wait < 1 {
		return 1
	}
	return wait
}

// Allow records a hit if under limit within the trailing 60-second window.
func (l *SlidingWindowLimiter) Allow(keyID string, limit int, now time.Time) (allowed bool, retryAfterSec int) {
	if limit <= 0 {
		limit = DefaultRateLimitMin
	}
	cutoff := now.Add(-1 * time.Minute)

	l.mu.Lock()
	defer l.mu.Unlock()

	kept := l.pruneLocked(keyID, cutoff)
	if len(kept) >= limit {
		return false, retryAfterSeconds(kept[0], now)
	}

	l.windows[keyID] = append(kept, now)
	return true, 0
}

// AllowPair checks and records a hit across both a per-key bucket and an aggregate per-user bucket atomically.
// If either limit is exceeded, neither bucket consumes a slot.
func (l *SlidingWindowLimiter) AllowPair(keyBucket string, keyLimit int, userBucket string, userLimit int, now time.Time) (allowed bool, scope string, retryAfterSec int) {
	if keyLimit <= 0 {
		keyLimit = DefaultRateLimitMin
	}
	if userLimit <= 0 {
		userLimit = DefaultRateLimitMin
	}
	cutoff := now.Add(-1 * time.Minute)

	l.mu.Lock()
	defer l.mu.Unlock()

	keyHits := l.pruneLocked(keyBucket, cutoff)
	if len(keyHits) >= keyLimit {
		return false, "key", retryAfterSeconds(keyHits[0], now)
	}

	userHits := l.pruneLocked(userBucket, cutoff)
	if len(userHits) >= userLimit {
		return false, "user", retryAfterSeconds(userHits[0], now)
	}

	l.windows[keyBucket] = append(keyHits, now)
	l.windows[userBucket] = append(userHits, now)
	return true, "", 0
}

type UsageService struct {
	repo    UsageRepository
	keyRepo APIKeyRepository
	limiter *SlidingWindowLimiter
	logger  *slog.Logger
}

func NewUsageService(repo UsageRepository, keyRepo APIKeyRepository, logger *slog.Logger) *UsageService {
	return &UsageService{
		repo:    repo,
		keyRepo: keyRepo,
		limiter: NewSlidingWindowLimiter(),
		logger:  logger,
	}
}

func (s *UsageService) CheckLimit(ctx context.Context, key APIKey, ownerRole auth.Role) (bool, int, int, string, error) {
	now := time.Now().UTC()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	userMaxRate, userMaxDaily := APIKeyLimitsForRole(ownerRole)

	usedKeyToday, err := s.repo.CountKeyRequestsSince(ctx, key.ID, startOfDay)
	if err != nil {
		return true, 0, key.DailyQuota, "", err
	}
	usedUserToday, err := s.repo.CountUserRequestsSince(ctx, key.UserID, startOfDay)
	if err != nil {
		return true, 0, key.DailyQuota, "", err
	}

	keyRemaining := key.DailyQuota - usedKeyToday
	userRemaining := userMaxDaily - usedUserToday
	remaining := keyRemaining
	if userRemaining < remaining {
		remaining = userRemaining
	}
	if remaining < 0 {
		remaining = 0
	}

	retryEndOfDay := int(startOfDay.Add(24 * time.Hour).Sub(now).Seconds())
	if retryEndOfDay < 1 {
		retryEndOfDay = 60
	}
	if keyRemaining <= 0 {
		return false, retryEndOfDay, 0, fmt.Sprintf("Kuota harian API key tercapai (%d/%d request).", usedKeyToday, key.DailyQuota), nil
	}
	if userRemaining <= 0 {
		return false, retryEndOfDay, 0, fmt.Sprintf("Kuota harian agregat akun tercapai (%d/%d request di semua API key).", usedUserToday, userMaxDaily), nil
	}

	effectiveKeyRate := key.RateLimitPerMin
	if effectiveKeyRate > userMaxRate {
		effectiveKeyRate = userMaxRate
	}
	if allowed, limitScope, retryAfter := s.limiter.AllowPair("key:"+key.ID, effectiveKeyRate, "user:"+key.UserID, userMaxRate, now); !allowed {
		if limitScope == "user" {
			return false, retryAfter, remaining, fmt.Sprintf("Rate limit agregat akun tercapai (%d request/menit di semua API key). Coba lagi dalam %d detik.", userMaxRate, retryAfter), nil
		}
		return false, retryAfter, remaining, fmt.Sprintf("Rate limit tercapai (%d request/menit). Coba lagi dalam %d detik.", effectiveKeyRate, retryAfter), nil
	}
	return true, 0, remaining - 1, "", nil
}

func (s *UsageService) RecordAsync(key APIKey, method, path string, statusCode int, latencyMs int, ipAddress string) {
	entry := APIUsageLog{
		APIKeyID:    key.ID,
		UserID:      key.UserID,
		Method:      method,
		Path:        path,
		StatusCode:  statusCode,
		LatencyMs:   latencyMs,
		IPAddress:   ipAddress,
		RequestedAt: time.Now().UTC(),
	}
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.repo.InsertLog(bg, entry); err != nil && s.logger != nil {
			s.logger.Warn("failed to insert api usage log", "error", err)
		}
		if err := s.keyRepo.IncrementUsage(bg, key.ID); err != nil && s.logger != nil {
			s.logger.Warn("failed to increment api key counter", "error", err)
		}
	}()
}

func (s *UsageService) GetReport(ctx context.Context, actorID string, actorRole auth.Role, keyID string, scope string) (UsageReportResponse, error) {
	ownerFilter := actorID
	if actorRole == auth.RoleAdmin && strings.EqualFold(strings.TrimSpace(scope), "all") {
		ownerFilter = ""
	}
	summary, err := s.repo.GetSummary(ctx, ownerFilter, keyID)
	if err != nil {
		return UsageReportResponse{}, err
	}
	trends, err := s.repo.GetTrends(ctx, ownerFilter, keyID, 14)
	if err != nil {
		return UsageReportResponse{}, err
	}
	perKey, err := s.repo.GetPerKeyBreakdown(ctx, ownerFilter)
	if err != nil {
		return UsageReportResponse{}, err
	}
	history, err := s.repo.ListHistory(ctx, ownerFilter, keyID, 50)
	if err != nil {
		return UsageReportResponse{}, err
	}
	return UsageReportResponse{
		Summary: summary,
		Trends:  trends,
		PerKey:  perKey,
		History: history,
	}, nil
}

type UsageHandler struct {
	service *UsageService
	logger  *slog.Logger
}

func NewUsageHandler(service *UsageService, logger *slog.Logger) *UsageHandler {
	return &UsageHandler{service: service, logger: logger}
}

func (h *UsageHandler) Report(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	q := r.URL.Query()
	resp, err := h.service.GetReport(r.Context(), actorID, actorRole, q.Get("keyId"), q.Get("scope"))
	if err != nil {
		h.logger.Error("api usage report failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}
