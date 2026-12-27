package shortener

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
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
		if s.RedirectCode == 0 {
			s.RedirectCode = DefaultRedirectCode
		}
		s.HasPassword = s.PasswordHash != nil && *s.PasswordHash != ""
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
	if item.RedirectCode == 0 {
		item.RedirectCode = DefaultRedirectCode
	}
	item.HasPassword = item.PasswordHash != nil && *item.PasswordHash != ""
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

func (m *memoryRepo) FindByCode(_ context.Context, code string) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byCode[strings.ToLower(strings.TrimSpace(code))]
	if !ok {
		return ShortURL{}, ErrNotFound
	}
	return m.items[id], nil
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
	if IsExpired(item.ExpiresAt, time.Now().UTC()) || (item.PasswordHash != nil && *item.PasswordHash != "") {
		return ShortURL{}, ErrNotFound
	}
	now := time.Now().UTC()
	item.Clicks++
	item.LastAccessedAt = &now
	item.UpdatedAt = now
	m.items[id] = item
	return item, nil
}

func (m *memoryRepo) IncrementClicksIfNotExpired(_ context.Context, code string) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byCode[strings.ToLower(strings.TrimSpace(code))]
	if !ok {
		return ShortURL{}, ErrNotFound
	}
	item := m.items[id]
	if IsExpired(item.ExpiresAt, time.Now().UTC()) {
		return ShortURL{}, ErrNotFound
	}
	now := time.Now().UTC()
	item.Clicks++
	item.LastAccessedAt = &now
	item.UpdatedAt = now
	m.items[id] = item
	return item, nil
}

func (m *memoryRepo) UpdateLinkStatus(_ context.Context, id string, status LinkStatusUpdate) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[id]
	if !ok {
		return ShortURL{}, ErrNotFound
	}
	s := status.Status
	item.LastLinkStatus = &s
	item.LastHTTPStatus = status.HTTPStatus
	t := status.CheckedAt
	item.LastCheckedAt = &t
	item.LastStatusError = status.Error
	ms := status.ResponseTimeMs
	item.LastResponseTimeMs = &ms
	item.UpdatedAt = time.Now().UTC()
	m.items[id] = item
	return item, nil
}

func (m *memoryRepo) UpdateExpiration(_ context.Context, id string, expiresAt *time.Time) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[id]
	if !ok {
		return ShortURL{}, ErrNotFound
	}
	item.ExpiresAt = expiresAt
	item.UpdatedAt = time.Now().UTC()
	m.items[id] = item
	return item, nil
}

func (m *memoryRepo) UpdatePassword(_ context.Context, id string, passwordHash *string) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[id]
	if !ok {
		return ShortURL{}, ErrNotFound
	}
	item.PasswordHash = passwordHash
	item.HasPassword = passwordHash != nil && *passwordHash != ""
	item.UpdatedAt = time.Now().UTC()
	m.items[id] = item
	return item, nil
}

func (m *memoryRepo) UpdateRedirectCode(_ context.Context, id string, redirectCode int) (ShortURL, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[id]
	if !ok {
		return ShortURL{}, ErrNotFound
	}
	item.RedirectCode = redirectCode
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

func TestResolveShortURL(t *testing.T) {
	userID := "user-1"
	_, _, tokens, handler := newTestEnv(true,
		ShortURL{
			ID:            "url-ok",
			UserID:        &userID,
			Code:          "VueGuide",
			OriginalURL:   "https://vuejs.org/guide/introduction.html",
			NormalizedURL: "https://vuejs.org/guide/introduction.html",
			Mode:          ModeCustom,
			Clicks:        4,
		},
		ShortURL{
			ID:            "url-unsafe",
			UserID:        &userID,
			Code:          "evil",
			OriginalURL:   "javascript:alert(1)",
			NormalizedURL: "javascript:alert(1)",
			Mode:          ModeCustom,
		},
	)

	optionalAuth := auth.OptionalAuth(tokens, "access_token", nil)
	mux := http.NewServeMux()
	mux.Handle("GET /api/urls/resolve/{code}", optionalAuth(http.HandlerFunc(handler.Resolve)))
	mux.HandleFunc("GET /s/{code}", handler.Redirect)

	doGet := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Valid case-insensitive resolve succeeds WITHOUT incrementing clicks or exposing userId
	rec := doGet("/api/urls/resolve/vueguide")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 resolve, got %d: %s", rec.Code, rec.Body.String())
	}
	var resolved ResolveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resolved); err != nil {
		t.Fatalf("decode resolve: %v", err)
	}
	if resolved.Code != "VueGuide" || resolved.DestinationHost != "vuejs.org" || resolved.Clicks != 4 || resolved.RedirectPath != "/s/VueGuide" {
		t.Fatalf("unexpected resolve response: %+v", resolved)
	}
	if strings.Contains(rec.Body.String(), "userId") {
		t.Fatalf("resolve response must not expose private userId: %s", rec.Body.String())
	}
	if cache := rec.Header().Get("Cache-Control"); cache != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", cache)
	}

	// Second resolve still shows 4 clicks (non-mutating)
	rec = doGet("/api/urls/resolve/VueGuide")
	if err := json.Unmarshal(rec.Body.Bytes(), &resolved); err != nil {
		t.Fatalf("decode second resolve: %v", err)
	}
	if resolved.Clicks != 4 {
		t.Fatalf("expected resolve not to increment clicks, got %d", resolved.Clicks)
	}

	// Invalid code format -> 400
	for _, bad := range []string{"ab", "-bad", "a--b", "bad!"} {
		if r := doGet("/api/urls/resolve/" + bad); r.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid code %q, got %d", bad, r.Code)
		}
	}

	// Unknown valid code -> 404
	if r := doGet("/api/urls/resolve/missing-link"); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing code, got %d", r.Code)
	}

	// Unsafe destination URL blocked on resolve & redirect -> 422
	if r := doGet("/api/urls/resolve/evil"); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unsafe resolve target, got %d", r.Code)
	}
	if r := doGet("/s/evil"); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unsafe redirect target, got %d", r.Code)
	}

	// Real redirect increments clicks to 5
	redir := doGet("/s/vueguide")
	if redir.Code != http.StatusFound || redir.Header().Get("Location") != "https://vuejs.org/guide/introduction.html" {
		t.Fatalf("unexpected redirect: status=%d location=%q", redir.Code, redir.Header().Get("Location"))
	}
	rec = doGet("/api/urls/resolve/vueguide")
	if err := json.Unmarshal(rec.Body.Bytes(), &resolved); err != nil {
		t.Fatalf("decode post-redirect resolve: %v", err)
	}
	if resolved.Clicks != 5 {
		t.Fatalf("expected clicks=5 after redirect, got %d", resolved.Clicks)
	}
}

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.5.4",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.0",
		"224.0.0.1",
		"::1",
		"fe80::1",
		"fc00::1",
		"::ffff:127.0.0.1",
	}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if !isBlockedIP(ip) {
			t.Errorf("expected IP %s to be blocked", raw)
		}
	}

	allowed := []string{
		"8.8.8.8",
		"1.1.1.1",
		"93.184.216.34",
		"2606:4700:4700::1111",
	}
	for _, raw := range allowed {
		ip := net.ParseIP(raw)
		if isBlockedIP(ip) {
			t.Errorf("expected public IP %s to be allowed", raw)
		}
	}
}

