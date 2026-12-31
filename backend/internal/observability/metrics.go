package observability

import (
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// QueueStatsProvider supplies optional background worker queue metrics.
type QueueStatsProvider func() (workers, depth int, enqueued, processed, dropped, panics uint64)

// MetricsSnapshot is the JSON view served to the admin monitoring dashboard.
type MetricsSnapshot struct {
	UptimeSeconds  int64            `json:"uptimeSeconds"`
	TotalRequests  uint64           `json:"totalRequests"`
	InFlight       int64            `json:"inFlight"`
	TotalErrors5xx uint64           `json:"totalErrors5xx"`
	Total4xx       uint64           `json:"total4xx"`
	AvgLatencyMs   float64          `json:"avgLatencyMs"`
	StatusCounts   map[string]int64 `json:"statusCounts"`
	Goroutines     int              `json:"goroutines"`
	MemoryAllocMB  float64          `json:"memoryAllocMb"`
	QueueWorkers   int              `json:"queueWorkers"`
	QueueDepth     int              `json:"queueDepth"`
	QueueEnqueued  uint64           `json:"queueEnqueued"`
	QueueProcessed uint64           `json:"queueProcessed"`
	QueueDropped   uint64           `json:"queueDropped"`
	QueuePanics    uint64           `json:"queuePanics"`
}

// Metrics is a lightweight, zero-dependency HTTP and runtime metrics collector.
// It supports both Prometheus text exposition (/metrics) and JSON snapshots (/api/admin/system/metrics).
type Metrics struct {
	startedAt    time.Time
	totalReqs    atomic.Uint64
	inFlight     atomic.Int64
	errors5xx    atomic.Uint64
	errors4xx    atomic.Uint64
	durationMs   atomic.Uint64
	mu           sync.Mutex
	statusCounts map[int]int64
	queueFn      QueueStatsProvider
}

func NewMetrics() *Metrics {
	return &Metrics{
		startedAt:    time.Now().UTC(),
		statusCounts: make(map[int]int64),
	}
}

func (m *Metrics) SetQueueStatsProvider(fn QueueStatsProvider) {
	m.mu.Lock()
	m.queueFn = fn
	m.mu.Unlock()
}

func (m *Metrics) Observe(status int, duration time.Duration) {
	m.totalReqs.Add(1)
	if ms := duration.Milliseconds(); ms > 0 {
		m.durationMs.Add(uint64(ms))
	}
	if status >= 500 {
		m.errors5xx.Add(1)
	} else if status >= 400 {
		m.errors4xx.Add(1)
	}
	m.mu.Lock()
	m.statusCounts[status]++
	m.mu.Unlock()
}

func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.inFlight.Add(1)
		defer m.inFlight.Add(-1)

		start := time.Now()
		rec := &metricsStatusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		m.Observe(rec.status, time.Since(start))
	})
}

type metricsStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *metricsStatusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *metricsStatusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (m *Metrics) Snapshot() MetricsSnapshot {
	total := m.totalReqs.Load()
	totalMs := m.durationMs.Load()
	avg := 0.0
	if total > 0 {
		avg = float64(int((float64(totalMs)/float64(total))*100+0.5)) / 100
	}

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	m.mu.Lock()
	counts := make(map[string]int64, len(m.statusCounts))
	for code, n := range m.statusCounts {
		counts[fmt.Sprintf("%d", code)] = n
	}
	qFn := m.queueFn
	m.mu.Unlock()

	snap := MetricsSnapshot{
		UptimeSeconds:  int64(time.Since(m.startedAt).Seconds()),
		TotalRequests:  total,
		InFlight:       m.inFlight.Load(),
		TotalErrors5xx: m.errors5xx.Load(),
		Total4xx:       m.errors4xx.Load(),
		AvgLatencyMs:   avg,
		StatusCounts:   counts,
		Goroutines:     runtime.NumGoroutine(),
		MemoryAllocMB:  float64(int((float64(mem.Alloc)/1024/1024)*100+0.5)) / 100,
	}
	if qFn != nil {
		snap.QueueWorkers, snap.QueueDepth, snap.QueueEnqueued, snap.QueueProcessed, snap.QueueDropped, snap.QueuePanics = qFn()
	}
	return snap
}

// RenderPrometheus formats metrics in Prometheus text exposition format 0.0.4.
func (m *Metrics) RenderPrometheus() string {
	snap := m.Snapshot()
	var b strings.Builder
	b.WriteString("# HELP ringkas_http_requests_total Total HTTP requests processed.\n")
	b.WriteString("# TYPE ringkas_http_requests_total counter\n")
	fmt.Fprintf(&b, "ringkas_http_requests_total %d\n", snap.TotalRequests)

	b.WriteString("# HELP ringkas_http_requests_in_flight Current in-flight HTTP requests.\n")
	b.WriteString("# TYPE ringkas_http_requests_in_flight gauge\n")
	fmt.Fprintf(&b, "ringkas_http_requests_in_flight %d\n", snap.InFlight)

	b.WriteString("# HELP ringkas_http_errors_5xx_total Total HTTP 5xx error responses.\n")
	b.WriteString("# TYPE ringkas_http_errors_5xx_total counter\n")
	fmt.Fprintf(&b, "ringkas_http_errors_5xx_total %d\n", snap.TotalErrors5xx)

	b.WriteString("# HELP ringkas_http_errors_4xx_total Total HTTP 4xx error responses.\n")
	b.WriteString("# TYPE ringkas_http_errors_4xx_total counter\n")
	fmt.Fprintf(&b, "ringkas_http_errors_4xx_total %d\n", snap.Total4xx)

	b.WriteString("# HELP ringkas_http_latency_avg_ms Average HTTP request duration in milliseconds.\n")
	b.WriteString("# TYPE ringkas_http_latency_avg_ms gauge\n")
	fmt.Fprintf(&b, "ringkas_http_latency_avg_ms %.2f\n", snap.AvgLatencyMs)

	codes := make([]string, 0, len(snap.StatusCounts))
	for c := range snap.StatusCounts {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		fmt.Fprintf(&b, "ringkas_http_responses_total{status=\"%s\"} %d\n", c, snap.StatusCounts[c])
	}

	b.WriteString("# HELP ringkas_go_goroutines Current number of goroutines.\n")
	b.WriteString("# TYPE ringkas_go_goroutines gauge\n")
	fmt.Fprintf(&b, "ringkas_go_goroutines %d\n", snap.Goroutines)

	b.WriteString("# HELP ringkas_queue_depth Current queued background jobs.\n")
	b.WriteString("# TYPE ringkas_queue_depth gauge\n")
	fmt.Fprintf(&b, "ringkas_queue_depth %d\n", snap.QueueDepth)

	b.WriteString("# HELP ringkas_queue_processed_total Total processed background jobs.\n")
	b.WriteString("# TYPE ringkas_queue_processed_total counter\n")
	fmt.Fprintf(&b, "ringkas_queue_processed_total %d\n", snap.QueueProcessed)

	b.WriteString("# HELP ringkas_queue_dropped_total Total dropped background jobs.\n")
	b.WriteString("# TYPE ringkas_queue_dropped_total counter\n")
	fmt.Fprintf(&b, "ringkas_queue_dropped_total %d\n", snap.QueueDropped)

	return b.String()
}
