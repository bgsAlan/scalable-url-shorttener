package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/config"
	"scalable-url-shortener/backend/internal/observability"
	"scalable-url-shortener/backend/internal/testutil"
)

func newTestRouterContainer(appEnv string, pingErr error) *Container {
	tm := auth.NewTokenManager(testutil.TestJWTSecret, "test-issuer", time.Hour)
	resolveRole := func(_ context.Context, userID string) (auth.Role, error) {
		if userID == "admin-1" {
			return auth.RoleAdmin, nil
		}
		return auth.RoleUser, nil
	}
	return &Container{
		Config: config.Config{
			AppEnv:             appEnv,
			InstanceID:         "replica-test-1",
			CORSAllowedOrigins: []string{"https://app.ringkas.test"},
			CookieName:         "access_token",
		},
		PingDB: func(context.Context) error { return pingErr },
		CacheActive:  true,
		Metrics:      observability.NewMetrics(),
		ErrorTracker: observability.NewErrorTracker(16),
		RequireAuth:  auth.RequireRole(tm, "access_token", resolveRole, auth.RoleUser, auth.RoleAdmin),
		OptionalAuth: auth.OptionalAuth(tm, "access_token", resolveRole),
		RequireAdmin: auth.RequireRole(tm, "access_token", resolveRole, auth.RoleAdmin),
	}
}

func TestIntegrationObservabilityAndReadinessRoutes(t *testing.T) {
	c := newTestRouterContainer("development", nil)
	mux := http.NewServeMux()
	c.registerSystemRoutes(mux)
	mux.Handle("GET /api/admin/system/metrics", c.RequireAdmin(http.HandlerFunc(c.adminMetricsHandler)))
	mux.Handle("GET /api/admin/system/errors", c.RequireAdmin(http.HandlerFunc(c.adminErrorsHandler)))
	mux.HandleFunc("GET /force-500", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	handler := wrapMiddleware(c, mux)

	// 1. Readiness probe reports db + cache + instance id + request id
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ready", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 ready, got %d", rec.Code)
	}
	if rec.Header().Get("X-Request-Id") == "" || rec.Header().Get("X-Instance-Id") != "replica-test-1" {
		t.Fatalf("missing correlation/instance headers: %+v", rec.Header())
	}
	var ready ReadinessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &ready); err != nil || ready.Status != "ready" || ready.Cache != "connected" {
		t.Fatalf("unexpected readiness body: %s", rec.Body.String())
	}

	// 2. Trigger a 500 -> recorded by ErrorTracker and counted by Metrics
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/force-500", nil))

	// 3. Prometheus /metrics reflects requests & 5xx
	promRec := httptest.NewRecorder()
	handler.ServeHTTP(promRec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if promRec.Code != http.StatusOK || !strings.Contains(promRec.Body.String(), "ringkas_http_errors_5xx_total 1") {
		t.Fatalf("unexpected /metrics output: status=%d body=%s", promRec.Code, promRec.Body.String())
	}

	// 4. Admin can fetch JSON metrics & error tracker
	tm := auth.NewTokenManager(testutil.TestJWTSecret, "test-issuer", time.Hour)
	adminTok, _ := tm.Generate(testutil.SampleAdmin("admin-1"))
	errReq := httptest.NewRequest(http.MethodGet, "/api/admin/system/errors", nil)
	errReq.Header.Set("Authorization", "Bearer "+adminTok)
	errRec := httptest.NewRecorder()
	handler.ServeHTTP(errRec, errReq)
	if errRec.Code != http.StatusOK || !strings.Contains(errRec.Body.String(), "/force-500") {
		t.Fatalf("expected admin errors list to include /force-500, got %d: %s", errRec.Code, errRec.Body.String())
	}

	// 5. Readiness returns 503 when DB is down
	cDown := newTestRouterContainer("development", errors.New("db unreachable"))
	downMux := http.NewServeMux()
	cDown.registerSystemRoutes(downMux)
	downRec := httptest.NewRecorder()
	wrapMiddleware(cDown, downMux).ServeHTTP(downRec, httptest.NewRequest(http.MethodGet, "/api/ready", nil))
	if downRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when DB down, got %d", downRec.Code)
	}
}

func wrapMiddleware(c *Container, mux *http.ServeMux) http.Handler {
	// Mirrors the exact middleware stack in NewRouter.
	return NewRouterWithHandler(c, mux)
}
