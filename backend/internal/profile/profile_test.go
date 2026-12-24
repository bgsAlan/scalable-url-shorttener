package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"scalable-url-shortener/backend/internal/auth"
)

type memoryRepo struct {
	mu    sync.Mutex
	users map[string]auth.User
}

func newMemoryRepo(seed ...auth.User) *memoryRepo {
	users := make(map[string]auth.User, len(seed))
	for _, u := range seed {
		users[u.ID] = u
	}
	return &memoryRepo{users: users}
}

func (m *memoryRepo) FindByID(_ context.Context, id string) (auth.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[id]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}
	return user, nil
}

func (m *memoryRepo) UpdateUser(_ context.Context, id string, req UpdateProfileRequest) (auth.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[id]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}

	for otherID, other := range m.users {
		if otherID == id {
			continue
		}
		if other.Email == req.Email {
			return auth.User{}, auth.ErrEmailTaken
		}
		if other.Username == req.Username {
			return auth.User{}, auth.ErrUsernameTaken
		}
	}

	user.FirstName = req.FirstName
	user.LastName = req.LastName
	user.Email = req.Email
	user.Username = req.Username
	user.UpdatedAt = time.Now().UTC()
	m.users[id] = user
	return user, nil
}

func (m *memoryRepo) UpdatePassword(_ context.Context, id, passwordHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[id]
	if !ok {
		return auth.ErrUserNotFound
	}
	user.PasswordHash = passwordHash
	user.UpdatedAt = time.Now().UTC()
	m.users[id] = user
	return nil
}

func (m *memoryRepo) DeleteUser(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.users[id]; !ok {
		return auth.ErrUserNotFound
	}
	delete(m.users, id)
	return nil
}

func seedUser(t *testing.T, id, email, username, password string) auth.User {
	t.Helper()
	hash, err := auth.HashPassword(password, bcrypt.MinCost)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	now := time.Now().UTC()
	return auth.User{
		ID:           id,
		FirstName:    "Budi",
		LastName:     "Santoso",
		Email:        email,
		Username:     username,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

func newTestEnv(t *testing.T, users ...auth.User) (*memoryRepo, *Service, *auth.TokenManager, *Handler) {
	t.Helper()
	repo := newMemoryRepo(users...)
	tokens := auth.NewTokenManager("test-secret-that-is-at-least-32-chars-long", "test-issuer", time.Hour)
	svc := NewServiceWithCost(repo, tokens, bcrypt.MinCost)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewHandler(svc, logger, "access_token", false, 3600)
	return repo, svc, tokens, handler
}

func TestGetAndUpdateProfile(t *testing.T) {
	ctx := context.Background()
	budi := seedUser(t, "user-1", "budi@domain.com", "budisantoso", "rahasia123")
	andi := seedUser(t, "user-2", "andi@domain.com", "andiwijaya", "rahasia123")
	_, svc, tokens, _ := newTestEnv(t, budi, andi)

	got, err := svc.GetProfile(ctx, "user-1")
	if err != nil {
		t.Fatalf("GetProfile failed: %v", err)
	}
	if got.Email != "budi@domain.com" {
		t.Fatalf("expected budi@domain.com, got %q", got.Email)
	}

	if _, err := svc.GetProfile(ctx, "missing"); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}

	// Update with normalization and verify JWT claim refresh
	updated, token, err := svc.UpdateProfile(ctx, "user-1", UpdateProfileRequest{
		FirstName: "  Budi Baru ",
		LastName:  " Santoso ",
		Email:     "BUDI.NEW@Domain.COM ",
		Username:  "Budi_Baru ",
	})
	if err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}
	if updated.Email != "budi.new@domain.com" || updated.Username != "budi_baru" || updated.FirstName != "Budi Baru" {
		t.Fatalf("unexpected normalized profile: %+v", updated)
	}
	claims, err := tokens.Verify(token)
	if err != nil {
		t.Fatalf("Verify refreshed token failed: %v", err)
	}
	if claims.Username != "budi_baru" || claims.Subject != "user-1" {
		t.Fatalf("unexpected refreshed claims: %+v", claims)
	}

	// Duplicate email
	if _, _, err := svc.UpdateProfile(ctx, "user-1", UpdateProfileRequest{
		FirstName: "Budi",
		LastName:  "Santoso",
		Email:     "andi@domain.com",
		Username:  "budi_baru",
	}); !errors.Is(err, auth.ErrEmailTaken) {
		t.Fatalf("expected ErrEmailTaken, got %v", err)
	}

	// Duplicate username
	if _, _, err := svc.UpdateProfile(ctx, "user-1", UpdateProfileRequest{
		FirstName: "Budi",
		LastName:  "Santoso",
		Email:     "budi.new@domain.com",
		Username:  "andiwijaya",
	}); !errors.Is(err, auth.ErrUsernameTaken) {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}

	// Validation error
	_, _, err = svc.UpdateProfile(ctx, "user-1", UpdateProfileRequest{
		FirstName: "",
		LastName:  "Santoso",
		Email:     "bad-email",
		Username:  "x",
	})
	var vErr *auth.ValidationError
	if !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	for _, field := range []string{"firstName", "email", "username"} {
		if _, ok := vErr.Fields[field]; !ok {
			t.Fatalf("expected validation error for %q", field)
		}
	}
}

