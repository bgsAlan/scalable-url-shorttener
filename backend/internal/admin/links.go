package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

var ErrLinkNotFound = errors.New("short URL tidak ditemukan")

type ModeratedLink struct {
	ID            string     `json:"id"`
	Code          string     `json:"code"`
	Domain        string     `json:"domain,omitempty"`
	OriginalURL   string     `json:"originalUrl"`
	Clicks        int64      `json:"clicks"`
	IsActive      bool       `json:"isActive"`
	IsBlocked     bool       `json:"isBlocked"`
	IsExpired     bool       `json:"isExpired"`
	BlockedAt     *time.Time `json:"blockedAt,omitempty"`
	BlockedReason string     `json:"blockedReason,omitempty"`
	OwnerEmail    string     `json:"ownerEmail,omitempty"`
	OwnerUsername string     `json:"ownerUsername,omitempty"`
	ExpiresAt     *time.Time `json:"expiresAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
}

type ModerationSummary struct {
	Total   int `json:"total"`
	Active  int `json:"active"`
	Blocked int `json:"blocked"`
	Expired int `json:"expired"`
}

type BlockLinkRequest struct {
	Reason string `json:"reason"`
}

type LinkModerationRepository interface {
	ListLinks(ctx context.Context, search, status string, page, pageSize int) ([]ModeratedLink, int, ModerationSummary, error)
	BlockLink(ctx context.Context, linkID, actorID, reason string) (ModeratedLink, error)
	UnblockLink(ctx context.Context, linkID string) (ModeratedLink, error)
	DeleteLink(ctx context.Context, linkID string) (code string, domain string, err error)
}

type PostgresLinkModerationRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresLinkModerationRepository(pool *pgxpool.Pool) *PostgresLinkModerationRepository {
	return &PostgresLinkModerationRepository{pool: pool}
}

func (r *PostgresLinkModerationRepository) ListLinks(ctx context.Context, search, status string, page, pageSize int) ([]ModeratedLink, int, ModerationSummary, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	conds := make([]string, 0, 2)
	args := make([]any, 0, 2)

	if t := strings.TrimSpace(search); t != "" {
		args = append(args, "%"+strings.ToLower(t)+"%")
		i := len(args)
		conds = append(conds, fmt.Sprintf("(LOWER(s.code) LIKE $%d OR LOWER(s.original_url) LIKE $%d OR LOWER(COALESCE(u.email, '')) LIKE $%d OR LOWER(COALESCE(u.username, '')) LIKE $%d)", i, i, i, i))
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "blocked":
		conds = append(conds, "s.is_blocked = TRUE")
	case "inactive":
		conds = append(conds, "s.is_active = FALSE")
	case "expired":
		conds = append(conds, "(s.expires_at IS NOT NULL AND s.expires_at <= NOW())")
	case "active":
		conds = append(conds, "(s.is_blocked = FALSE AND s.is_active = TRUE AND (s.expires_at IS NULL OR s.expires_at > NOW()))")
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var totalFiltered int
	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int FROM short_urls s LEFT JOIN users u ON u.id = s.user_id
	`+where, args...).Scan(&totalFiltered); err != nil {
		return nil, 0, ModerationSummary{}, err
	}

	listArgs := append(append([]any(nil), args...), pageSize, (page-1)*pageSize)
	query := fmt.Sprintf(`
		SELECT s.id, s.code, COALESCE(d.domain, ''), s.original_url, s.clicks,
		       s.is_active, s.is_blocked, (s.expires_at IS NOT NULL AND s.expires_at <= NOW()),
		       s.blocked_at, COALESCE(s.blocked_reason, ''),
		       COALESCE(u.email, ''), COALESCE(u.username, ''),
		       s.expires_at, s.created_at
		FROM short_urls s
		LEFT JOIN users u ON u.id = s.user_id
		LEFT JOIN custom_domains d ON d.id = s.domain_id
		%s
		ORDER BY s.is_blocked DESC, s.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(listArgs)-1, len(listArgs))

	rows, err := r.pool.Query(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, ModerationSummary{}, err
	}
	defer rows.Close()

	links := make([]ModeratedLink, 0)
	for rows.Next() {
		var l ModeratedLink
		if err := rows.Scan(
			&l.ID, &l.Code, &l.Domain, &l.OriginalURL, &l.Clicks,
			&l.IsActive, &l.IsBlocked, &l.IsExpired,
			&l.BlockedAt, &l.BlockedReason,
			&l.OwnerEmail, &l.OwnerUsername,
			&l.ExpiresAt, &l.CreatedAt,
		); err != nil {
			return nil, 0, ModerationSummary{}, err
		}
		links = append(links, l)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, ModerationSummary{}, err
	}

	var summary ModerationSummary
	if err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE is_blocked = FALSE AND is_active = TRUE AND (expires_at IS NULL OR expires_at > NOW()))::int,
			COUNT(*) FILTER (WHERE is_blocked = TRUE)::int,
			COUNT(*) FILTER (WHERE expires_at IS NOT NULL AND expires_at <= NOW())::int
		FROM short_urls
	`).Scan(&summary.Total, &summary.Active, &summary.Blocked, &summary.Expired); err != nil {
		return nil, 0, ModerationSummary{}, err
	}
	return links, totalFiltered, summary, nil
}

