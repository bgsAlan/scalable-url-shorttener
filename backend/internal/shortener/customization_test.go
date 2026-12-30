package shortener

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type fakeDomainResolver struct {
	domains map[string]struct {
		ownerID  string
		domain   string
		verified bool
	}
}

func (f *fakeDomainResolver) ValidateDomainForUser(_ context.Context, actorID string, isAdmin bool, domainID string) (string, error) {
	entry, ok := f.domains[domainID]
	if !ok {
		return "", errors.New("custom domain tidak ditemukan")
	}
	if !isAdmin && entry.ownerID != actorID {
		return "", errors.New("anda tidak memiliki izin untuk mengelola custom domain ini")
	}
	if !entry.verified {
		return "", errors.New("custom domain belum terverifikasi")
	}
	return entry.domain, nil
}

func (f *fakeDomainResolver) ResolveVerifiedDomainID(_ context.Context, host string) (string, string, bool, error) {
	clean := strings.ToLower(strings.TrimSuffix(host, "."))
	if idx := strings.Index(clean, ":"); idx != -1 {
		clean = clean[:idx]
	}
	for id, entry := range f.domains {
		if entry.verified && strings.EqualFold(entry.domain, clean) {
			return id, entry.domain, true, nil
		}
	}
	return "", "", false, nil
}

func TestLinkTaggingEndToEnd(t *testing.T) {
	_, svc, tokens, handler := newTestEnv(false)
	ctx := context.Background()

	// Normalization & dedupe
	tags, err := NormalizeTagInputs([]string{"  Marketing  ", "marketing", "Promo 2026!", ""})
	if err != nil {
		t.Fatalf("normalize failed: %v", err)
	}
	if len(tags) != 2 || tags[0].Slug != "marketing" || tags[1].Slug != "promo-2026" {
		t.Fatalf("unexpected tags: %+v", tags)
	}

	// Create link with tags
	created, err := svc.Create(ctx, "user-1", "", CreateRequest{
		OriginalURL: "https://example.com/campaign",
		Mode:        "custom",
		CustomAlias: "camp-1",
		Tags:        []string{"Marketing", "Q4 Launch", "marketing"},
	}, "localhost:8080")
	if err != nil {
		t.Fatalf("create with tags failed: %v", err)
	}
	if len(created.URL.Tags) != 2 {
		t.Fatalf("expected 2 tags on created link, got %+v", created.URL.Tags)
	}

	// Another link with different tag
	if _, err := svc.Create(ctx, "user-1", "", CreateRequest{
		OriginalURL: "https://example.com/docs",
		Mode:        "custom",
		CustomAlias: "docs-1",
		Tags:        []string{"Docs"},
	}, "localhost:8080"); err != nil {
		t.Fatalf("create second link failed: %v", err)
	}

	// Filter List by tag slug
	listResp, err := svc.List(ctx, "user-1", auth.RoleUser, ListQuery{Tag: "q4-launch"})
	if err != nil {
		t.Fatalf("list by tag failed: %v", err)
	}
	if len(listResp.URLs) != 1 || listResp.URLs[0].Code != "camp-1" {
		t.Fatalf("expected only camp-1, got %+v", listResp.URLs)
	}

	// Clear tags via Update
	empty := []string{}
	updated, err := svc.Update(ctx, "user-1", auth.RoleUser, created.URL.ID, UpdateLinkRequest{Tags: &empty}, "localhost:8080")
	if err != nil {
		t.Fatalf("clear tags failed: %v", err)
	}
	if len(updated.Tags) != 0 {
		t.Fatalf("expected 0 tags after clear, got %+v", updated.Tags)
	}

	// HTTP endpoints: POST /api/tags, GET /api/tags, PUT /api/urls/{id}/tags, DELETE /api/tags/{id}
	token, err := tokens.Generate(auth.User{ID: "user-1", Username: "alice", Email: "alice@example.com", Role: auth.RoleUser})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	mux := http.NewServeMux()
	requireAuth := auth.RequireRole(tokens, "access_token", nil, auth.RoleUser, auth.RoleAdmin)
	mux.Handle("GET /api/tags", requireAuth(http.HandlerFunc(handler.ListTags)))
	mux.Handle("POST /api/tags", requireAuth(http.HandlerFunc(handler.CreateTag)))
	mux.Handle("DELETE /api/tags/{id}", requireAuth(http.HandlerFunc(handler.DeleteTag)))
	mux.Handle("PUT /api/urls/{id}/tags", requireAuth(http.HandlerFunc(handler.UpdateLinkTags)))

	createReq := httptest.NewRequest(http.MethodPost, "/api/tags", strings.NewReader(`{"name":"Newsletter"}`))
	createReq.AddCookie(&http.Cookie{Name: "access_token", Value: token})
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/tags status = %d, body = %s", createRec.Code, createRec.Body.String())
	}
	var tagResp TagResponse
	if err := json.Unmarshal(createRec.Body.Bytes(), &tagResp); err != nil {
		t.Fatalf("decode tag resp: %v", err)
	}

	// Duplicate tag returns 409
	dupReq := httptest.NewRequest(http.MethodPost, "/api/tags", strings.NewReader(`{"name":"newsletter"}`))
	dupReq.AddCookie(&http.Cookie{Name: "access_token", Value: token})
	dupRec := httptest.NewRecorder()
	mux.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate tag, got %d", dupRec.Code)
	}

	// Delete tag returns 200
	delReq := httptest.NewRequest(http.MethodDelete, "/api/tags/"+tagResp.Tag.ID, nil)
	delReq.AddCookie(&http.Cookie{Name: "access_token", Value: token})
	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/tags status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
}

