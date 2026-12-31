package developer

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type memAPIKeyRepo struct {
	keys map[string]APIKey
	seq  int
}

func newMemAPIKeyRepo() *memAPIKeyRepo {
	return &memAPIKeyRepo{keys: make(map[string]APIKey)}
}

func (m *memAPIKeyRepo) Create(_ context.Context, k APIKey) (APIKey, error) {
	m.seq++
	k.ID = fmt.Sprintf("key-%d", m.seq)
	k.CreatedAt = time.Now().UTC()
	k.IsActive = true
	m.keys[k.ID] = k
	return k, nil
}

func (m *memAPIKeyRepo) ListByUser(_ context.Context, userID string) ([]APIKey, error) {
	out := make([]APIKey, 0)
	for _, k := range m.keys {
		if k.UserID == userID {
			out = append(out, k)
		}
	}
	return out, nil
}

func (m *memAPIKeyRepo) ListAll(_ context.Context) ([]APIKey, error) {
	out := make([]APIKey, 0, len(m.keys))
	for _, k := range m.keys {
		out = append(out, k)
	}
	return out, nil
}

func (m *memAPIKeyRepo) FindByID(_ context.Context, id string) (APIKey, error) {
	k, ok := m.keys[id]
	if !ok {
		return APIKey{}, ErrAPIKeyNotFound
	}
	return k, nil
}

func (m *memAPIKeyRepo) FindByHash(_ context.Context, hash string) (APIKey, error) {
	for _, k := range m.keys {
		if k.KeyHash == hash {
			return k, nil
		}
	}
	return APIKey{}, ErrAPIKeyNotFound
}

func (m *memAPIKeyRepo) Revoke(_ context.Context, id string) (APIKey, error) {
	k, ok := m.keys[id]
	if !ok {
		return APIKey{}, ErrAPIKeyNotFound
	}
	now := time.Now().UTC()
	k.RevokedAt = &now
	k.IsActive = false
	m.keys[id] = k
	return k, nil
}

func (m *memAPIKeyRepo) CountActiveByUser(_ context.Context, userID string) (int, error) {
	n := 0
	for _, k := range m.keys {
		if k.UserID == userID && k.RevokedAt == nil {
			n++
		}
	}
	return n, nil
}

func (m *memAPIKeyRepo) IncrementUsage(_ context.Context, id string) error {
	k, ok := m.keys[id]
	if !ok {
		return ErrAPIKeyNotFound
	}
	k.RequestsCount++
	now := time.Now().UTC()
	k.LastUsedAt = &now
	m.keys[id] = k
	return nil
}

func TestAPIKeyLifecycle(t *testing.T) {
	repo := newMemAPIKeyRepo()
	svc := NewAPIKeyService(repo)
	ctx := context.Background()

	// Generate key
	resp, err := svc.Generate(ctx, "user-1", auth.RoleUser, CreateAPIKeyRequest{
		Name:   "CI Integration",
		Scopes: []string{ScopeLinksRead, ScopeLinksWrite},
	})
	if err != nil {
		t.Fatalf("generate failed: %v", err)
	}
	if !strings.HasPrefix(resp.RawKey, APIKeyPrefix) {
		t.Fatalf("expected prefix %q, got %q", APIKeyPrefix, resp.RawKey)
	}
	if resp.APIKey.KeyHash != HashAPIKey(resp.RawKey) {
		t.Fatalf("hash mismatch")
	}

	// Authenticate succeeds
	authed, err := svc.AuthenticateKey(ctx, resp.RawKey)
	if err != nil {
		t.Fatalf("authenticate failed: %v", err)
	}
	if authed.ID != resp.APIKey.ID || !authed.HasScope(ScopeLinksWrite) || authed.HasScope(ScopeAnalyticsRead) {
		t.Fatalf("unexpected authenticated key scopes: %+v", authed.Scopes)
	}

	// Non-owner cannot revoke
	if _, err := svc.Revoke(ctx, "user-2", auth.RoleUser, resp.APIKey.ID); err != ErrAPIKeyForbidden {
		t.Fatalf("expected forbidden, got %v", err)
	}

	// Owner can revoke
	revoked, err := svc.Revoke(ctx, "user-1", auth.RoleUser, resp.APIKey.ID)
	if err != nil {
		t.Fatalf("revoke failed: %v", err)
	}
	if revoked.IsActive || revoked.RevokedAt == nil {
		t.Fatalf("expected revoked key")
	}

	// Revoked key fails authentication
	if _, err := svc.AuthenticateKey(ctx, resp.RawKey); err != ErrAPIKeyRevoked {
		t.Fatalf("expected ErrAPIKeyRevoked, got %v", err)
	}
}

func TestAPIKeyRoleLimitCaps(t *testing.T) {
	repo := newMemAPIKeyRepo()
	svc := NewAPIKeyService(repo)
	ctx := context.Background()

	// Regular user can lower limit for staging/testing keys.
	resp, err := svc.Generate(ctx, "user-1", auth.RoleUser, CreateAPIKeyRequest{
		Name:            "Staging Key",
		RateLimitPerMin: 15,
		DailyQuota:      200,
	})
	if err != nil {
		t.Fatalf("expected user lower limit to succeed, got %v", err)
	}
	if resp.APIKey.RateLimitPerMin != 15 || resp.APIKey.DailyQuota != 200 {
		t.Fatalf("unexpected limits: %d / %d", resp.APIKey.RateLimitPerMin, resp.APIKey.DailyQuota)
	}

	// Regular user cannot exceed DefaultRateLimitMin.
	if _, err := svc.Generate(ctx, "user-1", auth.RoleUser, CreateAPIKeyRequest{
		Name:            "Too Fast",
		RateLimitPerMin: DefaultRateLimitMin + 1,
	}); err == nil {
		t.Fatal("expected user rate limit above ceiling to fail")
	}

	// Regular user cannot exceed DefaultDailyQuota.
	if _, err := svc.Generate(ctx, "user-1", auth.RoleUser, CreateAPIKeyRequest{
		Name:       "Too Big",
		DailyQuota: DefaultDailyQuota + 1,
	}); err == nil {
		t.Fatal("expected user daily quota above ceiling to fail")
	}

	// Admin can set limits above regular user ceiling (within MaxRateLimitMin / MaxDailyQuota).
	adminResp, err := svc.Generate(ctx, "admin-1", auth.RoleAdmin, CreateAPIKeyRequest{
		Name:            "Admin High Throughput",
		RateLimitPerMin: 500,
		DailyQuota:      50000,
	})
	if err != nil {
		t.Fatalf("expected admin higher limit to succeed, got %v", err)
	}
	if adminResp.APIKey.RateLimitPerMin != 500 || adminResp.APIKey.DailyQuota != 50000 {
		t.Fatalf("unexpected admin limits: %d / %d", adminResp.APIKey.RateLimitPerMin, adminResp.APIKey.DailyQuota)
	}

	// Even admin cannot exceed global hard max.
	if _, err := svc.Generate(ctx, "admin-1", auth.RoleAdmin, CreateAPIKeyRequest{
		Name:            "Over Max",
		RateLimitPerMin: MaxRateLimitMin + 1,
	}); err == nil {
		t.Fatal("expected admin rate limit above global max to fail")
	}
}
