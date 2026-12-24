package access

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

func (m *memoryRepo) GetRoleByID(_ context.Context, id string) (auth.Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return "", auth.ErrUserNotFound
	}
	return u.Role, nil
}

func (m *memoryRepo) FindUserByID(_ context.Context, id string) (auth.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}
	return u, nil
}

func (m *memoryRepo) ListUsers(_ context.Context, search string, roleFilter string) ([]auth.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(search))
	out := make([]auth.User, 0)
	for _, u := range m.users {
		if roleFilter != "" && string(u.Role) != roleFilter {
			continue
		}
		if q != "" {
			haystack := strings.ToLower(u.FirstName + " " + u.LastName + " " + u.Email + " " + u.Username)
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		out = append(out, u)
	}
	return out, nil
}

func (m *memoryRepo) CountByRole(_ context.Context) (UserSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var s UserSummary
	for _, u := range m.users {
		s.Total++
		if u.Role == auth.RoleAdmin {
			s.Admins++
		} else {
			s.Users++
		}
	}
	return s, nil
}

func (m *memoryRepo) UpdateUserRole(_ context.Context, targetID string, newRole auth.Role) (auth.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[targetID]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}
	if u.Role == auth.RoleAdmin && newRole != auth.RoleAdmin {
		admins := 0
		for _, other := range m.users {
			if other.Role == auth.RoleAdmin {
				admins++
			}
		}
		if admins <= 1 {
			return auth.User{}, ErrLastAdmin
		}
	}
	u.Role = newRole
	u.UpdatedAt = time.Now().UTC()
	m.users[targetID] = u
	return u, nil
}

func (m *memoryRepo) DeleteUser(_ context.Context, targetID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[targetID]
	if !ok {
		return auth.ErrUserNotFound
	}
	if u.Role == auth.RoleAdmin {
		admins := 0
		for _, other := range m.users {
			if other.Role == auth.RoleAdmin {
				admins++
			}
		}
		if admins <= 1 {
			return ErrLastAdmin
		}
	}
	delete(m.users, targetID)
	return nil
}

func (m *memoryRepo) PromoteEmailsToAdmin(_ context.Context, emails []string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for id, u := range m.users {
		for _, email := range emails {
			if u.Email == strings.ToLower(strings.TrimSpace(email)) && u.Role != auth.RoleAdmin {
				u.Role = auth.RoleAdmin
				m.users[id] = u
				count++
			}
		}
	}
	return count, nil
}

