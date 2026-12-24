package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type memoryRepo struct {
	mu       sync.Mutex
	users    map[string]User
	byEmail  map[string]string
	byHandle map[string]string
	nextID   int
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{
		users:    make(map[string]User),
		byEmail:  make(map[string]string),
		byHandle: make(map[string]string),
	}
}

func (m *memoryRepo) CreateUser(_ context.Context, user User) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.byEmail[user.Email]; exists {
		return User{}, ErrEmailTaken
	}
	if _, exists := m.byHandle[user.Username]; exists {
		return User{}, ErrUsernameTaken
	}

	m.nextID++
	now := time.Now().UTC()
	if !IsValidAccountRole(user.Role) {
		user.Role = RoleUser
	}
	user.ID = fmt.Sprintf("user-%d", m.nextID)
	user.CreatedAt = now
	user.UpdatedAt = now

	m.users[user.ID] = user
	m.byEmail[user.Email] = user.ID
	m.byHandle[user.Username] = user.ID
	return user, nil
}

func (m *memoryRepo) FindByEmail(_ context.Context, email string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	id, ok := m.byEmail[email]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return m.users[id], nil
}

func (m *memoryRepo) FindByUsername(_ context.Context, username string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	id, ok := m.byHandle[username]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return m.users[id], nil
}

func (m *memoryRepo) FindByID(_ context.Context, id string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[id]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return user, nil
}

func newTestService(t *testing.T) (*Service, *TokenManager) {
	t.Helper()
	tokens := NewTokenManager("test-secret-that-is-at-least-32-chars-long", "test-issuer", time.Hour)
	svc, err := NewServiceWithCost(newMemoryRepo(), tokens, bcrypt.MinCost)
	if err != nil {
		t.Fatalf("NewServiceWithCost: %v", err)
	}
	return svc, tokens
}

func TestRegisterAndLogin(t *testing.T) {
	ctx := context.Background()
	svc, tokens := newTestService(t)

	regResp, err := svc.Register(ctx, RegisterRequest{
		FirstName: "  Budi ",
		LastName:  " Santoso ",
		Email:     "Budi@Domain.COM ",
		Username:  "BudiSantoso ",
		Password:  "rahasia123",
		Confirmed: "rahasia123",
	})
	if err != nil {
		t.Fatalf("Register unexpected error: %v", err)
	}

	if regResp.User.Email != "budi@domain.com" {
		t.Fatalf("expected normalized email, got %q", regResp.User.Email)
	}
	if regResp.User.Username != "budisantoso" {
		t.Fatalf("expected normalized username, got %q", regResp.User.Username)
	}
	if regResp.User.Role != RoleUser {
		t.Fatalf("expected default role %q, got %q", RoleUser, regResp.User.Role)
	}

	claims, err := tokens.Verify(regResp.Token)
	if err != nil {
		t.Fatalf("Verify token failed: %v", err)
	}
	if claims.Subject != regResp.User.ID {
		t.Fatalf("expected subject %q, got %q", regResp.User.ID, claims.Subject)
	}
	if claims.Role != RoleUser {
		t.Fatalf("expected token role %q, got %q", RoleUser, claims.Role)
	}

	// Login with email
	if _, err := svc.Login(ctx, LoginRequest{
		Identifier: "BUDI@domain.com",
		Password:   "rahasia123",
	}); err != nil {
		t.Fatalf("Login with email failed: %v", err)
	}

	// Login with username
	if _, err := svc.Login(ctx, LoginRequest{
		Identifier: "budisantoso",
		Password:   "rahasia123",
	}); err != nil {
		t.Fatalf("Login with username failed: %v", err)
	}

	// Wrong password
	if _, err := svc.Login(ctx, LoginRequest{
		Identifier: "budisantoso",
		Password:   "salahbanget",
	}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}

	// Unknown user
	if _, err := svc.Login(ctx, LoginRequest{
		Identifier: "tidakada",
		Password:   "rahasia123",
	}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for unknown user, got %v", err)
	}
}

func TestRegisterDuplicatesAndValidation(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)

	_, err := svc.Register(ctx, RegisterRequest{
		FirstName: "Budi",
		LastName:  "Santoso",
		Email:     "budi@domain.com",
		Username:  "budisantoso",
		Password:  "rahasia123",
		Confirmed: "rahasia123",
	})
	if err != nil {
		t.Fatalf("initial Register failed: %v", err)
	}

	// Duplicate email
	_, err = svc.Register(ctx, RegisterRequest{
		FirstName: "Andi",
		LastName:  "Wijaya",
		Email:     "budi@domain.com",
		Username:  "andiwijaya",
		Password:  "rahasia123",
		Confirmed: "rahasia123",
	})
	if !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("expected ErrEmailTaken, got %v", err)
	}

	// Duplicate username
	_, err = svc.Register(ctx, RegisterRequest{
		FirstName: "Andi",
		LastName:  "Wijaya",
		Email:     "andi@domain.com",
		Username:  "budisantoso",
		Password:  "rahasia123",
		Confirmed: "rahasia123",
	})
	if !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}

	// Validation failure
	_, err = svc.Register(ctx, RegisterRequest{
		FirstName: "Andi",
		LastName:  "Wijaya",
		Email:     "not-an-email",
		Username:  "a",
		Password:  "short",
		Confirmed: "different",
	})
	var vErr *ValidationError
	if !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	for _, field := range []string{"email", "username", "password", "confirmed"} {
		if _, ok := vErr.Fields[field]; !ok {
			t.Fatalf("expected validation error for field %q", field)
		}
	}
}

