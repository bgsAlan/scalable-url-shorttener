# Database Management (6.2)

Ringkas uses **PostgreSQL 17** via `pgx/v5` (`pgxpool`) with embedded transactional SQL migrations, advisory-lock coordination, checksum verification, an idempotent dev seeder CLI, and configurable connection pooling.

## Schema & Relationships (ERD)

```mermaid
erDiagram
    users ||--o{ short_urls : owns
    users ||--o{ tags : defines
    users ||--o{ custom_domains : verifies
    users ||--o{ api_keys : manages
    users ||--o{ api_usage_logs : generates
    users ||--o{ webhooks : configures
    users ||--o{ audit_logs : performs

    custom_domains ||--o{ short_urls : routes
    short_urls ||--o{ short_url_tags : tagged
    tags ||--o{ short_url_tags : labels
    short_urls ||--o{ click_events : records
    short_urls ||--o{ abuse_reports : reported

    api_keys ||--o{ api_usage_logs : tracks
    webhooks ||--o{ webhook_deliveries : logs
```

Additional standalone operational tables:
- `schema_migrations` — tracks applied SQL migration versions, SHA-256 checksums, and timestamps.
- `guest_usage` — tracks unauthenticated URL shortening quotas.

## Migrations (`backend/migrations/`)

20 sequential forward-only migrations (`000001`–`000020`) are embedded directly into the Go binary via `migrations.Files`.

### Safety Guarantees (`internal/database/postgres.go`)
- **Advisory Lock**: `Migrate()` acquires `pg_advisory_lock` so concurrent server replicas never race on schema changes.
- **Per-Migration Transaction**: Each migration SQL and its `schema_migrations` insert run atomically inside `ExecTx`.
- **SHA-256 Checksums**: Detects drift if an already-applied migration file is modified (CRLF/LF normalized for cross-OS consistency).

### CLI Tool (`cmd/db/main.go`)

Run from `backend/`:

```bash
go run ./cmd/db -action=migrate   # Apply pending migrations
go run ./cmd/db -action=status    # Show applied/pending migrations & checksums
go run ./cmd/db -action=seed      # Migrate + seed idempotent demo data (non-prod only)
```

## Database Seeder (`internal/database/seed.go`)

- Seeds demo accounts (`admin@ringkas.local`, `demo@ringkas.local`), sample tags, and sample short URLs inside a single transaction using `ON CONFLICT DO NOTHING`.
- **Production guard**: refuses to run when `APP_ENV=production` unless `-allow-prod` is explicitly passed.
- **Password**: pass `-password="..."` to override the dev-only default.

## Constraints & Indexing Highlights

- **Integrity constraints**:
  - Lowercase uniqueness & checks on `users.email`, `users.username`, `tags.slug`, `custom_domains.domain`.
  - Allowlist `CHECK` constraints on roles, URL modes, link status, redirect codes, device types, traffic sources, abuse reasons/statuses, and API usage HTTP methods.
  - Numeric bounds on counts, retries, clicks, HTTP status codes (`100`–`599`), latencies/response times (`>= 0`), API key rate limits (`1`–`10000`), and daily quotas (`1`–`1000000`).
  - Added in `000020_database_constraints_and_indexes.sql`: constraints on `api_usage_logs`, `webhooks`, and `webhook_deliveries`.
- **Indexing strategy**:
  - Partial unique indexes on `short_urls` allowing the same short code across different custom domains while keeping default-domain codes unique.
  - Partial indexes on `expires_at IS NOT NULL`, `is_suspended = TRUE`, `is_blocked = TRUE`, `status = 'verified'`, `revoked_at IS NULL`, `is_bot = FALSE`, `success = FALSE`, and `short_url_id IS NOT NULL` to keep hot lookups small.
  - Composite time-series indexes for analytics, usage quotas, audit target lookups, and webhook delivery histories.

## Transactions (`internal/database/tx.go`)

- `database.ExecTx(ctx, beginner, fn)` wraps `pgx.Tx` with automatic rollback on returned error or panic (re-panicking after rollback).
- `database.WithTx(ctx, beginner, fn)` provides a generic interface version for unit-testable transaction flows.

## Connection Pooling

Configured through environment variables (with safe defaults validated by `PoolConfig.Validate()`):

| Variable | Default | Purpose |
| --- | --- | --- |
| `DB_MAX_CONNS` | `25` | Maximum open pool connections |
| `DB_MIN_CONNS` | `2` | Minimum warm connections |
| `DB_MAX_CONN_LIFETIME` | `30m` | Maximum lifetime of a connection |
| `DB_MAX_CONN_IDLE_TIME` | `5m` | Maximum idle time before closing |
| `DB_HEALTH_CHECK_PERIOD` | `1m` | Interval for background connection health checks |
