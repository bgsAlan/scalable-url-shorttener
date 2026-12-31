package httpx

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// IPRateLimiter enforces per-IP sliding-window rate limits for sensitive and public endpoints.
type IPRateLimiter struct {
	mu          sync.Mutex
	windows     map[string][]time.Time
	lastCleanup time.Time
	nowFn       func() time.Time
}

func NewIPRateLimiter() *IPRateLimiter {
	now := time.Now().UTC()
	return &IPRateLimiter{
		windows:     make(map[string][]time.Time),
		lastCleanup: now,
		nowFn:       func() time.Time { return time.Now().UTC() },
	}
}

// ClientIP extracts the caller IP from common proxy headers or RemoteAddr.
func ClientIP(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if trimmed := strings.TrimSpace(first); trimmed != "" {
			return trimmed
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return strings.TrimSpace(host)
}

// Allow records a hit for bucket if within limit inside window.
func (l *IPRateLimiter) Allow(bucket string, limit int, window time.Duration) (allowed bool, remaining int, retryAfterSec int) {
	if limit <= 0 {
		return true, 0, 0
	}
	if window <= 0 {
		window = time.Minute
	}

	now := l.nowFn()
	cutoff := now.Add(-window)

	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastCleanup) >= 5*time.Minute {
		for k, hits := range l.windows {
			kept := pruneTimes(hits, cutoff)
			if len(kept) == 0 {
				delete(l.windows, k)
			} else {
				l.windows[k] = kept
			}
		}
		l.lastCleanup = now
	}

	kept := pruneTimes(l.windows[bucket], cutoff)
	if len(kept) >= limit {
		l.windows[bucket] = kept
		wait := int(kept[0].Add(window).Sub(now).Seconds()) + 1
		if wait < 1 {
			wait = 1
		}
		return false, 0, wait
	}

	kept = append(kept, now)
	l.windows[bucket] = kept
	return true, limit - len(kept), 0
}

// Middleware wraps an http.Handler with a named per-IP rate limit.
func (l *IPRateLimiter) Middleware(scope string, limit int, window time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := ClientIP(r)
		if ip == "" {
			ip = "unknown"
		}
		bucket := scope + ":" + ip
		allowed, remaining, retryAfter := l.Allow(bucket, limit, window)
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			WriteError(w, http.StatusTooManyRequests, fmt.Sprintf("Terlalu banyak permintaan. Coba lagi dalam %d detik.", retryAfter))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func pruneTimes(hits []time.Time, cutoff time.Time) []time.Time {
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	return kept
}