func TestChangePassword(t *testing.T) {
	ctx := context.Background()
	budi := seedUser(t, "user-1", "budi@domain.com", "budisantoso", "rahasia123")
	repo, svc, _, _ := newTestEnv(t, budi)

	// Wrong current password
	err := svc.ChangePassword(ctx, "user-1", ChangePasswordRequest{
		CurrentPassword: "salahpassword",
		NewPassword:     "passwordbaru1",
		Confirmed:       "passwordbaru1",
	})
	var vErr *auth.ValidationError
	if !errors.As(err, &vErr) || vErr.Fields["currentPassword"] == "" {
		t.Fatalf("expected currentPassword validation error, got %v", err)
	}

	// Same password rejected
	err = svc.ChangePassword(ctx, "user-1", ChangePasswordRequest{
		CurrentPassword: "rahasia123",
		NewPassword:     "rahasia123",
		Confirmed:       "rahasia123",
	})
	if !errors.As(err, &vErr) || vErr.Fields["newPassword"] == "" {
		t.Fatalf("expected newPassword validation error for reusing password, got %v", err)
	}

	// Short / mismatch validation
	err = svc.ChangePassword(ctx, "user-1", ChangePasswordRequest{
		CurrentPassword: "rahasia123",
		NewPassword:     "short",
		Confirmed:       "other",
	})
	if !errors.As(err, &vErr) || vErr.Fields["newPassword"] == "" || vErr.Fields["confirmed"] == "" {
		t.Fatalf("expected newPassword and confirmed validation errors, got %v", err)
	}

	// Success
	if err := svc.ChangePassword(ctx, "user-1", ChangePasswordRequest{
		CurrentPassword: "rahasia123",
		NewPassword:     "passwordbaru1",
		Confirmed:       "passwordbaru1",
	}); err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}

	updated, _ := repo.FindByID(ctx, "user-1")
	if auth.CheckPassword(updated.PasswordHash, "rahasia123") {
		t.Fatal("old password should no longer match")
	}
	if !auth.CheckPassword(updated.PasswordHash, "passwordbaru1") {
		t.Fatal("new password should match stored hash")
	}
}

func TestDeleteAccount(t *testing.T) {
	ctx := context.Background()
	budi := seedUser(t, "user-1", "budi@domain.com", "budisantoso", "rahasia123")
	repo, svc, _, _ := newTestEnv(t, budi)

	// Empty password
	var vErr *auth.ValidationError
	if err := svc.DeleteAccount(ctx, "user-1", DeleteAccountRequest{Password: ""}); !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError for empty password, got %v", err)
	}

	// Wrong password
	if err := svc.DeleteAccount(ctx, "user-1", DeleteAccountRequest{Password: "salah"}); !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError for wrong password, got %v", err)
	}

	// Success
	if err := svc.DeleteAccount(ctx, "user-1", DeleteAccountRequest{Password: "rahasia123"}); err != nil {
		t.Fatalf("DeleteAccount failed: %v", err)
	}
	if _, err := repo.FindByID(ctx, "user-1"); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("expected user to be deleted, got %v", err)
	}
}

func TestProfileHandlersHTTP(t *testing.T) {
	budi := seedUser(t, "user-1", "budi@domain.com", "budisantoso", "rahasia123")
	_, _, tokens, handler := newTestEnv(t, budi)

	token, err := tokens.Generate(budi)
	if err != nil {
		t.Fatalf("Generate token: %v", err)
	}

	requireAuth := auth.RequireAuth(tokens, "access_token")
	mux := http.NewServeMux()
	mux.Handle("GET /api/profile", requireAuth(http.HandlerFunc(handler.GetProfile)))
	mux.Handle("PUT /api/profile", requireAuth(http.HandlerFunc(handler.UpdateProfile)))
	mux.Handle("PUT /api/profile/password", requireAuth(http.HandlerFunc(handler.ChangePassword)))
	mux.Handle("DELETE /api/profile", requireAuth(http.HandlerFunc(handler.DeleteAccount)))

	doReq := func(method, path string, body any, withCookie bool) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if withCookie {
			req.AddCookie(&http.Cookie{Name: "access_token", Value: token})
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Unauthenticated -> 401
	if rec := doReq(http.MethodGet, "/api/profile", nil, false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// GET /api/profile -> 200
	if rec := doReq(http.MethodGet, "/api/profile", nil, true); rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// PUT /api/profile -> 200 + refreshed cookie
	rec := doReq(http.MethodPut, "/api/profile", UpdateProfileRequest{
		FirstName: "Budi",
		LastName:  "Utomo",
		Email:     "budi.utomo@domain.com",
		Username:  "budiutomo",
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on update, got %d: %s", rec.Code, rec.Body.String())
	}
	var refreshedCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "access_token" {
			refreshedCookie = c
		}
	}
	if refreshedCookie == nil || refreshedCookie.Value == "" {
		t.Fatal("expected refreshed access_token cookie on profile update")
	}

	// PUT /api/profile/password -> 200
	rec = doReq(http.MethodPut, "/api/profile/password", ChangePasswordRequest{
		CurrentPassword: "rahasia123",
		NewPassword:     "passwordbaru99",
		Confirmed:       "passwordbaru99",
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on password change, got %d: %s", rec.Code, rec.Body.String())
	}

	// DELETE /api/profile -> 200 + cleared cookie
	rec = doReq(http.MethodDelete, "/api/profile", DeleteAccountRequest{
		Password: "passwordbaru99",
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d: %s", rec.Code, rec.Body.String())
	}
	var cleared bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == "access_token" && c.MaxAge == -1 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("expected access_token cookie to be cleared on account delete")
	}
}
