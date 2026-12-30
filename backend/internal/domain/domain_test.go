package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type memDomainRepo struct {
	mu      sync.Mutex
	items   map[string]CustomDomain
	byHost  map[string]string
	nextSeq int
}

func newMemDomainRepo() *memDomainRepo {
	return &memDomainRepo{
		items:  make(map[string]CustomDomain),
		byHost: make(map[string]string),
	}
}

func (r *memDomainRepo) Create(_ context.Context, item CustomDomain) (CustomDomain, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := strings.ToLower(item.Domain)
	if _, exists := r.byHost[key]; exists {
		return CustomDomain{}, ErrDomainTaken
	}
	r.nextSeq++
	now := time.Now().UTC()
	item.ID = fmt.Sprintf("dom-%d", r.nextSeq)
	item.Domain = key
	item.CreatedAt = now
	item.UpdatedAt = now
	item.populateVerificationFields()
	r.items[item.ID] = item
	r.byHost[key] = item.ID
	return item, nil
}

func (r *memDomainRepo) FindByID(_ context.Context, id string) (CustomDomain, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return CustomDomain{}, ErrNotFound
	}
	return item, nil
}

func (r *memDomainRepo) FindByDomain(_ context.Context, domain string) (CustomDomain, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.byHost[strings.ToLower(domain)]
	if !ok {
		return CustomDomain{}, ErrNotFound
	}
	return r.items[id], nil
}

func (r *memDomainRepo) FindVerifiedByDomain(_ context.Context, domain string) (CustomDomain, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.byHost[strings.ToLower(domain)]
	if !ok {
		return CustomDomain{}, ErrNotFound
	}
	item := r.items[id]
	if item.Status != StatusVerified {
		return CustomDomain{}, ErrNotFound
	}
	return item, nil
}

func (r *memDomainRepo) List(_ context.Context, userID string) ([]CustomDomain, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]CustomDomain, 0)
	for _, item := range r.items {
		if userID != "" && item.UserID != userID {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func (r *memDomainRepo) UpdateVerification(_ context.Context, id string, status Status, verifiedAt *time.Time, checkedAt time.Time, lastError *string) (CustomDomain, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return CustomDomain{}, ErrNotFound
	}
	item.Status = status
	item.VerifiedAt = verifiedAt
	item.LastCheckedAt = &checkedAt
	item.LastError = lastError
	item.UpdatedAt = checkedAt
	r.items[id] = item
	return item, nil
}

func (r *memDomainRepo) DeleteByID(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return ErrNotFound
	}
	delete(r.byHost, strings.ToLower(item.Domain))
	delete(r.items, id)
	return nil
}

type fakeDNSVerifier struct {
	records map[string][]string
	err     error
}

func (f *fakeDNSVerifier) LookupTXT(_ context.Context, host string) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.records[strings.ToLower(host)], nil
}

func TestNormalizeDomain(t *testing.T) {
	got, err := NormalizeDomain("  HTTPS://Go.Example.COM.  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "go.example.com" {
		t.Fatalf("got %q, want go.example.com", got)
	}

	invalid := []string{
		"",
		"localhost",
		"127.0.0.1",
		"go.example.com/path",
		"go.example.com:8080",
		"bad domain.com",
		"example",
		"-bad.example.com",
		"go.example.1",
	}
	for _, tc := range invalid {
		if _, err := NormalizeDomain(tc); err == nil {
			t.Errorf("expected error for domain %q", tc)
		}
	}
}