func TestBulkCreate(t *testing.T) {
	_, svc, tokens, handler := newTestEnv(false)
	ctx := context.Background()

	// Reject empty
	if _, err := svc.BulkCreate(ctx, "user-1", auth.RoleUser, "", BulkCreateRequest{}, "localhost:8080"); err == nil {
		t.Fatal("expected error for empty batch")
	}

	// Reject over max items
	tooMany := make([]CreateRequest, MaxBulkCreateItems+1)
	for i := range tooMany {
		tooMany[i] = CreateRequest{OriginalURL: "https://example.com"}
	}
	if _, err := svc.BulkCreate(ctx, "user-1", auth.RoleUser, "", BulkCreateRequest{Items: tooMany}, "localhost:8080"); err == nil {
		t.Fatal("expected error for batch over limit")
	}

	// Partial success via HTTP (207 Multi-Status)
	token, err := tokens.Generate(auth.User{ID: "user-1", Username: "alice", Email: "alice@example.com", Role: auth.RoleUser})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	mux := http.NewServeMux()
	requireAuth := auth.RequireRole(tokens, "access_token", nil, auth.RoleUser, auth.RoleAdmin)
	mux.Handle("POST /api/urls/bulk", requireAuth(http.HandlerFunc(handler.BulkCreate)))

	payload := BulkCreateRequest{
		Items: []CreateRequest{
			{OriginalURL: "https://example.com/one", Mode: "custom", CustomAlias: "bulk-one"},
			{OriginalURL: "not-a-url"},
			{OriginalURL: "https://example.com/dup", Mode: "custom", CustomAlias: "bulk-one"},
		},
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/urls/bulk", bytes.NewReader(body))
	req.AddCookie(&http.Cookie{Name: "access_token", Value: token})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("expected 207, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp BulkCreateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode bulk resp: %v", err)
	}
	if resp.Summary.Total != 3 || resp.Summary.Succeeded != 1 || resp.Summary.Failed != 2 {
		t.Fatalf("unexpected summary: %+v", resp.Summary)
	}
	if !resp.Results[0].OK || resp.Results[1].OK || !resp.Results[2].Collision {
		t.Fatalf("unexpected results: %+v", resp.Results)
	}

	// Reject too many password items
	pwItems := make([]CreateRequest, MaxBulkPasswordItems+1)
	pw := "secret123"
	for i := range pwItems {
		pwItems[i] = CreateRequest{OriginalURL: fmt.Sprintf("https://example.com/%d", i), Password: &pw}
	}
	if _, err := svc.BulkCreate(ctx, "user-1", auth.RoleUser, "", BulkCreateRequest{Items: pwItems}, "localhost:8080"); err == nil {
		t.Fatal("expected error for too many password items")
	}
}

