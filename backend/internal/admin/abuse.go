package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

var (
	ValidAbuseReasons = []string{"phishing", "malware", "spam", "scam", "copyright", "other"}
	ErrReportNotFound = errors.New("laporan abuse tidak ditemukan")
)

type AbuseReport struct {
	ID             string     `json:"id"`
	ShortURLID     *string    `json:"shortUrlId,omitempty"`
	Code           string     `json:"code"`
	OriginalURL    string     `json:"originalUrl,omitempty"`
	LinkBlocked    bool       `json:"linkBlocked"`
	ReporterEmail  string     `json:"reporterEmail,omitempty"`
	Reason         string     `json:"reason"`
	Details        string     `json:"details,omitempty"`
	Status         string     `json:"status"`
	ResolutionNote string     `json:"resolutionNote,omitempty"`
	ReviewedAt     *time.Time `json:"reviewedAt,omitempty"`
	ResolvedAt     *time.Time `json:"resolvedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
}

type AbuseSummary struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Reviewing int `json:"reviewing"`
	Resolved  int `json:"resolved"`
	Dismissed int `json:"dismissed"`
}

type SubmitAbuseReportRequest struct {
	Code          string `json:"code"`
	Reason        string `json:"reason"`
	Details       string `json:"details"`
	ReporterEmail string `json:"reporterEmail"`
}

type ResolveAbuseReportRequest struct {
	Action    string `json:"action"` // "resolved" | "dismissed"
	Note      string `json:"note"`
	BlockLink bool   `json:"blockLink"`
}

type AbuseRepository interface {
	FindShortURLIDByCode(ctx context.Context, code string) (*string, error)
	CreateReport(ctx context.Context, report AbuseReport, reporterIP string) (AbuseReport, error)
	ListReports(ctx context.Context, status string, search string) ([]AbuseReport, AbuseSummary, error)
	MarkReviewing(ctx context.Context, id, actorID string) (AbuseReport, error)
	ResolveReport(ctx context.Context, id, actorID, status, note string) (AbuseReport, error)
}

type PostgresAbuseRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresAbuseRepository(pool *pgxpool.Pool) *PostgresAbuseRepository {
	return &PostgresAbuseRepository{pool: pool}
}

func (r *PostgresAbuseRepository) FindShortURLIDByCode(ctx context.Context, code string) (*string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `SELECT id FROM short_urls WHERE LOWER(code) = LOWER($1) LIMIT 1`, strings.TrimSpace(code)).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &id, nil
}

func (r *PostgresAbuseRepository) CreateReport(ctx context.Context, rep AbuseReport, reporterIP string) (AbuseReport, error) {
	var emailPtr, detailsPtr, ipPtr *string
	if t := strings.TrimSpace(rep.ReporterEmail); t != "" {
		emailPtr = &t
	}
	if t := strings.TrimSpace(rep.Details); t != "" {
		detailsPtr = &t
	}
	if t := strings.TrimSpace(reporterIP); t != "" {
		ipPtr = &t
	}
	err := r.pool.QueryRow(ctx, `
		INSERT INTO abuse_reports (short_url_id, code, reporter_email, reporter_ip, reason, details)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, short_url_id, code, COALESCE(reporter_email, ''), reason, COALESCE(details, ''), status, created_at
	`, rep.ShortURLID, rep.Code, emailPtr, ipPtr, rep.Reason, detailsPtr).Scan(
		&rep.ID, &rep.ShortURLID, &rep.Code, &rep.ReporterEmail, &rep.Reason, &rep.Details, &rep.Status, &rep.CreatedAt,
	)
	if err != nil {
		return AbuseReport{}, fmt.Errorf("insert abuse report: %w", err)
	}
	return rep, nil
}

func (r *PostgresAbuseRepository) ListReports(ctx context.Context, status, search string) ([]AbuseReport, AbuseSummary, error) {
	conds := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if st := strings.ToLower(strings.TrimSpace(status)); slices.Contains([]string{"pending", "reviewing", "resolved", "dismissed"}, st) {
		args = append(args, st)
		conds = append(conds, fmt.Sprintf("a.status = $%d", len(args)))
	}
	if t := strings.TrimSpace(search); t != "" {
		args = append(args, "%"+strings.ToLower(t)+"%")
		i := len(args)
		conds = append(conds, fmt.Sprintf("(LOWER(a.code) LIKE $%d OR LOWER(COALESCE(a.details, '')) LIKE $%d OR LOWER(COALESCE(a.reporter_email, '')) LIKE $%d)", i, i, i))
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	query := `
		SELECT a.id, a.short_url_id, a.code, COALESCE(s.original_url, ''), COALESCE(s.is_blocked, FALSE),
		       COALESCE(a.reporter_email, ''), a.reason, COALESCE(a.details, ''), a.status,
		       COALESCE(a.resolution_note, ''), a.reviewed_at, a.resolved_at, a.created_at
		FROM abuse_reports a
		LEFT JOIN short_urls s ON s.id = a.short_url_id
	` + where + `
		ORDER BY CASE a.status WHEN 'pending' THEN 0 WHEN 'reviewing' THEN 1 ELSE 2 END, a.created_at DESC
	`
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, AbuseSummary{}, err
	}
	defer rows.Close()

	list := make([]AbuseReport, 0)
	for rows.Next() {
		var rep AbuseReport
		if err := rows.Scan(
			&rep.ID, &rep.ShortURLID, &rep.Code, &rep.OriginalURL, &rep.LinkBlocked,
			&rep.ReporterEmail, &rep.Reason, &rep.Details, &rep.Status,
			&rep.ResolutionNote, &rep.ReviewedAt, &rep.ResolvedAt, &rep.CreatedAt,
		); err != nil {
			return nil, AbuseSummary{}, err
		}
		list = append(list, rep)
	}
	if err := rows.Err(); err != nil {
		return nil, AbuseSummary{}, err
	}

	var s AbuseSummary
	if err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE status = 'pending')::int,
			COUNT(*) FILTER (WHERE status = 'reviewing')::int,
			COUNT(*) FILTER (WHERE status = 'resolved')::int,
			COUNT(*) FILTER (WHERE status = 'dismissed')::int
		FROM abuse_reports
	`).Scan(&s.Total, &s.Pending, &s.Reviewing, &s.Resolved, &s.Dismissed); err != nil {
		return nil, AbuseSummary{}, err
	}
	return list, s, nil
}

