package developer

import (
	"testing"
	"time"
)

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
