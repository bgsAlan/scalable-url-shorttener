package shortener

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
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type memoryRepo struct {
	mu         sync.Mutex
	items      map[string]ShortURL
	byCode     map[string]string // lower(code) -> id
	guestUsage map[string]int
	nextSeq    int
}

func newMemoryRepo(seed ...ShortURL) *memoryRepo {
	m := &memoryRepo{
		items:      make(map[string]ShortURL, len(seed)),
		byCode:     make(map[string]string, len(seed)),
		guestUsage: make(map[string]int),
	}
	for _, s := range seed {
		if s.ID == "" {
			m.nextSeq++
			s.ID = fmt.Sprintf("url-%d", m.nextSeq)
		}
		if s.CreatedAt.IsZero() {
			s.CreatedAt = time.Now().UTC()
		}
		if s.UpdatedAt.IsZero() {
			s.UpdatedAt = s.CreatedAt
		}
		m.items[s.ID] = s
		m.byCode[strings.ToLower(s.Code)] = s.ID
	}
	return m
}

func (m *memoryRepo) Create(_ context.Context, item ShortURL) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	key := strings.ToLower(item.Code)
	if _, exists := m.byCode[key]; exists {
		return ShortURL{}, ErrCodeTaken
	}

	m.nextSeq++
	now := time.Now().UTC()
	item.ID = fmt.Sprintf("url-%d", m.nextSeq)
	item.CreatedAt = now
	item.UpdatedAt = now
	m.items[item.ID] = item
	m.byCode[key] = item.ID
	return item, nil
}

func (m *memoryRepo) ExistsByCode(_ context.Context, code string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, exists := m.byCode[strings.ToLower(strings.TrimSpace(code))]
	return exists, nil
}

func (m *memoryRepo) FindByID(_ context.Context, id string) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[id]
	if !ok {
		return ShortURL{}, ErrNotFound
	}
	return item, nil
}

