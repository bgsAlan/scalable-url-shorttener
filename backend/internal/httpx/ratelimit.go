package httpx

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var trustProxyHeaders atomic.Bool

// SetTrustProxyHeaders controls whether ClientIP trusts forwarding headers set by a reverse proxy.
// Keep false when the API is reachable directly to prevent IP spoofing of rate limits and guest quotas.
func SetTrustProxyHeaders(trust bool) {
	trustProxyHeaders.Store(trust)
}

// RemotePeerIP returns the direct TCP peer IP without consulting spoofable headers.
func RemotePeerIP(r *http.Request) string {
	remote := strings.TrimSpace(r.RemoteAddr)
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return remote
	}
	return strings.TrimSpace(host)
}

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

// ClientIP extracts the caller IP. Forwarding headers (X-Real-IP, X-Forwarded-For rightmost hop,
// CF-Connecting-IP) are only trusted when SetTrustProxyHeaders(true) is explicitly enabled.
func ClientIP(r *http.Request) string {
	if trustProxyHeaders.Load() {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			// Use the rightmost entry appended by our trusted reverse proxy rather than the spoofable leftmost value.
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				if trimmed := strings.TrimSpace(parts[i]); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return RemotePeerIP(r)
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
