package reliability

import (
	"sync"
	"time"
)

// Deduplicator tracks recently processed event keys with TTL expiration to ensure idempotent handling.
type Deduplicator struct {
	mu          sync.Mutex
	ttl         time.Duration
	maxEntries  int
	seen        map[string]time.Time
	lastCleanup time.Time
	nowFn       func() time.Time
}

func NewDeduplicator(ttl time.Duration, maxEntries int) *Deduplicator {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if maxEntries <= 0 {
		maxEntries = 10000
	}
	now := time.Now().UTC()
	return &Deduplicator{
		ttl:         ttl,
		maxEntries:  maxEntries,
		seen:        make(map[string]time.Time),
		lastCleanup: now,
		nowFn:       func() time.Time { return time.Now().UTC() },
	}
}

// Claim atomically registers key if it has not been seen within the TTL window.
// It returns true when the caller should process the event, or false if it is a duplicate.
func (d *Deduplicator) Claim(key string) bool {
	if key == "" {
		return true
	}
	now := d.nowFn()

	d.mu.Lock()
	defer d.mu.Unlock()

	if now.Sub(d.lastCleanup) >= d.ttl/2 || len(d.seen) >= d.maxEntries {
		d.pruneLocked(now)
	}

	if exp, exists := d.seen[key]; exists && now.Before(exp) {
		return false
	}
	if len(d.seen) >= d.maxEntries {
		d.pruneLocked(now)
	}
	d.seen[key] = now.Add(d.ttl)
	return true
}

func (d *Deduplicator) pruneLocked(now time.Time) {
	for k, exp := range d.seen {
		if !now.Before(exp) {
			delete(d.seen, k)
		}
	}
	d.lastCleanup = now
}

func (d *Deduplicator) Size() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.seen)
}
