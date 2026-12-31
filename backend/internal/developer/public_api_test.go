package developer

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"scalable-url-shortener/backend/internal/auth"
)

func TestExtractAPIKey(t *testing.T) {
	r1 := httptest.NewRequest(http.MethodGet, "/api/v1/links", nil)
	r1.Header.Set("X-API-Key", "rk_live_abc123")
	if got := extractAPIKey(r1); got != "rk_live_abc123" {
		t.Fatalf("expected X-API-Key value, got %q", got)
	}

	r2 := httptest.NewRequest(http.MethodGet, "/api/v1/links", nil)
	r2.Header.Set("Authorization", "Bearer rk_live_xyz789")
	if got := extractAPIKey(r2); got != "rk_live_xyz789" {
		t.Fatalf("expected Bearer API key, got %q", got)
	}

	r3 := httptest.NewRequest(http.MethodGet, "/api/v1/links", nil)
	r3.Header.Set("Authorization", "Bearer eyJ.jwt.token")
	if got := extractAPIKey(r3); got != "" {
		t.Fatalf("should ignore JWT tokens, got %q", got)
	}
}

func TestRequireAPIKeyMiddleware(t *testing.T) {
	repo := newMemAPIKeyRepo()
	keySvc := NewAPIKeyService(repo)
	created, err := keySvc.Generate(context.Background(), "u1", auth.RoleUser, CreateAPIKeyRequest{
		Name:   "Read Only",
		Scopes: []string{ScopeLinksRead},
	})
	if err != nil {
		t.Fatal(err)
	}

	h := NewPublicAPIHandler(keySvc, nil, nil, slog.Default())

	// Missing key -> 401
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/links", nil)
	h.RequireAPIKey(ScopeLinksRead, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Wrong scope -> 403
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/links", nil)
	req.Header.Set("X-API-Key", created.RawKey)
	h.RequireAPIKey(ScopeLinksWrite, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// Correct scope -> 200
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/links", nil)
	req.Header.Set("Authorization", "Bearer "+created.RawKey)
	h.RequireAPIKey(ScopeLinksRead, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}
