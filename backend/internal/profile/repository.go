package profile

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/auth"
)

type Repository interface {
	FindByID(ctx context.Context, id string) (auth.User, error)
	UpdateUser(ctx context.Context, id string, req UpdateProfileRequest) (auth.User, error)
	UpdatePassword(ctx context.Context, id, passwordHash string) error
	DeleteUser(ctx context.Context, id string) error
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) FindByID(ctx context.Context, id string) (auth.User, error) {
	const query = `
		SELECT id, first_name, last_name, email, username, role, password_hash, created_at, updated_at
		FROM users
		WHERE id = $1
	`

	var user auth.User
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&user.ID,
		&user.FirstName,
		&user.LastName,
		&user.Email,
		&user.Username,
		&user.Role,
		&user.PasswordHash,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.User{}, auth.ErrUserNotFound
		}
		return auth.User{}, fmt.Errorf("query user: %w", err)
	}
	return user, nil
}

func (r *PostgresRepository) UpdateUser(ctx context.Context, id string, req UpdateProfileRequest) (auth.User, error) {
	const query = `
		UPDATE users
		SET first_name = $1,
			last_name = $2,
			email = $3,
			username = $4,
			updated_at = NOW()
		WHERE id = $5
		RETURNING id, first_name, last_name, email, username, role, password_hash, created_at, updated_at
	`

	var updated auth.User
	err := r.pool.QueryRow(
		ctx,
		query,
		req.FirstName,
		req.LastName,
		req.Email,
		req.Username,
		id,
	).Scan(
		&updated.ID,
		&updated.FirstName,
		&updated.LastName,
		&updated.Email,
		&updated.Username,
		&updated.Role,
		&updated.PasswordHash,
		&updated.CreatedAt,
		&updated.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.User{}, auth.ErrUserNotFound
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			switch pgErr.ConstraintName {
			case "users_email_key":
				return auth.User{}, auth.ErrEmailTaken
			case "users_username_key":
				return auth.User{}, auth.ErrUsernameTaken
			}
		}
		return auth.User{}, fmt.Errorf("update user: %w", err)
	}

	return updated, nil
}

func (r *PostgresRepository) UpdatePassword(ctx context.Context, id, passwordHash string) error {
	const query = `
		UPDATE users
		SET password_hash = $1,
			updated_at = NOW()
		WHERE id = $2
	`

	tag, err := r.pool.Exec(ctx, query, passwordHash, id)
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return auth.ErrUserNotFound
	}
	return nil
}

func (r *PostgresRepository) DeleteUser(ctx context.Context, id string) error {
	const query = `DELETE FROM users WHERE id = $1`

	tag, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return auth.ErrUserNotFound
	}
	return nil
}
