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
	ExistsByCodeInDomain(ctx context.Context, code string, domainID string) (bool, error)
	FindByCode(ctx context.Context, code string) (ShortURL, error)
	FindByCodeInDomain(ctx context.Context, code string, domainID string) (ShortURL, error)
	FindByID(ctx context.Context, id string) (ShortURL, error)
	FindByIDWithOwner(ctx context.Context, id string) (ShortURL, error)
	List(ctx context.Context, filter ListFilter) ([]ShortURL, URLSummary, error)
	Update(ctx context.Context, id string, params LinkUpdateParams) (ShortURL, error)
	SetActive(ctx context.Context, id string, isActive bool) (ShortURL, error)
	DeleteByID(ctx context.Context, id string) error
	ResolveAndIncrementClicks(ctx context.Context, code string) (ShortURL, error)
	ResolveAndIncrementClicksInDomain(ctx context.Context, code string, domainID string) (ShortURL, error)
	IncrementClicksIfNotExpired(ctx context.Context, code string) (ShortURL, error)
	IncrementClicksIfNotExpiredInDomain(ctx context.Context, code string, domainID string) (ShortURL, error)
	UpdateLinkStatus(ctx context.Context, id string, status LinkStatusUpdate) (ShortURL, error)
	UpdateExpiration(ctx context.Context, id string, expiresAt *time.Time) (ShortURL, error)
	UpdatePassword(ctx context.Context, id string, passwordHash *string) (ShortURL, error)
	UpdateRedirectCode(ctx context.Context, id string, redirectCode int) (ShortURL, error)
	SampleExistingCodes(ctx context.Context, limit int) ([]string, error)
	GetGuestUsage(ctx context.Context, guestKey string) (int, error)
	ConsumeGuestQuota(ctx context.Context, guestKey string, limit int) (int, error)
	ReleaseGuestQuota(ctx context.Context, guestKey string) error
	ListTagsByUser(ctx context.Context, userID string) ([]Tag, error)
	CreateTag(ctx context.Context, userID, name, slug string) (Tag, error)
	FindTagByID(ctx context.Context, tagID string) (Tag, error)
	DeleteTagByID(ctx context.Context, tagID string) error
	SetTagsForLink(ctx context.Context, userID, linkID string, tags []Tag) ([]Tag, error)
	GetTagsForLinks(ctx context.Context, linkIDs []string) (map[string][]Tag, error)
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

const shortURLSelectColumns = `id, user_id, domain_id, code, original_url, normalized_url, mode, collision_retries, clicks, last_link_status, last_http_status, last_checked_at, last_status_error, last_response_time_ms, expires_at, is_active, is_blocked, blocked_at, COALESCE(blocked_reason, ''), password_hash, redirect_code, last_accessed_at, created_at, updated_at`

const shortURLSelectColumnsWithOwner = `s.id, s.user_id, s.domain_id, COALESCE(d.domain, ''), s.code, s.original_url, s.normalized_url, s.mode, s.collision_retries, s.clicks, s.last_link_status, s.last_http_status, s.last_checked_at, s.last_status_error, s.last_response_time_ms, s.expires_at, s.is_active, s.is_blocked, s.blocked_at, COALESCE(s.blocked_reason, ''), s.password_hash, s.redirect_code, s.last_accessed_at, s.created_at, s.updated_at, u.id, u.username, u.email, u.first_name, u.last_name`

