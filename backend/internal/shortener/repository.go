package shortener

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
	Create(ctx context.Context, item ShortURL) (ShortURL, error)
	ExistsByCode(ctx context.Context, code string) (bool, error)
	FindByCode(ctx context.Context, code string) (ShortURL, error)
	FindByID(ctx context.Context, id string) (ShortURL, error)
	List(ctx context.Context, filter ListFilter) ([]ShortURL, URLSummary, error)
	DeleteByID(ctx context.Context, id string) error
	ResolveAndIncrementClicks(ctx context.Context, code string) (ShortURL, error)
	IncrementClicksIfNotExpired(ctx context.Context, code string) (ShortURL, error)
	UpdateLinkStatus(ctx context.Context, id string, status LinkStatusUpdate) (ShortURL, error)
	UpdateExpiration(ctx context.Context, id string, expiresAt *time.Time) (ShortURL, error)
	UpdatePassword(ctx context.Context, id string, passwordHash *string) (ShortURL, error)
	UpdateRedirectCode(ctx context.Context, id string, redirectCode int) (ShortURL, error)
	SampleExistingCodes(ctx context.Context, limit int) ([]string, error)
	GetGuestUsage(ctx context.Context, guestKey string) (int, error)
	ConsumeGuestQuota(ctx context.Context, guestKey string, limit int) (int, error)
	ReleaseGuestQuota(ctx context.Context, guestKey string) error
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