func (r *PostgresLinkModerationRepository) BlockLink(ctx context.Context, linkID, actorID, reason string) (ModeratedLink, error) {
	var reasonPtr, actorPtr *string
	if t := strings.TrimSpace(reason); t != "" {
		reasonPtr = &t
	}
	if t := strings.TrimSpace(actorID); t != "" {
		actorPtr = &t
	}
	var l ModeratedLink
	err := r.pool.QueryRow(ctx, `
		UPDATE short_urls s
		SET is_blocked = TRUE,
		    blocked_at = NOW(),
		    blocked_reason = $2,
		    blocked_by = $3,
		    updated_at = NOW()
		WHERE s.id = $1
		RETURNING s.id, s.code, COALESCE((SELECT d.domain FROM custom_domains d WHERE d.id = s.domain_id), ''),
		          s.original_url, s.clicks, s.is_active, s.is_blocked,
		          (s.expires_at IS NOT NULL AND s.expires_at <= NOW()),
		          s.blocked_at, COALESCE(s.blocked_reason, ''), s.expires_at, s.created_at
	`, linkID, reasonPtr, actorPtr).Scan(
		&l.ID, &l.Code, &l.Domain, &l.OriginalURL, &l.Clicks, &l.IsActive, &l.IsBlocked,
		&l.IsExpired, &l.BlockedAt, &l.BlockedReason, &l.ExpiresAt, &l.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ModeratedLink{}, ErrLinkNotFound
		}
		return ModeratedLink{}, err
	}
	return l, nil
}

func (r *PostgresLinkModerationRepository) UnblockLink(ctx context.Context, linkID string) (ModeratedLink, error) {
	var l ModeratedLink
	err := r.pool.QueryRow(ctx, `
		UPDATE short_urls s
		SET is_blocked = FALSE,
		    blocked_at = NULL,
		    blocked_reason = NULL,
		    blocked_by = NULL,
		    updated_at = NOW()
		WHERE s.id = $1
		RETURNING s.id, s.code, COALESCE((SELECT d.domain FROM custom_domains d WHERE d.id = s.domain_id), ''),
		          s.original_url, s.clicks, s.is_active, s.is_blocked,
		          (s.expires_at IS NOT NULL AND s.expires_at <= NOW()),
		          s.blocked_at, COALESCE(s.blocked_reason, ''), s.expires_at, s.created_at
	`, linkID).Scan(
		&l.ID, &l.Code, &l.Domain, &l.OriginalURL, &l.Clicks, &l.IsActive, &l.IsBlocked,
		&l.IsExpired, &l.BlockedAt, &l.BlockedReason, &l.ExpiresAt, &l.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return ModeratedLink{}, ErrLinkNotFound
		}
		return ModeratedLink{}, err
	}
	return l, nil
}

func (r *PostgresLinkModerationRepository) DeleteLink(ctx context.Context, linkID string) (string, string, error) {
	var code, domain string
	err := r.pool.QueryRow(ctx, `
		DELETE FROM short_urls s
		WHERE s.id = $1
		RETURNING s.code, COALESCE((SELECT d.domain FROM custom_domains d WHERE d.id = s.domain_id), '')
	`, linkID).Scan(&code, &domain)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return "", "", ErrLinkNotFound
		}
		return "", "", err
	}
	return code, domain, nil
}

