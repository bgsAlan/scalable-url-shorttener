package observability

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMetricsCollectionAndPrometheusFormat(t *testing.T) {
	m := NewMetrics()
	m.SetQueueStatsProvider(func() (int, int, uint64, uint64, uint64, uint64) {
		return 4, 2, 10, 8, 1, 0
	})

	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/err" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ok", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/missing", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/err", nil))

	snap := m.Snapshot()
	if snap.TotalRequests != 3 || snap.Total4xx != 1 || snap.TotalErrors5xx != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if snap.QueueWorkers != 4 || snap.QueueDepth != 2 || snap.QueueDropped != 1 {
		t.Fatalf("unexpected queue stats in snapshot: %+v", snap)
	}

	prom := m.RenderPrometheus()
	for _, want := range []string{
		"ringkas_http_requests_total 3",
		"ringkas_http_errors_5xx_total 1",
		"ringkas_http_errors_4xx_total 1",
		"ringkas_queue_depth 2",
	} {
		if !strings.Contains(prom, want) {
			t.Fatalf("expected prometheus output to contain %q, got:\n%s", want, prom)
		}
	}
}

func TestErrorTrackerRingBuffer(t *testing.T) {
	tracker := NewErrorTracker(2)
	tracker.Record(ErrorEvent{Status: 500, Path: "/a", Message: "first", Timestamp: time.Now().UTC()})
	tracker.Record(ErrorEvent{Status: 502, Path: "/b", Message: "second", Timestamp: time.Now().UTC()})
	tracker.Record(ErrorEvent{Status: 503, Path: "/c", Message: "third", Timestamp: time.Now().UTC()})

	recent := tracker.Recent(10)
	if len(recent) != 2 || recent[0].Path != "/c" || recent[1].Path != "/b" {
		t.Fatalf("unexpected ring buffer ordering: %+v", recent)
	}
}
