package observability

import (
	"sync"
	"time"
)

// ErrorEvent stores a recent server error or recovered panic for admin error monitoring.
type ErrorEvent struct {
	Timestamp time.Time `json:"timestamp"`
	RequestID string    `json:"requestId,omitempty"`
	Method    string    `json:"method,omitempty"`
	Path      string    `json:"path,omitempty"`
	Status    int       `json:"status"`
	Message   string    `json:"message"`
}

// ErrorTracker is a bounded thread-safe ring buffer of recent 5xx / panic events.
type ErrorTracker struct {
	mu       sync.RWMutex
	capacity int
	events   []ErrorEvent
}

func NewErrorTracker(capacity int) *ErrorTracker {
	if capacity <= 0 {
		capacity = 100
	}
	return &ErrorTracker{
		capacity: capacity,
		events:   make([]ErrorEvent, 0, capacity),
	}
}

func (t *ErrorTracker) Record(ev ErrorEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.events) >= t.capacity {
		copy(t.events, t.events[1:])
		t.events[len(t.events)-1] = ev
		return
	}
	t.events = append(t.events, ev)
}

// Recent returns up to limit newest error events first.
func (t *ErrorTracker) Recent(limit int) []ErrorEvent {
	t.mu.RLock()
	defer t.mu.RUnlock()

	if limit <= 0 || limit > len(t.events) {
		limit = len(t.events)
	}
	out := make([]ErrorEvent, 0, limit)
	for i := len(t.events) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, t.events[i])
	}
	return out
}
