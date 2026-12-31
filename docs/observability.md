# Observability (6.7)

Ringkas provides built-in logging, metrics, health probes, and error tracking without requiring external paid agents:

1. **Structured Logging & Correlation (`httpx.RequestID`, `slog`)**
   - Every request receives or propagates an `X-Request-Id` header stored in context.
   - Logs are emitted as structured JSON (`stdout`) with `request_id`, `method`, `path`, `status`, `bytes`, `duration_ms`, and `ip`.
2. **Metrics Collection (`internal/observability/metrics.go`)**
   - `GET /metrics` exposes Prometheus text format `0.0.4` (`ringkas_http_requests_total`, `ringkas_http_requests_in_flight`, `ringkas_http_errors_5xx_total`, `ringkas_http_errors_4xx_total`, `ringkas_http_latency_avg_ms`, `ringkas_http_responses_total{status="..."}`, `ringkas_go_goroutines`, `ringkas_queue_*`).
   - `GET /api/admin/system/metrics` exposes the same data as JSON for the admin dashboard.
3. **Health & Readiness Checks**
   - `GET /api/health` — liveness probe (`200 {"status":"ok"}` or `503`).
   - `GET /api/ready` — readiness probe reporting PostgreSQL, Redis cache connectivity, and `instanceId`.
   - `GET /api/admin/system/health` — detailed runtime telemetry (memory, goroutines, DB pool stats, SSE subscribers).
4. **Error Monitoring (`internal/observability/errors.go`)**
   - Thread-safe ring buffer captures the latest 100 HTTP `5xx` responses with `requestId`, `method`, `path`, and timestamp.
   - Exposed via `GET /api/admin/system/errors` (admin-only).
5. **Monitoring Dashboard**
   - Existing `AdminPanel.vue` consumes `/api/admin/system/overview`, `/traffic`, `/health`, and can display `/metrics` and `/errors`.
