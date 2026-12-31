package admin

import (
	"context"
	"testing"

	"scalable-url-shortener/backend/internal/auth"
)

type memLinkModRepo struct {
	links map[string]ModeratedLink
}

func (m *memLinkModRepo) ListLinks(_ context.Context, _, _ string, _, _ int) ([]ModeratedLink, int, ModerationSummary, error) {
	out := make([]ModeratedLink, 0, len(m.links))
	var s ModerationSummary
	for _, l := range m.links {
		out = append(out, l)
		s.Total++
		if l.IsBlocked {
			s.Blocked++
		} else if l.IsActive {
			s.Active++
		}
	}
	return out, len(out), s, nil
}

func (m *memLinkModRepo) BlockLink(_ context.Context, id, _, reason string) (ModeratedLink, error) {
	l, ok := m.links[id]
	if !ok {
		return ModeratedLink{}, ErrLinkNotFound
	}
	l.IsBlocked = true
	l.BlockedReason = reason
	m.links[id] = l
	return l, nil
}

func (m *memLinkModRepo) UnblockLink(_ context.Context, id string) (ModeratedLink, error) {
	l, ok := m.links[id]
	if !ok {
		return ModeratedLink{}, ErrLinkNotFound
	}
	l.IsBlocked = false
	l.BlockedReason = ""
	m.links[id] = l
	return l, nil
}

func (m *memLinkModRepo) DeleteLink(_ context.Context, id string) (string, string, error) {
	l, ok := m.links[id]
	if !ok {
		return "", "", ErrLinkNotFound
	}
	delete(m.links, id)
	return l.Code, l.Domain, nil
}

func TestLinkModerationFlow(t *testing.T) {
	repo := &memLinkModRepo{
		links: map[string]ModeratedLink{
			"l1": {ID: "l1", Code: "bad123", Domain: "go.example.com", OriginalURL: "http://evil.example", IsActive: true},
		},
	}
	svc := NewLinkModerationService(repo)
	var actions []string
	var invalidated []string
	svc.SetAuditRecorder(func(_ context.Context, _ string, _ auth.Role, action, _, _ string, _ map[string]any, _ string) {
		actions = append(actions, action)
	})
	svc.SetCacheInvalidator(func(_ context.Context, domain, code string) {
		invalidated = append(invalidated, domain+":"+code)
	})

	blocked, err := svc.Block(context.Background(), "admin-1", auth.RoleAdmin, "l1", "malware", "1.2.3.4")
	if err != nil || !blocked.IsBlocked {
		t.Fatalf("block failed: %+v %v", blocked, err)
	}
	unblocked, err := svc.Unblock(context.Background(), "admin-1", auth.RoleAdmin, "l1", "1.2.3.4")
	if err != nil || unblocked.IsBlocked {
		t.Fatalf("unblock failed: %+v %v", unblocked, err)
	}
	if err := svc.Remove(context.Background(), "admin-1", auth.RoleAdmin, "l1", "1.2.3.4"); err != nil {
		t.Fatalf("remove failed: %v", err)
	}
	if len(actions) != 3 || actions[0] != "link.block" || actions[1] != "link.unblock" || actions[2] != "link.remove" {
		t.Fatalf("unexpected audit actions: %+v", actions)
	}
	if len(invalidated) != 3 || invalidated[0] != "go.example.com:bad123" {
		t.Fatalf("expected cache invalidation on block/unblock/remove, got %+v", invalidated)
	}
}
