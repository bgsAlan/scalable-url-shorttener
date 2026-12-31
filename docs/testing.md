# Testing Strategy (6.8)

Ringkas covers 7 layers of automated testing:

| Layer | Location | Command |
| --- | --- | --- |
| **Mock Data & Test Fixtures** | `backend/internal/testutil/fixtures.go` | Shared builders for users, admins, short URLs, and fixed timestamps |
| **Unit Testing** | `backend/internal/*/*_test.go` | `go test ./...` |
| **Integration Testing** | `backend/internal/app/integration_test.go` | `go test -v ./internal/app -run TestIntegration` |
| **End-to-End Testing** | `backend/internal/app/e2e_test.go` | `go test -v ./internal/app -run TestE2E` |
| **Security Testing** | `backend/internal/app/security_test.go` | `go test -v ./internal/app -run TestSecurityMatrix` |
| **Concurrency Testing** | `backend/internal/app/concurrency_test.go` | `go test -race ./...` |
| **Load Testing** | `deploy/loadtest/redirect.js` | `k6 run -e BASE_URL=http://localhost:8080 -e SHORT_CODE=demo-docs deploy/loadtest/redirect.js` |

### Run everything (including race detector)

```bash
cd backend
go test -race ./...
go build ./...
```

Frontend type-check & production build:

```bash
cd frontend
npm run build
```
