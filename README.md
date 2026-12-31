# Ringkas — Scalable URL Shortener Platform

A production-shaped, full-stack URL shortening platform built with **Go**, **Vue 3**, **PostgreSQL 17**, and **Redis 7**. Designed around a clean **modular monolith** architecture with real-time Server-Sent Events (SSE), a public versioned REST API, HMAC-signed webhooks, RBAC administration, observability, and horizontal scaling support.

![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Vue 3](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vuedotjs&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-6.0-3178C6?logo=typescript&logoColor=white)
![Tailwind CSS](https://img.shields.io/badge/Tailwind_CSS-4.3-06B6D4?logo=tailwindcss&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis-7-DC382D?logo=redis&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white)
![CI](https://github.com/bgsAlan/scalable-url-shorttener/actions/workflows/ci.yml/badge.svg)

---

## System Architecture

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

### Key Architectural Highlights
- **Modular Monolith** with strict `Handler → Service → Repository` boundaries enforced by automated AST architecture tests (`internal/app/architecture_test.go`).
- **Single Composition Root** (`internal/app/container.go`) with explicit Dependency Injection and a canonical `RouteManifest()` verified against OpenAPI 3.0.3.
- **Fail-Open Redis Caching** for redirect hot paths, with automatic mutation invalidation (including custom domains and admin moderation actions) and safe serialization that preserves link password flags.
- **Cross-Replica Real-Time Analytics** via Redis Pub/Sub fanning out click events to SSE clients connected to any API replica.
- **Bounded Background Worker Pool** (`internal/queue`) with non-blocking backpressure, panic recovery, event deduplication, exponential-backoff retries, PostgreSQL dead-letter queue (`failed_events`), and graceful SIGTERM draining.

---

## Core Features

### Link Shortening & Management
- Guest shortening with quota tracking + full authenticated workspace
- Auto-generated Base62 codes & custom aliases with live availability checks
- Custom redirect status codes (`301`, `302`, `307`) and HTTP `HEAD` support
- Link expiration timestamps, bcrypt password protection with dedicated unlock page, and active/inactive toggles
- Bulk URL shortening, tags/labels, dynamic QR code generation, and custom domain verification
- Live destination health & HTTP status checker with anti-SSRF DNS-pinning dialer

### Analytics & Real-Time Streaming
- Click tracking with privacy-safe daily **HMAC-SHA256** visitor fingerprinting (no raw IPs stored in `click_events`)
- Bot detection, device/browser/OS parsing, referrer & UTM attribution, and geo-header extraction
- Real-time live click feed over **Server-Sent Events (SSE)**
- Pre-aggregated daily rollup worker (`link_analytics_daily`) and CSV export

### Developer API & Integrations
- Scoped API key management (`links:read`, `links:write`, `analytics:read`) stored as **SHA-256** hashes and displayed once
- Role-based rate limit ceilings & **aggregate per-user daily quotas** (prevents bypassing limits with multiple keys)
- Versioned Public REST API (`/api/v1/links`, `/api/v1/links/{id}/analytics`) with live **OpenAPI 3.0.3** spec at `/api/openapi.json`
- Outbound **HMAC-SHA256 timestamped webhooks** (`X-Ringkas-Timestamp`, `X-Ringkas-Signature`) with anti-SSRF DNS dialer, retries, delivery logs, and dead-letter persistence

### Administration & Security
- **Auth & Sessions**: bcrypt hashing with timing-safe dummy check, strict HS256 JWTs with `jti`, `HttpOnly` + `SameSite=Lax` cookies, and **refresh token rotation with family reuse detection**
- **Live RBAC**: middleware always resolves role & suspension status directly from PostgreSQL
- **Moderation**: user suspension/restore, link block/unblock/removal (with instant cache eviction), public abuse report submission & triage, and audit logs
- **Hardening**: global security headers (`nosniff`, `DENY`, `Referrer-Policy`, `Permissions-Policy`, HSTS in production), trusted-proxy IP resolution (anti-spoofing), IP-based rate limiting on auth/unlock/abuse endpoints, URL phishing/blocklist guard, and restricted `/metrics`

---

## Screenshots

> Add captured screenshots to `docs/screenshots/` and uncomment the table rows below.

| View | Preview |
| --- | --- |
| Guest Landing & Shortener | *Capture `http://localhost:5173` → `docs/screenshots/landing.png`* |
| Dashboard & Link Management | *Capture authenticated Links view → `docs/screenshots/links.png`* |
| Analytics & Live SSE Feed | *Capture Analytics tab → `docs/screenshots/analytics.png`* |
| Developer API & Webhooks | *Capture Developer tab → `docs/screenshots/developer.png`* |
| Admin Console & Observability | *Capture Admin tab → `docs/screenshots/admin.png`* |
| Grafana API Overview | *Capture `http://localhost:3000` → `docs/screenshots/grafana.png`* |

---

## Quick Start

### Option 1: Full Stack with Docker Compose (Recommended)

Starts **PostgreSQL 17**, **Redis 7**, **Go API** (auto-runs migrations `000001`–`000023`), and **Vue Frontend** with Nginx API/SSE proxying:

```bash
git clone https://github.com/bgsAlan/scalable-url-shorttener.git
cd scalable-url-shorttener
docker compose up -d --build
```

| Service | URL |
| --- | --- |
| Frontend (Vue + Nginx) | `http://localhost:5173` |
| Backend API | `http://localhost:8080` |
| Health / Readiness | `http://localhost:8080/api/health` · `/api/ready` |
| OpenAPI 3.0.3 Spec | `http://localhost:8080/api/openapi.json` |
| PostgreSQL 17 | `localhost:5432` |
| Redis 7 | `localhost:6379` |

To auto-promote an email to admin on registration:

```bash
ADMIN_EMAILS=you@example.com docker compose up -d --build
```

### Option 2: Add Prometheus & Grafana Monitoring

Includes an auto-provisioned datasource and the **Ringkas API Overview** dashboard (8 panels):

```bash
docker compose -f docker-compose.yml -f docker-compose.monitoring.yml up -d --build
```

- **Prometheus**: `http://localhost:9090/targets`
- **Grafana**: `http://localhost:3000` (default dev credentials: `admin` / `admin_change_me`)

### Option 3: Production Deployment (Caddy Automatic HTTPS)

```bash
cp .env.prod.example .env.prod
# Fill in DOMAIN, ACME_EMAIL, and strong generated secrets
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
```

See [docs/deployment.md](docs/deployment.md) for DNS setup, scaling (`--scale api=3`), backups, and rollback steps.

### Option 4: Local Development (Go + Vite)

```bash
# Start Postgres & Redis only
docker compose up -d postgres redis

# Backend
cd backend
cp .env.example .env
go run ./cmd/db -action=migrate
go run ./cmd/db -action=seed   # optional demo accounts (non-prod only)
go run ./cmd/api

# Frontend (new terminal)
cd frontend
npm ci
npm run dev
```

Demo accounts created by `-action=seed` (non-production only):
- Admin: `admin@ringkas.local` / `RingkasDev123!`
- User: `demo@ringkas.local` / `RingkasDev123!`

---

## Testing & Verification

```bash
# Backend: unit, integration, E2E, security matrix, architecture contracts & race detector
cd backend
go vet ./...
go test -race ./...
go build ./...

# Go micro-benchmarks
go test -bench=. -benchmem -benchtime=500ms -run=^$ ./internal/shortener ./internal/analytics ./internal/developer

# Frontend: TypeScript check & production build
cd ../frontend
npm run build

# Load test (requires k6)
k6 run -e BASE_URL=http://localhost:8080 -e SHORT_CODE=demo-docs deploy/loadtest/redirect.js
```

### Selected Micro-Benchmarks

Measured on `linux/amd64` (`12th Gen Intel Core i5-12450HX`, `-benchtime=500ms`):

| Benchmark | Latency | Memory | Allocs |
| --- | ---: | ---: | ---: |
| `BenchmarkDetectBot` | 135.1 ns/op | 80 B/op | 1 |
| `BenchmarkCheckURLSafety` | 156.6 ns/op | 48 B/op | 1 |
| `BenchmarkGenerateRandomCode` | 643.9 ns/op | 336 B/op | 22 |
| `BenchmarkComputeVisitorHashWithSecret` | 747.1 ns/op | 928 B/op | 12 |
| `BenchmarkParseUserAgent` | 1,986 ns/op | 256 B/op | 2 |
| `BenchmarkCachedRedirectRoundTrip` | 2,570 ns/op | 744 B/op | 12 |

Full benchmark & query plan notes are in [docs/performance.md](docs/performance.md).

---

## Database Management CLI

Run from `backend/`:

```bash
go run ./cmd/db -action=status    # Show applied/pending migrations & SHA-256 checksums
go run ./cmd/db -action=migrate   # Apply pending migrations under pg_advisory_lock
go run ./cmd/db -action=seed      # Seed idempotent demo data (blocked in production)
```

Backup & restore scripts live in `scripts/`:

```bash
./scripts/db-backup.sh
./scripts/db-restore.sh backups/<filename>.dump
```

---

## Project Structure

```text
scalable-url-shortener/
├── .github/workflows/ci.yml       # Go vet/test -race/build, Vue build, Docker builds
├── backend/
│   ├── cmd/
│   │   ├── api/                   # HTTP server bootstrap & graceful shutdown
│   │   └── db/                    # Migration, status, and seeder CLI
│   ├── internal/
│   │   ├── app/                   # DI container, modular router, adapters, contract/E2E tests
│   │   ├── access/                # RBAC overview & role management
│   │   ├── admin/                 # User suspension, link moderation, abuse, system/audit
│   │   ├── analytics/             # Click ingestion, daily rollups, Redis Pub/Sub SSE hub
│   │   ├── auth/                  # bcrypt, JWT (jti), refresh token rotation & reuse detection
│   │   ├── cache/                 # Fail-open Redis cache store & Pub/Sub helper
│   │   ├── config/                # Typed environment configuration
│   │   ├── database/              # pgxpool config, advisory-locked migrations, Tx helper, seeder
│   │   ├── developer/             # API keys, /api/v1, usage limits, OpenAPI 3.0.3, webhooks
│   │   ├── domain/                # Custom domains & verification
│   │   ├── httpx/                 # Request ID, logging, metrics hook, security headers, CORS, IP limiter
│   │   ├── observability/         # Prometheus metrics collector & 5xx error ring buffer
│   │   ├── profile/               # Profile, password & account lifecycle
│   │   ├── queue/                 # Bounded background worker pool
│   │   ├── reliability/           # Exponential backoff retry, TTL dedup, dead-letter queue
│   │   ├── shortener/             # Core URL shortening, redirects, QR, tags, URL safety guard
│   │   └── testutil/              # Shared deterministic test fixtures
│   ├── migrations/                # 23 embedded sequential PostgreSQL migrations
│   └── Dockerfile
├── deploy/
│   ├── caddy/Caddyfile            # Production reverse proxy & automatic Let's Encrypt HTTPS
│   ├── loadtest/redirect.js       # k6 load test script
│   ├── monitoring/                # Prometheus scrape config & auto-provisioned Grafana dashboard
│   └── nginx/nginx.conf           # Multi-replica least_conn load balancer config
├── docs/                          # Engineering documentation index
├── frontend/                      # Vue 3 + TypeScript + Tailwind CSS 4 SPA + Dockerfile
├── scripts/                       # db-backup.sh & db-restore.sh
├── docker-compose.yml             # One-command full dev stack (BE + FE + Postgres + Redis)
├── docker-compose.monitoring.yml  # Prometheus + Grafana overlay
├── docker-compose.scale.yml       # Multi-replica API + Nginx load balancer overlay
└── docker-compose.prod.yml        # Production stack with Caddy HTTPS
```

---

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

---

## Future Improvements
- Move rate limiters (`httpx.IPRateLimiter`, `developer.SlidingWindowLimiter`) to Redis Token Bucket / Lua scripts for strict multi-replica parity.
- Replace the in-memory `queue.Pool` with a durable message broker (Redis Streams / NATS) for zero job loss across crashes.
- Integrate external URL reputation APIs (e.g., Google Safe Browsing) alongside the built-in phishing & blocklist guard.
- Add automated CD deployment job and off-site encrypted backup uploads.