const shortURLSelectColumnsWithDomain = `s.id, s.user_id, s.domain_id, COALESCE(d.domain, ''), s.code, s.original_url, s.normalized_url, s.mode, s.collision_retries, s.clicks, s.last_link_status, s.last_http_status, s.last_checked_at, s.last_status_error, s.last_response_time_ms, s.expires_at, s.is_active, s.is_blocked, s.blocked_at, COALESCE(s.blocked_reason, ''), s.password_hash, s.redirect_code, s.last_accessed_at, s.created_at, s.updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanShortURL(scanner rowScanner) (ShortURL, error) {
	var item ShortURL
	var lastStatus *string
	err := scanner.Scan(
		&item.ID,
		&item.UserID,
		&item.DomainID,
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
		&item.IsActive,
		&item.IsBlocked,
		&item.BlockedAt,
		&item.BlockedReason,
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
	item.IsExpired = IsExpired(item.ExpiresAt, time.Now().UTC())
	if lastStatus != nil {
		status := LinkStatus(*lastStatus)
		item.LastLinkStatus = &status
	}
	return item, nil
}

func scanShortURLWithDomain(scanner rowScanner) (ShortURL, error) {
	var item ShortURL
	var lastStatus *string
	err := scanner.Scan(
		&item.ID,
		&item.UserID,
		&item.DomainID,
		&item.Domain,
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
		&item.IsActive,
		&item.IsBlocked,
		&item.BlockedAt,
		&item.BlockedReason,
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
	item.IsExpired = IsExpired(item.ExpiresAt, time.Now().UTC())
	if lastStatus != nil {
		status := LinkStatus(*lastStatus)
		item.LastLinkStatus = &status
	}
	return item, nil
}

func scanShortURLWithOwner(scanner rowScanner, now time.Time) (ShortURL, error) {
	var (
		item      ShortURL
		lastStat  *string
		ownerID   *string
		ownerUser *string
		ownerMail *string
		ownerF    *string
		ownerL    *string
	)
	err := scanner.Scan(
		&item.ID,
		&item.UserID,
		&item.DomainID,
		&item.Domain,
		&item.Code,
		&item.OriginalURL,
		&item.NormalizedURL,
		&item.Mode,
		&item.CollisionRetries,
		&item.Clicks,
		&lastStat,
		&item.LastHTTPStatus,
		&item.LastCheckedAt,
		&item.LastStatusError,
		&item.LastResponseTimeMs,
		&item.ExpiresAt,
		&item.IsActive,
		&item.IsBlocked,
		&item.BlockedAt,
		&item.BlockedReason,
		&item.PasswordHash,
		&item.RedirectCode,
		&item.LastAccessedAt,
		&item.CreatedAt,
		&item.UpdatedAt,
		&ownerID,
		&ownerUser,
		&ownerMail,
		&ownerF,
		&ownerL,
	)
	if err != nil {
		return ShortURL{}, err
	}
	item.HasPassword = item.PasswordHash != nil && *item.PasswordHash != ""
	item.IsExpired = IsExpired(item.ExpiresAt, now)
	if lastStat != nil {
		status := LinkStatus(*lastStat)
		item.LastLinkStatus = &status
	}
	if ownerID != nil && *ownerID != "" {
		owner := &LinkOwner{ID: *ownerID}
		if ownerUser != nil {
			owner.Username = *ownerUser
		}
		if ownerMail != nil {
			owner.Email = *ownerMail
		}
		fullParts := make([]string, 0, 2)
		if ownerF != nil && strings.TrimSpace(*ownerF) != "" {
			fullParts = append(fullParts, strings.TrimSpace(*ownerF))
		}
		if ownerL != nil && strings.TrimSpace(*ownerL) != "" {
			fullParts = append(fullParts, strings.TrimSpace(*ownerL))
		}
		owner.FullName = strings.Join(fullParts, " ")
		item.Owner = owner
	}
	return item, nil
}

func buildListOrderBy(sortBy, sortDir string) string {
	dir := "DESC"
	if strings.EqualFold(sortDir, "asc") {
		dir = "ASC"
	}
	switch sortBy {
	case "clicks":
		return fmt.Sprintf("s.clicks %s, s.created_at DESC, s.id DESC", dir)
	case "code":
		return fmt.Sprintf("LOWER(s.code) %s, s.created_at DESC, s.id DESC", dir)
	case "expires_at":
		return fmt.Sprintf("s.expires_at %s NULLS LAST, s.created_at DESC, s.id DESC", dir)
	case "last_accessed_at":
		return fmt.Sprintf("s.last_accessed_at %s NULLS LAST, s.created_at DESC, s.id DESC", dir)
	case "updated_at":
		return fmt.Sprintf("s.updated_at %s, s.id DESC", dir)
	default:
		return fmt.Sprintf("s.created_at %s, s.id DESC", dir)
	}
}

func (r *PostgresRepository) Create(ctx context.Context, item ShortURL) (ShortURL, error) {
	redirectCode := item.RedirectCode
	if redirectCode == 0 {
		redirectCode = DefaultRedirectCode
	}
	const query = `
		INSERT INTO short_urls (
			user_id, domain_id, code, original_url, normalized_url, mode, collision_retries, expires_at, password_hash, redirect_code
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING ` + shortURLSelectColumns

	created, err := scanShortURL(r.pool.QueryRow(
		ctx,
		query,
		item.UserID,
		item.DomainID,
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
	return r.ExistsByCodeInDomain(ctx, code, "")
}

func (r *PostgresRepository) ExistsByCodeInDomain(ctx context.Context, code string, domainID string) (bool, error) {
	trimmedDomain := strings.TrimSpace(domainID)
	var exists bool
	var err error
	if trimmedDomain == "" {
		err = r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM short_urls WHERE LOWER(code) = LOWER($1) AND domain_id IS NULL)`, strings.TrimSpace(code)).Scan(&exists)
	} else {
		err = r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM short_urls WHERE LOWER(code) = LOWER($1) AND domain_id = $2)`, strings.TrimSpace(code), trimmedDomain).Scan(&exists)
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return false, nil
		}
		return false, fmt.Errorf("check code exists: %w", err)
	}
	return exists, nil
}

func (r *PostgresRepository) FindByCode(ctx context.Context, code string) (ShortURL, error) {
	return r.FindByCodeInDomain(ctx, code, "")
}

func (r *PostgresRepository) FindByCodeInDomain(ctx context.Context, code string, domainID string) (ShortURL, error) {
	trimmedDomain := strings.TrimSpace(domainID)
	var (
		item ShortURL
		err  error
	)
	if trimmedDomain == "" {
		const query = `
			SELECT ` + shortURLSelectColumnsWithDomain + `
			FROM short_urls s
			LEFT JOIN custom_domains d ON d.id = s.domain_id
			WHERE LOWER(s.code) = LOWER($1) AND s.domain_id IS NULL
		`
		item, err = scanShortURLWithDomain(r.pool.QueryRow(ctx, query, strings.TrimSpace(code)))
	} else {
		const query = `
			SELECT ` + shortURLSelectColumnsWithDomain + `
			FROM short_urls s
			LEFT JOIN custom_domains d ON d.id = s.domain_id
			WHERE LOWER(s.code) = LOWER($1) AND s.domain_id = $2
		`
		item, err = scanShortURLWithDomain(r.pool.QueryRow(ctx, query, strings.TrimSpace(code), trimmedDomain))
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("find short url by code: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) FindByID(ctx context.Context, id string) (ShortURL, error) {
	const query = `
		SELECT ` + shortURLSelectColumnsWithDomain + `
		FROM short_urls s
		LEFT JOIN custom_domains d ON d.id = s.domain_id
		WHERE s.id = $1
	`
	item, err := scanShortURLWithDomain(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("find short url by id: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) FindByIDWithOwner(ctx context.Context, id string) (ShortURL, error) {
	const query = `
		SELECT ` + shortURLSelectColumnsWithOwner + `
		FROM short_urls s
		LEFT JOIN users u ON u.id = s.user_id
		LEFT JOIN custom_domains d ON d.id = s.domain_id
		WHERE s.id = $1
	`
	item, err := scanShortURLWithOwner(r.pool.QueryRow(ctx, query, id), time.Now().UTC())
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("find short url by id with owner: %w", err)
	}
	tagsMap, err := r.GetTagsForLinks(ctx, []string{item.ID})
	if err == nil {
		item.Tags = tagsMap[item.ID]
	}
	return item, nil
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]ShortURL, URLSummary, error) {
	conditions := make([]string, 0, 6)
	args := make([]any, 0, 6)
	userID := strings.TrimSpace(filter.UserID)

	if userID != "" {
		args = append(args, userID)
		conditions = append(conditions, fmt.Sprintf("s.user_id = $%d", len(args)))
	}

	if trimmed := strings.TrimSpace(filter.Search); trimmed != "" {
		args = append(args, "%"+strings.ToLower(trimmed)+"%")
		idx := len(args)
		if userID == "" {
			conditions = append(
				conditions,
				fmt.Sprintf(
					"(LOWER(s.code) LIKE $%d OR LOWER(s.original_url) LIKE $%d OR LOWER(s.normalized_url) LIKE $%d OR LOWER(COALESCE(u.username, '')) LIKE $%d OR LOWER(COALESCE(u.email, '')) LIKE $%d)",
					idx, idx, idx, idx, idx,
				),
			)
		} else {
			conditions = append(
				conditions,
				fmt.Sprintf(
					"(LOWER(s.code) LIKE $%d OR LOWER(s.original_url) LIKE $%d OR LOWER(s.normalized_url) LIKE $%d)",
					idx, idx, idx,
				),
			)
		}
	}

	if filter.ModeFilter == string(ModeAuto) || filter.ModeFilter == string(ModeCustom) {
		args = append(args, filter.ModeFilter)
		conditions = append(conditions, fmt.Sprintf("s.mode = $%d", len(args)))
	}

	switch filter.StatusFilter {
	case "active":
		conditions = append(conditions, "(s.is_active = TRUE AND (s.expires_at IS NULL OR s.expires_at > NOW()))")
	case "inactive":
		conditions = append(conditions, "s.is_active = FALSE")
	case "expired":
		conditions = append(conditions, "(s.expires_at IS NOT NULL AND s.expires_at <= NOW())")
	case "protected":
		conditions = append(conditions, "(s.password_hash IS NOT NULL AND s.password_hash <> '')")
	case "public":
		conditions = append(conditions, "(s.password_hash IS NULL OR s.password_hash = '')")
	}

	if filter.LinkStatus == "unchecked" {
		conditions = append(conditions, "s.last_link_status IS NULL")
	} else if filter.LinkStatus != "" {
		args = append(args, filter.LinkStatus)
		conditions = append(conditions, fmt.Sprintf("s.last_link_status = $%d", len(args)))
	}

	if filter.RedirectCode != 0 {
		args = append(args, filter.RedirectCode)
		conditions = append(conditions, fmt.Sprintf("s.redirect_code = $%d", len(args)))
	}

	if tagFilter := strings.ToLower(strings.TrimSpace(filter.Tag)); tagFilter != "" {
		args = append(args, tagFilter)
		conditions = append(conditions, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM short_url_tags st JOIN tags t ON t.id = st.tag_id WHERE st.short_url_id = s.id AND LOWER(t.slug) = $%d)",
			len(args),
		))
	}

	if domainFilter := strings.TrimSpace(filter.DomainID); domainFilter != "" {
		if strings.EqualFold(domainFilter, "default") {
			conditions = append(conditions, "s.domain_id IS NULL")
		} else {
			args = append(args, domainFilter)
			conditions = append(conditions, fmt.Sprintf("s.domain_id = $%d", len(args)))
		}
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := `
		SELECT COUNT(*)::int
		FROM short_urls s
		LEFT JOIN users u ON u.id = s.user_id
		LEFT JOIN custom_domains d ON d.id = s.domain_id
	` + whereClause

	var filteredCount int
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&filteredCount); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return []ShortURL{}, URLSummary{}, nil
		}
		return nil, URLSummary{}, fmt.Errorf("count filtered short urls: %w", err)
	}

	page := filter.Page
	if page <= 0 {
		page = DefaultPage
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	offset := (page - 1) * pageSize

	listArgs := append(append([]any(nil), args...), pageSize, offset)
	limitIdx := len(listArgs) - 1
	offsetIdx := len(listArgs)

	listQuery := `
		SELECT ` + shortURLSelectColumnsWithOwner + `
		FROM short_urls s
		LEFT JOIN users u ON u.id = s.user_id
		LEFT JOIN custom_domains d ON d.id = s.domain_id
	` + whereClause + ` ORDER BY ` + buildListOrderBy(filter.SortBy, filter.SortDir) + fmt.Sprintf(" LIMIT $%d OFFSET $%d", limitIdx, offsetIdx)

	rows, err := r.pool.Query(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, URLSummary{}, fmt.Errorf("list short urls: %w", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	urls := make([]ShortURL, 0)
	linkIDs := make([]string, 0)
	for rows.Next() {
		item, err := scanShortURLWithOwner(rows, now)
		if err != nil {
			return nil, URLSummary{}, fmt.Errorf("scan short url: %w", err)
		}
		urls = append(urls, item)
		linkIDs = append(linkIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, URLSummary{}, fmt.Errorf("iterate short urls: %w", err)
	}

	if len(linkIDs) > 0 {
		if tagsMap, err := r.GetTagsForLinks(ctx, linkIDs); err == nil {
			for i := range urls {
				if tags, ok := tagsMap[urls[i].ID]; ok {
					urls[i].Tags = tags
				}
			}
		}
	}

	// Summary reflects the user's scope (independent of search/filters)
	summaryQuery := `
		SELECT
			COUNT(*)::int AS total,
			COUNT(*) FILTER (WHERE is_active = TRUE AND (expires_at IS NULL OR expires_at > NOW()))::int AS active_count,
			COUNT(*) FILTER (WHERE is_active = FALSE)::int AS inactive_count,
			COUNT(*) FILTER (WHERE expires_at IS NOT NULL AND expires_at <= NOW())::int AS expired_count,
			COUNT(*) FILTER (WHERE password_hash IS NOT NULL AND password_hash <> '')::int AS protected_count,
			COUNT(*) FILTER (WHERE mode = 'auto')::int AS auto_count,
			COUNT(*) FILTER (WHERE mode = 'custom')::int AS custom_count,
			COALESCE(SUM(clicks), 0)::bigint AS clicks
		FROM short_urls
	`
	var summaryArgs []any
	if userID != "" {
		summaryQuery += ` WHERE user_id = $1`
		summaryArgs = append(summaryArgs, userID)
	}

	var summary URLSummary
	if err := r.pool.QueryRow(ctx, summaryQuery, summaryArgs...).Scan(
		&summary.Total,
		&summary.Active,
		&summary.Inactive,
		&summary.Expired,
		&summary.Protected,
		&summary.Auto,
		&summary.Custom,
		&summary.Clicks,
	); err != nil {
		return nil, URLSummary{}, fmt.Errorf("summarize short urls: %w", err)
	}
	summary.Filtered = filteredCount

	return urls, summary, nil
}

func (r *PostgresRepository) Update(ctx context.Context, id string, params LinkUpdateParams) (ShortURL, error) {
	setClauses := []string{
		"original_url = $2",
		"normalized_url = $3",
		"code = $4",
		"mode = $5",
		"updated_at = NOW()",
	}
	args := []any{
		id,
		params.OriginalURL,
		params.NormalizedURL,
		params.Code,
		string(params.Mode),
	}

	if params.UpdateExpiresAt {
		args = append(args, params.ExpiresAt)
		setClauses = append(setClauses, fmt.Sprintf("expires_at = $%d", len(args)))
	}
	if params.UpdatePassword {
		args = append(args, params.PasswordHash)
		setClauses = append(setClauses, fmt.Sprintf("password_hash = $%d", len(args)))
	}
	if params.UpdateRedirect {
		args = append(args, params.RedirectCode)
		setClauses = append(setClauses, fmt.Sprintf("redirect_code = $%d", len(args)))
	}
	if params.UpdateDomain {
		args = append(args, params.DomainID)
		setClauses = append(setClauses, fmt.Sprintf("domain_id = $%d", len(args)))
	}

	query := `
		UPDATE short_urls
		SET ` + strings.Join(setClauses, ", ") + `
		WHERE id = $1
		RETURNING ` + shortURLSelectColumns

	item, err := scanShortURL(r.pool.QueryRow(ctx, query, args...))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ShortURL{}, ErrCodeTaken
		}
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("update short url: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) SetActive(ctx context.Context, id string, isActive bool) (ShortURL, error) {
	const query = `
		UPDATE short_urls
		SET is_active = $2,
			updated_at = NOW()
		WHERE id = $1
		RETURNING ` + shortURLSelectColumns

	item, err := scanShortURL(r.pool.QueryRow(ctx, query, id, isActive))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("set short url active: %w", err)
	}
	return item, nil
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
	return r.ResolveAndIncrementClicksInDomain(ctx, code, "")
}

func (r *PostgresRepository) ResolveAndIncrementClicksInDomain(ctx context.Context, code string, domainID string) (ShortURL, error) {
	trimmedDomain := strings.TrimSpace(domainID)
	var (
		item ShortURL
		err  error
	)
	if trimmedDomain == "" {
		const query = `
			UPDATE short_urls
			SET clicks = clicks + 1,
				updated_at = NOW(),
				last_accessed_at = NOW()
			WHERE LOWER(code) = LOWER($1)
				AND domain_id IS NULL
				AND is_active = TRUE
				AND is_blocked = FALSE
				AND (expires_at IS NULL OR expires_at > NOW())
				AND password_hash IS NULL
			RETURNING ` + shortURLSelectColumns
		item, err = scanShortURL(r.pool.QueryRow(ctx, query, strings.TrimSpace(code)))
	} else {
		const query = `
			UPDATE short_urls
			SET clicks = clicks + 1,
				updated_at = NOW(),
				last_accessed_at = NOW()
			WHERE LOWER(code) = LOWER($1)
				AND domain_id = $2
				AND is_active = TRUE
				AND is_blocked = FALSE
				AND (expires_at IS NULL OR expires_at > NOW())
				AND password_hash IS NULL
			RETURNING ` + shortURLSelectColumns
		item, err = scanShortURL(r.pool.QueryRow(ctx, query, strings.TrimSpace(code), trimmedDomain))
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ShortURL{}, ErrNotFound
		}
		return ShortURL{}, fmt.Errorf("resolve short url: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) IncrementClicksIfNotExpired(ctx context.Context, code string) (ShortURL, error) {
	return r.IncrementClicksIfNotExpiredInDomain(ctx, code, "")
}

func (r *PostgresRepository) IncrementClicksIfNotExpiredInDomain(ctx context.Context, code string, domainID string) (ShortURL, error) {
	trimmedDomain := strings.TrimSpace(domainID)
	var (
		item ShortURL
		err  error
	)
	if trimmedDomain == "" {
		const query = `
			UPDATE short_urls
			SET clicks = clicks + 1,
				updated_at = NOW(),
				last_accessed_at = NOW()
			WHERE LOWER(code) = LOWER($1)
				AND domain_id IS NULL
				AND is_active = TRUE
				AND is_blocked = FALSE
				AND (expires_at IS NULL OR expires_at > NOW())
			RETURNING ` + shortURLSelectColumns
		item, err = scanShortURL(r.pool.QueryRow(ctx, query, strings.TrimSpace(code)))
	} else {
		const query = `
			UPDATE short_urls
			SET clicks = clicks + 1,
				updated_at = NOW(),
				last_accessed_at = NOW()
			WHERE LOWER(code) = LOWER($1)
				AND domain_id = $2
				AND is_active = TRUE
				AND is_blocked = FALSE
				AND (expires_at IS NULL OR expires_at > NOW())
			RETURNING ` + shortURLSelectColumns
		item, err = scanShortURL(r.pool.QueryRow(ctx, query, strings.TrimSpace(code), trimmedDomain))
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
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

func (r *PostgresRepository) ListTagsByUser(ctx context.Context, userID string) ([]Tag, error) {
	const query = `
		SELECT t.id, t.user_id, t.name, t.slug, COUNT(st.short_url_id)::int AS link_count, t.created_at, t.updated_at
		FROM tags t
		LEFT JOIN short_url_tags st ON st.tag_id = t.id
		WHERE t.user_id = $1
		GROUP BY t.id
		ORDER BY LOWER(t.name) ASC, t.created_at ASC
	`
	rows, err := r.pool.Query(ctx, query, strings.TrimSpace(userID))
	if err != nil {
		return nil, fmt.Errorf("list tags by user: %w", err)
	}
	defer rows.Close()

	tags := make([]Tag, 0)
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Slug, &t.LinkCount, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		tags = append(tags, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tags: %w", err)
	}
	return tags, nil
}

func (r *PostgresRepository) CreateTag(ctx context.Context, userID, name, slug string) (Tag, error) {
	const query = `
		INSERT INTO tags (user_id, name, slug)
		VALUES ($1, $2, LOWER($3))
		RETURNING id, user_id, name, slug, created_at, updated_at
	`
	var t Tag
	if err := r.pool.QueryRow(ctx, query, strings.TrimSpace(userID), name, slug).Scan(
		&t.ID, &t.UserID, &t.Name, &t.Slug, &t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Tag{}, ErrTagTaken
		}
		return Tag{}, fmt.Errorf("insert tag: %w", err)
	}
	return t, nil
}

func (r *PostgresRepository) FindTagByID(ctx context.Context, tagID string) (Tag, error) {
	const query = `SELECT id, user_id, name, slug, created_at, updated_at FROM tags WHERE id = $1`
	var t Tag
	if err := r.pool.QueryRow(ctx, query, strings.TrimSpace(tagID)).Scan(
		&t.ID, &t.UserID, &t.Name, &t.Slug, &t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return Tag{}, ErrTagNotFound
		}
		return Tag{}, fmt.Errorf("find tag by id: %w", err)
	}
	return t, nil
}

func (r *PostgresRepository) DeleteTagByID(ctx context.Context, tagID string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM tags WHERE id = $1`, strings.TrimSpace(tagID))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return ErrTagNotFound
		}
		return fmt.Errorf("delete tag: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrTagNotFound
	}
	return nil
}