func (m *memoryRepo) List(_ context.Context, filter ListFilter) ([]ShortURL, URLSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	query := strings.ToLower(strings.TrimSpace(filter.Search))
	out := make([]ShortURL, 0)
	var summary URLSummary

	for _, item := range m.items {
		if filter.UserID != "" && (item.UserID == nil || *item.UserID != filter.UserID) {
			continue
		}
		summary.Total++
		if item.Mode == ModeCustom {
			summary.Custom++
		} else {
			summary.Auto++
		}
		summary.Clicks += item.Clicks

		if filter.ModeFilter != "" && string(item.Mode) != filter.ModeFilter {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(item.Code + " " + item.OriginalURL + " " + item.NormalizedURL)
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		out = append(out, item)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, summary, nil
}

func (m *memoryRepo) DeleteByID(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[id]
	if !ok {
		return ErrNotFound
	}
	delete(m.byCode, strings.ToLower(item.Code))
	delete(m.items, id)
	return nil
}

func (m *memoryRepo) ResolveAndIncrementClicks(_ context.Context, code string) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byCode[strings.ToLower(strings.TrimSpace(code))]
	if !ok {
		return ShortURL{}, ErrNotFound
	}
	item := m.items[id]
	item.Clicks++
	item.UpdatedAt = time.Now().UTC()
	m.items[id] = item
	return item, nil
}

func (m *memoryRepo) SampleExistingCodes(_ context.Context, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, limit)
	for _, item := range m.items {
		out = append(out, item.Code)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memoryRepo) GetGuestUsage(_ context.Context, guestKey string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.guestUsage[guestKey], nil
}

func (m *memoryRepo) ConsumeGuestQuota(_ context.Context, guestKey string, limit int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	used := m.guestUsage[guestKey]
	if used >= limit {
		return limit, ErrGuestLimitReached
	}
	used++
	m.guestUsage[guestKey] = used
	return used, nil
}

func (m *memoryRepo) ReleaseGuestQuota(_ context.Context, guestKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.guestUsage[guestKey] > 0 {
		m.guestUsage[guestKey]--
	}
	return nil
}

func strPtr(s string) *string { return &s }

func newTestEnv(allowSimulation bool, seed ...ShortURL) (*memoryRepo, *Service, *auth.TokenManager, *Handler) {
	repo := newMemoryRepo(seed...)
	svc := NewService(repo, allowSimulation)
	svc.SetSelfHosts("localhost:5173", "localhost:8080")
	tokens := auth.NewTokenManager("test-secret-that-is-at-least-32-chars-long", "test-issuer", time.Hour)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewHandler(svc, logger)
	return repo, svc, tokens, handler
}

func TestValidateOriginalURL(t *testing.T) {
	_, svc, _, _ := newTestEnv(true)

	validCases := []string{
		"https://vuejs.org/guide/introduction.html",
		"http://localhost:3000/test?a=1",
		"https://127.0.0.1:8080/health",
		"http://example.com",
	}
	for _, raw := range validCases {
		if _, err := svc.ValidateOriginalURL(raw, "localhost:8080"); err != nil {
			t.Errorf("expected %q to be valid, got error: %v", raw, err)
		}
	}

	invalidCases := []string{
		"",
		"   ",
		"example.com",
		"javascript:alert(1)",
		"ftp://files.example.com/a",
		"https://invalid host.com",
		"https://bad",
		"https://localhost:5173/s/abc123",
		"http://localhost:8080/s/docs",
		"https://example.com/" + strings.Repeat("a", MaxURLLength),
	}
	for _, raw := range invalidCases {
		if _, err := svc.ValidateOriginalURL(raw, "localhost:8080"); err == nil {
			t.Errorf("expected %q to be invalid, got nil error", raw)
		}
	}
}

func TestAliasCheckAndCollisionHandling(t *testing.T) {
	ctx := context.Background()
	_, svc, _, _ := newTestEnv(true, ShortURL{
		Code:          "docs",
		OriginalURL:   "https://vuejs.org",
		NormalizedURL: "https://vuejs.org",
		Mode:          ModeCustom,
	})

	// Format errors
	for _, bad := range []string{"ab", "-abc", "abc_", "a--b", "a b", strings.Repeat("a", 33)} {
		res, err := svc.CheckAlias(ctx, bad)
		if err != nil {
			t.Fatalf("CheckAlias(%q): %v", bad, err)
		}
		if res.Available || res.Status != "invalid" {
			t.Fatalf("expected invalid for %q, got %+v", bad, res)
		}
	}

	// Reserved alias
	res, err := svc.CheckAlias(ctx, "ADMIN")
	if err != nil {
		t.Fatalf("CheckAlias reserved: %v", err)
	}
	if res.Available || res.Status != "reserved" || len(res.Suggestions) != 3 {
		t.Fatalf("expected reserved with 3 suggestions, got %+v", res)
	}

	// Taken alias (case-insensitive)
	res, err = svc.CheckAlias(ctx, "DOCS")
	if err != nil {
		t.Fatalf("CheckAlias taken: %v", err)
	}
	if res.Available || res.Status != "taken" || len(res.Suggestions) != 3 {
		t.Fatalf("expected taken with 3 suggestions, got %+v", res)
	}

	// Custom create collision returns CollisionError with suggestions
	_, err = svc.Create(ctx, "", "ip:127.0.0.1", CreateRequest{
		OriginalURL: "https://example.com",
		Mode:        "custom",
		CustomAlias: "docs",
	}, "localhost:8080")
	var colErr *CollisionError
	if !errors.As(err, &colErr) {
		t.Fatalf("expected CollisionError, got %T: %v", err, err)
	}
	if colErr.Reason != "taken" || len(colErr.Suggestions) != 3 {
		t.Fatalf("unexpected collision error: %+v", colErr)
	}

	// Auto create with preferredCode colliding with "docs" retries automatically
	autoResp, err := svc.Create(ctx, "", "ip:127.0.0.1", CreateRequest{
		OriginalURL:   "https://example.com",
		Mode:          "auto",
		PreferredCode: "docs",
		CodeLength:    6,
	}, "localhost:8080")
	if err != nil {
		t.Fatalf("auto create retry failed: %v", err)
	}
	if autoResp.URL.CollisionRetries != 1 || len(autoResp.RetryLog) != 2 {
		t.Fatalf("expected 1 retry and 2 log entries, got retries=%d log=%v", autoResp.URL.CollisionRetries, autoResp.RetryLog)
	}
	if strings.EqualFold(autoResp.URL.Code, "docs") {
		t.Fatalf("expected regenerated code different from docs")
	}

	// Simulated collision creates 2 retries and succeeds
	simResp, err := svc.Create(ctx, "", "ip:127.0.0.1", CreateRequest{
		OriginalURL:        "https://tailwindcss.com",
		Mode:               "auto",
		CodeLength:         6,
		SimulateCollisions: true,
	}, "localhost:8080")
	if err != nil {
		t.Fatalf("simulated collision create failed: %v", err)
	}
	if simResp.URL.CollisionRetries != 2 || len(simResp.RetryLog) != 3 {
		t.Fatalf("expected 2 simulated retries and 3 log lines, got retries=%d log=%v", simResp.URL.CollisionRetries, simResp.RetryLog)
	}

	// Simulation disabled in production mode
	_, prodSvc, _, _ := newTestEnv(false)
	prodResp, err := prodSvc.Create(ctx, "", "ip:127.0.0.1", CreateRequest{
		OriginalURL:        "https://example.com",
		Mode:               "auto",
		SimulateCollisions: true,
	}, "localhost:8080")
	if err != nil {
		t.Fatalf("prod create failed: %v", err)
	}
	if prodResp.URL.CollisionRetries != 0 {
		t.Fatalf("expected simulation ignored in production, got retries=%d", prodResp.URL.CollisionRetries)
	}
}

func TestShortenerHTTPEndpointsAndPermissions(t *testing.T) {
	now := time.Now().UTC()
	user1 := auth.User{ID: "user-1", Email: "u1@test.com", Username: "u1", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	user2 := auth.User{ID: "user-2", Email: "u2@test.com", Username: "u2", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	admin := auth.User{ID: "admin-1", Email: "admin@test.com", Username: "admin", Role: auth.RoleAdmin, CreatedAt: now, UpdatedAt: now}

	_, _, tokens, handler := newTestEnv(true, ShortURL{
		ID:            "seed-1",
		UserID:        strPtr(user1.ID),
		Code:          "promo",
		OriginalURL:   "https://example.com/promo",
		NormalizedURL: "https://example.com/promo",
		Mode:          ModeCustom,
	})

	u1Token, _ := tokens.Generate(user1)
	u2Token, _ := tokens.Generate(user2)
	adminToken, _ := tokens.Generate(admin)

	optionalAuth := auth.OptionalAuth(tokens, "access_token", nil)
	requireAuth := auth.RequireAuth(tokens, "access_token")

	mux := http.NewServeMux()
	mux.Handle("POST /api/urls", optionalAuth(http.HandlerFunc(handler.Create)))
	mux.Handle("GET /api/urls/check", optionalAuth(http.HandlerFunc(handler.CheckAlias)))
	mux.Handle("GET /api/urls/generate", optionalAuth(http.HandlerFunc(handler.GenerateCode)))
	mux.Handle("GET /api/urls", requireAuth(http.HandlerFunc(handler.List)))
	mux.Handle("DELETE /api/urls/{id}", requireAuth(http.HandlerFunc(handler.Delete)))
	mux.HandleFunc("GET /s/{code}", handler.Redirect)

	doReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Guest can generate preview code
	rec := doReq(http.MethodGet, "/api/urls/generate?length=7", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 generate, got %d", rec.Code)
	}
	var genResp GenerateCodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &genResp); err != nil {
		t.Fatalf("decode generate: %v", err)
	}
	if len(genResp.Code) != 7 || genResp.Length != 7 {
		t.Fatalf("unexpected generated code: %+v", genResp)
	}

	// Guest can create short URL -> 201
	rec = doReq(http.MethodPost, "/api/urls", "", CreateRequest{
		OriginalURL: "https://vuejs.org/guide",
		Mode:        "custom",
		CustomAlias: "vue-guide",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 guest create, got %d: %s", rec.Code, rec.Body.String())
	}

	// Custom alias collision -> 409 with suggestions
	rec = doReq(http.MethodPost, "/api/urls", u1Token, CreateRequest{
		OriginalURL: "https://vuejs.org",
		Mode:        "custom",
		CustomAlias: "PROMO",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 collision, got %d: %s", rec.Code, rec.Body.String())
	}

	// Redirect increments click counter -> 302
	rec = doReq(http.MethodGet, "/s/promo", "", nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://example.com/promo" {
		t.Fatalf("unexpected redirect location: %q", loc)
	}

	// Unknown short code -> 404
	if rec := doReq(http.MethodGet, "/s/does-not-exist", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown code, got %d", rec.Code)
	}

	// Guest cannot list -> 401
	if rec := doReq(http.MethodGet, "/api/urls", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for guest list, got %d", rec.Code)
	}

	// User1 sees own link with 1 click
	rec = doReq(http.MethodGet, "/api/urls", u1Token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 user1 list, got %d", rec.Code)
	}
	var listResp ListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.URLs) != 1 || listResp.URLs[0].Clicks != 1 || listResp.Summary.Total != 1 {
		t.Fatalf("unexpected user1 list: %+v", listResp)
	}

	// Admin with scope=all sees both user1's and guest's link
	rec = doReq(http.MethodGet, "/api/urls?scope=all", adminToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 admin list, got %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode admin list: %v", err)
	}
	if len(listResp.URLs) != 2 {
		t.Fatalf("expected 2 urls in admin scope=all, got %d", len(listResp.URLs))
	}

	// User2 cannot delete user1's link -> 403
	if rec := doReq(http.MethodDelete, "/api/urls/seed-1", u2Token, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when deleting another user's link, got %d", rec.Code)
	}

	// Admin can delete user1's link -> 200
	if rec := doReq(http.MethodDelete, "/api/urls/seed-1", adminToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when admin deletes link, got %d", rec.Code)
	}
}

func TestGuestQuotaLimit(t *testing.T) {
	now := time.Now().UTC()
	user1 := auth.User{ID: "user-1", Email: "u1@test.com", Username: "u1", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	_, _, tokens, handler := newTestEnv(true)
	u1Token, _ := tokens.Generate(user1)

	optionalAuth := auth.OptionalAuth(tokens, "access_token", nil)
	mux := http.NewServeMux()
	mux.Handle("POST /api/urls", optionalAuth(http.HandlerFunc(handler.Create)))
	mux.Handle("GET /api/urls/quota", optionalAuth(http.HandlerFunc(handler.Quota)))

	doReq := func(method, path, token, remoteAddr string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.RemoteAddr = remoteAddr
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Initial guest quota: 0/5 used, 5 remaining
	rec := doReq(http.MethodGet, "/api/urls/quota", "", "127.0.0.1:50000", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 quota, got %d", rec.Code)
	}
	var quota GuestQuota
	if err := json.Unmarshal(rec.Body.Bytes(), &quota); err != nil {
		t.Fatalf("decode quota: %v", err)
	}
	if !quota.Limited || quota.Limit != 5 || quota.Used != 0 || quota.Remaining != 5 {
		t.Fatalf("unexpected initial quota: %+v", quota)
	}

	// Invalid URL does NOT consume guest quota
	rec = doReq(http.MethodPost, "/api/urls", "", "127.0.0.1:50001", CreateRequest{
		OriginalURL: "not-a-url",
		Mode:        "auto",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid url, got %d", rec.Code)
	}

	// Create 5 guest links successfully
	for i := 1; i <= 5; i++ {
		rec = doReq(http.MethodPost, "/api/urls", "", "127.0.0.1:50002", CreateRequest{
			OriginalURL: fmt.Sprintf("https://example.com/page-%d", i),
			Mode:        "auto",
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 on guest create #%d, got %d: %s", i, rec.Code, rec.Body.String())
		}
		var createResp CreateResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
			t.Fatalf("decode create #%d: %v", i, err)
		}
		if createResp.GuestQuota == nil || createResp.GuestQuota.Used != i || createResp.GuestQuota.Remaining != 5-i {
			t.Fatalf("unexpected quota on create #%d: %+v", i, createResp.GuestQuota)
		}
	}

	// Colliding custom alias after quota is used returns 409 (pre-check) or 429; 6th valid link MUST return 429
	rec = doReq(http.MethodPost, "/api/urls", "", "127.0.0.1:50003", CreateRequest{
		OriginalURL: "https://example.com/page-6",
		Mode:        "auto",
	})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 6th guest create, got %d: %s", rec.Code, rec.Body.String())
	}

	// Authenticated user on the same IP is NOT limited
	rec = doReq(http.MethodGet, "/api/urls/quota", u1Token, "127.0.0.1:50004", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 user quota, got %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &quota); err != nil {
		t.Fatalf("decode user quota: %v", err)
	}
	if quota.Limited {
		t.Fatalf("expected authenticated user unlimited, got %+v", quota)
	}
	rec = doReq(http.MethodPost, "/api/urls", u1Token, "127.0.0.1:50005", CreateRequest{
		OriginalURL: "https://example.com/auth-user-ok",
		Mode:        "auto",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for authenticated user even when guest IP is exhausted, got %d", rec.Code)
	}
}
