# Production Deployment Guide (6.9)

Complete setup for deploying Ringkas with Docker Compose, automatic HTTPS (Caddy + Let's Encrypt), horizontally scaled Go API replicas, static Vue frontend, private PostgreSQL/Redis, and CI/CD.

## Deployment Architecture

```mermaid
flowchart LR
    User["HTTPS Client"] --> Caddy["Caddy Reverse Proxy<br/>(:80/:443, Let's Encrypt TLS)"]
    Caddy -->|"/api/*, /s/*"| API1["API Replica 1<br/>(Go Alpine)"]
    Caddy -->|"/api/*, /s/*"| API2["API Replica 2<br/>(Go Alpine)"]
    Caddy -->|"/"| FE["Frontend Container<br/>(Nginx + Vue dist)"]
    API1 --> PG["PostgreSQL 17<br/>(private network)"]
    API2 --> PG
    API1 --> Redis["Redis 7<br/>(private network)"]
    API2 --> Redis
```

## 1. Environment Configuration

Copy the production template and fill in real domain & strong secrets (never commit `.env.prod`):

```bash
cp .env.prod.example .env.prod
# Generate secrets:
openssl rand -hex 32   # -> JWT_SECRET
openssl rand -hex 32   # -> ANALYTICS_HASH_SALT
openssl rand -hex 24   # -> POSTGRES_PASSWORD
openssl rand -hex 24   # -> METRICS_TOKEN
```

Key production values:
- `APP_ENV=production` & `COOKIE_SECURE=true` (enforced by `docker-compose.prod.yml`)
- `TRUST_PROXY_HEADERS=true` (API is only reachable through Caddy inside the private Docker network)
- `JWT_EXPIRES_IN=15m` with `REFRESH_TOKEN_EXPIRES_IN=168h` (refresh token rotation active)
- `ADMIN_EMAILS=...` — register/claim your admin account immediately after first boot.

## 2. Domain & DNS Configuration

Point your primary domain to your server's public IP before starting Caddy:

| Type | Name | Value | Notes |
| --- | --- | --- | --- |
| `A` | `ringkas.example.com` | `<SERVER_IPV4>` | Primary app & short-link domain |
| `AAAA` | `ringkas.example.com` | `<SERVER_IPV6>` | Optional IPv6 |
| `CNAME` | `go.customer.com` | `ringkas.example.com` | For user custom domains (verified inside app) |

Ensure firewall allows inbound TCP `80` and `443` (and UDP `443` for HTTP/3). Keep `5432`, `6379`, and `8080` closed externally.

## 3. Launch Production Stack

```bash
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
```

Caddy automatically obtains and renews Let's Encrypt TLS certificates for `DOMAIN`, redirects HTTP → HTTPS, applies HSTS, blocks public `/metrics`, disables buffering on `/api/analytics/stream` (SSE), and load-balances `/api/*` and `/s/*` across API replicas using `least_conn`.

Verify deployment:

```bash
docker compose --env-file .env.prod -f docker-compose.prod.yml ps
curl -fsS https://ringkas.example.com/api/health
curl -fsS https://ringkas.example.com/api/ready
curl -i https://ringkas.example.com/metrics   # Must return 403 publicly
```

## 4. Scaling, Updates & Rollback

```bash
# Scale API horizontally
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --scale api=3

# Zero-fuss rebuild update
git pull origin main
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build

# Rollback to previous commit
git checkout <previous-sha>
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
```

*(Database migrations run automatically under `pg_advisory_lock` on API startup.)*

## 5. CI/CD Pipeline

[.github/workflows/ci.yml](file:///home/alan/scalable-url-shoter/.github/workflows/ci.yml) runs on every push & PR to `main`:
1. **Backend**: `go vet ./...`, `go test -race ./...`, `go build ./...`
2. **Frontend**: `npm ci`, `npm run build` (`vue-tsc` + `vite build`)
3. **Docker**: verifies both `backend/Dockerfile` and `frontend/Dockerfile` build cleanly with GitHub Actions cache.

To add automated CD to a VPS, append a deploy job on `refs/heads/main` using `appleboy/ssh-action` with GitHub Secrets (`SSH_HOST`, `SSH_USER`, `SSH_KEY`).

## 6. Automated Backups

Schedule [scripts/db-backup.sh](file:///home/alan/scalable-url-shoter/scripts/db-backup.sh) via cron daily (set `CONTAINER_NAME` to your production Postgres container name) and copy `.dump` + `.sha256` files to off-site object storage (S3/R2/Backblaze).
