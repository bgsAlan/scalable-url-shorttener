package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	RefreshTokenPrefix = "rt_"
	DefaultRefreshTTL  = 7 * 24 * time.Hour
	RefreshCookieName  = "refresh_token"
	RefreshCookiePath  = "/api/auth"
)

var (
	ErrRefreshTokenInvalid = errors.New("refresh token tidak valid atau sudah kedaluwarsa")
	ErrRefreshTokenReused  = errors.New("refresh token sudah pernah digunakan; semua sesi pada perangkat ini dicabut")
)

type RefreshTokenRecord struct {
	ID             string
	UserID         string
	FamilyID       string
	TokenHash      string
	ExpiresAt      time.Time
	RevokedAt      *time.Time
	ReplacedByHash *string
	CreatedAt      time.Time
}

type RefreshTokenRepository interface {
	Create(ctx context.Context, rec RefreshTokenRecord) error
	FindByHash(ctx context.Context, tokenHash string) (RefreshTokenRecord, error)
	Rotate(ctx context.Context, oldHash string, newRec RefreshTokenRecord) (bool, error)
	RevokeByHash(ctx context.Context, tokenHash string) error
	RevokeFamily(ctx context.Context, familyID string) error
	RevokeAllForUser(ctx context.Context, userID string) error
}

type PostgresRefreshTokenRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRefreshTokenRepository(pool *pgxpool.Pool) *PostgresRefreshTokenRepository {
	return &PostgresRefreshTokenRepository{pool: pool}
}

func (r *PostgresRefreshTokenRepository) Create(ctx context.Context, rec RefreshTokenRecord) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
	`, rec.UserID, rec.FamilyID, rec.TokenHash, rec.ExpiresAt.UTC())
	if err != nil {
		return fmt.Errorf("create refresh token: %w", err)
	}
	return nil
}

func (r *PostgresRefreshTokenRepository) FindByHash(ctx context.Context, tokenHash string) (RefreshTokenRecord, error) {
	var rec RefreshTokenRecord
	err := r.pool.QueryRow(ctx, `
		SELECT id, user_id, family_id, token_hash, expires_at, revoked_at, replaced_by_hash, created_at
		FROM refresh_tokens
		WHERE token_hash = $1
	`, tokenHash).Scan(
		&rec.ID, &rec.UserID, &rec.FamilyID, &rec.TokenHash,
		&rec.ExpiresAt, &rec.RevokedAt, &rec.ReplacedByHash, &rec.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RefreshTokenRecord{}, ErrRefreshTokenInvalid
		}
		return RefreshTokenRecord{}, fmt.Errorf("find refresh token: %w", err)
	}
	return rec, nil
}

// Rotate atomically revokes oldHash (only if still active) and inserts newRec in the same family.
// Returns (false, nil) if oldHash was already revoked/expired concurrently.
func (r *PostgresRefreshTokenRepository) Rotate(ctx context.Context, oldHash string, newRec RefreshTokenRecord) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin rotate tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE refresh_tokens
		SET revoked_at = NOW(), replaced_by_hash = $2
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > NOW()
	`, oldHash, newRec.TokenHash)
	if err != nil {
		return false, fmt.Errorf("revoke old refresh token: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
	`, newRec.UserID, newRec.FamilyID, newRec.TokenHash, newRec.ExpiresAt.UTC()); err != nil {
		return false, fmt.Errorf("insert rotated refresh token: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit rotate tx: %w", err)
	}
	return true, nil
}

func (r *PostgresRefreshTokenRepository) RevokeByHash(ctx context.Context, tokenHash string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE refresh_tokens SET revoked_at = NOW()
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, tokenHash)
	return err
}

func (r *PostgresRefreshTokenRepository) RevokeFamily(ctx context.Context, familyID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE refresh_tokens SET revoked_at = NOW()
		WHERE family_id = $1 AND revoked_at IS NULL
	`, familyID)
	return err
}

