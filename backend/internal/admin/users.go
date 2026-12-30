package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

var (
	ErrSelfSuspend       = errors.New("anda tidak dapat menangguhkan akun Anda sendiri")
	ErrCannotSuspendAdmin = errors.New("admin terakhir tidak dapat ditangguhkan")
)

// AuditRecorder decouples admin handlers from the audit log repository for clean unit testing.
type AuditRecorder func(ctx context.Context, actorID string, actorRole auth.Role, action, targetType, targetID string, details map[string]any, ip string)

type AdminUserSummary struct {
	Total     int `json:"total"`
	Active    int `json:"active"`
	Suspended int `json:"suspended"`
	Admins    int `json:"admins"`
}

type SuspendUserRequest struct {
	Reason string `json:"reason"`
}

type UserAdminRepository interface {
	ListUsers(ctx context.Context, search, status, role string) ([]auth.User, AdminUserSummary, error)
	GetUserStatus(ctx context.Context, userID string) (auth.Role, bool, error)
	SuspendUser(ctx context.Context, targetID, actorID, reason string) (auth.User, error)
	RestoreUser(ctx context.Context, targetID string) (auth.User, error)
}

type PostgresUserAdminRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresUserAdminRepository(pool *pgxpool.Pool) *PostgresUserAdminRepository {
	return &PostgresUserAdminRepository{pool: pool}
}

func (r *PostgresUserAdminRepository) ListUsers(ctx context.Context, search, status, role string) ([]auth.User, AdminUserSummary, error) {
	conds := make([]string, 0, 3)
	args := make([]any, 0, 3)

	if t := strings.TrimSpace(search); t != "" {
		args = append(args, "%"+strings.ToLower(t)+"%")
		i := len(args)
		conds = append(conds, fmt.Sprintf("(LOWER(first_name) LIKE $%d OR LOWER(last_name) LIKE $%d OR LOWER(email) LIKE $%d OR LOWER(username) LIKE $%d)", i, i, i, i))
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active":
		conds = append(conds, "is_suspended = FALSE")
	case "suspended":
		conds = append(conds, "is_suspended = TRUE")
	}
	if rf := strings.ToLower(strings.TrimSpace(role)); rf == "admin" || rf == "user" {
		args = append(args, rf)
		conds = append(conds, fmt.Sprintf("role = $%d", len(args)))
	}

	query := `
		SELECT id, first_name, last_name, email, username, role,
		       is_suspended, suspended_at, COALESCE(suspended_reason, ''), created_at, updated_at
		FROM users
	`
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY is_suspended DESC, CASE WHEN role = 'admin' THEN 0 ELSE 1 END, created_at DESC"

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, AdminUserSummary{}, fmt.Errorf("list admin users: %w", err)
	}
	defer rows.Close()

	users := make([]auth.User, 0)
	for rows.Next() {
		var u auth.User
		if err := rows.Scan(
			&u.ID, &u.FirstName, &u.LastName, &u.Email, &u.Username, &u.Role,
			&u.IsSuspended, &u.SuspendedAt, &u.SuspendedReason, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return nil, AdminUserSummary{}, fmt.Errorf("scan admin user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, AdminUserSummary{}, err
	}

	var summary AdminUserSummary
	if err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE is_suspended = FALSE)::int,
			COUNT(*) FILTER (WHERE is_suspended = TRUE)::int,
			COUNT(*) FILTER (WHERE role = 'admin')::int
		FROM users
	`).Scan(&summary.Total, &summary.Active, &summary.Suspended, &summary.Admins); err != nil {
		return nil, AdminUserSummary{}, fmt.Errorf("summarize admin users: %w", err)
	}
	return users, summary, nil
}

func (r *PostgresUserAdminRepository) GetUserStatus(ctx context.Context, userID string) (auth.Role, bool, error) {
	var (
		role      auth.Role
		suspended bool
	)
	err := r.pool.QueryRow(ctx, `SELECT role, is_suspended FROM users WHERE id = $1`, userID).Scan(&role, &suspended)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return "", false, auth.ErrUserNotFound
		}
		return "", false, fmt.Errorf("get user status: %w", err)
	}
	return role, suspended, nil
}

func (r *PostgresUserAdminRepository) SuspendUser(ctx context.Context, targetID, actorID, reason string) (auth.User, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var role auth.Role
	if err := tx.QueryRow(ctx, `SELECT role FROM users WHERE id = $1 FOR UPDATE`, targetID).Scan(&role); err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return auth.User{}, auth.ErrUserNotFound
		}
		return auth.User{}, err
	}
	if role == auth.RoleAdmin {
		var activeAdmins int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM users WHERE role = 'admin' AND is_suspended = FALSE`).Scan(&activeAdmins); err != nil {
			return auth.User{}, err
		}
		if activeAdmins <= 1 {
			return auth.User{}, ErrCannotSuspendAdmin
		}
	}

	var reasonPtr *string
	if trimmed := strings.TrimSpace(reason); trimmed != "" {
		reasonPtr = &trimmed
	}
	var actorPtr *string
	if strings.TrimSpace(actorID) != "" {
		actorPtr = &actorID
	}

	var u auth.User
	err = tx.QueryRow(ctx, `
		UPDATE users
		SET is_suspended = TRUE,
		    suspended_at = NOW(),
		    suspended_reason = $2,
		    suspended_by = $3,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, first_name, last_name, email, username, role,
		          is_suspended, suspended_at, COALESCE(suspended_reason, ''), created_at, updated_at
	`, targetID, reasonPtr, actorPtr).Scan(
		&u.ID, &u.FirstName, &u.LastName, &u.Email, &u.Username, &u.Role,
		&u.IsSuspended, &u.SuspendedAt, &u.SuspendedReason, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return auth.User{}, fmt.Errorf("suspend user: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return u, nil
}

func (r *PostgresUserAdminRepository) RestoreUser(ctx context.Context, targetID string) (auth.User, error) {
	var u auth.User
	err := r.pool.QueryRow(ctx, `
		UPDATE users
		SET is_suspended = FALSE,
		    suspended_at = NULL,
		    suspended_reason = NULL,
		    suspended_by = NULL,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, first_name, last_name, email, username, role,
		          is_suspended, suspended_at, COALESCE(suspended_reason, ''), created_at, updated_at
	`, targetID).Scan(
		&u.ID, &u.FirstName, &u.LastName, &u.Email, &u.Username, &u.Role,
		&u.IsSuspended, &u.SuspendedAt, &u.SuspendedReason, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return auth.User{}, auth.ErrUserNotFound
		}
		return auth.User{}, fmt.Errorf("restore user: %w", err)
	}
	return u, nil
}

