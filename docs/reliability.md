# Reliability (6.6)

Controls designed to keep Ringkas resilient against transient failures, duplicates, crashes, and data loss:

1. **Centralized Error Handling** (`backend/internal/httpx/errors.go`)
   - Typed `AppError` with HTTP status, stable error code, safe client message, optional field map, and wrapped internal error.
   - `HandleError` logs 5xx errors with `request_id` correlation while never exposing internal stack/SQL messages to clients.
2. **Retry Mechanism** (`backend/internal/reliability/retry.go`)
   - `DoRetry` with exponential backoff, optional jitter, retryable predicate, and context cancellation.
3. **Event Deduplication** (`backend/internal/reliability/dedup.go`)
   - Thread-safe TTL `Deduplicator.Claim(key)` guaranteeing idempotent event processing across retries.
4. **Failed Event Handling / Dead-Letter Queue** (`backend/internal/reliability/dlq.go`, `000023_create_dead_letter_events.sql`)
   - `failed_events` table stores exhausted background/webhook events with payload JSONB, attempt count, error message, and status (`pending`, `retrying`, `resolved`, `exhausted`).
5. **Graceful Shutdown** (`backend/cmd/api/main.go`)
   - On `SIGINT`/`SIGTERM`, cancels background rollup/pubsub contexts, stops accepting new HTTP traffic via `server.Shutdown`, drains queued jobs via `workerPool.Shutdown`, and cleanly closes Redis and PostgreSQL connections.
6. **Database Backup & Recovery** (`scripts/db-backup.sh`, `scripts/db-restore.sh`)
   - Backup: `./scripts/db-backup.sh` (custom-format `pg_dump`, SHA-256 checksum, 14-day retention).
   - Restore: `./scripts/db-restore.sh backups/<file>.dump` (verifies SHA-256 checksum, restores cleanly with `--clean --if-exists`).