func (r *PostgresAbuseRepository) MarkReviewing(ctx context.Context, id, actorID string) (AbuseReport, error) {
	var actorPtr *string
	if strings.TrimSpace(actorID) != "" {
		actorPtr = &actorID
	}
	var rep AbuseReport
	err := r.pool.QueryRow(ctx, `
		UPDATE abuse_reports
		SET status = 'reviewing',
		    reviewed_by = $2,
		    reviewed_at = NOW()
		WHERE id = $1
		RETURNING id, short_url_id, code, COALESCE(reporter_email, ''), reason, COALESCE(details, ''),
		          status, COALESCE(resolution_note, ''), reviewed_at, resolved_at, created_at
	`, id, actorPtr).Scan(
		&rep.ID, &rep.ShortURLID, &rep.Code, &rep.ReporterEmail, &rep.Reason, &rep.Details,
		&rep.Status, &rep.ResolutionNote, &rep.ReviewedAt, &rep.ResolvedAt, &rep.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return AbuseReport{}, ErrReportNotFound
		}
		return AbuseReport{}, err
	}
	return rep, nil
}

func (r *PostgresAbuseRepository) ResolveReport(ctx context.Context, id, actorID, status, note string) (AbuseReport, error) {
	var actorPtr, notePtr *string
	if strings.TrimSpace(actorID) != "" {
		actorPtr = &actorID
	}
	if t := strings.TrimSpace(note); t != "" {
		notePtr = &t
	}
	var rep AbuseReport
	err := r.pool.QueryRow(ctx, `
		UPDATE abuse_reports
		SET status = $2,
		    resolution_note = $3,
		    resolved_by = $4,
		    resolved_at = NOW(),
		    reviewed_by = COALESCE(reviewed_by, $4),
		    reviewed_at = COALESCE(reviewed_at, NOW())
		WHERE id = $1
		RETURNING id, short_url_id, code, COALESCE(reporter_email, ''), reason, COALESCE(details, ''),
		          status, COALESCE(resolution_note, ''), reviewed_at, resolved_at, created_at
	`, id, status, notePtr, actorPtr).Scan(
		&rep.ID, &rep.ShortURLID, &rep.Code, &rep.ReporterEmail, &rep.Reason, &rep.Details,
		&rep.Status, &rep.ResolutionNote, &rep.ReviewedAt, &rep.ResolvedAt, &rep.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return AbuseReport{}, ErrReportNotFound
		}
		return AbuseReport{}, err
	}
	return rep, nil
}

func extractCodeFromInput(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.Index(trimmed, "/s/"); idx != -1 {
		trimmed = trimmed[idx+3:]
	}
	trimmed = strings.TrimPrefix(trimmed, "/")
	if qIdx := strings.IndexAny(trimmed, "?#/"); qIdx != -1 {
		trimmed = trimmed[:qIdx]
	}
	return strings.TrimSpace(trimmed)
}

type AbuseService struct {
	repo    AbuseRepository
	linkMod *LinkModerationService
	audit   AuditRecorder
}

func NewAbuseService(repo AbuseRepository, linkMod *LinkModerationService) *AbuseService {
	return &AbuseService{repo: repo, linkMod: linkMod}
}

func (s *AbuseService) SetAuditRecorder(fn AuditRecorder) {
	s.audit = fn
}