func TestHTTPLinkChecker(t *testing.T) {
	ctx := context.Background()

	var mux http.ServeMux
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/head-405", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/head-403", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ok", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(300 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	})

	server := httptest.NewServer(&mux)
	defer server.Close()

	// Default checker (SSRF enabled) must block loopback/private targets and invalid schemes.
	safeChecker := NewHTTPLinkChecker(2 * time.Second)
	for _, target := range []string{
		server.URL + "/ok",
		"http://localhost:8080/api/health",
		"http://169.254.169.254/latest/meta-data",
		"javascript:alert(1)",
	} {
		res := safeChecker.Check(ctx, target)
		if res.Status != LinkStatusUnsafe || res.Healthy {
			t.Fatalf("expected unsafe for %q, got %+v", target, res)
		}
	}

	// Test checker allows loopback so we can exercise live HTTP probing against httptest.
	testChecker := NewHTTPLinkChecker(150 * time.Millisecond)
	testChecker.allowPrivate = true

	// 200 OK via HEAD
	res := testChecker.Check(ctx, server.URL+"/ok")
	if res.Status != LinkStatusActive || !res.Healthy || res.MethodUsed != http.MethodHead || res.HTTPStatus == nil || *res.HTTPStatus != 200 {
		t.Fatalf("unexpected /ok result: %+v", res)
	}

	// HEAD 405 fallback to GET 200
	res = testChecker.Check(ctx, server.URL+"/head-405")
	if res.Status != LinkStatusActive || !res.Healthy || res.MethodUsed != http.MethodGet || res.HTTPStatus == nil || *res.HTTPStatus != 200 {
		t.Fatalf("unexpected /head-405 result: %+v", res)
	}

	// HEAD 403 fallback to GET 200
	res = testChecker.Check(ctx, server.URL+"/head-403")
	if res.Status != LinkStatusActive || !res.Healthy || res.MethodUsed != http.MethodGet || res.HTTPStatus == nil || *res.HTTPStatus != 200 {
		t.Fatalf("unexpected /head-403 result: %+v", res)
	}

	// Single redirect to /ok
	res = testChecker.Check(ctx, server.URL+"/redirect")
	if res.Status != LinkStatusActive || !res.Healthy || !res.Redirected || res.RedirectCount != 1 || res.FinalURL != server.URL+"/ok" {
		t.Fatalf("unexpected /redirect result: %+v", res)
	}

	// Redirect loop exceeding max redirects
	res = testChecker.Check(ctx, server.URL+"/loop")
	if res.Status != LinkStatusRedirect || res.Healthy {
		t.Fatalf("unexpected /loop result: %+v", res)
	}

	// 404 Not Found -> broken
	res = testChecker.Check(ctx, server.URL+"/missing")
	if res.Status != LinkStatusBroken || res.Healthy || res.HTTPStatus == nil || *res.HTTPStatus != 404 {
		t.Fatalf("unexpected /missing result: %+v", res)
	}

	// Slow endpoint -> timeout
	res = testChecker.Check(ctx, server.URL+"/slow")
	if res.Status != LinkStatusTimeout || res.Healthy {
		t.Fatalf("unexpected /slow result: %+v", res)
	}
}

