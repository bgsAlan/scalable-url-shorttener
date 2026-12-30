package domain

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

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

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	var req CreateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.service.Create(r.Context(), actorID, req)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, CreateResponse{
		Message: "Custom domain berhasil ditambahkan. Pasang DNS TXT record lalu jalankan verifikasi.",
		Domain:  created,
	})
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	scopeAll := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scope")), "all")

	domains, err := h.service.List(r.Context(), actorID, actorRole, scopeAll)
	if err != nil {
		h.writeError(w, err)
		return
	}
	if domains == nil {
		domains = []CustomDomain{}
	}

	httpx.WriteJSON(w, http.StatusOK, ListResponse{Domains: domains})
}

func (h *Handler) GetByID(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	item, err := h.service.GetByID(r.Context(), actorID, actorRole, r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, DetailResponse{Domain: item})
}

func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	resp, err := h.service.Verify(r.Context(), actorID, actorRole, r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}

	status := http.StatusOK
	if !resp.Verified {
		status = http.StatusUnprocessableEntity
	}
	httpx.WriteJSON(w, status, resp)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	if err := h.service.Delete(r.Context(), actorID, actorRole, r.PathValue("id")); err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, MessageResponse{Message: "Custom domain berhasil dihapus."})
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.Is(err, ErrInvalidDomain), errors.Is(err, ErrReservedDomain):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, ErrForbidden.Error())
	case errors.Is(err, ErrDomainTaken):
		httpx.WriteError(w, http.StatusConflict, ErrDomainTaken.Error())
	case errors.Is(err, ErrNotVerified):
		httpx.WriteError(w, http.StatusUnprocessableEntity, ErrNotVerified.Error())
	default:
		h.logger.Error("domain handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
