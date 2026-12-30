package developer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresAPIKeyRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresAPIKeyRepository(pool *pgxpool.Pool) *PostgresAPIKeyRepository {
	return &PostgresAPIKeyRepository{pool: pool}
}

func computeKeyActive(k APIKey, now time.Time) bool {
	if k.RevokedAt != nil {
		return false
	}
	if k.ExpiresAt != nil && !k.ExpiresAt.After(now) {
		return false
	}
	return true
}

func (r *PostgresAPIKeyRepository) Create(ctx context.Context, key APIKey) (APIKey, error) {
	const query = `
		INSERT INTO api_keys (
			user_id, name, key_prefix, key_hash, scopes, rate_limit_per_min, daily_quota, expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, user_id, name, key_prefix, key_hash, scopes, rate_limit_per_min, daily_quota, requests_count, last_used_at, expires_at, revoked_at, created_at
	`
	var out APIKey
	err := r.pool.QueryRow(
		ctx,
		query,
		key.UserID,
		key.Name,
		key.KeyPrefix,
		key.KeyHash,
		key.Scopes,
		key.RateLimitPerMin,
		key.DailyQuota,
		key.ExpiresAt,
	).Scan(
		&out.ID,
		&out.UserID,
		&out.Name,
		&out.KeyPrefix,
		&out.KeyHash,
		&out.Scopes,
		&out.RateLimitPerMin,
		&out.DailyQuota,
		&out.RequestsCount,
		&out.LastUsedAt,
		&out.ExpiresAt,
		&out.RevokedAt,
		&out.CreatedAt,
	)
	if err != nil {
		return APIKey{}, fmt.Errorf("insert api key: %w", err)
	}
	out.IsActive = computeKeyActive(out, time.Now().UTC())
	return out, nil
}

func (r *PostgresAPIKeyRepository) ListByUser(ctx context.Context, userID string) ([]APIKey, error) {
	const query = `
		SELECT id, user_id, name, key_prefix, key_hash, scopes, rate_limit_per_min, daily_quota, requests_count, last_used_at, expires_at, revoked_at, created_at
		FROM api_keys
		WHERE user_id = $1
		ORDER BY created_at DESC
	`
	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	out := make([]APIKey, 0)
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(
			&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &k.KeyHash, &k.Scopes,
			&k.RateLimitPerMin, &k.DailyQuota, &k.RequestsCount,
			&k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt, &k.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan api key: %w", err)
		}
		k.IsActive = computeKeyActive(k, now)
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *PostgresAPIKeyRepository) ListAll(ctx context.Context) ([]APIKey, error) {
	const query = `
		SELECT k.id, k.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
		       k.name, k.key_prefix, k.key_hash, k.scopes, k.rate_limit_per_min,
		       k.daily_quota, k.requests_count, k.last_used_at, k.expires_at, k.revoked_at, k.created_at
		FROM api_keys k
		LEFT JOIN users u ON u.id = k.user_id
		ORDER BY k.created_at DESC
	`
	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list all api keys: %w", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	out := make([]APIKey, 0)
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(
			&k.ID, &k.UserID, &k.OwnerEmail, &k.OwnerUsername,
			&k.Name, &k.KeyPrefix, &k.KeyHash, &k.Scopes,
			&k.RateLimitPerMin, &k.DailyQuota, &k.RequestsCount,
			&k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt, &k.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan api key: %w", err)
		}
		k.IsActive = computeKeyActive(k, now)
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *PostgresAPIKeyRepository) FindByID(ctx context.Context, id string) (APIKey, error) {
	const query = `
		SELECT id, user_id, name, key_prefix, key_hash, scopes, rate_limit_per_min, daily_quota, requests_count, last_used_at, expires_at, revoked_at, created_at
		FROM api_keys
		WHERE id = $1
	`
	var k APIKey
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &k.KeyHash, &k.Scopes,
		&k.RateLimitPerMin, &k.DailyQuota, &k.RequestsCount,
		&k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt, &k.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return APIKey{}, ErrAPIKeyNotFound
		}
		return APIKey{}, fmt.Errorf("find api key by id: %w", err)
	}
	k.IsActive = computeKeyActive(k, time.Now().UTC())
	return k, nil
}

func (r *PostgresAPIKeyRepository) FindByHash(ctx context.Context, hash string) (APIKey, error) {
	const query = `
		SELECT id, user_id, name, key_prefix, key_hash, scopes, rate_limit_per_min, daily_quota, requests_count, last_used_at, expires_at, revoked_at, created_at
		FROM api_keys
		WHERE key_hash = $1
	`
	var k APIKey
	err := r.pool.QueryRow(ctx, query, hash).Scan(
		&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &k.KeyHash, &k.Scopes,
		&k.RateLimitPerMin, &k.DailyQuota, &k.RequestsCount,
		&k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt, &k.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return APIKey{}, ErrAPIKeyNotFound
		}
		return APIKey{}, fmt.Errorf("find api key by hash: %w", err)
	}
	k.IsActive = computeKeyActive(k, time.Now().UTC())
	return k, nil
}

func (r *PostgresAPIKeyRepository) Revoke(ctx context.Context, id string) (APIKey, error) {
	const query = `
		UPDATE api_keys
		SET revoked_at = NOW()
		WHERE id = $1
		RETURNING id, user_id, name, key_prefix, key_hash, scopes, rate_limit_per_min, daily_quota, requests_count, last_used_at, expires_at, revoked_at, created_at
	`
	var k APIKey
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &k.KeyHash, &k.Scopes,
		&k.RateLimitPerMin, &k.DailyQuota, &k.RequestsCount,
		&k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt, &k.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return APIKey{}, ErrAPIKeyNotFound
		}
		return APIKey{}, fmt.Errorf("revoke api key: %w", err)
	}
	k.IsActive = false
	return k, nil
}

func (r *PostgresAPIKeyRepository) CountActiveByUser(ctx context.Context, userID string) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int FROM api_keys
		WHERE user_id = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > NOW())
	`, userID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count active api keys: %w", err)
	}
	return count, nil
}

func (r *PostgresAPIKeyRepository) IncrementUsage(ctx context.Context, id string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE api_keys
		SET requests_count = requests_count + 1,
		    last_used_at = NOW()
		WHERE id = $1
	`, id)
	if err != nil {
		return fmt.Errorf("increment api key usage: %w", err)
	}
	return nil
}
