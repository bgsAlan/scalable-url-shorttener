package analytics

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

type Handler struct {
	service *Service
	logger  *slog.Logger
}

func NewHandler(service *Service, logger *slog.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  logger,
	}
}

func parseQuery(r *http.Request) Query {
	q := r.URL.Query()
	includeBots := false
	if raw := strings.TrimSpace(q.Get("includeBots")); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			includeBots = parsed
		} else {
			includeBots = raw == "1"
		}
	}
	return Query{
		Range:       q.Get("range"),
		From:        q.Get("from"),
		To:          q.Get("to"),
		IncludeBots: includeBots,
		Scope:       q.Get("scope"),
	}
}

func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	resp, err := h.service.GetDashboard(r.Context(), actorID, actorRole, parseQuery(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) LinkDetail(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	resp, err := h.service.GetLinkAnalytics(r.Context(), actorID, actorRole, r.PathValue("id"), parseQuery(r))
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) LiveSnapshot(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	q := parseQuery(r)
	linkID := r.URL.Query().Get("linkId")

	resp, err := h.service.GetLiveSnapshot(r.Context(), actorID, actorRole, linkID, q.Scope, q.IncludeBots)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	linkID := r.URL.Query().Get("linkId")

	csvBytes, filename, err := h.service.ExportCSV(r.Context(), actorID, actorRole, linkID, parseQuery(r))
	if err != nil {
		h.writeError(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(csvBytes)
}

// Stream serves real-time click events using Server-Sent Events (SSE).
func (h *Handler) Stream(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.WriteError(w, http.StatusInternalServerError, "Streaming tidak didukung server.")
		return
	}

	q := r.URL.Query()
	scopeAll := actorRole == auth.RoleAdmin && strings.EqualFold(strings.TrimSpace(q.Get("scope")), "all")
	linkID := strings.TrimSpace(q.Get("linkId"))
	if linkID != "" {
		info, err := h.service.authorizeLink(r.Context(), actorID, actorRole, linkID)
		if err != nil {
			h.writeError(w, err)
			return
		}
		linkID = info.ID
		scopeAll = true // already authorized for this exact link
	}

	// Disable server WriteTimeout so the SSE connection remains open.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsubscribe := h.service.Hub().Subscribe(actorID, scopeAll, linkID)
	defer unsubscribe()

	fmt.Fprintf(w, "event: connected\ndata: {\"status\":\"ok\",\"time\":%q}\n\n", time.Now().UTC().Format(time.RFC3339))
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case event, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(LiveEvent{Event: event})
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: click\ndata: %s\n\n", payload)
			flusher.Flush()
		case <-heartbeat.C:
			fmt.Fprintf(w, ": heartbeat %d\n\n", time.Now().Unix())
			flusher.Flush()
		}
	}
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.Is(err, ErrLinkNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrLinkNotFound.Error())
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, ErrForbidden.Error())
	default:
		h.logger.Error("analytics handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
