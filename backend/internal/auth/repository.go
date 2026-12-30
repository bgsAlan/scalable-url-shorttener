package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUserNotFound  = errors.New("pengguna tidak ditemukan")
	ErrUserSuspended = errors.New("akun Anda sedang ditangguhkan oleh administrator")
	ErrEmailTaken    = errors.New("email sudah terdaftar")
	ErrUsernameTaken = errors.New("username sudah digunakan")
)

type Repository interface {
	CreateUser(ctx context.Context, user User) (User, error)
	FindByEmail(ctx context.Context, email string) (User, error)
	FindByUsername(ctx context.Context, username string) (User, error)
	FindByID(ctx context.Context, id string) (User, error)
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) CreateUser(ctx context.Context, user User) (User, error) {
	role := user.Role
	if !IsValidAccountRole(role) {
		role = RoleUser
	}

	const query = `
		INSERT INTO users (first_name, last_name, email, username, role, password_hash)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, first_name, last_name, email, username, role, password_hash, created_at, updated_at
	`

	var created User
	err := r.pool.QueryRow(
		ctx,
		query,
		user.FirstName,
		user.LastName,
		user.Email,
		user.Username,
		string(role),
		user.PasswordHash,
	).Scan(
		&created.ID,
		&created.FirstName,
		&created.LastName,
		&created.Email,
		&created.Username,
		&created.Role,
		&created.PasswordHash,
		&created.CreatedAt,
		&created.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			switch pgErr.ConstraintName {
			case "users_email_key":
				return User{}, ErrEmailTaken
			case "users_username_key":
				return User{}, ErrUsernameTaken
			}
		}
		return User{}, fmt.Errorf("insert user: %w", err)
	}

	return created, nil
}

func (r *PostgresRepository) FindByEmail(ctx context.Context, email string) (User, error) {
	const query = `
		SELECT id, first_name, last_name, email, username, role, password_hash, is_suspended, suspended_at, COALESCE(suspended_reason, ''), created_at, updated_at
		FROM users
		WHERE email = $1
	`
	return r.findOne(ctx, query, email)
}

func (r *PostgresRepository) FindByUsername(ctx context.Context, username string) (User, error) {
	const query = `
		SELECT id, first_name, last_name, email, username, role, password_hash, is_suspended, suspended_at, COALESCE(suspended_reason, ''), created_at, updated_at
		FROM users
		WHERE username = $1
	`
	return r.findOne(ctx, query, username)
}

func (r *PostgresRepository) FindByID(ctx context.Context, id string) (User, error) {
	const query = `
		SELECT id, first_name, last_name, email, username, role, password_hash, is_suspended, suspended_at, COALESCE(suspended_reason, ''), created_at, updated_at
		FROM users
		WHERE id = $1
	`
	return r.findOne(ctx, query, id)
}

func (r *PostgresRepository) findOne(ctx context.Context, query, arg string) (User, error) {
	var user User
	err := r.pool.QueryRow(ctx, query, arg).Scan(
		&user.ID,
		&user.FirstName,
		&user.LastName,
		&user.Email,
		&user.Username,
		&user.Role,
		&user.PasswordHash,
		&user.IsSuspended,
		&user.SuspendedAt,
		&user.SuspendedReason,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrUserNotFound
		}
		return User{}, fmt.Errorf("query user: %w", err)
	}
	return user, nil
}
