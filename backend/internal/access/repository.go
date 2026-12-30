package access

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/auth"
)

type Repository interface {
	GetRoleByID(ctx context.Context, id string) (auth.Role, error)
	FindUserByID(ctx context.Context, id string) (auth.User, error)
	ListUsers(ctx context.Context, search string, roleFilter string) ([]auth.User, error)
	CountByRole(ctx context.Context) (UserSummary, error)
	UpdateUserRole(ctx context.Context, targetID string, newRole auth.Role) (auth.User, error)
	DeleteUser(ctx context.Context, targetID string) error
	PromoteEmailsToAdmin(ctx context.Context, emails []string) (int64, error)
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) GetRoleByID(ctx context.Context, id string) (auth.Role, error) {
	const query = `SELECT role, is_suspended FROM users WHERE id = $1`
	var (
		role      auth.Role
		suspended bool
	)
	if err := r.pool.QueryRow(ctx, query, id).Scan(&role, &suspended); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", auth.ErrUserNotFound
		}
		return "", fmt.Errorf("get user role: %w", err)
	}
	if suspended {
		return role, auth.ErrUserSuspended
	}
	return role, nil
}

func (r *PostgresRepository) FindUserByID(ctx context.Context, id string) (auth.User, error) {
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
		return auth.User{}, fmt.Errorf("find user by id: %w", err)
	}
	return user, nil
}

func (r *PostgresRepository) ListUsers(ctx context.Context, search string, roleFilter string) ([]auth.User, error) {
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 2)

	if trimmed := strings.TrimSpace(search); trimmed != "" {
		args = append(args, "%"+strings.ToLower(trimmed)+"%")
		idx := len(args)
		conditions = append(
			conditions,
			fmt.Sprintf(
				"(LOWER(first_name) LIKE $%d OR LOWER(last_name) LIKE $%d OR LOWER(first_name || ' ' || last_name) LIKE $%d OR LOWER(email) LIKE $%d OR LOWER(username) LIKE $%d)",
				idx, idx, idx, idx, idx,
			),
		)
	}

	if roleFilter != "" {
		args = append(args, roleFilter)
		conditions = append(conditions, fmt.Sprintf("role = $%d", len(args)))
	}

	query := `
		SELECT id, first_name, last_name, email, username, role, created_at, updated_at
		FROM users
	`
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY CASE WHEN role = 'admin' THEN 0 ELSE 1 END, created_at DESC"

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	users := make([]auth.User, 0)
	for rows.Next() {
		var u auth.User
		if err := rows.Scan(
			&u.ID,
			&u.FirstName,
			&u.LastName,
			&u.Email,
			&u.Username,
			&u.Role,
			&u.CreatedAt,
			&u.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate users: %w", err)
	}

	return users, nil
}

func (r *PostgresRepository) CountByRole(ctx context.Context) (UserSummary, error) {
	const query = `
		SELECT
			COUNT(*)::int AS total,
			COUNT(*) FILTER (WHERE role = 'admin')::int AS admins,
			COUNT(*) FILTER (WHERE role = 'user')::int AS users
		FROM users
	`
	var summary UserSummary
	if err := r.pool.QueryRow(ctx, query).Scan(&summary.Total, &summary.Admins, &summary.Users); err != nil {
		return UserSummary{}, fmt.Errorf("count users by role: %w", err)
	}
	return summary, nil
}

func (r *PostgresRepository) UpdateUserRole(ctx context.Context, targetID string, newRole auth.Role) (auth.User, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return auth.User{}, fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var currentRole auth.Role
	if err := tx.QueryRow(ctx, `SELECT role FROM users WHERE id = $1 FOR UPDATE`, targetID).Scan(&currentRole); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.User{}, auth.ErrUserNotFound
		}
		return auth.User{}, fmt.Errorf("lock user for role update: %w", err)
	}

	if currentRole == auth.RoleAdmin && newRole != auth.RoleAdmin {
		var adminCount int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM users WHERE role = 'admin'`).Scan(&adminCount); err != nil {
			return auth.User{}, fmt.Errorf("count admins: %w", err)
		}
		if adminCount <= 1 {
			return auth.User{}, ErrLastAdmin
		}
	}

	const updateQuery = `
		UPDATE users
		SET role = $1,
			updated_at = NOW()
		WHERE id = $2
		RETURNING id, first_name, last_name, email, username, role, created_at, updated_at
	`
	var updated auth.User
	if err := tx.QueryRow(ctx, updateQuery, string(newRole), targetID).Scan(
		&updated.ID,
		&updated.FirstName,
		&updated.LastName,
		&updated.Email,
		&updated.Username,
		&updated.Role,
		&updated.CreatedAt,
		&updated.UpdatedAt,
	); err != nil {
		return auth.User{}, fmt.Errorf("update user role: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return auth.User{}, fmt.Errorf("commit role update: %w", err)
	}
	return updated, nil
}

func (r *PostgresRepository) DeleteUser(ctx context.Context, targetID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var currentRole auth.Role
	if err := tx.QueryRow(ctx, `SELECT role FROM users WHERE id = $1 FOR UPDATE`, targetID).Scan(&currentRole); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.ErrUserNotFound
		}
		return fmt.Errorf("lock user for delete: %w", err)
	}

	if currentRole == auth.RoleAdmin {
		var adminCount int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM users WHERE role = 'admin'`).Scan(&adminCount); err != nil {
			return fmt.Errorf("count admins: %w", err)
		}
		if adminCount <= 1 {
			return ErrLastAdmin
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, targetID); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit user delete: %w", err)
	}
	return nil
}

func (r *PostgresRepository) PromoteEmailsToAdmin(ctx context.Context, emails []string) (int64, error) {
	normalized := make([]string, 0, len(emails))
	for _, email := range emails {
		e := strings.ToLower(strings.TrimSpace(email))
		if e != "" {
			normalized = append(normalized, e)
		}
	}
	if len(normalized) == 0 {
		return 0, nil
	}

	tag, err := r.pool.Exec(
		ctx,
		`UPDATE users SET role = 'admin', updated_at = NOW() WHERE email = ANY($1) AND role <> 'admin'`,
		normalized,
	)
	if err != nil {
		return 0, fmt.Errorf("promote bootstrap admins: %w", err)
	}
	return tag.RowsAffected(), nil
}
