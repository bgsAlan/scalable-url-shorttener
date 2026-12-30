package domain

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository interface {
	Create(ctx context.Context, item CustomDomain) (CustomDomain, error)
	FindByID(ctx context.Context, id string) (CustomDomain, error)
	FindByDomain(ctx context.Context, domain string) (CustomDomain, error)
	FindVerifiedByDomain(ctx context.Context, domain string) (CustomDomain, error)
	List(ctx context.Context, userID string) ([]CustomDomain, error)
	UpdateVerification(ctx context.Context, id string, status Status, verifiedAt *time.Time, checkedAt time.Time, lastError *string) (CustomDomain, error)
	DeleteByID(ctx context.Context, id string) error
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

const selectColumns = `id, user_id, domain, status, verification_token, verified_at, last_checked_at, last_error, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDomain(scanner rowScanner) (CustomDomain, error) {
	var (
		item   CustomDomain
		status string
	)
	err := scanner.Scan(
		&item.ID,
		&item.UserID,
		&item.Domain,
		&status,
		&item.VerificationToken,
		&item.VerifiedAt,
		&item.LastCheckedAt,
		&item.LastError,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		return CustomDomain{}, err
	}
	item.Status = Status(status)
	item.populateVerificationFields()
	return item, nil
}

func (r *PostgresRepository) Create(ctx context.Context, item CustomDomain) (CustomDomain, error) {
	const query = `
		INSERT INTO custom_domains (user_id, domain, status, verification_token)
		VALUES ($1, LOWER($2), $3, $4)
		RETURNING ` + selectColumns

	created, err := scanDomain(r.pool.QueryRow(
		ctx,
		query,
		item.UserID,
		strings.TrimSpace(item.Domain),
		string(item.Status),
		item.VerificationToken,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return CustomDomain{}, ErrDomainTaken
		}
		return CustomDomain{}, fmt.Errorf("insert custom domain: %w", err)
	}
	return created, nil
}

func (r *PostgresRepository) FindByID(ctx context.Context, id string) (CustomDomain, error) {
	const query = `SELECT ` + selectColumns + ` FROM custom_domains WHERE id = $1`
	item, err := scanDomain(r.pool.QueryRow(ctx, query, strings.TrimSpace(id)))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return CustomDomain{}, ErrNotFound
		}
		return CustomDomain{}, fmt.Errorf("find custom domain by id: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) FindByDomain(ctx context.Context, domain string) (CustomDomain, error) {
	const query = `SELECT ` + selectColumns + ` FROM custom_domains WHERE LOWER(domain) = LOWER($1)`
	item, err := scanDomain(r.pool.QueryRow(ctx, query, strings.TrimSpace(domain)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CustomDomain{}, ErrNotFound
		}
		return CustomDomain{}, fmt.Errorf("find custom domain by host: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) FindVerifiedByDomain(ctx context.Context, domain string) (CustomDomain, error) {
	const query = `
		SELECT ` + selectColumns + `
		FROM custom_domains
		WHERE LOWER(domain) = LOWER($1) AND status = 'verified'
	`
	item, err := scanDomain(r.pool.QueryRow(ctx, query, strings.TrimSpace(domain)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CustomDomain{}, ErrNotFound
		}
		return CustomDomain{}, fmt.Errorf("find verified custom domain: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) List(ctx context.Context, userID string) ([]CustomDomain, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if strings.TrimSpace(userID) == "" {
		rows, err = r.pool.Query(ctx, `SELECT `+selectColumns+` FROM custom_domains ORDER BY created_at DESC, id DESC`)
	} else {
		rows, err = r.pool.Query(ctx, `SELECT `+selectColumns+` FROM custom_domains WHERE user_id = $1 ORDER BY created_at DESC, id DESC`, strings.TrimSpace(userID))
	}
	if err != nil {
		return nil, fmt.Errorf("list custom domains: %w", err)
	}
	defer rows.Close()

	items := make([]CustomDomain, 0)
	for rows.Next() {
		item, err := scanDomain(rows)
		if err != nil {
			return nil, fmt.Errorf("scan custom domain: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate custom domains: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) UpdateVerification(ctx context.Context, id string, status Status, verifiedAt *time.Time, checkedAt time.Time, lastError *string) (CustomDomain, error) {
	const query = `
		UPDATE custom_domains
		SET status = $2,
			verified_at = $3,
			last_checked_at = $4,
			last_error = $5,
			updated_at = NOW()
		WHERE id = $1
		RETURNING ` + selectColumns

	item, err := scanDomain(r.pool.QueryRow(ctx, query, id, string(status), verifiedAt, checkedAt, lastError))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return CustomDomain{}, ErrNotFound
		}
		return CustomDomain{}, fmt.Errorf("update custom domain verification: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) DeleteByID(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM custom_domains WHERE id = $1`, strings.TrimSpace(id))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return ErrNotFound
		}
		return fmt.Errorf("delete custom domain: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
