package analytics

import (
	"sync"
)

type subscriber struct {
	userID     string
	scopeAll   bool
	shortURLID string
	ch         chan ClickEvent
}

// Hub fans out newly recorded click events to connected SSE clients without blocking redirects.
type Hub struct {
	mu          sync.RWMutex
	subscribers map[*subscriber]struct{}
}

func NewHub() *Hub {
	return &Hub{
		subscribers: make(map[*subscriber]struct{}),
	}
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

func (h *Hub) Publish(event ClickEvent) {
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