func TestValidateLinkStatusEndpoints(t *testing.T) {
	now := time.Now().UTC()
	user1 := auth.User{ID: "user-1", Email: "u1@test.com", Username: "u1", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	user2 := auth.User{ID: "user-2", Email: "u2@test.com", Username: "u2", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	admin := auth.User{ID: "admin-1", Email: "admin@test.com", Username: "admin", Role: auth.RoleAdmin, CreatedAt: now, UpdatedAt: now}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/alive":
			w.WriteHeader(http.StatusOK)
		case "/dead":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	repo, svc, tokens, handler := newTestEnv(true,
		ShortURL{
			ID:            "link-ok",
			UserID:        strPtr(user1.ID),
			Code:          "AliveLink",
			OriginalURL:   server.URL + "/alive",
			NormalizedURL: server.URL + "/alive",
			Mode:          ModeCustom,
			Clicks:        3,
		},
		ShortURL{
			ID:            "link-dead",
			UserID:        strPtr(user1.ID),
			Code:          "deadlink",
			OriginalURL:   server.URL + "/dead",
			NormalizedURL: server.URL + "/dead",
			Mode:          ModeCustom,
		},
		ShortURL{
			ID:            "link-unsafe",
			UserID:        strPtr(user1.ID),
			Code:          "unsafelink",
			OriginalURL:   "javascript:alert(1)",
			NormalizedURL: "javascript:alert(1)",
			Mode:          ModeCustom,
		},
	)

	checker := NewHTTPLinkChecker(2 * time.Second)
	checker.allowPrivate = true
	svc.SetLinkChecker(checker)

	u1Token, _ := tokens.Generate(user1)
	u2Token, _ := tokens.Generate(user2)
	adminToken, _ := tokens.Generate(admin)

	optionalAuth := auth.OptionalAuth(tokens, "access_token", nil)
	requireAuth := auth.RequireAuth(tokens, "access_token")

	mux := http.NewServeMux()
	mux.Handle("GET /api/urls/status/{code}", optionalAuth(http.HandlerFunc(handler.ValidateStatusByCode)))
	mux.Handle("POST /api/urls/{id}/validate", requireAuth(http.HandlerFunc(handler.ValidateStatusByID)))
	mux.Handle("GET /api/urls", requireAuth(http.HandlerFunc(handler.List)))

	doReq := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Guest can check status by code (case-insensitive) without mutating DB or clicks
	rec := doReq(http.MethodGet, "/api/urls/status/alivelink", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 status by code, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store")
	}
	var statusResp LinkStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode status response: %v", err)
	}
	if statusResp.Status != LinkStatusActive || !statusResp.Healthy || statusResp.Code != "AliveLink" || statusResp.ID != "" {
		t.Fatalf("unexpected status response: %+v", statusResp)
	}
	item, _ := repo.FindByID(context.Background(), "link-ok")
	if item.Clicks != 3 || item.LastLinkStatus != nil {
		t.Fatalf("GET status must not increment clicks or persist status, got clicks=%d status=%v", item.Clicks, item.LastLinkStatus)
	}

	// Unsafe link returns 200 with status=unsafe
	rec = doReq(http.MethodGet, "/api/urls/status/unsafelink", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 unsafe status report, got %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode unsafe status response: %v", err)
	}
	if statusResp.Status != LinkStatusUnsafe || statusResp.Healthy {
		t.Fatalf("expected unsafe status, got %+v", statusResp)
	}

	// Invalid code -> 400, missing code -> 404
	if r := doReq(http.MethodGet, "/api/urls/status/ab", ""); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid code, got %d", r.Code)
	}
	if r := doReq(http.MethodGet, "/api/urls/status/missing-code", ""); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing code, got %d", r.Code)
	}

	// POST /api/urls/{id}/validate auth & permissions
	if r := doReq(http.MethodPost, "/api/urls/link-ok/validate", ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 guest validate by id, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/api/urls/link-ok/validate", u2Token); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 non-owner validate by id, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/api/urls/nonexistent/validate", u1Token); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing id, got %d", r.Code)
	}

	// Owner validates dead link -> 200 and persisted in repository & list response
	rec = doReq(http.MethodPost, "/api/urls/link-dead/validate", u1Token)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 owner validate, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode validate response: %v", err)
	}
	if statusResp.ID != "link-dead" || statusResp.Status != LinkStatusBroken || statusResp.Healthy || statusResp.HTTPStatus == nil || *statusResp.HTTPStatus != 404 {
		t.Fatalf("unexpected owner validate response: %+v", statusResp)
	}

	// Admin can validate user1's link -> 200 and persisted
	rec = doReq(http.MethodPost, "/api/urls/link-ok/validate", adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 admin validate, got %d: %s", rec.Code, rec.Body.String())
	}

	// List shows persisted status fields
	rec = doReq(http.MethodGet, "/api/urls", u1Token)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 list, got %d", rec.Code)
	}
	var listResp ListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	foundBroken := false
	foundActive := false
	for _, u := range listResp.URLs {
		if u.ID == "link-dead" && u.LastLinkStatus != nil && *u.LastLinkStatus == LinkStatusBroken && u.LastHTTPStatus != nil && *u.LastHTTPStatus == 404 && u.LastCheckedAt != nil {
			foundBroken = true
		}
		if u.ID == "link-ok" && u.LastLinkStatus != nil && *u.LastLinkStatus == LinkStatusActive && u.LastHTTPStatus != nil && *u.LastHTTPStatus == 200 && u.LastCheckedAt != nil {
			foundActive = true
		}
	}
	if !foundBroken || !foundActive {
		t.Fatalf("expected persisted statuses in list response, got %+v", listResp.URLs)
	}
}

func TestIsExpired(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	future := now.Add(time.Minute)
	past := now.Add(-time.Minute)
	exact := now
	wib := time.FixedZone("WIB", 7*60*60)
	exactWIB := now.In(wib)
	pastWIB := now.Add(-time.Second).In(wib)

	if IsExpired(nil, now) {
		t.Errorf("expected nil expiresAt to never expire")
	}
	if IsExpired(&future, now) {
		t.Errorf("expected future expiresAt not to be expired")
	}
	if !IsExpired(&exact, now) {
		t.Errorf("expected exact boundary expiresAt == now to be expired")
	}
	if !IsExpired(&exactWIB, now) {
		t.Errorf("expected exact boundary in WIB timezone to be expired")
	}
	if !IsExpired(&past, now) {
		t.Errorf("expected past expiresAt to be expired")
	}
	if !IsExpired(&pastWIB, now) {
		t.Errorf("expected past expiresAt in WIB timezone to be expired")
	}
}

