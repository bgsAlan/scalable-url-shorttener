package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCORSAllowsXAPIKey(t *testing.T) {
	h := CORS([]string{"https://app.example.com"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/links", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 preflight, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, "X-API-Key") {
		t.Fatalf("expected X-API-Key in Access-Control-Allow-Headers, got %q", got)
	}
}

func TestSecurityHeaders(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	recDev := httptest.NewRecorder()
	SecurityHeaders(false)(okHandler).ServeHTTP(recDev, httptest.NewRequest(http.MethodGet, "/", nil))
	if recDev.Header().Get("X-Content-Type-Options") != "nosniff" || recDev.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing baseline security headers: %+v", recDev.Header())
	}
	if recDev.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS should not be set in non-production")
	}

	recProd := httptest.NewRecorder()
	SecurityHeaders(true)(okHandler).ServeHTTP(recProd, httptest.NewRequest(http.MethodGet, "/", nil))
	if recProd.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("expected HSTS header in production")
	}
}

func TestIPRateLimiter(t *testing.T) {
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	limiter := NewIPRateLimiter()
	limiter.nowFn = func() time.Time { return now }

	handler := limiter.Middleware("login", 2, time.Minute, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	makeReq := func(ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		req.RemoteAddr = ip + ":12345"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := makeReq("203.0.113.10"); rec.Code != http.StatusOK {
		t.Fatalf("first request expected 200, got %d", rec.Code)
	}
	if rec := makeReq("203.0.113.10"); rec.Code != http.StatusOK {
		t.Fatalf("second request expected 200, got %d", rec.Code)
	}
	if rec := makeReq("203.0.113.10"); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("third request expected 429 with Retry-After, got %d", rec.Code)
	}
	// Different IP has its own bucket.
	if rec := makeReq("203.0.113.20"); rec.Code != http.StatusOK {
		t.Fatalf("other IP expected 200, got %d", rec.Code)
	}
	// Window advances -> original IP allowed again.
	now = now.Add(61 * time.Second)
	if rec := makeReq("203.0.113.10"); rec.Code != http.StatusOK {
		t.Fatalf("after window expiry expected 200, got %d", rec.Code)
	}
}