func TestQRCodeGeneration(t *testing.T) {
	repo, svc, _, handler := newTestEnv(false)
	svc.SetPublicBaseURL("https://sho.rt")
	ctx := context.Background()

	created, err := svc.Create(ctx, "user-1", "", CreateRequest{
		OriginalURL: "https://example.com/qr-target",
		Mode:        "custom",
		CustomAlias: "qr-demo",
	}, "localhost:8080")
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	// PNG request
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/urls/qr/{code}", handler.QRByCode)

	pngReq := httptest.NewRequest(http.MethodGet, "/api/urls/qr/qr-demo?format=png&size=256&download=true", nil)
	pngRec := httptest.NewRecorder()
	mux.ServeHTTP(pngRec, pngReq)
	if pngRec.Code != http.StatusOK {
		t.Fatalf("PNG status = %d, body = %s", pngRec.Code, pngRec.Body.String())
	}
	if ct := pngRec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", ct)
	}
	if !strings.HasPrefix(pngRec.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected attachment disposition, got %q", pngRec.Header().Get("Content-Disposition"))
	}
	pngBytes := pngRec.Body.Bytes()
	if len(pngBytes) < 8 || string(pngBytes[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatal("response body is not a valid PNG")
	}

	// SVG request
	svgReq := httptest.NewRequest(http.MethodGet, "/api/urls/qr/qr-demo?format=svg&size=300", nil)
	svgRec := httptest.NewRecorder()
	mux.ServeHTTP(svgRec, svgReq)
	if svgRec.Code != http.StatusOK {
		t.Fatalf("SVG status = %d", svgRec.Code)
	}
	if !strings.Contains(svgRec.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("unexpected SVG content type: %q", svgRec.Header().Get("Content-Type"))
	}
	if !strings.HasPrefix(svgRec.Body.String(), "<svg ") {
		t.Fatalf("expected SVG body, got %q", svgRec.Body.String()[:min(40, len(svgRec.Body.String()))])
	}

	// Click counter must stay 0
	stored, err := repo.FindByID(ctx, created.URL.ID)
	if err != nil || stored.Clicks != 0 {
		t.Fatalf("QR generation must not increment clicks, got clicks=%d err=%v", stored.Clicks, err)
	}

	// Invalid size returns 400
	badReq := httptest.NewRequest(http.MethodGet, "/api/urls/qr/qr-demo?size=50", nil)
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid QR size, got %d", badRec.Code)
	}

	// Inactive link returns 423
	if _, err := svc.SetActive(ctx, "user-1", auth.RoleUser, created.URL.ID, false); err != nil {
		t.Fatalf("deactivate failed: %v", err)
	}
	inactiveReq := httptest.NewRequest(http.MethodGet, "/api/urls/qr/qr-demo", nil)
	inactiveRec := httptest.NewRecorder()
	mux.ServeHTTP(inactiveRec, inactiveReq)
	if inactiveRec.Code != http.StatusLocked {
		t.Fatalf("expected 423 for inactive link QR, got %d", inactiveRec.Code)
	}
}

func TestCustomDomainScopedShorteningAndRedirect(t *testing.T) {
	_, svc, _, _ := newTestEnv(false)
	resolver := &fakeDomainResolver{
		domains: map[string]struct {
			ownerID  string
			domain   string
			verified bool
		}{
			"dom-verified": {ownerID: "user-1", domain: "go.brand.com", verified: true},
			"dom-pending":  {ownerID: "user-1", domain: "pending.brand.com", verified: false},
		},
	}
	svc.SetDomainResolver(resolver)
	svc.SetPublicBaseURL("http://localhost:8080")
	ctx := context.Background()

	// Unverified domain rejected
	pendingID := "dom-pending"
	if _, err := svc.Create(ctx, "user-1", "", CreateRequest{
		OriginalURL: "https://example.com/a",
		DomainID:    &pendingID,
	}, "localhost:8080"); err == nil {
		t.Fatal("expected error when using unverified domain")
	}

	// Same code "promo" on default domain and on custom domain must NOT collide
	defaultLink, err := svc.Create(ctx, "user-1", "", CreateRequest{
		OriginalURL: "https://default.example.com",
		Mode:        "custom",
		CustomAlias: "promo",
	}, "localhost:8080")
	if err != nil {
		t.Fatalf("create default promo failed: %v", err)
	}

	verifiedID := "dom-verified"
	customLink, err := svc.Create(ctx, "user-1", "", CreateRequest{
		OriginalURL: "https://brand.example.com",
		Mode:        "custom",
		CustomAlias: "promo",
		DomainID:    &verifiedID,
	}, "localhost:8080")
	if err != nil {
		t.Fatalf("create custom domain promo failed: %v", err)
	}
	if customLink.URL.Domain != "go.brand.com" {
		t.Fatalf("expected domain go.brand.com, got %q", customLink.URL.Domain)
	}

	// Redirect by Host routes to the right destination
	defResolved, err := svc.ResolveForRedirectWithHost(ctx, "promo", "localhost:8080")
	if err != nil || defResolved.NormalizedURL != defaultLink.URL.NormalizedURL {
		t.Fatalf("default host resolve = (%q, %v)", defResolved.NormalizedURL, err)
	}
	customResolved, err := svc.ResolveForRedirectWithHost(ctx, "promo", "go.brand.com:443")
	if err != nil || customResolved.NormalizedURL != customLink.URL.NormalizedURL {
		t.Fatalf("custom host resolve = (%q, %v)", customResolved.NormalizedURL, err)
	}

	// Unknown/unverified host returns ErrNotFound
	if _, err := svc.ResolveForRedirectWithHost(ctx, "promo", "unknown.brand.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown host, got %v", err)
	}

	// QR BuildShortURL uses custom domain when set
	if got := svc.BuildShortURL("promo", customLink.URL.Domain); got != "https://go.brand.com/s/promo" {
		t.Fatalf("BuildShortURL = %q", got)
	}
	if got := svc.BuildShortURL("promo", ""); got != "http://localhost:8080/s/promo" {
		t.Fatalf("BuildShortURL default = %q", got)
	}

	// List filter by domainId
	listResp, err := svc.List(ctx, "user-1", auth.RoleUser, ListQuery{DomainID: "dom-verified"})
	if err != nil || len(listResp.URLs) != 1 || listResp.URLs[0].ID != customLink.URL.ID {
		t.Fatalf("List by domainId failed: %+v, err=%v", listResp.URLs, err)
	}
	defaultList, err := svc.List(ctx, "user-1", auth.RoleUser, ListQuery{DomainID: "default"})
	if err != nil || len(defaultList.URLs) != 1 || defaultList.URLs[0].ID != defaultLink.URL.ID {
		t.Fatalf("List by domainId=default failed: %+v, err=%v", defaultList.URLs, err)
	}

	// Sanity check timestamps
	_ = time.Now()
}