func TestParseAndValidateExpiration(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

	// nil, empty, and whitespace -> permanent (nil, nil)
	for _, raw := range []*string{nil, strPtr(""), strPtr("   ")} {
		got, err := ParseAndValidateExpiration(raw, now)
		if err != nil || got != nil {
			t.Fatalf("expected (nil, nil) for %v, got (%v, %v)", raw, got, err)
		}
	}

	// Valid UTC RFC3339
	validUTC := now.Add(2 * time.Hour).Format(time.RFC3339)
	got, err := ParseAndValidateExpiration(&validUTC, now)
	if err != nil || got == nil {
		t.Fatalf("expected valid UTC expiration, got (%v, %v)", got, err)
	}
	if !got.Equal(now.Add(2*time.Hour)) || got.Location() != time.UTC {
		t.Fatalf("expected UTC normalized time %v, got %v (%v)", now.Add(2*time.Hour), got, got.Location())
	}

	// Valid non-UTC RFC3339 is normalized to UTC
	wib := time.FixedZone("WIB", 7*60*60)
	expectedUTC := now.Add(24 * time.Hour)
	validWIB := expectedUTC.In(wib).Format(time.RFC3339)
	got, err = ParseAndValidateExpiration(&validWIB, now)
	if err != nil || got == nil {
		t.Fatalf("expected valid WIB expiration, got (%v, %v)", got, err)
	}
	if !got.Equal(expectedUTC) || got.Location() != time.UTC {
		t.Fatalf("expected UTC normalized time %v, got %v (%v)", expectedUTC, got, got.Location())
	}

	// Invalid cases
	invalidCases := []struct {
		name string
		raw  string
	}{
		{"invalid format", "2026-12-27"},
		{"past", now.Add(-10 * time.Minute).Format(time.RFC3339)},
		{"equal now", now.Format(time.RFC3339)},
		{"below min duration", now.Add(MinExpirationDuration - time.Second).Format(time.RFC3339)},
		{"above max duration", now.Add(MaxExpirationDuration + time.Second).Format(time.RFC3339)},
	}
	for _, tc := range invalidCases {
		raw := tc.raw
		if got, err := ParseAndValidateExpiration(&raw, now); err == nil || got != nil {
			t.Errorf("%s: expected error for %q, got (%v, %v)", tc.name, tc.raw, got, err)
		}
	}
}