type UserAdminService struct {
	repo  UserAdminRepository
	audit AuditRecorder
}

func NewUserAdminService(repo UserAdminRepository) *UserAdminService {
	return &UserAdminService{repo: repo}
}

func (s *UserAdminService) SetAuditRecorder(fn AuditRecorder) {
	s.audit = fn
}

func (s *UserAdminService) List(ctx context.Context, search, status, role string) ([]auth.User, AdminUserSummary, error) {
	return s.repo.ListUsers(ctx, search, status, role)
}

func (s *UserAdminService) GetUserStatus(ctx context.Context, userID string) (auth.Role, bool, error) {
	return s.repo.GetUserStatus(ctx, userID)
}

func (s *UserAdminService) Suspend(ctx context.Context, actorID string, actorRole auth.Role, targetID, reason, ip string) (auth.User, error) {
	targetID = strings.TrimSpace(targetID)
	if actorID == targetID {
		return auth.User{}, ErrSelfSuspend
	}
	cleanReason := strings.TrimSpace(reason)
	if len(cleanReason) > 500 {
		cleanReason = cleanReason[:500]
	}
	u, err := s.repo.SuspendUser(ctx, targetID, actorID, cleanReason)
	if err != nil {
		return auth.User{}, err
	}
	if s.audit != nil {
		s.audit(ctx, actorID, actorRole, "user.suspend", "user", u.ID, map[string]any{
			"username": u.Username,
			"email":    u.Email,
			"reason":   cleanReason,
		}, ip)
	}
	return u, nil
}

func (s *UserAdminService) Restore(ctx context.Context, actorID string, actorRole auth.Role, targetID, ip string) (auth.User, error) {
	u, err := s.repo.RestoreUser(ctx, strings.TrimSpace(targetID))
	if err != nil {
		return auth.User{}, err
	}
	if s.audit != nil {
		s.audit(ctx, actorID, actorRole, "user.restore", "user", u.ID, map[string]any{
			"username": u.Username,
			"email":    u.Email,
		}, ip)
	}
	return u, nil
}

func clientIP(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if trimmed := strings.TrimSpace(first); trimmed != "" {
			return trimmed
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return strings.TrimSpace(host)
}

type UserAdminHandler struct {
	service *UserAdminService
	logger  *slog.Logger
}

func NewUserAdminHandler(service *UserAdminService, logger *slog.Logger) *UserAdminHandler {
	return &UserAdminHandler{service: service, logger: logger}
}

func (h *UserAdminHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	users, summary, err := h.service.List(r.Context(), q.Get("search"), q.Get("status"), q.Get("role"))
	if err != nil {
		h.logger.Error("admin list users failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"users":   users,
		"summary": summary,
	})
}

func (h *UserAdminHandler) Suspend(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	var req SuspendUserRequest
	_ = httpx.DecodeJSON(w, r, &req) // reason is optional

	u, err := h.service.Suspend(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"), req.Reason, clientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "Pengguna berhasil ditangguhkan.",
		"user":    u,
	})
}

func (h *UserAdminHandler) Restore(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	u, err := h.service.Restore(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"), clientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "Akun pengguna berhasil dipulihkan.",
		"user":    u,
	})
}

func (h *UserAdminHandler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrUserNotFound):
		httpx.WriteError(w, http.StatusNotFound, "Pengguna tidak ditemukan.")
	case errors.Is(err, ErrSelfSuspend), errors.Is(err, ErrCannotSuspendAdmin):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		h.logger.Error("admin user handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}

// Keep time import used cleanly if future helpers are added.
var _ = time.Now
