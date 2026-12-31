package developer

import (
	"context"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type stubUsageRepo struct {
	keyCount  map[string]int
	userCount map[string]int
}

func (s *stubUsageRepo) InsertLog(context.Context, APIUsageLog) error { return nil }
func (s *stubUsageRepo) CountKeyRequestsSince(_ context.Context, keyID string, _ time.Time) (int, error) {
	return s.keyCount[keyID], nil
}
func (s *stubUsageRepo) CountUserRequestsSince(_ context.Context, userID string, _ time.Time) (int, error) {
	return s.userCount[userID], nil
}
func (s *stubUsageRepo) GetSummary(context.Context, string, string) (UsageSummary, error) {
	return UsageSummary{}, nil
}
func (s *stubUsageRepo) GetTrends(context.Context, string, string, int) ([]UsageTrendPoint, error) {
	return nil, nil
}
func (s *stubUsageRepo) GetPerKeyBreakdown(context.Context, string) ([]KeyUsageBreakdown, error) {
	return nil, nil
}
func (s *stubUsageRepo) ListHistory(context.Context, string, string, int) ([]APIUsageLog, error) {
	return nil, nil
}

func TestSlidingWindowLimiter(t *testing.T) {
	limiter := NewSlidingWindowLimiter()
	base := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	if ok, _ := limiter.Allow("k1", 2, base); !ok {
		t.Fatal("first request should be allowed")
	}
	if ok, _ := limiter.Allow("k1", 2, base.Add(10*time.Second)); !ok {
		t.Fatal("second request should be allowed")
	}
	if ok, retry := limiter.Allow("k1", 2, base.Add(20*time.Second)); ok || retry <= 0 {
		t.Fatalf("third request should be rate limited with retryAfter > 0, got ok=%v retry=%d", ok, retry)
	}
	// After 61 seconds window slides and allows again.
	if ok, _ := limiter.Allow("k1", 2, base.Add(61*time.Second)); !ok {
		t.Fatal("request after window expiry should be allowed")
	}
}

func TestAggregatePerUserRateAndQuotaLimits(t *testing.T) {
	repo := &stubUsageRepo{
		keyCount:  map[string]int{"k1": 0, "k2": 0},
		userCount: map[string]int{"u1": DefaultDailyQuota - 1},
	}
	svc := NewUsageService(repo, newMemAPIKeyRepo(), nil)
	ctx := context.Background()

	key1 := APIKey{ID: "k1", UserID: "u1", RateLimitPerMin: DefaultRateLimitMin, DailyQuota: DefaultDailyQuota}
	key2 := APIKey{ID: "k2", UserID: "u1", RateLimitPerMin: DefaultRateLimitMin, DailyQuota: DefaultDailyQuota}

	// Remaining is bounded by aggregate user quota (1 left -> 0 after this request).
	allowed, _, remaining, _, err := svc.CheckLimit(ctx, key1, auth.RoleUser)
	if err != nil || !allowed || remaining != 0 {
		t.Fatalf("expected allowed=true remaining=0, got allowed=%v remaining=%d err=%v", allowed, remaining, err)
	}

	// Once aggregate user quota is hit across keys, key2 is blocked even with 0 requests of its own.
	repo.userCount["u1"] = DefaultDailyQuota
	allowed, retry, remaining, _, err := svc.CheckLimit(ctx, key2, auth.RoleUser)
	if err != nil || allowed || remaining != 0 || retry <= 0 {
		t.Fatalf("expected key2 blocked by aggregate user quota, got allowed=%v remaining=%d retry=%d err=%v", allowed, remaining, retry, err)
	}

	// Aggregate per-minute rate limit rejects key2 without consuming key2's slot.
	limiter := NewSlidingWindowLimiter()
	base := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		if ok, scope, _ := limiter.AllowPair("key:k1", 2, "user:u1", 2, base.Add(time.Duration(i)*time.Second)); !ok || scope != "" {
			t.Fatalf("expected k1 request %d allowed, got ok=%v scope=%q", i+1, ok, scope)
		}
	}
	if ok, scope, retry := limiter.AllowPair("key:k2", 2, "user:u1", 2, base.Add(5*time.Second)); ok || scope != "user" || retry <= 0 {
		t.Fatalf("expected k2 blocked by user aggregate limit, got ok=%v scope=%q retry=%d", ok, scope, retry)
	}
	if len(limiter.windows["key:k2"]) != 0 {
		t.Fatalf("expected rejected request not to consume key:k2 slot, got %d hits", len(limiter.windows["key:k2"]))
	}

	// Regular user with legacy high-limit key is still capped by user ceiling when demoted.
	legacyHighKey := APIKey{ID: "k-legacy", UserID: "u-demoted", RateLimitPerMin: 500, DailyQuota: 50000}
	repo.keyCount["k-legacy"] = 0
	repo.userCount["u-demoted"] = DefaultDailyQuota
	allowed, _, _, _, err = svc.CheckLimit(ctx, legacyHighKey, auth.RoleUser)
	if err != nil || allowed {
		t.Fatalf("expected demoted user legacy key blocked by user ceiling, got allowed=%v err=%v", allowed, err)
	}
}