func TestExpirationEndpoints(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-1 * time.Hour)
	future := now.Add(24 * time.Hour)
	user1 := auth.User{ID: "user-1", Email: "u1@test.com", Username: "u1", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	user2 := auth.User{ID: "user-2", Email: "u2@test.com", Username: "u2", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	admin := auth.User{ID: "admin-1", Email: "admin@test.com", Username: "admin", Role: auth.RoleAdmin, CreatedAt: now, UpdatedAt: now}

	repo, _, tokens, handler := newTestEnv(true,
		ShortURL{
			ID:            "url-expired",
			UserID:        strPtr(user1.ID),
			Code:          "expired-link",
			OriginalURL:   "https://example.com/old",
			NormalizedURL: "https://example.com/old",
			Mode:          ModeCustom,
			Clicks:        2,
			ExpiresAt:     &past,
		},
		ShortURL{
			ID:            "url-active",
			UserID:        strPtr(user1.ID),
			Code:          "active-link",
			OriginalURL:   "https://example.com/live",
			NormalizedURL: "https://example.com/live",
			Mode:          ModeCustom,
			Clicks:        1,
			ExpiresAt:     &future,
		},
	)

	u1Token, _ := tokens.Generate(user1)
	u2Token, _ := tokens.Generate(user2)
	adminToken, _ := tokens.Generate(admin)

	optionalAuth := auth.OptionalAuth(tokens, "access_token", nil)
	requireAuth := auth.RequireAuth(tokens, "access_token")

	mux := http.NewServeMux()
	mux.Handle("POST /api/urls", optionalAuth(http.HandlerFunc(handler.Create)))
	mux.Handle("GET /api/urls/resolve/{code}", optionalAuth(http.HandlerFunc(handler.Resolve)))
	mux.Handle("PUT /api/urls/{id}/expiration", requireAuth(http.HandlerFunc(handler.UpdateExpiration)))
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

	// Redirect on expired link returns 410 Gone and does NOT increment clicks
	rec := doReq(http.MethodGet, "/s/expired-link", "", nil)
	if rec.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone for expired redirect, got %d: %s", rec.Code, rec.Body.String())
	}
	expiredItem, _ := repo.FindByID(context.Background(), "url-expired")
	if expiredItem.Clicks != 2 {
		t.Fatalf("expected expired redirect not to increment clicks, got %d", expiredItem.Clicks)
	}

	// Resolve on expired link returns isExpired=true and expiresAt
	rec = doReq(http.MethodGet, "/api/urls/resolve/expired-link", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 resolve for expired link, got %d: %s", rec.Code, rec.Body.String())
	}
	var resolveResp ResolveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resolveResp); err != nil {
		t.Fatalf("decode resolve expired: %v", err)
	}
	if !resolveResp.IsExpired || resolveResp.ExpiresAt == nil {
		t.Fatalf("expected isExpired=true with expiresAt, got %+v", resolveResp)
	}

	// Redirect on active (unexpired) link returns 302 and increments clicks
	rec = doReq(http.MethodGet, "/s/active-link", "", nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect for active link, got %d", rec.Code)
	}
	activeItem, _ := repo.FindByID(context.Background(), "url-active")
	if activeItem.Clicks != 2 {
		t.Fatalf("expected active redirect to increment clicks to 2, got %d", activeItem.Clicks)
	}

	// Create with invalid expiresAt -> 400
	rec = doReq(http.MethodPost, "/api/urls", u1Token, CreateRequest{
		OriginalURL: "https://example.com/bad-exp",
		Mode:        "auto",
		ExpiresAt:   strPtr(past.Format(time.RFC3339)),
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for past expiresAt on create, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create with valid expiresAt -> 201 and stored as UTC
	createExp := now.Add(48 * time.Hour).Truncate(time.Second)
	rec = doReq(http.MethodPost, "/api/urls", u1Token, CreateRequest{
		OriginalURL: "https://example.com/good-exp",
		Mode:        "auto",
		ExpiresAt:   strPtr(createExp.Format(time.RFC3339)),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid expiresAt on create, got %d: %s", rec.Code, rec.Body.String())
	}
	var createResp CreateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if createResp.URL.ExpiresAt == nil || !createResp.URL.ExpiresAt.Equal(createExp) {
		t.Fatalf("expected persisted expiresAt=%v, got %v", createExp, createResp.URL.ExpiresAt)
	}

	// PUT /api/urls/{id}/expiration auth, permissions & validation
	newExpStr := now.Add(72 * time.Hour).Truncate(time.Second).Format(time.RFC3339)
	if r := doReq(http.MethodPut, "/api/urls/url-expired/expiration", "", UpdateExpirationRequest{ExpiresAt: &newExpStr}); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for guest update expiration, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/url-expired/expiration", u2Token, UpdateExpirationRequest{ExpiresAt: &newExpStr}); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner update expiration, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/nonexistent/expiration", u1Token, UpdateExpirationRequest{ExpiresAt: &newExpStr}); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing url update expiration, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/url-expired/expiration", u1Token, UpdateExpirationRequest{ExpiresAt: strPtr("not-a-date")}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid expiresAt update, got %d", r.Code)
	}

	// Owner extends expired link -> becomes active again and redirects
	rec = doReq(http.MethodPut, "/api/urls/url-expired/expiration", u1Token, UpdateExpirationRequest{ExpiresAt: &newExpStr})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 owner update expiration, got %d: %s", rec.Code, rec.Body.String())
	}
	if r := doReq(http.MethodGet, "/s/expired-link", "", nil); r.Code != http.StatusFound {
		t.Fatalf("expected 302 after extending expired link, got %d", r.Code)
	}

	// Admin clears expiration (sets to null -> permanent)
	rec = doReq(http.MethodPut, "/api/urls/url-active/expiration", adminToken, UpdateExpirationRequest{ExpiresAt: nil})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 admin clear expiration, got %d: %s", rec.Code, rec.Body.String())
	}
	var updResp UpdateExpirationResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updResp); err != nil {
		t.Fatalf("decode update expiration response: %v", err)
	}
	if updResp.URL.ExpiresAt != nil {
		t.Fatalf("expected nil expiresAt after clearing, got %v", updResp.URL.ExpiresAt)
	}
}

func TestValidateAndHashLinkPassword(t *testing.T) {
	// nil, empty, whitespace -> public (nil, nil)
	for _, raw := range []*string{nil, strPtr(""), strPtr("   ")} {
		got, err := ValidateAndHashLinkPassword(raw)
		if err != nil || got != nil {
			t.Fatalf("expected (nil, nil) for %v, got (%v, %v)", raw, got, err)
		}
	}

	// Valid password returns bcrypt hash distinct from plaintext
	plain := "rahasia123"
	hash, err := ValidateAndHashLinkPassword(&plain)
	if err != nil || hash == nil {
		t.Fatalf("expected valid hash, got (%v, %v)", hash, err)
	}
	if *hash == plain || !auth.CheckPassword(*hash, plain) {
		t.Fatalf("expected valid bcrypt hash for password")
	}

	// Invalid lengths
	tooShort := "123"
	if got, err := ValidateAndHashLinkPassword(&tooShort); err == nil || got != nil {
		t.Errorf("expected error for short password, got (%v, %v)", got, err)
	}
	tooLong := strings.Repeat("a", MaxLinkPasswordLength+1)
	if got, err := ValidateAndHashLinkPassword(&tooLong); err == nil || got != nil {
		t.Errorf("expected error for password exceeding 72 bytes, got (%v, %v)", got, err)
	}
}

