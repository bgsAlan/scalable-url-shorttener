# Application Architecture (6.1)

Ringkas backend uses a **Modular Monolith** built with Go (`net/http`) and PostgreSQL (`pgx`). Domain logic is split into cohesive feature packages wired together in a single Dependency Injection (DI) composition root.

## High-Level Architecture

```mermaid
flowchart TD
    Main["cmd/api/main.go<br/>(Bootstrap & Graceful Shutdown)"] --> App["internal/app<br/>(DI Container, Router, Adapters, RouteManifest)"]
    App --> MW["internal/httpx<br/>(Recover, RequestLogger, CORS, JSON Contract)"]
    MW --> Handlers["Handler Layer<br/>(HTTP Parsing, Auth Context, Status Codes)"]
    Handlers --> Services["Service Layer<br/>(Business Rules, Validation, Orchestration)"]
    Services --> Repos["Repository Layer<br/>(Interfaces & Postgres SQL)"]
    Repos --> DB["PostgreSQL<br/>(pgxpool + Embedded Migrations)"]
```

## Module Structure

| Module | Package | Responsibility |
| --- | --- | --- |
| Composition Root | `internal/app` | Wires dependencies (`NewContainer`), mounts routes (`NewRouter`), bridges cross-module adapters, defines `RouteManifest()` |
| Auth & RBAC | `internal/auth` | JWT cookies, password hashing, roles, `RequireRole` / `OptionalAuth` middleware |
| Profile | `internal/profile` | Profile updates, password changes, self account deletion |
| Access | `internal/access` | Permission overview and admin role management |
| Shortener | `internal/shortener` | Short URL lifecycle, aliases, expiration, passwords, redirects, bulk, QR, tags |
| Domain | `internal/domain` | Custom domains and verification |
| Analytics | `internal/analytics` | Click event ingestion, breakdowns, SSE live hub, CSV export |
| Developer API | `internal/developer` | API keys, `/api/v1` public REST API, rate limits/quotas, OpenAPI 3.0.3, HMAC webhooks |
| Administration | `internal/admin` | User suspension, link moderation, abuse reports, system overview/health, audit logs |
| Shared HTTP | `internal/httpx` | Standard JSON/error envelopes (`ErrorResponse`), strict decoding, HTTP middleware |
| Config & DB | `internal/config`, `internal/database` | Environment config loading, PostgreSQL pool, embedded SQL migrations |

## Layer Responsibilities

1. **Handler Layer** (`handler.go`, `public_api.go`): Decodes JSON via `httpx.DecodeJSON`, reads auth context, invokes service methods, and serializes JSON/errors using `httpx.WriteJSON` / `httpx.WriteError` / `httpx.WriteValidationError`.
2. **Service Layer** (`service.go`, `apikey.go`, `usage.go`, `webhook.go`, `system.go`): Owns business rules, validation, authorization checks, and orchestration. Depends on repository interfaces — never imports `pgxpool` directly.
3. **Repository Layer** (`repository.go`, `apikey_repo.go`, `system_repo.go`): Encapsulates all PostgreSQL queries behind Go interfaces so services remain unit-testable with in-memory fakes/stubs.
4. **Dependency Injection** (`internal/app/container.go`): Single composition root constructing repositories → services → cross-module adapters (`clickRecorderAdapter`, `makeLinkLookupAdapter`) → handlers.
5. **API Contract**:
   - Unified JSON/error envelope via `httpx.ErrorResponse` (`{"error": "...", "fields": {...}}`).
   - Canonical route inventory in `app.RouteManifest()` covering method, path, module, auth mode, and required API scope.
   - OpenAPI 3.0.3 spec exposed at `GET /api/openapi.json` (`developer.BuildOpenAPISpec`).
   - Automated contract and boundary enforcement in `internal/app/architecture_test.go`.

## Automated Architecture Verification

Run from `backend/`:

```bash
go test ./...
go build ./...
```

`internal/app/architecture_test.go` verifies:
- Every route in `RouteManifest()` has a valid method, path, module, auth mode, and no duplicates.
- Every path/method documented in OpenAPI 3.0.3 matches `RouteManifest()`, and `/api/v1/*` routes enforce `AuthAPIKey`.
- Domain modules never import `internal/app`, and service/handler files (`service.go`, `handler.go`, `system.go`) never import `pgxpool` directly.
- `GET /api/health` adheres to `HealthResponse` (`200`) and `httpx.ErrorResponse` (`503`).
