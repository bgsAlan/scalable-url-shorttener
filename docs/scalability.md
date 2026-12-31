# Scalability Architecture (6.5)

Ringkas is designed to run smoothly as a single binary locally and scale horizontally behind a load balancer using shared PostgreSQL + Redis.

## Horizontal Scaling Topology

```mermaid
flowchart LR
    Client["Clients / Browsers / SSE"] --> LB["Nginx Load Balancer<br/>(least_conn, SSE unbuffered)"]
    LB --> API1["API Replica 1<br/>(Go + Worker Pool)"]
    LB --> API2["API Replica 2<br/>(Go + Worker Pool)"]
    API1 --> PG["PostgreSQL 17<br/>(Advisory-locked Migrations)"]
    API2 --> PG
    API1 --> Redis["Redis 7<br/>(Cache + Pub/Sub SSE)"]
    API2 --> Redis
```

## Components

1. **Concurrent Request Handling**
   - Go `net/http` serves concurrent requests natively; shared state uses `sync.RWMutex` (`analytics.Hub`) and atomics (`queue.Pool` counters).
   - Every response includes `X-Instance-Id` (`INSTANCE_ID` env or container hostname) so load balancing across replicas is directly observable.
2. **Message Queue & Background Worker (`internal/queue/pool.go`)**
   - Bounded buffered channel queue + configurable worker pool (`WORKER_COUNT`, `WORKER_QUEUE_SIZE`).
   - Non-blocking `Enqueue` prevents slow background work from stalling HTTP redirects; full queues drop gracefully and increment `Dropped`.
   - Panic-safe job execution (`Panics` counter) and graceful drain during SIGTERM after `http.Server.Shutdown`.
3. **Asynchronous Processing**
   - Redirect click recording (`RecordClickAsync`) and cached GET click increments are dispatched through `queue.Pool` via `shortener.Service.SetBackgroundDispatcher`.
   - Daily analytics aggregation runs via `analytics.StartRollupWorker` every 5 minutes.
4. **Distributed Server-Sent Events (`internal/analytics/hub.go`, `internal/cache/pubsub.go`)**
   - When Redis is connected, `Hub.Publish` broadcasts click events over Redis Pub/Sub channel `ringkas:analytics:events`.
   - Every API replica subscribes to that channel and calls `PublishLocal`, so clicks handled by Replica 1 stream instantly to SSE clients connected to Replica 2.
5. **Load Balancing (`deploy/nginx/nginx.conf`)**
   - Uses `least_conn` upstream with Docker DNS resolution (`resolver 127.0.0.11`).
   - Dedicated `/api/analytics/stream` location disables `proxy_buffering` and sets `proxy_read_timeout 3600s` for long-lived SSE connections.
   - Forwards `Host`, `X-Real-IP`, `X-Forwarded-For`, and `X-Forwarded-Proto`.
6. **Horizontal Scaling (`backend/Dockerfile`, `docker-compose.scale.yml`)**
   - Multi-stage minimal Alpine image running as non-root `appuser` with `/api/health` container healthcheck.
   - Scale API replicas dynamically:

```bash
# Run 2 API replicas behind Nginx + shared Postgres & Redis
JWT_SECRET="replace-with-a-32-char-secret-for-scaled-demo" \
  docker compose -f docker-compose.yml -f docker-compose.scale.yml up --build -d

# Scale to 3 replicas
docker compose -f docker-compose.yml -f docker-compose.scale.yml up -d --scale api=3

# Observe load balancing via X-Instance-Id
for i in 1 2 3 4 5 6; do curl -sI http://localhost:8080/api/health | grep -i x-instance-id; done
```

## Notes for Larger Production Clusters
- Swap the in-memory `queue.Pool` for a durable broker (Redis Streams / NATS / RabbitMQ) if zero job loss across process crashes is required.
- Swap the in-memory rate limiters (`httpx.IPRateLimiter`, `developer.SlidingWindowLimiter`) for Redis Token Bucket / Lua scripts so limits are strictly shared across replicas.