func TestDomainLifecycleAndVerification(t *testing.T) {
	repo := newMemDomainRepo()
	dns := &fakeDNSVerifier{records: make(map[string][]string)}
	svc := NewService(repo)
	svc.SetDNSVerifier(dns)
	svc.SetReservedHosts("localhost:8080", "short.app")

	ctx := context.Background()

	// Reserved host rejected
	if _, err := svc.Create(ctx, "user-1", CreateRequest{Domain: "short.app"}); !errors.Is(err, ErrReservedDomain) {
		t.Fatalf("expected ErrReservedDomain, got %v", err)
	}

	// Create valid domain
	created, err := svc.Create(ctx, "user-1", CreateRequest{Domain: "go.acme.id"})
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if created.Status != StatusPending {
		t.Fatalf("expected pending, got %s", created.Status)
	}
	if !strings.HasPrefix(created.VerificationValue, VerificationTokenPrefix) {
		t.Fatalf("unexpected token: %q", created.VerificationValue)
	}

	// Duplicate rejected
	if _, err := svc.Create(ctx, "user-2", CreateRequest{Domain: "GO.ACME.ID"}); !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("expected ErrDomainTaken, got %v", err)
	}

	// Unverified cannot be attached to link
	if _, err := svc.ValidateDomainForUser(ctx, "user-1", false, created.ID); !errors.Is(err, ErrNotVerified) {
		t.Fatalf("expected ErrNotVerified, got %v", err)
	}

	// Verify fails before TXT exists
	failRes, err := svc.Verify(ctx, "user-1", auth.RoleUser, created.ID)
	if err != nil {
		t.Fatalf("verify error: %v", err)
	}
	if failRes.Verified || failRes.Domain.Status != StatusFailed {
		t.Fatalf("expected failed verification, got %+v", failRes)
	}

	// Other user cannot verify or delete
	if _, err := svc.Verify(ctx, "user-2", auth.RoleUser, created.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden on verify, got %v", err)
	}
	if err := svc.Delete(ctx, "user-2", auth.RoleUser, created.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden on delete, got %v", err)
	}

	// Place TXT record and verify
	dns.records[created.VerificationHost] = []string{created.VerificationValue}
	okRes, err := svc.Verify(ctx, "user-1", auth.RoleUser, created.ID)
	if err != nil {
		t.Fatalf("verify error: %v", err)
	}
	if !okRes.Verified || okRes.Domain.Status != StatusVerified {
		t.Fatalf("expected verified, got %+v", okRes)
	}

	// Now usable by owner and resolvable by host
	host, err := svc.ValidateDomainForUser(ctx, "user-1", false, created.ID)
	if err != nil || host != "go.acme.id" {
		t.Fatalf("ValidateDomainForUser = (%q, %v)", host, err)
	}
	id, resolvedHost, found, err := svc.ResolveVerifiedDomainID(ctx, "go.acme.id:443")
	if err != nil || !found || id != created.ID || resolvedHost != "go.acme.id" {
		t.Fatalf("ResolveVerifiedDomainID = (%q, %q, %v, %v)", id, resolvedHost, found, err)
	}

	// HTTP handler smoke test
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewHandler(svc, logger)
	tokens := auth.NewTokenManager("test-secret-that-is-at-least-32-chars-long", "test-issuer", time.Hour)
	token, err := tokens.Generate(auth.User{ID: "user-1", Username: "alice", Email: "alice@example.com", Role: auth.RoleUser})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	mux := http.NewServeMux()
	requireAuth := auth.RequireRole(tokens, "access_token", nil, auth.RoleUser, auth.RoleAdmin)
	mux.Handle("POST /api/domains", requireAuth(http.HandlerFunc(handler.Create)))
	mux.Handle("GET /api/domains", requireAuth(http.HandlerFunc(handler.List)))

	body, _ := json.Marshal(CreateRequest{Domain: "links.acme.id"})
	req := httptest.NewRequest(http.MethodPost, "/api/domains", bytes.NewReader(body))
	req.AddCookie(&http.Cookie{Name: "access_token", Value: token})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/domains status = %d, body = %s", rec.Code, rec.Body.String())
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/domains", nil)
	listReq.AddCookie(&http.Cookie{Name: "access_token", Value: token})
	listRec := httptest.NewRecorder()
	mux.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/domains status = %d", listRec.Code)
	}
	var listResp ListResponse
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.Domains) != 2 {
		t.Fatalf("expected 2 domains, got %d", len(listResp.Domains))
	}
}