const shortURLSelectColumns = `id, user_id, code, original_url, normalized_url, mode, collision_retries, clicks, last_link_status, last_http_status, last_checked_at, last_status_error, last_response_time_ms, expires_at, password_hash, redirect_code, last_accessed_at, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanShortURL(scanner rowScanner) (ShortURL, error) {
	var item ShortURL
	var lastStatus *string
	err := scanner.Scan(
		&item.ID,
		&item.UserID,
		&item.Code,
		&item.OriginalURL,
		&item.NormalizedURL,
		&item.Mode,
		&item.CollisionRetries,
		&item.Clicks,
		&lastStatus,
		&item.LastHTTPStatus,
		&item.LastCheckedAt,
		&item.LastStatusError,
		&item.LastResponseTimeMs,
		&item.ExpiresAt,
		&item.PasswordHash,
		&item.RedirectCode,
		&item.LastAccessedAt,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		return ShortURL{}, err
	}
	item.HasPassword = item.PasswordHash != nil && *item.PasswordHash != ""
	if lastStatus != nil {
		status := LinkStatus(*lastStatus)
		item.LastLinkStatus = &status
	}
	return item, nil
}

func (r *PostgresRepository) Create(ctx context.Context, item ShortURL) (ShortURL, error) {
	redirectCode := item.RedirectCode
	if redirectCode == 0 {
		redirectCode = DefaultRedirectCode
	}
	const query = `
		INSERT INTO short_urls (
			user_id, code, original_url, normalized_url, mode, collision_retries, expires_at, password_hash, redirect_code
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING ` + shortURLSelectColumns

	created, err := scanShortURL(r.pool.QueryRow(
		ctx,
		query,
		item.UserID,
		item.Code,
		item.OriginalURL,
		item.NormalizedURL,
		string(item.Mode),
		item.CollisionRetries,
		item.ExpiresAt,
		item.PasswordHash,
		redirectCode,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ShortURL{}, ErrCodeTaken
		}
		return ShortURL{}, fmt.Errorf("insert short url: %w", err)
	}

	return created, nil
}

func (r *PostgresRepository) ExistsByCode(ctx context.Context, code string) (bool, error) {
	const query = `SELECT EXISTS (SELECT 1 FROM short_urls WHERE LOWER(code) = LOWER($1))`
	var exists bool
	if err := r.pool.QueryRow(ctx, query, strings.TrimSpace(code)).Scan(&exists); err != nil {
		return false, fmt.Errorf("check code exists: %w", err)
	}
	return exists, nil
}

func (r *PostgresRepository) FindByCode(ctx context.Context, code string) (ShortURL, error) {
	const query = `
		SELECT ` + shortURLSelectColumns + `
		FROM short_urls
		WHERE LOWER(code) = LOWER($1)
	`
	item, err := scanShortURL(r.pool.QueryRow(ctx, query, strings.TrimSpace(code)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("find short url by code: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) FindByID(ctx context.Context, id string) (ShortURL, error) {
	const query = `
		SELECT ` + shortURLSelectColumns + `
		FROM short_urls
		WHERE id = $1
	`
	item, err := scanShortURL(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("find short url by id: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]ShortURL, URLSummary, error) {
	conditions := make([]string, 0, 3)
	args := make([]any, 0, 3)

	if strings.TrimSpace(filter.UserID) != "" {
		args = append(args, strings.TrimSpace(filter.UserID))
		conditions = append(conditions, fmt.Sprintf("user_id = $%d", len(args)))
	}

	if trimmed := strings.TrimSpace(filter.Search); trimmed != "" {
		args = append(args, "%"+strings.ToLower(trimmed)+"%")
		idx := len(args)
		conditions = append(
			conditions,
			fmt.Sprintf("(LOWER(code) LIKE $%d OR LOWER(original_url) LIKE $%d OR LOWER(normalized_url) LIKE $%d)", idx, idx, idx),
		)
	}

	if filter.ModeFilter == string(ModeAuto) || filter.ModeFilter == string(ModeCustom) {
		args = append(args, filter.ModeFilter)
		conditions = append(conditions, fmt.Sprintf("mode = $%d", len(args)))
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	listQuery := `
		SELECT ` + shortURLSelectColumns + `
		FROM short_urls
	` + whereClause + ` ORDER BY created_at DESC`

	rows, err := r.pool.Query(ctx, listQuery, args...)
	if err != nil {
		return nil, URLSummary{}, fmt.Errorf("list short urls: %w", err)
	}
	defer rows.Close()

	urls := make([]ShortURL, 0)
	for rows.Next() {
		item, err := scanShortURL(rows)
		if err != nil {
			return nil, URLSummary{}, fmt.Errorf("scan short url: %w", err)
		}
		urls = append(urls, item)
	}
	if err := rows.Err(); err != nil {
		return nil, URLSummary{}, fmt.Errorf("iterate short urls: %w", err)
	}

	// Summary reflects the user's scope (independent of search/mode filter)
	summaryQuery := `
		SELECT
			COUNT(*)::int AS total,
			COUNT(*) FILTER (WHERE mode = 'auto')::int AS auto_count,
			COUNT(*) FILTER (WHERE mode = 'custom')::int AS custom_count,
			COALESCE(SUM(clicks), 0)::bigint AS clicks
		FROM short_urls
	`
	var summaryArgs []any
	if strings.TrimSpace(filter.UserID) != "" {
		summaryQuery += ` WHERE user_id = $1`
		summaryArgs = append(summaryArgs, strings.TrimSpace(filter.UserID))
	}

	var summary URLSummary
	if err := r.pool.QueryRow(ctx, summaryQuery, summaryArgs...).Scan(
		&summary.Total,
		&summary.Auto,
		&summary.Custom,
		&summary.Clicks,
	); err != nil {
		return nil, URLSummary{}, fmt.Errorf("summarize short urls: %w", err)
	}

	return urls, summary, nil
}

func (r *PostgresRepository) DeleteByID(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM short_urls WHERE id = $1`, id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return ErrNotFound
		}
		return fmt.Errorf("delete short url: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) ResolveAndIncrementClicks(ctx context.Context, code string) (ShortURL, error) {
	const query = `
		UPDATE short_urls
		SET clicks = clicks + 1,
			updated_at = NOW(),
			last_accessed_at = NOW()
		WHERE LOWER(code) = LOWER($1)
			AND (expires_at IS NULL OR expires_at > NOW())
			AND password_hash IS NULL
		RETURNING ` + shortURLSelectColumns

	item, err := scanShortURL(r.pool.QueryRow(ctx, query, strings.TrimSpace(code)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("resolve short url: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) IncrementClicksIfNotExpired(ctx context.Context, code string) (ShortURL, error) {
	const query = `
		UPDATE short_urls
		SET clicks = clicks + 1,
			updated_at = NOW(),
			last_accessed_at = NOW()
		WHERE LOWER(code) = LOWER($1)
			AND (expires_at IS NULL OR expires_at > NOW())
		RETURNING ` + shortURLSelectColumns

	item, err := scanShortURL(r.pool.QueryRow(ctx, query, strings.TrimSpace(code)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("increment unlocked short url clicks: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) UpdateLinkStatus(ctx context.Context, id string, status LinkStatusUpdate) (ShortURL, error) {
	const query = `
		UPDATE short_urls
		SET last_link_status = $2,
			last_http_status = $3,
			last_checked_at = $4,
			last_status_error = $5,
			last_response_time_ms = $6,
			updated_at = NOW()
		WHERE id = $1
		RETURNING ` + shortURLSelectColumns

	item, err := scanShortURL(r.pool.QueryRow(
		ctx,
		query,
		id,
		string(status.Status),
		status.HTTPStatus,
		status.CheckedAt,
		status.Error,
		status.ResponseTimeMs,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("update link status: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) UpdateExpiration(ctx context.Context, id string, expiresAt *time.Time) (ShortURL, error) {
	const query = `
		UPDATE short_urls
		SET expires_at = $2,
			updated_at = NOW()
		WHERE id = $1
		RETURNING ` + shortURLSelectColumns

	item, err := scanShortURL(r.pool.QueryRow(ctx, query, id, expiresAt))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("update expiration: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) UpdatePassword(ctx context.Context, id string, passwordHash *string) (ShortURL, error) {
	const query = `
		UPDATE short_urls
		SET password_hash = $2,
			updated_at = NOW()
		WHERE id = $1
		RETURNING ` + shortURLSelectColumns

	item, err := scanShortURL(r.pool.QueryRow(ctx, query, id, passwordHash))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("update password: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) UpdateRedirectCode(ctx context.Context, id string, redirectCode int) (ShortURL, error) {
	const query = `
		UPDATE short_urls
		SET redirect_code = $2,
			updated_at = NOW()
		WHERE id = $1
		RETURNING ` + shortURLSelectColumns

	item, err := scanShortURL(r.pool.QueryRow(ctx, query, id, redirectCode))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("update redirect code: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) SampleExistingCodes(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT code FROM short_urls ORDER BY created_at ASC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("sample existing codes: %w", err)
	}
	defer rows.Close()

	codes := make([]string, 0, limit)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("scan sample code: %w", err)
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sample codes: %w", err)
	}
	return codes, nil
}

func (r *PostgresRepository) GetGuestUsage(ctx context.Context, guestKey string) (int, error) {
	const query = `SELECT generated_count FROM guest_usage WHERE guest_key = $1`
	var count int
	if err := r.pool.QueryRow(ctx, query, guestKey).Scan(&count); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, fmt.Errorf("get guest usage: %w", err)
	}
	return count, nil
}

func (r *PostgresRepository) ConsumeGuestQuota(ctx context.Context, guestKey string, limit int) (int, error) {
	const query = `
		INSERT INTO guest_usage (guest_key, generated_count, updated_at)
		VALUES ($1, 1, NOW())
		ON CONFLICT (guest_key) DO UPDATE
		SET generated_count = guest_usage.generated_count + 1,
			updated_at = NOW()
		WHERE guest_usage.generated_count < $2
		RETURNING generated_count
	`
	var used int
	if err := r.pool.QueryRow(ctx, query, guestKey, limit).Scan(&used); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return limit, ErrGuestLimitReached
		}
		return 0, fmt.Errorf("consume guest quota: %w", err)
	}
	return used, nil
}

func (r *PostgresRepository) ReleaseGuestQuota(ctx context.Context, guestKey string) error {
	const query = `
		UPDATE guest_usage
		SET generated_count = GREATEST(generated_count - 1, 0),
			updated_at = NOW()
		WHERE guest_key = $1
	`
	if _, err := r.pool.Exec(ctx, query, guestKey); err != nil {
		return fmt.Errorf("release guest quota: %w", err)
	}
	return nil
}