func (s *AbuseService) Submit(ctx context.Context, req SubmitAbuseReportRequest, ip string) (AbuseReport, error) {
	code := extractCodeFromInput(req.Code)
	if code == "" || len(code) > 64 {
		return AbuseReport{}, &auth.ValidationError{
			Message: "Kode atau URL short link wajib diisi.",
			Fields:  map[string]string{"code": "Kode wajib diisi."},
		}
	}
	reason := strings.ToLower(strings.TrimSpace(req.Reason))
	if !slices.Contains(ValidAbuseReasons, reason) {
		return AbuseReport{}, &auth.ValidationError{
			Message: "Alasan laporan tidak valid. Gunakan: " + strings.Join(ValidAbuseReasons, ", "),
			Fields:  map[string]string{"reason": "Alasan tidak valid."},
		}
	}
	details := strings.TrimSpace(req.Details)
	if len(details) > 2000 {
		details = details[:2000]
	}
	email := strings.ToLower(strings.TrimSpace(req.ReporterEmail))
	if email != "" && !auth.IsValidEmail(email) {
		return AbuseReport{}, &auth.ValidationError{
			Message: "Format email pelapor tidak valid.",
			Fields:  map[string]string{"reporterEmail": "Email tidak valid."},
		}
	}

	linkID, err := s.repo.FindShortURLIDByCode(ctx, code)
	if err != nil {
		return AbuseReport{}, err
	}
	return s.repo.CreateReport(ctx, AbuseReport{
		ShortURLID:    linkID,
		Code:          code,
		ReporterEmail: email,
		Reason:        reason,
		Details:       details,
	}, ip)
}

func (s *AbuseService) List(ctx context.Context, status, search string) ([]AbuseReport, AbuseSummary, error) {
	return s.repo.ListReports(ctx, status, search)
}

func (s *AbuseService) Review(ctx context.Context, actorID string, actorRole auth.Role, id, ip string) (AbuseReport, error) {
	rep, err := s.repo.MarkReviewing(ctx, strings.TrimSpace(id), actorID)
	if err != nil {
		return AbuseReport{}, err
	}
	if s.audit != nil {
		s.audit(ctx, actorID, actorRole, "abuse.review", "abuse_report", rep.ID, map[string]any{"code": rep.Code}, ip)
	}
	return rep, nil
}

func (s *AbuseService) Resolve(ctx context.Context, actorID string, actorRole auth.Role, id string, req ResolveAbuseReportRequest, ip string) (AbuseReport, error) {
	status := strings.ToLower(strings.TrimSpace(req.Action))
	if status == "" {
		status = "resolved"
	}
	if status != "resolved" && status != "dismissed" {
		return AbuseReport{}, &auth.ValidationError{Message: "Status resolusi harus 'resolved' atau 'dismissed'."}
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > 1000 {
		note = note[:1000]
	}

	rep, err := s.repo.ResolveReport(ctx, strings.TrimSpace(id), actorID, status, note)
	if err != nil {
		return AbuseReport{}, err
	}

	if req.BlockLink && rep.ShortURLID != nil && *rep.ShortURLID != "" && s.linkMod != nil {
		reason := fmt.Sprintf("Diblokir dari laporan abuse (%s)", rep.Reason)
		if note != "" {
			reason += ": " + note
		}
		_, _ = s.linkMod.Block(ctx, actorID, actorRole, *rep.ShortURLID, reason, ip)
		rep.LinkBlocked = true
	}

	if s.audit != nil {
		s.audit(ctx, actorID, actorRole, "abuse.resolve", "abuse_report", rep.ID, map[string]any{
			"code":      rep.Code,
			"status":    status,
			"blockLink": req.BlockLink,
		}, ip)
	}
	return rep, nil
}

type AbuseHandler struct {
	service *AbuseService
	logger  *slog.Logger
}

func NewAbuseHandler(service *AbuseService, logger *slog.Logger) *AbuseHandler {
	return &AbuseHandler{service: service, logger: logger}
}

func (h *AbuseHandler) Submit(w http.ResponseWriter, r *http.Request) {
	var req SubmitAbuseReportRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rep, err := h.service.Submit(r.Context(), req, clientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"message": "Laporan berhasil diterima dan akan ditinjau oleh tim administrator.",
		"report":  rep,
	})
}

func (h *AbuseHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, summary, err := h.service.List(r.Context(), q.Get("status"), q.Get("search"))
	if err != nil {
		h.logger.Error("admin list abuse reports failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"reports": list,
		"summary": summary,
	})
}

func (h *AbuseHandler) Review(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	rep, err := h.service.Review(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"), clientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "Laporan ditandai sedang ditinjau.",
		"report":  rep,
	})
}

func (h *AbuseHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	var req ResolveAbuseReportRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rep, err := h.service.Resolve(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"), req, clientIP(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "Laporan berhasil diselesaikan.",
		"report":  rep,
	})
}

func (h *AbuseHandler) writeError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.Is(err, ErrReportNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrReportNotFound.Error())
	default:
		h.logger.Error("abuse handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
