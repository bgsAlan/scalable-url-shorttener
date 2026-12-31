package reliability

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestDoRetry(t *testing.T) {
	calls := 0
	attempts, err := DoRetry(context.Background(), RetryConfig{
		MaxAttempts: 3,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
	}, nil, func(attempt int) error {
		calls++
		if attempt < 3 {
			return errors.New("temporary failure")
		}
		return nil
	})
	if err != nil || attempts != 3 || calls != 3 {
		t.Fatalf("expected success on 3rd attempt, got attempts=%d calls=%d err=%v", attempts, calls, err)
	}

	// Non-retryable stops immediately
	calls = 0
	sentinel := errors.New("fatal 400")
	attempts, err = DoRetry(context.Background(), RetryConfig{
		MaxAttempts: 3,
		BaseDelay:   time.Millisecond,
	}, func(error) bool { return false }, func(int) error {
		calls++
		return sentinel
	})
	if !errors.Is(err, sentinel) || attempts != 1 || calls != 1 {
		t.Fatalf("expected immediate stop on non-retryable, got attempts=%d calls=%d err=%v", attempts, calls, err)
	}
}

func TestDeduplicator(t *testing.T) {
	now := time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC)
	d := NewDeduplicator(time.Minute, 10)
	d.nowFn = func() time.Time { return now }

	if !d.Claim("ev-1") {
		t.Fatal("first claim should succeed")
	}
	if d.Claim("ev-1") {
		t.Fatal("duplicate claim within TTL should be rejected")
	}
	if !d.Claim("ev-2") {
		t.Fatal("distinct key should succeed")
	}
	now = now.Add(61 * time.Second)
	if !d.Claim("ev-1") {
		t.Fatal("claim after TTL expiry should succeed again")
	}
}

func TestMemoryDeadLetterStore(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryDeadLetterStore()

	saved, err := store.Record(ctx, FailedEvent{
		Source:       "webhook",
		EventType:    "link.created",
		EventKey:     "wh-1:link-1",
		Payload:      json.RawMessage(`{"code":"abc"}`),
		ErrorMessage: "HTTP 503",
		Attempts:     3,
		Status:       StatusExhausted,
	})
	if err != nil || saved.ID == "" {
		t.Fatalf("record failed: %+v %v", saved, err)
	}

	items, err := store.List(ctx, StatusExhausted, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 exhausted item, got %d err=%v", len(items), err)
	}

	if err := store.MarkResolved(ctx, saved.ID); err != nil {
		t.Fatalf("mark resolved failed: %v", err)
	}
	resolved, _ := store.List(ctx, StatusResolved, 10)
	if len(resolved) != 1 {
		t.Fatalf("expected 1 resolved item, got %d", len(resolved))
	}
}
