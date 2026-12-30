package admin

import (
	"context"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type memUserAdminRepo struct {
	users map[string]auth.User
}

func (m *memUserAdminRepo) ListUsers(_ context.Context, _, _, _ string) ([]auth.User, AdminUserSummary, error) {
	out := make([]auth.User, 0, len(m.users))
	var s AdminUserSummary
	for _, u := range m.users {
		out = append(out, u)
		s.Total++
		if u.IsSuspended {
			s.Suspended++
		} else {
			s.Active++
		}
		if u.Role == auth.RoleAdmin {
			s.Admins++
		}
	}
	return out, s, nil
}

func (m *memUserAdminRepo) GetUserStatus(_ context.Context, id string) (auth.Role, bool, error) {
	u, ok := m.users[id]
	if !ok {
		return "", false, auth.ErrUserNotFound
	}
	return u.Role, u.IsSuspended, nil
}

func (m *memUserAdminRepo) SuspendUser(_ context.Context, targetID, _, reason string) (auth.User, error) {
	u, ok := m.users[targetID]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}
	now := time.Now().UTC()
	u.IsSuspended = true
	u.SuspendedAt = &now
	u.SuspendedReason = reason
	m.users[targetID] = u
	return u, nil
}

func (m *memUserAdminRepo) RestoreUser(_ context.Context, targetID string) (auth.User, error) {
	u, ok := m.users[targetID]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}
	u.IsSuspended = false
	u.SuspendedAt = nil
	u.SuspendedReason = ""
	m.users[targetID] = u
	return u, nil
}

func TestUserSuspendAndRestore(t *testing.T) {
	repo := &memUserAdminRepo{
		users: map[string]auth.User{
			"admin-1": {ID: "admin-1", Username: "admin", Role: auth.RoleAdmin},
			"user-1":  {ID: "user-1", Username: "spammer", Role: auth.RoleUser},
		},
	}
	svc := NewUserAdminService(repo)
	var recordedAction string
	svc.SetAuditRecorder(func(_ context.Context, _ string, _ auth.Role, action, _, _ string, _ map[string]any, _ string) {
		recordedAction = action
	})

	// Self suspend blocked
	if _, err := svc.Suspend(context.Background(), "admin-1", auth.RoleAdmin, "admin-1", "oops", "1.2.3.4"); err != ErrSelfSuspend {
		t.Fatalf("expected ErrSelfSuspend, got %v", err)
	}

	// Suspend user
	u, err := svc.Suspend(context.Background(), "admin-1", auth.RoleAdmin, "user-1", "phishing links", "1.2.3.4")
	if err != nil {
		t.Fatalf("suspend failed: %v", err)
	}
	if !u.IsSuspended || u.SuspendedReason != "phishing links" || recordedAction != "user.suspend" {
		t.Fatalf("unexpected suspend result: %+v action=%s", u, recordedAction)
	}

	// Restore user
	r, err := svc.Restore(context.Background(), "admin-1", auth.RoleAdmin, "user-1", "1.2.3.4")
	if err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if r.IsSuspended || recordedAction != "user.restore" {
		t.Fatalf("unexpected restore result: %+v action=%s", r, recordedAction)
	}
}