type LinkModerationService struct {
	repo         LinkModerationRepository
	audit        AuditRecorder
	onInvalidate func(ctx context.Context, domainHost, code string)
}

func NewLinkModerationService(repo LinkModerationRepository) *LinkModerationService {
	return &LinkModerationService{repo: repo}
}

func (s *LinkModerationService) SetAuditRecorder(fn AuditRecorder) {
	s.audit = fn
}

func (s *LinkModerationService) SetCacheInvalidator(fn func(ctx context.Context, domainHost, code string)) {
	s.onInvalidate = fn
}

func (s *LinkModerationService) invalidate(ctx context.Context, domainHost, code string) {
	if s.onInvalidate != nil && strings.TrimSpace(code) != "" {
		s.onInvalidate(ctx, domainHost, code)
	}
}

func (s *LinkModerationService) List(ctx context.Context, search, status string, page, pageSize int) ([]ModeratedLink, int, ModerationSummary, error) {
	return s.repo.ListLinks(ctx, search, status, page, pageSize)
}

func (s *LinkModerationService) Block(ctx context.Context, actorID string, actorRole auth.Role, linkID, reason, ip string) (ModeratedLink, error) {
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		cleanReason = "Terdeteksi sebagai tautan berbahaya / melanggar kebijakan"
	}
	if len(cleanReason) > 500 {
		cleanReason = cleanReason[:500]
	}
	l, err := s.repo.BlockLink(ctx, strings.TrimSpace(linkID), actorID, cleanReason)
	if err != nil {
		return ModeratedLink{}, err
	}
	s.invalidate(ctx, l.Domain, l.Code)
	if s.audit != nil {
		s.audit(ctx, actorID, actorRole, "link.block", "short_url", l.ID, map[string]any{
			"code":   l.Code,
			"reason": cleanReason,
		}, ip)
	}
	return l, nil
}

func (s *LinkModerationService) Unblock(ctx context.Context, actorID string, actorRole auth.Role, linkID, ip string) (ModeratedLink, error) {
	l, err := s.repo.UnblockLink(ctx, strings.TrimSpace(linkID))
	if err != nil {
		return ModeratedLink{}, err
	}
	s.invalidate(ctx, l.Domain, l.Code)
	if s.audit != nil {
		s.audit(ctx, actorID, actorRole, "link.unblock", "short_url", l.ID, map[string]any{"code": l.Code}, ip)
	}
	return l, nil
}

func (s *LinkModerationService) Remove(ctx context.Context, actorID string, actorRole auth.Role, linkID, ip string) error {
	code, domain, err := s.repo.DeleteLink(ctx, strings.TrimSpace(linkID))
	if err != nil {
		return err
	}
	s.invalidate(ctx, domain, code)
	if s.audit != nil {
		s.audit(ctx, actorID, actorRole, "link.remove", "short_url", linkID, map[string]any{"code": code}, ip)
	}
	return nil
}

type LinkModerationHandler struct {
	service *LinkModerationService
	logger  *slog.Logger
}

func NewLinkModerationHandler(service *LinkModerationService, logger *slog.Logger) *LinkModerationHandler {
	return &LinkModerationHandler{service: service, logger: logger}
}

func (h *LinkModerationHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	links, totalFiltered, summary, err := h.service.List(r.Context(), q.Get("search"), q.Get("status"), page, pageSize)
	if err != nil {
		h.logger.Error("admin list links failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"links":         links,
		"totalFiltered": totalFiltered,
		"summary":       summary,
	})
}

func (h *LinkModerationHandler) Block(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	var req BlockLinkRequest
	_ = httpx.DecodeJSON(w, r, &req)
	l, err := h.service.Block(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"), req.Reason, clientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "Short URL berhasil diblokir.",
		"link":    l,
	})
}

func (h *LinkModerationHandler) Unblock(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	l, err := h.service.Unblock(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"), clientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "Blokir short URL berhasil dicabut.",
		"link":    l,
	})
}

func (h *LinkModerationHandler) Remove(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	if err := h.service.Remove(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"), clientIP(r)); err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{
		"message": "Short URL berhasil dihapus permanen.",
	})
}

func (h *LinkModerationHandler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrLinkNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrLinkNotFound.Error())
	default:
		h.logger.Error("admin link moderation error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
