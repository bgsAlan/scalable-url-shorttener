package analytics

import (
	"context"
	"encoding/json"
	"sync"
)

type subscriber struct {
	userID     string
	scopeAll   bool
	shortURLID string
	ch         chan ClickEvent
}

// EventBroadcaster propagates click events across multiple API replicas (e.g. via Redis Pub/Sub).
type EventBroadcaster interface {
	Publish(ctx context.Context, payload []byte)
}

// Hub fans out newly recorded click events to connected SSE clients without blocking redirects.
// When a cross-instance broadcaster is attached, Publish relays events through it so every replica streams live updates.
type Hub struct {
	mu          sync.RWMutex
	subscribers map[*subscriber]struct{}
	broadcaster EventBroadcaster
}

func NewHub() *Hub {
	return &Hub{
		subscribers: make(map[*subscriber]struct{}),
	}
}

// SetBroadcaster enables multi-instance SSE fan-out via an external pub/sub channel.
func (h *Hub) SetBroadcaster(b EventBroadcaster) {
	h.mu.Lock()
	h.broadcaster = b
	h.mu.Unlock()
}

func (h *Hub) Subscribe(userID string, scopeAll bool, shortURLID string) (<-chan ClickEvent, func()) {
	sub := &subscriber{
		userID:     userID,
		scopeAll:   scopeAll,
		shortURLID: shortURLID,
		ch:         make(chan ClickEvent, 32),
	}
	h.mu.Lock()
	h.subscribers[sub] = struct{}{}
	h.mu.Unlock()

	cancel := func() {
		h.mu.Lock()
		if _, ok := h.subscribers[sub]; ok {
			delete(h.subscribers, sub)
			close(sub.ch)
		}
		h.mu.Unlock()
	}
	return sub.ch, cancel
}

// Publish dispatches an event to remote replicas when a broadcaster is configured, or locally otherwise.
func (h *Hub) Publish(event ClickEvent) {
	h.mu.RLock()
	b := h.broadcaster
	h.mu.RUnlock()

	if b != nil {
		if payload, err := json.Marshal(event); err == nil {
			b.Publish(context.Background(), payload)
			return
		}
	}
	h.PublishLocal(event)
}

// PublishLocal fans out an event strictly to SSE clients connected to this process.
func (h *Hub) PublishLocal(event ClickEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for sub := range h.subscribers {
		if sub.shortURLID != "" && sub.shortURLID != event.ShortURLID {
			continue
		}
		if !sub.scopeAll {
			if event.OwnerID == nil || *event.OwnerID != sub.userID {
				continue
			}
		}
		select {
		case sub.ch <- event:
		default:
			// Slow consumer: drop event rather than blocking redirects.
		}
	}
}

func (h *Hub) ActiveSubscribers() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subscribers)
}
