package shortener

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type memRedirectCache struct {
	mu      sync.Mutex
	entries map[string][]byte
	gets    int
	sets    int
	dels    int
}

func newMemRedirectCache() *memRedirectCache {
	return &memRedirectCache{entries: make(map[string][]byte)}
}

func (m *memRedirectCache) Get(_ context.Context, key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gets++
	v, ok := m.entries[key]
	return v, ok
}

func (m *memRedirectCache) Set(_ context.Context, key string, value []byte, _ time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sets++
	cp := make([]byte, len(value))
	copy(cp, value)
	m.entries[key] = cp
}

func (m *memRedirectCache) Delete(_ context.Context, keys ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dels++
	for _, k := range keys {
		delete(m.entries, k)
	}
}

func TestRedirectCacheHitAndInvalidation(t *testing.T) {
	repo := newMemoryRepo()
	owner := "user-1"
	now := time.Now().UTC()
	_, err := repo.Create(context.Background(), ShortURL{
		ID:            "url-1",
		UserID:        &owner,
		Code:          "cached1",
		OriginalURL:   "https://example.com/original",
		NormalizedURL: "https://example.com/original",
		Mode:          ModeCustom,
		RedirectCode:  302,
		IsActive:      true,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
	if err != nil {
		t.Fatal(err)
	}

	svc := NewService(repo, true)
	c := newMemRedirectCache()
	keyFn := func(domainHost, code string) string {
		if domainHost == "" {
			domainHost = "default"
		}
		return "shorturl:" + domainHost + ":" + strings.ToLower(code)
	}
	svc.SetRedirectCache(c, 5*time.Minute, keyFn)

	ctx := context.Background()

	// 1st HEAD lookup -> cache miss -> populates Redis cache
	item, err := svc.ResolveForHeadWithHost(ctx, "cached1", "")
	if err != nil || item.NormalizedURL != "https://example.com/original" {
		t.Fatalf("first head lookup failed: %+v %v", item, err)
	}
	if c.sets != 1 {
		t.Fatalf("expected 1 cache set after miss, got %d", c.sets)
	}

	// 2nd HEAD lookup -> cache hit (no extra set)
	item, err = svc.ResolveForHeadWithHost(ctx, "cached1", "")
	if err != nil || item.NormalizedURL != "https://example.com/original" {
		t.Fatalf("second head lookup failed: %+v %v", item, err)
	}
	if c.sets != 1 || c.gets != 2 {
		t.Fatalf("expected cache hit without re-set, got sets=%d gets=%d", c.sets, c.gets)
	}

	// Password-protected link preserves HasPassword=true through cache serialization
	pwd := "secret123"
	if _, err := svc.UpdatePassword(ctx, owner, auth.RoleUser, "url-1", &pwd); err != nil {
		t.Fatalf("update password failed: %v", err)
	}
	if c.dels != 1 {
		t.Fatalf("expected cache invalidation on UpdatePassword, got dels=%d", c.dels)
	}
	if _, err := svc.ResolveForHeadWithHost(ctx, "cached1", ""); err != ErrPasswordRequired {
		t.Fatalf("expected ErrPasswordRequired after cache refresh, got %v", err)
	}
	// Cached hit must STILL enforce password protection
	if _, err := svc.ResolveForHeadWithHost(ctx, "cached1", ""); err != ErrPasswordRequired {
		t.Fatalf("expected cached protected link to return ErrPasswordRequired, got %v", err)
	}

	// SetActive invalidates cache
	if _, err := svc.SetActive(ctx, owner, auth.RoleUser, "url-1", false); err != nil {
		t.Fatalf("set active failed: %v", err)
	}
	if _, err := svc.ResolveForHeadWithHost(ctx, "cached1", ""); err != ErrLinkInactive {
		t.Fatalf("expected ErrLinkInactive after invalidation, got %v", err)
	}

	// UpdateRedirectCode invalidates cache
	if _, err := svc.UpdateRedirectCode(ctx, owner, auth.RoleUser, "url-1", 301); err != nil {
		t.Fatalf("update redirect code failed: %v", err)
	}
	// Delete invalidates cache
	if err := svc.Delete(ctx, owner, auth.RoleUser, "url-1"); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if _, exists := c.entries["shorturl:default:cached1"]; exists {
		t.Fatal("expected cache key deleted after Delete")
	}
}
