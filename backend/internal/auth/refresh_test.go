package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

type memRefreshRepo struct {
	tokens map[string]RefreshTokenRecord
}

func newMemRefreshRepo() *memRefreshRepo {
	return &memRefreshRepo{tokens: make(map[string]RefreshTokenRecord)}
}

func (m *memRefreshRepo) Create(_ context.Context, rec RefreshTokenRecord) error {
	m.tokens[rec.TokenHash] = rec
	return nil
}

func (m *memRefreshRepo) FindByHash(_ context.Context, tokenHash string) (RefreshTokenRecord, error) {
	rec, ok := m.tokens[tokenHash]
	if !ok {
		return RefreshTokenRecord{}, ErrRefreshTokenInvalid
	}
	return rec, nil
}

func (m *memRefreshRepo) Rotate(_ context.Context, oldHash string, newRec RefreshTokenRecord) (bool, error) {
	rec, ok := m.tokens[oldHash]
	if !ok || rec.RevokedAt != nil || !rec.ExpiresAt.After(time.Now().UTC()) {
		return false, nil
	}
	now := time.Now().UTC()
	rec.RevokedAt = &now
	rec.ReplacedByHash = &newRec.TokenHash
	m.tokens[oldHash] = rec
	m.tokens[newRec.TokenHash] = newRec
	return true, nil
}

func (m *memRefreshRepo) RevokeByHash(_ context.Context, tokenHash string) error {
	if rec, ok := m.tokens[tokenHash]; ok && rec.RevokedAt == nil {
		now := time.Now().UTC()
		rec.RevokedAt = &now
		m.tokens[tokenHash] = rec
	}
	return nil
}

func (m *memRefreshRepo) RevokeFamily(_ context.Context, familyID string) error {
	now := time.Now().UTC()
	for h, rec := range m.tokens {
		if rec.FamilyID == familyID && rec.RevokedAt == nil {
			rec.RevokedAt = &now
			m.tokens[h] = rec
		}
	}
	return nil
}

func (m *memRefreshRepo) RevokeAllForUser(_ context.Context, userID string) error {
	now := time.Now().UTC()
	for h, rec := range m.tokens {
		if rec.UserID == userID && rec.RevokedAt == nil {
			rec.RevokedAt = &now
			m.tokens[h] = rec
		}
	}
	return nil
}

func TestRefreshTokenRotationAndReuseDetection(t *testing.T) {
	ctx := context.Background()
	userRepo := newMemoryRepo()
	user, err := userRepo.CreateUser(ctx, User{
		FirstName:    "Alice",
		LastName:     "Dev",
		Email:        "alice@example.com",
		Username:     "alicedev",
		Role:         RoleUser,
		PasswordHash: "hashed",
	})
	if err != nil {
		t.Fatal(err)
	}

	tm := NewTokenManager("super-secret-key-at-least-32-characters-long", "test", time.Hour)
	refreshRepo := newMemRefreshRepo()
	svc := NewRefreshService(refreshRepo, userRepo, tm, 24*time.Hour)

	// Issue initial token
	t1, err := svc.Issue(ctx, user.ID)
	if err != nil {
		t.Fatalf("issue failed: %v", err)
	}

	// Rotate t1 -> t2
	sess, err := svc.Rotate(ctx, t1)
	if err != nil {
		t.Fatalf("rotate t1 failed: %v", err)
	}
	if sess.RefreshToken == t1 || sess.AccessToken == "" {
		t.Fatal("expected distinct rotated refresh token and non-empty access token")
	}

	// Reuse old t1 -> detected and entire family revoked (including t2!)
	if _, err := svc.Rotate(ctx, t1); !errors.Is(err, ErrRefreshTokenReused) {
		t.Fatalf("expected ErrRefreshTokenReused, got %v", err)
	}
	if _, err := svc.Rotate(ctx, sess.RefreshToken); !errors.Is(err, ErrRefreshTokenReused) {
		t.Fatalf("expected rotated sibling t2 to be revoked after reuse, got %v", err)
	}

	// Logout revokes active token
	t3, err := svc.Issue(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Revoke(ctx, t3)
	if _, err := svc.Rotate(ctx, t3); !errors.Is(err, ErrRefreshTokenReused) {
		t.Fatalf("expected revoked token after logout to fail, got %v", err)
	}
}

func TestAccessJWTIncludesUniqueJTI(t *testing.T) {
	tm := NewTokenManager("super-secret-key-at-least-32-characters-long", "test", time.Hour)
	u := User{ID: "u-1", Username: "alice", Role: RoleUser}
	tok1, _ := tm.Generate(u)
	tok2, _ := tm.Generate(u)
	c1, err := tm.Verify(tok1)
	if err != nil || c1.ID == "" {
		t.Fatalf("expected non-empty jti on jwt, got %+v err=%v", c1, err)
	}
	c2, err := tm.Verify(tok2)
	if err != nil || c2.ID == "" || c1.ID == c2.ID {
		t.Fatalf("expected unique jti per jwt, got %q and %q", c1.ID, c2.ID)
	}
}
