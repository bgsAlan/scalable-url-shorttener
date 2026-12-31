package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
	"scalable-url-shortener/backend/internal/testutil"
)

func TestSecurityMatrix(t *testing.T) {
	c := newTestRouterContainer("production", nil)
	c.IPRateLimit = httpx.NewIPRateLimiter()

	mux := http.NewServeMux()
	mux.Handle("GET /api/admin/secret", c.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
	mux.Handle("POST /api/auth/login", c.limitIP("sec_login", 2, time.Minute, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})))
	handler := NewRouterWithHandler(c, mux)

	// 1. Unauthenticated access to admin route -> 401
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/secret", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rec.Code)
	}

	// 2. Authenticated regular user access to admin route -> 403
	tm := auth.NewTokenManager(testutil.TestJWTSecret, "test-issuer", time.Hour)
	userTok, _ := tm.Generate(testutil.SampleUser("user-1", "bob", "bob@example.com"))
	req := httptest.NewRequest(http.MethodGet, "/api/admin/secret", nil)
	req.Header.Set("Authorization", "Bearer "+userTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", rec.Code)
	}

	// 3. Global security headers enforced in production
	for _, hdr := range []string{"X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy", "Strict-Transport-Security"} {
		if rec.Header().Get(hdr) == "" {
			t.Fatalf("missing required security header %s", hdr)
		}
	}

	// 4. CORS allows whitelisted origin with X-API-Key, rejects unknown origin
	allowed := httptest.NewRequest(http.MethodOptions, "/api/admin/secret", nil)
	allowed.Header.Set("Origin", "https://app.ringkas.test")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, allowed)
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://app.ringkas.test" ||
		!strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "X-API-Key") {
		t.Fatalf("unexpected allowed CORS headers: %+v", rec.Header())
	}

	denied := httptest.NewRequest(http.MethodOptions, "/api/admin/secret", nil)
	denied.Header.Set("Origin", "https://evil.attacker.test")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, denied)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("disallowed origin must not receive ACAO header, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 5. IP rate limiting triggers 429 on brute-force login attempts
	for i := range 3 {
		lreq := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		lreq.RemoteAddr = "198.51.100.7:4444"
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, lreq)
		if i < 2 && rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, rec.Code)
		}
		if i == 2 && (rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "") {
			t.Fatalf("attempt %d expected 429 with Retry-After, got %d", i+1, rec.Code)
		}
	}
}