func (r *PostgresRepository) SetTagsForLink(ctx context.Context, userID, linkID string, tags []Tag) ([]Tag, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tag tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM short_url_tags WHERE short_url_id = $1`, linkID); err != nil {
		return nil, fmt.Errorf("clear link tags: %w", err)
	}

	persisted := make([]Tag, 0, len(tags))
	const upsertTagSQL = `
		INSERT INTO tags (user_id, name, slug)
		VALUES ($1, $2, LOWER($3))
		ON CONFLICT (user_id, LOWER(slug)) DO UPDATE
		SET name = EXCLUDED.name,
			updated_at = NOW()
		RETURNING id, user_id, name, slug, created_at, updated_at
	`
	const linkTagSQL = `
		INSERT INTO short_url_tags (short_url_id, tag_id)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING
	`

	for _, t := range tags {
		var saved Tag
		if err := tx.QueryRow(ctx, upsertTagSQL, userID, t.Name, t.Slug).Scan(
			&saved.ID, &saved.UserID, &saved.Name, &saved.Slug, &saved.CreatedAt, &saved.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("upsert tag %q: %w", t.Name, err)
		}
		if _, err := tx.Exec(ctx, linkTagSQL, linkID, saved.ID); err != nil {
			return nil, fmt.Errorf("attach tag %q: %w", saved.Name, err)
		}
		persisted = append(persisted, saved)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tag tx: %w", err)
	}
	return persisted, nil
}

func (r *PostgresRepository) GetTagsForLinks(ctx context.Context, linkIDs []string) (map[string][]Tag, error) {
	result := make(map[string][]Tag, len(linkIDs))
	if len(linkIDs) == 0 {
		return result, nil
	}

	const query = `
		SELECT st.short_url_id, t.id, t.user_id, t.name, t.slug, t.created_at, t.updated_at
		FROM short_url_tags st
		JOIN tags t ON t.id = st.tag_id
		WHERE st.short_url_id = ANY($1::uuid[])
		ORDER BY LOWER(t.name) ASC
	`
	rows, err := r.pool.Query(ctx, query, linkIDs)
	if err != nil {
		return nil, fmt.Errorf("get tags for links: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			linkID string
			t      Tag
		)
		if err := rows.Scan(&linkID, &t.ID, &t.UserID, &t.Name, &t.Slug, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan link tag: %w", err)
		}
		result[linkID] = append(result[linkID], t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate link tags: %w", err)
	}
	return result, nil
}
