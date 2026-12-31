package admin

import (
	"context"
	"errors"
	"testing"
)

type stubSystemRepo struct {
	pingErr error
	stats   DBPoolStats
	clicks  map[string]*TrafficPoint
	apiReqs map[string]int64
}

func (s *stubSystemRepo) FindActorEmail(context.Context, string) (string, error) {
	return "admin@example.com", nil
}
func (s *stubSystemRepo) InsertAuditLog(context.Context, *string, *string, string, string, string, *string, []byte, *string) error {
	return nil
}
func (s *stubSystemRepo) GetOverview(context.Context) (SystemOverview, error) {
	return SystemOverview{TotalUsers: 10, AdminUsers: 1}, nil
}
func (s *stubSystemRepo) GetTrafficClicks(context.Context, string, string, string) (map[string]*TrafficPoint, error) {
	return s.clicks, nil
}
func (s *stubSystemRepo) GetTrafficAPIRequests(context.Context, string, string, string) (map[string]int64, error) {
	return s.apiReqs, nil
}
func (s *stubSystemRepo) ListAuditLogs(context.Context, AuditLogFilter) ([]AuditLog, error) {
	return nil, nil
}
func (s *stubSystemRepo) Ping(context.Context) error { return s.pingErr }
func (s *stubSystemRepo) PoolStats() DBPoolStats     { return s.stats }

func TestSortStrings(t *testing.T) {
	in := []string{"2026-12-30", "2026-12-28", "2026-12-29"}
	sortStrings(in)
	if in[0] != "2026-12-28" || in[1] != "2026-12-29" || in[2] != "2026-12-30" {
		t.Fatalf("unexpected sort order: %v", in)
	}
}

func TestSystemServiceWithRepository(t *testing.T) {
	repo := &stubSystemRepo{
		stats: DBPoolStats{OpenConns: 5, IdleConns: 3, MaxConns: 20},
		clicks: map[string]*TrafficPoint{
			"2026-12-30": {Bucket: "2026-12-30", Clicks: 12, UniqueVisitors: 9},
		},
		apiReqs: map[string]int64{
			"2026-12-30": 7,
			"2026-12-31": 4,
		},
	}
	svc := NewSystemService(repo, nil)
	svc.SetSSESubscriberCounter(func() int { return 2 })

	// Healthy status merges DB stats and SSE subscriber counter.
	h := svc.GetHealth(context.Background())
	if h.Status != "healthy" || h.DatabaseStatus != "ok" || h.DBOpenConns != 5 || h.SSESubscribers != 2 {
		t.Fatalf("unexpected health response: %+v", h)
	}

	// Degraded when DB ping fails.
	repo.pingErr = errors.New("db down")
	h = svc.GetHealth(context.Background())
	if h.Status != "degraded" || h.DatabaseStatus != "down" {
		t.Fatalf("expected degraded health, got %+v", h)
	}

	// Traffic merges click and API buckets sorted chronologically.
	points, bucket, err := svc.GetTraffic(context.Background(), "7d")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bucket != "day" || len(points) != 2 {
		t.Fatalf("expected 2 daily points, got bucket=%s len=%d", bucket, len(points))
	}
	if points[0].Bucket != "2026-12-30" || points[0].Clicks != 12 || points[0].APIRequests != 7 {
		t.Fatalf("unexpected merged point: %+v", points[0])
	}
	if points[1].Bucket != "2026-12-31" || points[1].APIRequests != 4 {
		t.Fatalf("unexpected API-only point: %+v", points[1])
	}
}