func (r *PostgresRefreshTokenRepository) RevokeAllForUser(ctx context.Context, userID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE refresh_tokens SET revoked_at = NOW()
		WHERE user_id = $1 AND revoked_at IS NULL
	`, userID)
	return err
}

// GenerateRefreshToken returns an opaque random refresh token and its SHA-256 hex digest.
func GenerateRefreshToken() (raw string, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate refresh token bytes: %w", err)
	}
	raw = RefreshTokenPrefix + base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashRefreshToken(raw), nil
}

func HashRefreshToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func generateFamilyUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate family id: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

type RefreshSession struct {
	User         User
	AccessToken  string
	RefreshToken string
	RefreshTTL   time.Duration
}

// RefreshService manages opaque refresh token issuance, rotation, reuse detection, and revocation.
type RefreshService struct {
	repo     RefreshTokenRepository
	userRepo Repository
	tokens   *TokenManager
	ttl      time.Duration
}

func NewRefreshService(repo RefreshTokenRepository, userRepo Repository, tokens *TokenManager, ttl time.Duration) *RefreshService {
	if ttl <= 0 {
		ttl = DefaultRefreshTTL
	}
	return &RefreshService{
		repo:     repo,
		userRepo: userRepo,
		tokens:   tokens,
		ttl:      ttl,
	}
}

func (s *RefreshService) TTL() time.Duration {
	return s.ttl
}

func (s *RefreshService) Issue(ctx context.Context, userID string) (string, error) {
	familyID, err := generateFamilyUUID()
	if err != nil {
		return "", err
	}
	raw, hash, err := GenerateRefreshToken()
	if err != nil {
		return "", err
	}
	if err := s.repo.Create(ctx, RefreshTokenRecord{
		UserID:    userID,
		FamilyID:  familyID,
		TokenHash: hash,
		ExpiresAt: time.Now().UTC().Add(s.ttl),
	}); err != nil {
		return "", err
	}
	return raw, nil
}

// Rotate validates rawToken, rotates it atomically, and revokes the entire token family if reuse is detected.
func (s *RefreshService) Rotate(ctx context.Context, rawToken string) (RefreshSession, error) {
	trimmed := strings.TrimSpace(rawToken)
	if !strings.HasPrefix(trimmed, RefreshTokenPrefix) {
		return RefreshSession{}, ErrRefreshTokenInvalid
	}

	oldHash := HashRefreshToken(trimmed)
	rec, err := s.repo.FindByHash(ctx, oldHash)
	if err != nil {
		return RefreshSession{}, err
	}

	// Reuse detection: presenting an already-revoked token compromises the entire session family.
	if rec.RevokedAt != nil {
		_ = s.repo.RevokeFamily(ctx, rec.FamilyID)
		return RefreshSession{}, ErrRefreshTokenReused
	}

	if !rec.ExpiresAt.After(time.Now().UTC()) {
		_ = s.repo.RevokeByHash(ctx, oldHash)
		return RefreshSession{}, ErrRefreshTokenInvalid
	}

	user, err := s.userRepo.FindByID(ctx, rec.UserID)
	if err != nil {
		_ = s.repo.RevokeFamily(ctx, rec.FamilyID)
		return RefreshSession{}, ErrRefreshTokenInvalid
	}
	if user.IsSuspended {
		_ = s.repo.RevokeAllForUser(ctx, user.ID)
		return RefreshSession{}, ErrUserSuspended
	}

	newRaw, newHash, err := GenerateRefreshToken()
	if err != nil {
		return RefreshSession{}, err
	}

	rotated, err := s.repo.Rotate(ctx, oldHash, RefreshTokenRecord{
		UserID:    rec.UserID,
		FamilyID:  rec.FamilyID,
		TokenHash: newHash,
		ExpiresAt: time.Now().UTC().Add(s.ttl),
	})
	if err != nil {
		return RefreshSession{}, err
	}
	if !rotated {
		_ = s.repo.RevokeFamily(ctx, rec.FamilyID)
		return RefreshSession{}, ErrRefreshTokenReused
	}

	accessToken, err := s.tokens.Generate(user)
	if err != nil {
		return RefreshSession{}, fmt.Errorf("generate access token: %w", err)
	}

	return RefreshSession{
		User:         user,
		AccessToken:  accessToken,
		RefreshToken: newRaw,
		RefreshTTL:   s.ttl,
	}, nil
}

func (s *RefreshService) Revoke(ctx context.Context, rawToken string) {
	trimmed := strings.TrimSpace(rawToken)
	if !strings.HasPrefix(trimmed, RefreshTokenPrefix) {
		return
	}
	_ = s.repo.RevokeByHash(ctx, HashRefreshToken(trimmed))
}