func TestDirectBrowserPasswordUnlockPage(t *testing.T) {
	repo, svc, _, handler := newTestEnv(false)
	ctx := context.Background()

	pw := "rahasia123"
	created, err := svc.Create(ctx, "user-1", "", CreateRequest{
		OriginalURL: "https://example.com/private-page",
		Mode:        "custom",
		CustomAlias: "secret-link",
		Password:    &pw,
	}, "localhost:8080")
	if err != nil {
		t.Fatalf("create protected link failed: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /s/{code}", handler.Redirect)
	mux.HandleFunc("POST /s/{code}", handler.UnlockFormSubmit)

	// 1. Browser GET returns HTML password form
	browserReq := httptest.NewRequest(http.MethodGet, "/s/secret-link", nil)
	browserReq.Header.Set("Accept", "text/html,application/xhtml+xml")
	browserRec := httptest.NewRecorder()
	mux.ServeHTTP(browserRec, browserReq)
	if browserRec.Code != http.StatusUnauthorized {
		t.Fatalf("browser GET status = %d, want 401", browserRec.Code)
	}
	if !strings.Contains(browserRec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("expected text/html, got %q", browserRec.Header().Get("Content-Type"))
	}
	if !strings.Contains(browserRec.Body.String(), `<form method="POST" action="/s/secret-link"`) {
		t.Fatal("expected HTML unlock form in response")
	}

	// 2. Non-HTML client keeps JSON 401
	apiReq := httptest.NewRequest(http.MethodGet, "/s/secret-link", nil)
	apiReq.Header.Set("Accept", "application/json")
	apiRec := httptest.NewRecorder()
	mux.ServeHTTP(apiRec, apiReq)
	if apiRec.Code != http.StatusUnauthorized || !strings.Contains(apiRec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("API GET status=%d content-type=%q", apiRec.Code, apiRec.Header().Get("Content-Type"))
	}

	// 3. Wrong password re-renders HTML form with error, clicks stay 0
	badForm := url.Values{"password": {"salah"}}
	badReq := httptest.NewRequest(http.MethodPost, "/s/secret-link", strings.NewReader(badForm.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized || !strings.Contains(badRec.Body.String(), "Password salah") {
		t.Fatalf("wrong password status=%d body=%s", badRec.Code, badRec.Body.String())
	}
	stored, _ := repo.FindByID(ctx, created.URL.ID)
	if stored.Clicks != 0 {
		t.Fatalf("expected 0 clicks after wrong password, got %d", stored.Clicks)
	}

	// 4. Correct password redirects 303 to target and increments clicks
	okForm := url.Values{"password": {"rahasia123"}}
	okReq := httptest.NewRequest(http.MethodPost, "/s/secret-link", strings.NewReader(okForm.Encode()))
	okReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	okRec := httptest.NewRecorder()
	mux.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusSeeOther {
		t.Fatalf("correct password status = %d, want 303", okRec.Code)
	}
	if loc := okRec.Header().Get("Location"); loc != "https://example.com/private-page" {
		t.Fatalf("Location = %q, want https://example.com/private-page", loc)
	}
	stored, _ = repo.FindByID(ctx, created.URL.ID)
	if stored.Clicks != 1 {
		t.Fatalf("expected 1 click after unlock redirect, got %d", stored.Clicks)
	}
}