func TestVerifyLinkPassword(t *testing.T) {
	if !VerifyLinkPassword(nil, "") {
		t.Errorf("expected unprotected link (nil hash) to return true")
	}
	empty := ""
	if !VerifyLinkPassword(&empty, "anything") {
		t.Errorf("expected unprotected link (empty hash) to return true")
	}

	hash, err := auth.HashPassword("rahasia123", LinkPasswordCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if VerifyLinkPassword(&hash, "") {
		t.Errorf("expected empty candidate to return false")
	}
	if VerifyLinkPassword(&hash, "salah") {
		t.Errorf("expected wrong password to return false")
	}
	if !VerifyLinkPassword(&hash, "rahasia123") {
		t.Errorf("expected correct password to return true")
	}
	if !VerifyLinkPassword(&hash, "  rahasia123  ") {
		t.Errorf("expected trimmed correct password to return true")
	}
}

func TestLinkPasswordEndpoints(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-1 * time.Hour)
	user1 := auth.User{ID: "user-1", Email: "u1@test.com", Username: "u1", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	user2 := auth.User{ID: "user-2", Email: "u2@test.com", Username: "u2", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	admin := auth.User{ID: "admin-1", Email: "admin@test.com", Username: "admin", Role: auth.RoleAdmin, CreatedAt: now, UpdatedAt: now}

	secretHash, err := auth.HashPassword("kopi123", LinkPasswordCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	repo, _, tokens, handler := newTestEnv(true,
		ShortURL{
			ID:            "url-secret",
			UserID:        strPtr(user1.ID),
			Code:          "secret-link",
			OriginalURL:   "https://example.com/private",
			NormalizedURL: "https://example.com/private",
			Mode:          ModeCustom,
			Clicks:        1,
			PasswordHash:  &secretHash,
		},
		ShortURL{
			ID:            "url-expired-secret",
			UserID:        strPtr(user1.ID),
			Code:          "expired-secret",
			OriginalURL:   "https://example.com/old-private",
			NormalizedURL: "https://example.com/old-private",
			Mode:          ModeCustom,
			ExpiresAt:     &past,
			PasswordHash:  &secretHash,
		},
		ShortURL{
			ID:            "url-unsafe-secret",
			UserID:        strPtr(user1.ID),
			Code:          "unsafe-secret",
			OriginalURL:   "javascript:alert(1)",
			NormalizedURL: "javascript:alert(1)",
			Mode:          ModeCustom,
			PasswordHash:  &secretHash,
		},
		ShortURL{
			ID:            "url-public",
			UserID:        strPtr(user1.ID),
			Code:          "public-link",
			OriginalURL:   "https://example.com/public",
			NormalizedURL: "https://example.com/public",
			Mode:          ModeCustom,
		},
	)

	u1Token, _ := tokens.Generate(user1)
	u2Token, _ := tokens.Generate(user2)
	adminToken, _ := tokens.Generate(admin)

	optionalAuth := auth.OptionalAuth(tokens, "access_token", nil)
	requireAuth := auth.RequireAuth(tokens, "access_token")

	mux := http.NewServeMux()
	mux.Handle("POST /api/urls", optionalAuth(http.HandlerFunc(handler.Create)))
	mux.Handle("GET /api/urls/resolve/{code}", optionalAuth(http.HandlerFunc(handler.Resolve)))
	mux.Handle("POST /api/urls/unlock/{code}", optionalAuth(http.HandlerFunc(handler.Unlock)))
	mux.Handle("PUT /api/urls/{id}/password", requireAuth(http.HandlerFunc(handler.UpdatePassword)))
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

	// Create with too-short password -> 400
	if r := doReq(http.MethodPost, "/api/urls", u1Token, CreateRequest{
		OriginalURL: "https://example.com/new",
		Mode:        "auto",
		Password:    strPtr("12"),
	}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short password on create, got %d: %s", r.Code, r.Body.String())
	}

	// Create with valid password -> 201, hasPassword=true, hash NEVER leaked
	rec := doReq(http.MethodPost, "/api/urls", u1Token, CreateRequest{
		OriginalURL: "https://example.com/protected",
		Mode:        "custom",
		CustomAlias: "my-secret",
		Password:    strPtr("rahasia99"),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 create with password, got %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "passwordHash") || strings.Contains(rec.Body.String(), "$2a$") || strings.Contains(rec.Body.String(), "rahasia99") {
		t.Fatalf("create response must never leak password or hash: %s", rec.Body.String())
	}
	var createResp CreateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if !createResp.URL.HasPassword {
		t.Fatalf("expected hasPassword=true on created link")
	}

	// Resolve on protected link hides destination URL
	rec = doReq(http.MethodGet, "/api/urls/resolve/secret-link", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 resolve protected link, got %d: %s", rec.Code, rec.Body.String())
	}
	var resolveResp ResolveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resolveResp); err != nil {
		t.Fatalf("decode resolve protected link: %v", err)
	}
	if !resolveResp.HasPassword || resolveResp.OriginalURL != "" || resolveResp.NormalizedURL != "" || resolveResp.DestinationHost != "" {
		t.Fatalf("protected resolve must hide destination URL, got %+v", resolveResp)
	}

	// Direct redirect on protected link returns 401 and does NOT increment clicks
	if r := doReq(http.MethodGet, "/s/secret-link", "", nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 direct redirect on protected link, got %d", r.Code)
	}
	secretItem, _ := repo.FindByID(context.Background(), "url-secret")
	if secretItem.Clicks != 1 {
		t.Fatalf("expected protected redirect not to increment clicks, got %d", secretItem.Clicks)
	}

	// Unlock validation & failure cases
	if r := doReq(http.MethodPost, "/api/urls/unlock/ab", "", UnlockRequest{Password: "kopi123"}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid code on unlock, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/api/urls/unlock/missing-link", "", UnlockRequest{Password: "kopi123"}); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing code on unlock, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/api/urls/unlock/expired-secret", "", UnlockRequest{Password: "kopi123"}); r.Code != http.StatusGone {
		t.Fatalf("expected 410 expired protected link on unlock, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/api/urls/unlock/secret-link", "", UnlockRequest{Password: ""}); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 empty password on unlock, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/api/urls/unlock/secret-link", "", UnlockRequest{Password: "salah"}); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 wrong password on unlock, got %d", r.Code)
	}

	// Unsafe destination does NOT increment clicks on unlock -> 422
	if r := doReq(http.MethodPost, "/api/urls/unlock/unsafe-secret", "", UnlockRequest{Password: "kopi123"}); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 unsafe destination on unlock, got %d", r.Code)
	}
	unsafeItem, _ := repo.FindByID(context.Background(), "url-unsafe-secret")
	if unsafeItem.Clicks != 0 {
		t.Fatalf("expected unsafe unlock not to increment clicks, got %d", unsafeItem.Clicks)
	}

	// Correct password unlocks and increments clicks -> 200
	rec = doReq(http.MethodPost, "/api/urls/unlock/secret-link", "", UnlockRequest{Password: "kopi123"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 unlock with correct password, got %d: %s", rec.Code, rec.Body.String())
	}
	var unlockResp UnlockResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &unlockResp); err != nil {
		t.Fatalf("decode unlock response: %v", err)
	}
	if unlockResp.NormalizedURL != "https://example.com/private" || unlockResp.DestinationHost != "example.com" || unlockResp.Clicks != 2 {
		t.Fatalf("unexpected unlock response: %+v", unlockResp)
	}

	// PUT /api/urls/{id}/password auth, permissions & validation
	if r := doReq(http.MethodPut, "/api/urls/url-public/password", "", UpdatePasswordRequest{Password: strPtr("baru123")}); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 guest update password, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/url-public/password", u2Token, UpdatePasswordRequest{Password: strPtr("baru123")}); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 non-owner update password, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/nonexistent/password", u1Token, UpdatePasswordRequest{Password: strPtr("baru123")}); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing url update password, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/url-public/password", u1Token, UpdatePasswordRequest{Password: strPtr("12")}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 short password update, got %d", r.Code)
	}

	// Owner sets password on public link -> direct redirect now returns 401
	rec = doReq(http.MethodPut, "/api/urls/url-public/password", u1Token, UpdatePasswordRequest{Password: strPtr("baru123")})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 owner set password, got %d: %s", rec.Code, rec.Body.String())
	}
	if r := doReq(http.MethodGet, "/s/public-link", "", nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after protecting public link, got %d", r.Code)
	}

	// Admin removes password -> link becomes public again and redirects
	rec = doReq(http.MethodPut, "/api/urls/url-public/password", adminToken, UpdatePasswordRequest{Password: nil})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 admin remove password, got %d: %s", rec.Code, rec.Body.String())
	}
	var updResp UpdatePasswordResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updResp); err != nil {
		t.Fatalf("decode update password response: %v", err)
	}
	if updResp.URL.HasPassword {
		t.Fatalf("expected hasPassword=false after removing password")
	}
	if r := doReq(http.MethodGet, "/s/public-link", "", nil); r.Code != http.StatusFound {
		t.Fatalf("expected 302 after removing password, got %d", r.Code)
	}
}