func seedUser(id, first, last, email, username string, role auth.Role) auth.User {
	now := time.Now().UTC()
	return auth.User{
		ID:        id,
		FirstName: first,
		LastName:  last,
		Email:     email,
		Username:  username,
		Role:      role,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func newTestEnv(users ...auth.User) (*memoryRepo, *Service, *auth.TokenManager, *Handler) {
	repo := newMemoryRepo(users...)
	tokens := auth.NewTokenManager("test-secret-that-is-at-least-32-chars-long", "test-issuer", time.Hour)
	svc := NewService(repo)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewHandler(svc, logger)
	return repo, svc, tokens, handler
}

func TestAccessOverviewRoles(t *testing.T) {
	ctx := context.Background()
	admin := seedUser("admin-1", "Super", "Admin", "admin@domain.com", "admin", auth.RoleAdmin)
	user := seedUser("user-1", "Budi", "Santoso", "budi@domain.com", "budi", auth.RoleUser)
	_, svc, _, _ := newTestEnv(admin, user)

	// Guest
	guestView, err := svc.GetOverview(ctx, "", auth.RoleGuest)
	if err != nil {
		t.Fatalf("GetOverview guest: %v", err)
	}
	if guestView.Authenticated || guestView.Role != auth.RoleGuest || len(guestView.Roles) != 3 {
		t.Fatalf("unexpected guest overview: %+v", guestView)
	}

	// User
	userView, err := svc.GetOverview(ctx, user.ID, auth.RoleUser)
	if err != nil {
		t.Fatalf("GetOverview user: %v", err)
	}
	if !userView.Authenticated || userView.Role != auth.RoleUser || userView.User == nil {
		t.Fatalf("unexpected user overview: %+v", userView)
	}

	// Admin
	adminView, err := svc.GetOverview(ctx, admin.ID, auth.RoleAdmin)
	if err != nil {
		t.Fatalf("GetOverview admin: %v", err)
	}
	if !adminView.Authenticated || adminView.Role != auth.RoleAdmin {
		t.Fatalf("unexpected admin overview: %+v", adminView)
	}
}

func TestUpdateRoleAndDeleteGuards(t *testing.T) {
	ctx := context.Background()
	admin := seedUser("admin-1", "Super", "Admin", "admin@domain.com", "admin", auth.RoleAdmin)
	user := seedUser("user-1", "Budi", "Santoso", "budi@domain.com", "budi", auth.RoleUser)
	_, svc, _, _ := newTestEnv(admin, user)

	// Reject guest as account role
	if _, err := svc.UpdateUserRole(ctx, admin.ID, user.ID, "guest"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("expected ErrInvalidRole for guest, got %v", err)
	}

	// Self role change forbidden
	if _, err := svc.UpdateUserRole(ctx, admin.ID, admin.ID, "user"); !errors.Is(err, ErrSelfRoleChange) {
		t.Fatalf("expected ErrSelfRoleChange, got %v", err)
	}

	// Self delete forbidden
	if err := svc.DeleteUser(ctx, admin.ID, admin.ID); !errors.Is(err, ErrSelfDelete) {
		t.Fatalf("expected ErrSelfDelete, got %v", err)
	}

	// Last admin cannot be demoted or deleted even by another actor ID
	if _, err := svc.UpdateUserRole(ctx, "other-admin", admin.ID, "user"); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin on demote, got %v", err)
	}
	if err := svc.DeleteUser(ctx, "other-admin", admin.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin on delete, got %v", err)
	}

	// Promote user -> admin
	promoted, err := svc.UpdateUserRole(ctx, admin.ID, user.ID, "admin")
	if err != nil {
		t.Fatalf("promote user failed: %v", err)
	}
	if promoted.Role != auth.RoleAdmin {
		t.Fatalf("expected admin role, got %q", promoted.Role)
	}

	// Now demoting one admin succeeds because 2 admins exist
	demoted, err := svc.UpdateUserRole(ctx, user.ID, admin.ID, "user")
	if err != nil {
		t.Fatalf("demote admin failed: %v", err)
	}
	if demoted.Role != auth.RoleUser {
		t.Fatalf("expected user role, got %q", demoted.Role)
	}

	// Delete regular user succeeds
	if err := svc.DeleteUser(ctx, user.ID, admin.ID); err != nil {
		t.Fatalf("delete user failed: %v", err)
	}
}

func TestAccessManagementHTTP(t *testing.T) {
	admin := seedUser("admin-1", "Super", "Admin", "admin@domain.com", "admin", auth.RoleAdmin)
	user := seedUser("user-1", "Budi", "Santoso", "budi@domain.com", "budi", auth.RoleUser)
	_, svc, tokens, handler := newTestEnv(admin, user)

	adminToken, _ := tokens.Generate(admin)
	userToken, _ := tokens.Generate(user)

	optionalAuth := auth.OptionalAuth(tokens, "access_token", svc.ResolveRole)
	requireAdmin := auth.RequireRole(tokens, "access_token", svc.ResolveRole, auth.RoleAdmin)

	mux := http.NewServeMux()
	mux.Handle("GET /api/access/me", optionalAuth(http.HandlerFunc(handler.Overview)))
	mux.Handle("GET /api/admin/users", requireAdmin(http.HandlerFunc(handler.ListUsers)))
	mux.Handle("PUT /api/admin/users/{id}/role", requireAdmin(http.HandlerFunc(handler.UpdateUserRole)))
	mux.Handle("DELETE /api/admin/users/{id}", requireAdmin(http.HandlerFunc(handler.DeleteUser)))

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

	// Guest can read /api/access/me
	rec := doReq(http.MethodGet, "/api/access/me", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for guest overview, got %d", rec.Code)
	}
	var overview AccessOverviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode guest overview: %v", err)
	}
	if overview.Role != auth.RoleGuest || overview.Authenticated {
		t.Fatalf("expected guest overview, got %+v", overview)
	}

	// Guest cannot access admin list -> 401
	if rec := doReq(http.MethodGet, "/api/admin/users", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for guest admin list, got %d", rec.Code)
	}

	// User cannot access admin routes -> 403
	if rec := doReq(http.MethodGet, "/api/admin/users", userToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for user admin list, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPut, "/api/admin/users/admin-1/role", userToken, UpdateRoleRequest{Role: "user"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for user role update, got %d", rec.Code)
	}

	// Admin can list and filter users
	rec = doReq(http.MethodGet, "/api/admin/users?search=budi&role=user", adminToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin list, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp ListUsersResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list users: %v", err)
	}
	if len(listResp.Users) != 1 || listResp.Users[0].ID != "user-1" || listResp.Summary.Total != 2 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// Admin can promote user -> admin
	rec = doReq(http.MethodPut, "/api/admin/users/user-1/role", adminToken, UpdateRoleRequest{Role: "admin"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on promote, got %d: %s", rec.Code, rec.Body.String())
	}

	// Promoted user's existing JWT immediately gains admin access (live DB role check)
	if rec := doReq(http.MethodGet, "/api/admin/users", userToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for newly promoted admin, got %d", rec.Code)
	}

	// Admin cannot change own role -> 409
	if rec := doReq(http.MethodPut, "/api/admin/users/admin-1/role", adminToken, UpdateRoleRequest{Role: "user"}); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on self role change, got %d", rec.Code)
	}

	// Admin can demote user back and delete them
	if rec := doReq(http.MethodPut, "/api/admin/users/user-1/role", adminToken, UpdateRoleRequest{Role: "user"}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on demote, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/admin/users", userToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 immediately after demote, got %d", rec.Code)
	}
	if rec := doReq(http.MethodDelete, "/api/admin/users/user-1", adminToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete user, got %d: %s", rec.Code, rec.Body.String())
	}
}
