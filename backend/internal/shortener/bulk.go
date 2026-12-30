package shortener

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

const (
	MaxBulkCreateItems   = 50
	MaxBulkPasswordItems = 10
)

type BulkCreateRequest struct {
	Items []CreateRequest `json:"items"`
}

type BulkCreateSummary struct {
	Total     int `json:"total"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
}

type BulkCreateItemResult struct {
	Index       int               `json:"index"`
	OK          bool              `json:"ok"`
	URL         *ShortURL         `json:"url,omitempty"`
	RetryLog    []string          `json:"retryLog,omitempty"`
	Error       string            `json:"error,omitempty"`
	Fields      map[string]string `json:"fields,omitempty"`
	Collision   bool              `json:"collision,omitempty"`
	Suggestions []string          `json:"suggestions,omitempty"`
}

type BulkCreateResponse struct {
	Message string                 `json:"message"`
	Summary BulkCreateSummary      `json:"summary"`
	Results []BulkCreateItemResult `json:"results"`
}

// BulkCreate creates multiple short URLs in one request with partial success semantics.
// Reuses Create per item so URL validation, domain ownership, tags, expiration, password, and collisions stay consistent.
func (s *Service) BulkCreate(ctx context.Context, userID string, actorRole auth.Role, guestKey string, req BulkCreateRequest, requestHost string) (BulkCreateResponse, error) {
	if len(req.Items) == 0 {
		return BulkCreateResponse{}, &auth.ValidationError{
			Message: "Daftar URL untuk bulk shortening tidak boleh kosong.",
			Fields:  map[string]string{"items": "Minimal 1 URL wajib dikirim."},
		}
	}
	if len(req.Items) > MaxBulkCreateItems {
		return BulkCreateResponse{}, &auth.ValidationError{
			Message: fmt.Sprintf("Maksimal %d URL per permintaan bulk.", MaxBulkCreateItems),
			Fields:  map[string]string{"items": fmt.Sprintf("Maksimal %d URL per permintaan bulk.", MaxBulkCreateItems)},
		}
	}

	passwordCount := 0
	for _, item := range req.Items {
		if item.Password != nil && strings.TrimSpace(*item.Password) != "" {
			passwordCount++
		}
	}
	if passwordCount > MaxBulkPasswordItems {
		return BulkCreateResponse{}, &auth.ValidationError{
			Message: fmt.Sprintf("Maksimal %d URL berpassword dalam satu permintaan bulk.", MaxBulkPasswordItems),
			Fields:  map[string]string{"items": fmt.Sprintf("Maksimal %d URL berpassword per batch untuk menjaga performa server.", MaxBulkPasswordItems)},
		}
	}

	results := make([]BulkCreateItemResult, 0, len(req.Items))
	summary := BulkCreateSummary{Total: len(req.Items)}

	for idx, item := range req.Items {
		if err := ctx.Err(); err != nil {
			results = append(results, BulkCreateItemResult{
				Index: idx,
				OK:    false,
				Error: "Permintaan dibatalkan sebelum item ini selesai diproses.",
			})
			summary.Failed++
			continue
		}

		resp, err := s.CreateWithRole(ctx, userID, actorRole, guestKey, item, requestHost)
		if err != nil {
			results = append(results, buildBulkFailureResult(idx, err))
			summary.Failed++
			continue
		}

		created := resp.URL
		results = append(results, BulkCreateItemResult{
			Index:    idx,
			OK:       true,
			URL:      &created,
			RetryLog: resp.RetryLog,
		})
		summary.Succeeded++
	}

	message := fmt.Sprintf("Berhasil membuat %d dari %d short URL.", summary.Succeeded, summary.Total)
	if summary.Failed == 0 {
		message = fmt.Sprintf("Semua %d short URL berhasil dibuat.", summary.Total)
	}

	return BulkCreateResponse{
		Message: message,
		Summary: summary,
		Results: results,
	}, nil
}

func buildBulkFailureResult(index int, err error) BulkCreateItemResult {
	res := BulkCreateItemResult{
		Index: index,
		OK:    false,
		Error: err.Error(),
	}
	var validationErr *auth.ValidationError
	var collisionErr *CollisionError
	if errors.As(err, &validationErr) {
		res.Error = validationErr.Message
		res.Fields = validationErr.Fields
	} else if errors.As(err, &collisionErr) {
		res.Error = collisionErr.Message
		res.Collision = true
		res.Suggestions = collisionErr.Suggestions
		res.RetryLog = collisionErr.RetryLog
	}
	return res
}

func (h *Handler) BulkCreate(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan untuk bulk URL shortening.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	var req BulkCreateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	resp, err := h.service.BulkCreate(r.Context(), actorID, actorRole, guestKeyFromRequest(r), req, r.Host)
	if err != nil {
		h.writeError(w, err)
		return
	}

	status := http.StatusCreated
	if resp.Summary.Succeeded == 0 && resp.Summary.Failed > 0 {
		status = http.StatusBadRequest
	} else if resp.Summary.Failed > 0 {
		status = http.StatusMultiStatus
	}

	httpx.WriteJSON(w, status, resp)
}
