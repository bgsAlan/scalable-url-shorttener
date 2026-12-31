package queue

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkerPoolProcessesAndDrains(t *testing.T) {
	pool := NewPool("test", 4, 32, 2*time.Second, nil)
	pool.Start()

	var count atomic.Int64
	for range 20 {
		if !pool.Enqueue(Job{
			Name: "inc",
			Run: func(context.Context) {
				time.Sleep(5 * time.Millisecond)
				count.Add(1)
			},
		}) {
			t.Fatal("expected job to enqueue cleanly")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := pool.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown failed: %v", err)
	}

	if got := count.Load(); got != 20 {
		t.Fatalf("expected 20 processed jobs, got %d", got)
	}
	stats := pool.Stats()
	if stats.Enqueued != 20 || stats.Processed != 20 || stats.Dropped != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if pool.Enqueue(Job{Name: "after-close", Run: func(context.Context) {}}) {
		t.Fatal("expected enqueue after shutdown to fail")
	}
}

func TestWorkerPoolDropsWhenFullAndRecoversPanic(t *testing.T) {
	gate := make(chan struct{})
	pool := NewPool("bounded", 1, 1, 2*time.Second, nil)
	pool.Start()

	// Occupy the single worker
	if !pool.Enqueue(Job{Name: "blocker", Run: func(context.Context) { <-gate }}) {
		t.Fatal("expected blocker enqueue")
	}
	// Give worker a moment to pick up blocker
	time.Sleep(10 * time.Millisecond)

	// Fill buffer of size 1
	if !pool.Enqueue(Job{Name: "panic-job", Run: func(context.Context) { panic("boom") }}) {
		t.Fatal("expected buffered job enqueue")
	}
	// Overflow must drop non-blockingly
	if pool.Enqueue(Job{Name: "overflow", Run: func(context.Context) {}}) {
		t.Fatal("expected overflow job to be dropped")
	}

	close(gate)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := pool.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown failed: %v", err)
	}

	stats := pool.Stats()
	if stats.Dropped != 1 || stats.Panics != 1 || stats.Processed != 2 {
		t.Fatalf("expected dropped=1 panics=1 processed=2, got %+v", stats)
	}
}
