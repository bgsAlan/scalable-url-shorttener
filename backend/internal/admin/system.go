package admin

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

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
	repo      SystemRepository
	startedAt time.Time
	sseCount  func() int
	logger    *slog.Logger
}

func NewSystemService(repo SystemRepository, logger *slog.Logger) *SystemService {
	return &SystemService{
		repo:      repo,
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
			if email, err := s.repo.FindActorEmail(bg, actorID); err == nil {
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
		if err := s.repo.InsertAuditLog(bg, actorPtr, actorEmail, string(actorRole), action, targetType, targetPtr, detailsJSON, ipPtr); err != nil && s.logger != nil {
			s.logger.Warn("failed to record audit log", "action", action, "error", err)
		}
	}()
}

func (s *SystemService) GetOverview(ctx context.Context) (SystemOverview, error) {
	return s.repo.GetOverview(ctx)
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

	merged, err := s.repo.GetTrafficClicks(ctx, truncUnit, format, interval)
	if err != nil {
		if s.logger != nil {
			s.logger.Warn("system traffic clicks query failed", "error", err)
		}
		merged = make(map[string]*TrafficPoint)
	}

	apiCounts, err := s.repo.GetTrafficAPIRequests(ctx, truncUnit, format, interval)
	if err != nil && s.logger != nil {
		s.logger.Warn("system traffic api query failed", "error", err)
	}
	for bucket, reqs := range apiCounts {
		if pt, ok := merged[bucket]; ok {
			pt.APIRequests = reqs
		} else {
			merged[bucket] = &TrafficPoint{Bucket: bucket, APIRequests: reqs}
		}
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

	dbStatus := "ok"
	overall := "healthy"
	if err := s.repo.Ping(ctx); err != nil {
		dbStatus = "down"
		overall = "degraded"
	}
	dbLatency := time.Since(pingStart).Milliseconds()

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	stat := s.repo.PoolStats()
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
		DBOpenConns:     stat.OpenConns,
		DBIdleConns:     stat.IdleConns,
		DBMaxConns:      stat.MaxConns,
		SSESubscribers:  sse,
		CheckedAt:       now,
	}
}

func (s *SystemService) ListAuditLogs(ctx context.Context, action, targetType, search string, limit int) ([]AuditLog, error) {
	return s.repo.ListAuditLogs(ctx, AuditLogFilter{
		Action:     action,
		TargetType: targetType,
		Search:     search,
		Limit:      limit,
	})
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
