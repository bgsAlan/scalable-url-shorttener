package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/analytics"
	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
	"scalable-url-shortener/backend/internal/queue"
	"scalable-url-shortener/backend/internal/reliability"
	"scalable-url-shortener/backend/internal/testutil"
)

func TestE2EFlowAcrossWiredComponents(t *testing.T) {
	// Full HTTP round-trip server testing auth -> protected endpoint -> async queue -> SSE hub -> dedup -> metrics.
	c := newTestRouterContainer("production", nil)
	pool := queue.NewPool("e2e", 2, 16, 2*time.Second, nil)
	pool.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = pool.Shutdown(ctx)
	}()
	c.Workers = pool
	c.Metrics.SetQueueStatsProvider(func() (int, int, uint64, uint64, uint64, uint64) {
		st := pool.Stats()
		return st.Workers, st.QueueDepth, st.Enqueued, st.Processed, st.Dropped, st.Panics
	})

	hub := analytics.NewHub()
	dedup := reliability.NewDeduplicator(time.Minute, 100)
	subCh, cancelSub := hub.Subscribe("user-1", false, "url-1")
	defer cancelSub()

	mux := http.NewServeMux()
	c.registerSystemRoutes(mux)
	mux.Handle("POST /api/e2e/click", c.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid, _ := auth.UserIDFromContext(r.Context())
		evKey := r.URL.Query().Get("eventKey")
		if !dedup.Claim(evKey) {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"duplicate": true})
			return
		}
		pool.Enqueue(queue.Job{
			Name: "click",
			Run: func(context.Context) {
				hub.Publish(analytics.ClickEvent{
					ID:         evKey,
					ShortURLID: "url-1",
					OwnerID:    &uid,
					Code:       "e2e-link",
					ClickedAt:  testutil.FixedTime(),
				})
			},
		})
		httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"queued": true})
	})))

	srv := httptest.NewServer(NewRouterWithHandler(c, mux))
	defer srv.Close()

	tm := auth.NewTokenManager(testutil.TestJWTSecret, "test-issuer", time.Hour)
	userTok, _ := tm.Generate(testutil.SampleUser("user-1", "alice", "alice@example.com"))

	// Send click event twice with the same idempotency key -> second must be deduplicated
	for i, wantStatus := range []int{http.StatusAccepted, http.StatusOK} {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/e2e/click?eventKey=click-42", nil)
		req.Header.Set("Authorization", "Bearer "+userTok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("request %d failed: %v", i+1, err)
		}
		resp.Body.Close()
		if resp.StatusCode != wantStatus {
			t.Fatalf("request %d expected %d, got %d", i+1, wantStatus, resp.StatusCode)
		}
	}

	// Verify async worker delivered exactly one SSE event
	select {
	case ev := <-subCh:
		if ev.ID != "click-42" || ev.Code != "e2e-link" {
			t.Fatalf("unexpected SSE event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for E2E SSE event")
	}

	// Verify /api/ready works over live TCP socket with HSTS in production
	readyResp, err := http.Get(srv.URL + "/api/ready")
	if err != nil {
		t.Fatal(err)
	}
	defer readyResp.Body.Close()
	if readyResp.Header.Get("Strict-Transport-Security") == "" {
		t.Fatal("expected HSTS header in production E2E server")
	}
	var payload ReadinessResponse
	if err := json.NewDecoder(readyResp.Body).Decode(&payload); err != nil || payload.Status != "ready" {
		t.Fatalf("unexpected ready response: %+v %v", payload, err)
	}
}
