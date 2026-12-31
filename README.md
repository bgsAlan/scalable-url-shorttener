# Ringkas

Ringkas is a full-stack URL shortening platform built with **Go 1.26**, **Vue 3**, **PostgreSQL 17**, and **Redis 7**. It runs as a modular monolith with a strict `Handler -> Service -> Repository` layout, real-time analytics over Server-Sent Events (SSE), a scoped public REST API, HMAC-signed webhooks, RBAC moderation tools, Prometheus metrics, and horizontal scaling behind Nginx or Caddy.

![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Vue 3](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vuedotjs&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-6.0-3178C6?logo=typescript&logoColor=white)
![Tailwind CSS](https://img.shields.io/badge/Tailwind_CSS-4.3-06B6D4?logo=tailwindcss&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis-7-DC382D?logo=redis&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white)
[![CI](https://github.com/bgsAlan/scalable-url-shorttener/actions/workflows/ci.yml/badge.svg)](https://github.com/bgsAlan/scalable-url-shorttener/actions/workflows/ci.yml)

## Contents

- [Architecture](#architecture)
- [Engineering Decisions and Trade-offs](#engineering-decisions-and-trade-offs)
- [Features](#features)
- [Quick Start](#quick-start)
- [API Quick Example](#api-quick-example)
- [Testing and Benchmarks](#testing-and-benchmarks)
- [Configuration](#configuration)
- [Database CLI and Backups](#database-cli-and-backups)
- [Project Structure](#project-structure)
- [Screenshots](#screenshots)
- [Documentation](#documentation)
- [Known Limitations and Roadmap](#known-limitations-and-roadmap)
- [License](#license)

## Architecture

```mermaid
flowchart LR
    Client["Browser / API Clients"] --> Edge["Caddy (HTTPS) / Nginx LB<br/>(least_conn, SSE unbuffered)"]
    Edge -->|"/"| FE["Vue 3 + Nginx SPA"]
    Edge -->|"/api/*, /s/*"| API1["Go API Replica 1<br/>(Worker Pool + Dedup)"]
    Edge -->|"/api/*, /s/*"| API2["Go API Replica 2<br/>(Worker Pool + Dedup)"]
    API1 --> PG["PostgreSQL 17<br/>(23 Advisory-Locked Migrations)"]
    API2 --> PG
    API1 --> Redis["Redis 7<br/>(Cache + Pub/Sub SSE)"]
    API2 --> Redis
    Prom["Prometheus"] -.->|"/metrics (internal)"| API1
    Prom -.->|"/metrics (internal)"| API2
    Grafana["Grafana Dashboard"] --> Prom
```

Each API process is wired from one composition root ([`backend/internal/app/container.go`](backend/internal/app/container.go)) and shares state through PostgreSQL and Redis so replicas can scale behind a `least_conn` load balancer. Automated AST tests in [`backend/internal/app/architecture_test.go`](backend/internal/app/architecture_test.go) enforce module boundaries and keep the OpenAPI 3.0.3 spec aligned with `RouteManifest()`.

## Engineering Decisions and Trade-offs

| Area | Decision | Why / Trade-off |
| --- | --- | --- |
| Application layout | Modular monolith with explicit DI and AST boundary tests | Separates domains cleanly without adding network latency or distributed deployment overhead. Services depend on repository interfaces and never import `pgxpool` or `internal/app`. |
| Redirect caching | Fail-open Redis cache-aside with a `cachedRedirect` struct | Keeps redirects fast while preventing a Redis outage from taking down links. Storing a dedicated struct exposes `hasPassword` without ever caching `PasswordHash`. Keys follow `shorturl:<domain\|default>:<lowercase_code>` and invalidate on link updates and admin moderation. |
| Cross-replica SSE | Redis Pub/Sub channel `ringkas:analytics:events` | A click handled by replica 1 broadcasts to SSE subscribers connected to replica 2. Slow SSE consumers drop events instead of blocking redirect requests. |
| Background work | Bounded in-memory worker pool (`internal/queue`) with `SIGTERM` drain | Non-blocking enqueue protects redirect latency during spikes and recovers from panics. Trade-off: unpersisted jobs in memory can be lost on a hard crash until replaced by a durable broker. |
| Schema migrations | 23 embedded SQL files under `pg_advisory_lock` with SHA-256 checksums | Concurrent replicas never race on startup migrations, and drift in already-applied files fails loudly. |
| Privacy and auth | Daily salted HMAC-SHA256 visitor hashes, bcrypt with dummy check, HS256 JWT (`jti`) + rotating refresh tokens | Raw visitor IPs are not persisted in `click_events`. Unknown-user logins run a dummy bcrypt check to avoid timing leaks. Refresh rotation revokes the entire token family if a revoked token is reused. |
| Outbound safety | DNS-pinning anti-SSRF dialers on link checks and webhooks | Blocks loopback, private, link-local, multicast, unspecified, and CGNAT (`100.64.0.0/10`) targets after DNS resolution. Webhook deliveries sign `<timestamp>.<body>` with HMAC-SHA256 (`sha256=<hex>`), retry up to 2 attempts with jittered backoff, and persist exhausted failures to `failed_events`. |
| Metrics exposure | Built-in Prometheus text format (`0.0.4`) gated at app and edge | Zero external collector agents needed. Production enforces `METRICS_TOKEN` (constant-time compare) or private/loopback peer IPs, while Caddy and Nginx return `403` publicly. |

## Features

| Domain | Capabilities |
| --- | --- |
| Link shortening | Guest shortening with quota tracking (limit: 5 links), authenticated workspace, Base62 auto codes, custom aliases with live checks, `301`/`302`/`307` redirects, `HEAD` support, expiration timestamps, bcrypt password protection with unlock page, active/inactive toggles, bulk creation, tags, QR codes, custom domain verification, and destination health checking. |
| Analytics and streaming | Privacy-safe daily visitor fingerprinting, bot detection, device/browser/OS parsing, referrer and UTM attribution, geo-header extraction, real-time SSE feed across replicas, 5-minute background rollup worker into `link_analytics_daily`, and CSV export. |
| Developer API and webhooks | Scoped API keys (`links:read`, `links:write`, `analytics:read`, `rk_live_` prefix) stored as SHA-256 hashes and shown once, role-based rate limits with aggregate per-user daily quotas, `/api/v1` REST endpoints, live OpenAPI 3.0.3 spec at `/api/openapi.json`, and signed webhooks (`X-Ringkas-Event`, `X-Ringkas-Timestamp`, `X-Ringkas-Signature`) with delivery logs and DLQ persistence. |
| Auth, RBAC, and moderation | `HttpOnly` + `SameSite=Lax` cookies, refresh token rotation with family reuse detection, live PostgreSQL role and suspension checks on every protected request, user suspend/restore, link block/unblock/remove with cache eviction, public abuse report submission and admin triage, audit logs, security headers (`nosniff`, `DENY`, `Referrer-Policy`, `Permissions-Policy`, HSTS in production), trusted-proxy IP handling, IP rate limits on auth/create/unlock/abuse routes, and URL phishing/blocklist checks. |
| Observability | `X-Request-Id` correlation in JSON `slog` output, `/api/health` and `/api/ready` probes, `/metrics` Prometheus endpoint, 100-entry HTTP `5xx` ring buffer at `/api/admin/system/errors`, admin telemetry endpoints, and an 8-panel Grafana dashboard. |

## Quick Start

### Docker Compose (Recommended)

Starts PostgreSQL 17, Redis 7, the Go API (auto-applies migrations `000001` through `000023`), and the Vue 3 frontend served by Nginx with `/api`, `/s`, and unbuffered SSE proxying:

```bash
git clone https://github.com/bgsAlan/scalable-url-shorttener.git
cd scalable-url-shorttener
docker compose up -d --build
```

| Service | URL |
| --- | --- |
| Frontend (Vue + Nginx) | `http://localhost:5173` |
| Backend API | `http://localhost:8080` |
| Health / Readiness | `http://localhost:8080/api/health` and `/api/ready` |
| OpenAPI 3.0.3 Spec | `http://localhost:8080/api/openapi.json` |
| PostgreSQL 17 | `localhost:5432` |
| Redis 7 | `localhost:6379` |

Promote an email to admin automatically when registering:

```bash
ADMIN_EMAILS=you@example.com docker compose up -d --build
```

### Add Prometheus and Grafana Monitoring

Starts Prometheus and Grafana bound strictly to `127.0.0.1`, with an auto-provisioned datasource and the 8-panel Ringkas API Overview dashboard:

```bash
docker compose -f docker-compose.yml -f docker-compose.monitoring.yml up -d --build
```

- Prometheus: `http://localhost:9090/targets`
- Grafana: `http://localhost:3000` (default dev credentials: `admin` / `admin_change_me`)

### Multi-Replica Local Scaling (Nginx Load Balancer)

```bash
JWT_SECRET="replace-with-a-32-char-secret-for-scaled-demo" \
  docker compose -f docker-compose.yml -f docker-compose.scale.yml up -d --build

# Check instance distribution via X-Instance-Id
for i in 1 2 3 4 5 6; do curl -sI http://localhost:8080/api/health | grep -i x-instance-id; done
```

### Production Stack (Caddy Automatic HTTPS)

```bash
cp .env.prod.example .env.prod
# Fill in DOMAIN, ACME_EMAIL, and generated secrets
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
```

See [docs/deployment.md](docs/deployment.md) for DNS setup, `--scale api=3`, firewall rules, and rollback commands.

### Local Development (Go + Vite)

```bash
# 1. Start PostgreSQL and Redis only
docker compose up -d postgres redis

# 2. Run migrations, optional demo seed, and API
cd backend
cp .env.example .env
go run ./cmd/db -action=migrate
go run ./cmd/db -action=seed   # optional, blocked when APP_ENV=production
go run ./cmd/api

# 3. Start frontend in a second terminal
cd frontend
npm ci
npm run dev
```

Demo accounts inserted by `-action=seed` (non-production only):
- Admin: `admin@ringkas.local` / `RingkasDev123!`
- User: `demo@ringkas.local` / `RingkasDev123!`

## API Quick Example

Verify the running service, shorten a link as a guest, and inspect the redirect header:

```bash
# Liveness and readiness (database, Redis cache status)
curl -s http://localhost:8080/api/health
curl -s http://localhost:8080/api/ready

# Create a short URL (guest quota: 5 links)
curl -s -X POST http://localhost:8080/api/urls \
  -H "Content-Type: application/json" \
  -d '{"originalUrl":"https://go.dev/doc/","mode":"auto"}'

# Inspect the redirect without following it (default status: 302)
curl -i http://localhost:8080/s/<code-from-response>

# Public v1 API with a scoped key created in the Developer dashboard
curl -s -X POST http://localhost:8080/api/v1/links \
  -H "Content-Type: application/json" \
  -H "X-API-Key: rk_live_your_key_here" \
  -d '{"originalUrl":"https://www.postgresql.org/docs/","mode":"custom","customAlias":"pg-docs"}'
```

`Authorization: Bearer rk_live_...` is also accepted on `/api/v1/*`. Full interactive schema is served from `GET /api/openapi.json`.

## Testing and Benchmarks

```bash
# Backend: unit, integration, E2E, security matrix, architecture contracts, and race detector
cd backend
go vet ./...
go test -race ./...
go build ./...

# Go micro-benchmarks
go test -bench=. -benchmem -benchtime=500ms -run=^$ ./internal/shortener ./internal/analytics ./internal/developer

# Frontend: TypeScript check and production build
cd ../frontend
npm run build

# Load test (requires k6)
k6 run -e BASE_URL=http://localhost:8080 -e SHORT_CODE=demo-docs deploy/loadtest/redirect.js
```

### Recorded Micro-Benchmarks

Recorded in [docs/performance.md](docs/performance.md) on `linux/amd64` (`12th Gen Intel(R) Core(TM) i5-12450HX`, `-benchtime=500ms`):

| Benchmark | Iterations | Latency | Memory | Allocs |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkDetectBot` | 4,612,498 | 135.1 ns/op | 80 B/op | 1 |
| `BenchmarkCheckURLSafety` | 3,878,108 | 156.6 ns/op | 48 B/op | 1 |
| `BenchmarkGenerateRandomCode` | 936,704 | 643.9 ns/op | 336 B/op | 22 |
| `BenchmarkComputeVisitorHashWithSecret` | 774,697 | 747.1 ns/op | 928 B/op | 12 |
| `BenchmarkParseUserAgent` | 291,112 | 1,986 ns/op | 256 B/op | 2 |
| `BenchmarkCachedRedirectRoundTrip` | 223,584 | 2,570 ns/op | 744 B/op | 12 |
| `BenchmarkSlidingWindowLimiterAllowPair` | 19,900 | 60,650 ns/op | 229 B/op | 0 |

CI runs `go vet ./...`, `go test -race ./...`, `go build ./...`, `npm run build`, and Docker image builds for both backend and frontend on every push and pull request to `main` (see [`.github/workflows/ci.yml`](.github/workflows/ci.yml)).

## Configuration

Full templates live in [`.env.prod.example`](.env.prod.example) and [`backend/.env.example`](backend/.env.example). Main runtime variables (defaults come from `backend/internal/config/config.go`; `docker-compose.prod.yml` overrides select auth and pool settings for production):

| Variable | Default (`config.go`) | Purpose |
| --- | --- | --- |
| `APP_ENV` | `development` | Enables production guards (required `JWT_SECRET`, HSTS, cookie flags, restricted `/metrics`, blocked seeder). |
| `DATABASE_URL` | local dev Postgres DSN | PostgreSQL connection string. |
| `REDIS_URL` | empty (cache disabled) | Enables fail-open redirect caching and cross-replica SSE Pub/Sub. |
| `REDIS_CACHE_TTL` | `5m` | TTL for cached redirect entries. |
| `JWT_SECRET` | dev fallback (non-prod only) | Required in production, minimum 32 characters. |
| `JWT_EXPIRES_IN` / `REFRESH_TOKEN_EXPIRES_IN` | `24h` / `168h` | Access and refresh token lifetimes (`docker-compose.prod.yml` sets `JWT_EXPIRES_IN=15m`). |
| `ANALYTICS_HASH_SALT` | falls back to `JWT_SECRET` | Dedicated HMAC-SHA256 secret for daily visitor fingerprinting. |
| `TRUST_PROXY_HEADERS` | `false` | Set `true` only when the API sits behind a trusted reverse proxy (`docker-compose.prod.yml` sets `true`). |
| `METRICS_TOKEN` | empty | Optional bearer token for `GET /metrics`; without it, production permits loopback/private peers only. |
| `BLOCKED_DOMAINS` | empty | Extra comma-separated domains rejected by `CheckURLSafety`. |
| `ADMIN_EMAILS` | empty | Comma-separated emails promoted to admin on registration or startup. |
| `WORKER_COUNT` / `WORKER_QUEUE_SIZE` | `4` / `1024` | Bounded background worker pool concurrency and buffer capacity. |
| `DB_MAX_CONNS` / `DB_MIN_CONNS` | `25` / `2` | `pgxpool` sizing (`docker-compose.prod.yml` sets `DB_MIN_CONNS=4`). |

## Database CLI and Backups

Run from `backend/`:

```bash
go run ./cmd/db -action=status    # Show applied/pending migrations and SHA-256 checksums
go run ./cmd/db -action=migrate   # Apply pending migrations under pg_advisory_lock
go run ./cmd/db -action=seed      # Seed idempotent demo data (blocked in production)
```

Backup and restore scripts live in `scripts/` (custom-format `pg_dump`, SHA-256 verification, 14-day retention pruning):

```bash
./scripts/db-backup.sh
./scripts/db-restore.sh backups/<filename>.dump
```

## Project Structure

```text
scalable-url-shorttener/
├── .github/workflows/ci.yml        # Go vet/test -race/build, Vue build, Docker builds
├── backend/
│   ├── cmd/
│   │   ├── api/                    # HTTP server bootstrap and graceful shutdown
│   │   └── db/                     # Migration, status, and seeder CLI
│   ├── internal/
│   │   ├── app/                    # DI container, modular router, adapters, contract/E2E tests
│   │   ├── access/                 # RBAC overview and role management
│   │   ├── admin/                  # User suspension, link moderation, abuse, system/audit
│   │   ├── analytics/              # Click ingestion, daily rollups, Redis Pub/Sub SSE hub
│   │   ├── auth/                   # bcrypt, JWT (jti), refresh token rotation and reuse detection
│   │   ├── cache/                  # Fail-open Redis cache store and Pub/Sub helper
│   │   ├── config/                 # Typed environment configuration
│   │   ├── database/               # pgxpool config, advisory-locked migrations, Tx helper, seeder
│   │   ├── developer/              # API keys, /api/v1, usage limits, OpenAPI 3.0.3, webhooks
│   │   ├── domain/                 # Custom domains and verification
│   │   ├── httpx/                  # Request ID, logging, security headers, CORS, IP rate limiter
│   │   ├── observability/          # Prometheus metrics collector and 5xx error ring buffer
│   │   ├── profile/                # Profile, password, and account lifecycle
│   │   ├── queue/                  # Bounded background worker pool
│   │   ├── reliability/            # Exponential backoff retry, TTL dedup, dead-letter queue
│   │   ├── shortener/              # URL shortening, redirects, QR, tags, URL safety guard
│   │   └── testutil/               # Shared deterministic test fixtures
│   ├── migrations/                 # 23 embedded sequential PostgreSQL migrations
│   └── Dockerfile
├── deploy/
│   ├── caddy/Caddyfile             # Production reverse proxy and automatic HTTPS
│   ├── loadtest/redirect.js        # k6 load test script
│   ├── monitoring/                 # Prometheus config and Grafana provisioning/dashboard
│   └── nginx/nginx.conf            # Multi-replica least_conn load balancer config
├── docs/                           # Engineering documentation
├── frontend/                       # Vue 3 + TypeScript + Tailwind CSS 4 SPA + Dockerfile
├── scripts/                        # db-backup.sh and db-restore.sh
├── docker-compose.yml              # Full dev stack (BE + FE + Postgres + Redis)
├── docker-compose.monitoring.yml   # Prometheus + Grafana overlay
├── docker-compose.scale.yml        # Multi-replica API + Nginx load balancer overlay
└── docker-compose.prod.yml         # Production stack with Caddy HTTPS
```

## Screenshots

All screenshots below were captured from a clean local Docker Compose stack running sample demo data.

| Guest Landing and Shortener | Link Management Dashboard |
| --- | --- |
| ![Ringkas guest landing and URL shortener](docs/screenshots/landing.png) | ![Ringkas authenticated link management dashboard](docs/screenshots/links.png) |

| Analytics and Live SSE Feed | Developer API Keys |
| --- | --- |
| ![Ringkas analytics overview and traffic breakdown](docs/screenshots/analytics.png) | ![Ringkas developer API keys panel with masked prefixes](docs/screenshots/developer.png) |

| Admin Console and Runtime Health | Grafana API Overview |
| --- | --- |
| ![Ringkas admin console showing system overview and health monitoring](docs/screenshots/admin.png) | ![Grafana Ringkas API Overview dashboard](docs/screenshots/grafana.png) |

## Documentation

| Document | Topic |
| --- | --- |
| [docs/architecture.md](docs/architecture.md) | Modular monolith layers, DI container, API contracts |
| [docs/database.md](docs/database.md) | Schema ERD, migrations, constraints, indexing, pooling |
| [docs/performance.md](docs/performance.md) | `EXPLAIN ANALYZE`, Redis caching, invalidation, benchmarks |
| [docs/scalability.md](docs/scalability.md) | Worker queue, Redis Pub/Sub SSE, load balancing, scaling |
| [docs/reliability.md](docs/reliability.md) | `AppError`, retries, dedup, DLQ, graceful shutdown, backups |
| [docs/observability.md](docs/observability.md) | Request ID logs, Prometheus metrics, probes, error tracking |
| [docs/testing.md](docs/testing.md) | Test pyramid, race tests, security matrix, `k6` load testing |
| [docs/deployment.md](docs/deployment.md) | Production env, DNS, Caddy HTTPS, CI/CD, rollback |

## Known Limitations and Roadmap

- In-memory rate limiters (`httpx.IPRateLimiter` and `developer.SlidingWindowLimiter`) keep per-instance counters; move them to Redis token buckets or Lua scripts for strict parity across multiple replicas.
- Background jobs use an in-memory `queue.Pool`; swap it for a durable broker (such as Redis Streams or NATS) if zero job loss across process crashes is required.
- URL reputation checks currently rely on the built-in phishing/blocklist guard (`CheckURLSafety`) and `BLOCKED_DOMAINS`; external feeds like Google Safe Browsing are not wired yet.
- CI verifies builds and tests, while automated CD deployment and off-site encrypted backup uploads are not configured yet.

## License

No `LICENSE` file is currently included in this repository. Add one before distributing or accepting external contributions.
