package app

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/analytics"
	"scalable-url-shortener/backend/internal/httpx"
	"scalable-url-shortener/backend/internal/observability"
	"scalable-url-shortener/backend/internal/queue"
	"scalable-url-shortener/backend/internal/reliability"
)

func TestConcurrencySafety(t *testing.T) {
	pool := queue.NewPool("race-test", 8, 256, 2*time.Second, nil)
	pool.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = pool.Shutdown(ctx)
	}()

	limiter := httpx.NewIPRateLimiter()
	dedup := reliability.NewDeduplicator(time.Minute, 10000)
	metrics := observability.NewMetrics()
	tracker := observability.NewErrorTracker(50)
	hub := analytics.NewHub()

	_, cancelSub := hub.Subscribe("user-race", false, "")
	defer cancelSub()

	var wg sync.WaitGroup
	const workers = 16
	const opsPerWorker = 50
	owner := "user-race"

	for w := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range opsPerWorker {
				key := fmt.Sprintf("w%d-i%d", id, i)
				_, _, _ = limiter.Allow(fmt.Sprintf("ip-%d", id), 1000, time.Minute)
				_ = dedup.Claim(key)
				metrics.Observe(200, time.Millisecond)
				if i%10 == 0 {
					metrics.Observe(500, 2*time.Millisecond)
					tracker.Record(observability.ErrorEvent{Status: 500, Path: "/race", Message: key})
				}
				pool.Enqueue(queue.Job{
					Name: "race-job",
					Run: func(context.Context) {
						hub.Publish(analytics.ClickEvent{ID: key, OwnerID: &owner, ShortURLID: "u1"})
					},
				})
			}
		}(w)
	}
	wg.Wait()

	snap := metrics.Snapshot()
	if snap.TotalRequests < workers*opsPerWorker {
		t.Fatalf("expected at least %d observed requests, got %d", workers*opsPerWorker, snap.TotalRequests)
	}
}