func TestRequireAuthMiddleware(t *testing.T) {
	tokens := NewTokenManager("test-secret-that-is-at-least-32-chars-long", "test-issuer", time.Hour)
	token, err := tokens.Generate(User{ID: "user-42", Username: "budi"})
	if err != nil {
		t.Fatalf("Generate token: %v", err)
	}

	protected := RequireAuth(tokens, "access_token")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := UserIDFromContext(r.Context())
		if !ok || id != "user-42" {
			t.Fatalf("expected user-42 in context, got %q (ok=%v)", id, ok)
		}
		w.WriteHeader(http.StatusOK)
	}))

	// No token -> 401
	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Bearer token -> 200
	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with bearer token, got %d", rec.Code)
	}

	// Cookie token -> 200
	req = httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "access_token", Value: token})
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with cookie token, got %d", rec.Code)
	}
}

func TestBootstrapAdminRoleOnRegister(t *testing.T) {
	ctx := context.Background()
	svc, tokens := newTestService(t)
	svc.SetBootstrapAdminEmails([]string{"Admin@Domain.COM"})

	adminResp, err := svc.Register(ctx, RegisterRequest{
		FirstName: "Super",
		LastName:  "Admin",
		Email:     "admin@domain.com",
		Username:  "superadmin",
		Password:  "rahasia123",
		Confirmed: "rahasia123",
	})
	if err != nil {
		t.Fatalf("Register admin failed: %v", err)
	}
	if adminResp.User.Role != RoleAdmin {
		t.Fatalf("expected role %q, got %q", RoleAdmin, adminResp.User.Role)
	}
	claims, err := tokens.Verify(adminResp.Token)
	if err != nil || claims.Role != RoleAdmin {
		t.Fatalf("expected admin claim in token, got %+v (err=%v)", claims, err)
	}
}

func TestOptionalAuthAndRequireRoleMiddleware(t *testing.T) {
	tokens := NewTokenManager("test-secret-that-is-at-least-32-chars-long", "test-issuer", time.Hour)
	adminToken, err := tokens.Generate(User{ID: "admin-1", Username: "admin", Role: RoleAdmin})
	if err != nil {
		t.Fatalf("Generate admin token: %v", err)
	}
	userToken, err := tokens.Generate(User{ID: "user-1", Username: "user", Role: RoleUser})
	if err != nil {
		t.Fatalf("Generate user token: %v", err)
	}

	liveRoles := map[string]Role{
		"admin-1": RoleAdmin,
		"user-1":  RoleUser,
	}
	resolver := func(_ context.Context, id string) (Role, error) {
		r, ok := liveRoles[id]
		if !ok {
			return "", ErrUserNotFound
		}
		return r, nil
	}

	optHandler := OptionalAuth(tokens, "access_token", resolver)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(string(UserRoleFromContext(r.Context()))))
	}))

	// No token -> guest
	rec := httptest.NewRecorder()
	optHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/access/me", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != string(RoleGuest) {
		t.Fatalf("expected 200 guest, got %d %q", rec.Code, rec.Body.String())
	}

	// Invalid token -> guest
	req := httptest.NewRequest(http.MethodGet, "/api/access/me", nil)
	req.Header.Set("Authorization", "Bearer invalid-token")
	rec = httptest.NewRecorder()
	optHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != string(RoleGuest) {
		t.Fatalf("expected 200 guest for invalid token, got %d %q", rec.Code, rec.Body.String())
	}

	// Deleted user -> guest
	deletedToken, _ := tokens.Generate(User{ID: "deleted-1", Username: "gone", Role: RoleAdmin})
	req = httptest.NewRequest(http.MethodGet, "/api/access/me", nil)
	req.Header.Set("Authorization", "Bearer "+deletedToken)
	rec = httptest.NewRecorder()
	optHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != string(RoleGuest) {
		t.Fatalf("expected 200 guest for deleted user, got %d %q", rec.Code, rec.Body.String())
	}

	adminOnly := RequireRole(tokens, "access_token", resolver, RoleAdmin)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Guest -> 401
	rec = httptest.NewRecorder()
	adminOnly.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/users", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for guest, got %d", rec.Code)
	}

	// User -> 403
	req = httptest.NewRequest(http.MethodGet, "/api/admin/users", nil)
	req.Header.Set("Authorization", "Bearer "+userToken)
	rec = httptest.NewRecorder()
	adminOnly.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for user, got %d", rec.Code)
	}

	// Admin -> 200
	req = httptest.NewRequest(http.MethodGet, "/api/admin/users", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	adminOnly.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin, got %d", rec.Code)
	}

	// Demoted admin with old JWT -> immediately 403
	liveRoles["admin-1"] = RoleUser
	req = httptest.NewRequest(http.MethodGet, "/api/admin/users", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	adminOnly.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for demoted admin, got %d", rec.Code)
	}
}
