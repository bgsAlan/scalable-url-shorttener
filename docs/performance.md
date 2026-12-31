# Performance Optimization (6.4)

Summary of query verification, Redis caching, cache invalidation, daily analytics aggregation, and Go micro-benchmarks for Ringkas backend.

## 1. Query Optimization

Redirect lookup hot path verified with PostgreSQL `EXPLAIN (ANALYZE, BUFFERS)`:

```sql
SELECT id, original_url, normalized_url, redirect_code, expires_at, is_active, is_blocked
FROM short_urls
WHERE domain_id IS NULL AND LOWER(code) = LOWER('demo-docs');
```

Observed results:
- On small table (4 rows): PostgreSQL intentionally uses `Seq Scan` (`shared hit=1`, `Execution Time: 0.170 ms`).
- With `enable_seqscan = off`: uses **`Index Scan using idx_short_urls_default_code_lower_unique`** (`Planning Time: 0.120 ms`, `shared read=1` on cold disk read).

## 2. Redis Caching (`internal/cache`, `internal/shortener/cache.go`)

- **Container**: `redis:7-alpine` in `docker-compose.yml` (AOF enabled + `redis-cli ping` healthcheck).
- **Config**: Optional `REDIS_URL` and `REDIS_CACHE_TTL` (default `5m`).
- **Fail-open design**: If `REDIS_URL` is unset or Redis is unreachable, the server logs a warning and continues serving straight from PostgreSQL.
- **Short timeouts**: Dial `2s`, read/write `1s` so slow Redis never stalls redirects.
- **Safe serialization**: Uses dedicated `cachedRedirect` struct preserving `hasPassword` (never serializes raw `ShortURL.PasswordHash`, and never drops protection flags).
- **Hot paths cached**:
  - `ResolveForHeadWithHost` (read-only cache-aside).
  - `ResolveForRedirectWithHost` (cache-aside + async click increment on cache hit).

## 3. Cache Invalidation

Keys use normalized format `shorturl:<domain|default>:<lowercase_code>` (`cache.ShortURLKey`).

Invalidation triggers automatically on every mutation:
- `shortener.Service`: `Update` (deletes both old and new `(domain, code)` keys), `SetActive`, `Delete`, `UpdateExpiration`, `UpdatePassword`, `UpdateRedirectCode`.
- `admin.LinkModerationService`: `Block`, `Unblock`, `Remove` (resolves custom domain hostname via `custom_domains` so custom-domain keys are also evicted).

## 4. Analytics Aggregation

- Migration [000022_create_analytics_daily.sql](file:///home/alan/scalable-url-shoter/backend/migrations/000022_create_analytics_daily.sql) introduces `link_analytics_daily` (`short_url_id`, `owner_id`, `day`, `human_clicks`, `bot_clicks`, `unique_visitors`).
- [rollup.go](file:///home/alan/scalable-url-shoter/backend/internal/analytics/rollup.go) provides idempotent `RefreshDailyRollup(ctx, pool, since)` (`INSERT ... ON CONFLICT DO UPDATE`) and `StartRollupWorker` (runs every `5m` for the trailing 2 days in the background).

## 5. Performance Benchmarks

Measured on `linux/amd64` (`12th Gen Intel(R) Core(TM) i5-12450HX`, `-benchtime=500ms`):

| Benchmark | Iterations | Latency | Memory | Allocs |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkDetectBot` | 4,612,498 | 135.1 ns/op | 80 B/op | 1 |
| `BenchmarkCheckURLSafety` | 3,878,108 | 156.6 ns/op | 48 B/op | 1 |
| `BenchmarkGenerateRandomCode` | 936,704 | 643.9 ns/op | 336 B/op | 22 |
| `BenchmarkComputeVisitorHashWithSecret` | 774,697 | 747.1 ns/op | 928 B/op | 12 |
| `BenchmarkParseUserAgent` | 291,112 | 1,986 ns/op | 256 B/op | 2 |
| `BenchmarkCachedRedirectRoundTrip` | 223,584 | 2,570 ns/op | 744 B/op | 12 |
| `BenchmarkSlidingWindowLimiterAllowPair` | 19,900 | 60,650 ns/op | 229 B/op | 0 |

> Note: `BenchmarkSlidingWindowLimiterAllowPair` tests an extreme 1,000,000/min window; pruning the linear slice grows with hit count. At high scale / multi-replica deployments, migrate the limiter to Redis.

Re-run from `backend/`:

```bash
go test -bench=. -benchmem -benchtime=500ms -run=^$ ./internal/shortener ./internal/analytics ./internal/developer
```