func TestIsValidAndNormalizeRedirectCode(t *testing.T) {
	for _, code := range []int{301, 302, 307} {
		if !IsValidRedirectCode(code) {
			t.Errorf("expected IsValidRedirectCode(%d) to be true", code)
		}
		got, err := NormalizeRedirectCode(code)
		if err != nil || got != code {
			t.Errorf("NormalizeRedirectCode(%d) = (%d, %v), want (%d, nil)", code, got, err, code)
		}
	}

	got, err := NormalizeRedirectCode(0)
	if err != nil || got != DefaultRedirectCode {
		t.Errorf("NormalizeRedirectCode(0) = (%d, %v), want (%d, nil)", got, err, DefaultRedirectCode)
	}

	for _, bad := range []int{-1, 200, 303, 308, 404} {
		if IsValidRedirectCode(bad) {
			t.Errorf("expected IsValidRedirectCode(%d) to be false", bad)
		}
		if _, err := NormalizeRedirectCode(bad); !errors.Is(err, ErrInvalidRedirectCode) {
			t.Errorf("NormalizeRedirectCode(%d) err = %v, want ErrInvalidRedirectCode", bad, err)
		}
	}
}

func TestRedirectStatusCodesHeadAndTracking(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-time.Hour)
	secretHash, err := auth.HashPassword("rahasia", LinkPasswordCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	user1 := auth.User{ID: "user-1", Email: "u1@test.com", Username: "u1", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	user2 := auth.User{ID: "user-2", Email: "u2@test.com", Username: "u2", Role: auth.RoleUser, CreatedAt: now, UpdatedAt: now}
	admin := auth.User{ID: "admin-1", Email: "admin@test.com", Username: "admin", Role: auth.RoleAdmin, CreatedAt: now, UpdatedAt: now}

	repo, _, tokens, handler := newTestEnv(true,
		ShortURL{
			ID:            "url-301",
			UserID:        strPtr(user1.ID),
			Code:          "perm-link",
			OriginalURL:   "https://example.com/permanent",
			NormalizedURL: "https://example.com/permanent",
			Mode:          ModeCustom,
			RedirectCode:  http.StatusMovedPermanently,
		},
		ShortURL{
			ID:            "url-307",
			UserID:        strPtr(user1.ID),
			Code:          "temp-link",
			OriginalURL:   "https://example.com/temporary",
			NormalizedURL: "https://example.com/temporary",
			Mode:          ModeCustom,
			RedirectCode:  http.StatusTemporaryRedirect,
		},
		ShortURL{
			ID:            "url-exp",
			UserID:        strPtr(user1.ID),
			Code:          "exp-head",
			OriginalURL:   "https://example.com/expired",
			NormalizedURL: "https://example.com/expired",
			Mode:          ModeCustom,
			ExpiresAt:     &past,
		},
		ShortURL{
			ID:            "url-sec",
			UserID:        strPtr(user1.ID),
			Code:          "sec-head",
			OriginalURL:   "https://example.com/secret",
			NormalizedURL: "https://example.com/secret",
			Mode:          ModeCustom,
			PasswordHash:  &secretHash,
		},
	)

	u1Token, _ := tokens.Generate(user1)
	u2Token, _ := tokens.Generate(user2)
	adminToken, _ := tokens.Generate(admin)

	optionalAuth := auth.OptionalAuth(tokens, "access_token", nil)
	requireAuth := auth.RequireAuth(tokens, "access_token")

	mux := http.NewServeMux()
	mux.Handle("POST /api/urls", optionalAuth(http.HandlerFunc(handler.Create)))
	mux.Handle("PUT /api/urls/{id}/redirect-code", requireAuth(http.HandlerFunc(handler.UpdateRedirectCode)))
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

	// HEAD /s/perm-link returns 301 + Location + cache header WITHOUT incrementing clicks or setting LastAccessedAt
	headRec := doReq(http.MethodHead, "/s/perm-link", "", nil)
	if headRec.Code != http.StatusMovedPermanently {
		t.Fatalf("expected 301 on HEAD perm-link, got %d", headRec.Code)
	}
	if headRec.Header().Get("Location") != "https://example.com/permanent" {
		t.Fatalf("unexpected Location header: %q", headRec.Header().Get("Location"))
	}
	if headRec.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("expected Cache-Control public, max-age=60 for 301, got %q", headRec.Header().Get("Cache-Control"))
	}
	if headRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff")
	}
	if headRec.Body.Len() != 0 {
		t.Fatalf("expected empty body for HEAD redirect, got %q", headRec.Body.String())
	}
	item301, _ := repo.FindByID(context.Background(), "url-301")
	if item301.Clicks != 0 || item301.LastAccessedAt != nil {
		t.Fatalf("HEAD must not increment clicks or set lastAccessedAt, got clicks=%d lastAccessedAt=%v", item301.Clicks, item301.LastAccessedAt)
	}

	// HEAD on expired / password-protected / missing links
	if r := doReq(http.MethodHead, "/s/exp-head", "", nil); r.Code != http.StatusGone {
		t.Fatalf("expected 410 on HEAD expired, got %d", r.Code)
	}
	if r := doReq(http.MethodHead, "/s/sec-head", "", nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on HEAD protected, got %d", r.Code)
	}
	if r := doReq(http.MethodHead, "/s/no-such-code", "", nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on HEAD missing, got %d", r.Code)
	}

	// GET /s/temp-link returns 307 + no-store + increments clicks + sets LastAccessedAt
	getRec := doReq(http.MethodGet, "/s/temp-link", "", nil)
	if getRec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307 on GET temp-link, got %d", getRec.Code)
	}
	if getRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control no-store for 307, got %q", getRec.Header().Get("Cache-Control"))
	}
	item307, _ := repo.FindByID(context.Background(), "url-307")
	if item307.Clicks != 1 || item307.LastAccessedAt == nil {
		t.Fatalf("expected GET to increment clicks and set lastAccessedAt, got clicks=%d lastAccessedAt=%v", item307.Clicks, item307.LastAccessedAt)
	}

	// POST /api/urls validates and saves redirectCode
	if r := doReq(http.MethodPost, "/api/urls", u1Token, CreateRequest{
		OriginalURL:  "https://example.com/bad-rc",
		Mode:         "auto",
		RedirectCode: 308,
	}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid redirectCode on create, got %d: %s", r.Code, r.Body.String())
	}
	createRec := doReq(http.MethodPost, "/api/urls", u1Token, CreateRequest{
		OriginalURL:  "https://example.com/good-301",
		Mode:         "custom",
		CustomAlias:  "created-301",
		RedirectCode: 301,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 create with redirectCode 301, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var createResp CreateResponse
	if err := json.Unmarshal(createRec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if createResp.URL.RedirectCode != 301 {
		t.Fatalf("expected persisted redirectCode 301, got %d", createResp.URL.RedirectCode)
	}
	if r := doReq(http.MethodGet, "/s/created-301", "", nil); r.Code != http.StatusMovedPermanently {
		t.Fatalf("expected 301 redirect for created-301, got %d", r.Code)
	}

	// PUT /api/urls/{id}/redirect-code auth, permissions & validation
	if r := doReq(http.MethodPut, "/api/urls/url-301/redirect-code", "", UpdateRedirectCodeRequest{RedirectCode: 307}); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 guest update redirectCode, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/url-301/redirect-code", u2Token, UpdateRedirectCodeRequest{RedirectCode: 307}); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 non-owner update redirectCode, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/missing/redirect-code", u1Token, UpdateRedirectCodeRequest{RedirectCode: 307}); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 missing url update redirectCode, got %d", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/urls/url-301/redirect-code", u1Token, UpdateRedirectCodeRequest{RedirectCode: 308}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid redirectCode update, got %d", r.Code)
	}

	// Admin updates url-301 -> 307, subsequent GET redirects with 307
	updRec := doReq(http.MethodPut, "/api/urls/url-301/redirect-code", adminToken, UpdateRedirectCodeRequest{RedirectCode: 307})
	if updRec.Code != http.StatusOK {
		t.Fatalf("expected 200 admin update redirectCode, got %d: %s", updRec.Code, updRec.Body.String())
	}
	if r := doReq(http.MethodGet, "/s/perm-link", "", nil); r.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307 after updating redirectCode, got %d", r.Code)
	}
}
