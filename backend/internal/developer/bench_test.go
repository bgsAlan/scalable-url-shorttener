package developer

import (
	"testing"
	"time"
)

func BenchmarkSlidingWindowLimiterAllowPair(b *testing.B) {
	limiter := NewSlidingWindowLimiter()
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		_, _, _ = limiter.AllowPair("key:k1", 1000000, "user:u1", 1000000, now.Add(time.Duration(i)*time.Millisecond))
	}
}
