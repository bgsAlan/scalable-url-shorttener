package access

import (
	"errors"
	"log/slog"
	"net/http"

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

func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	role := auth.UserRoleFromContext(r.Context())

	overview, err := h.service.GetOverview(r.Context(), userID, role)
	if err != nil {
		h.writeAccessError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, overview)
}

func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	search := r.URL.Query().Get("search")
	roleFilter := r.URL.Query().Get("role")

	resp, err := h.service.ListUsers(r.Context(), search, roleFilter)
	if err != nil {
		h.writeAccessError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) UpdateUserRole(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	targetID := r.PathValue("id")
	var req UpdateRoleRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, err := h.service.UpdateUserRole(r.Context(), actorID, targetID, req.Role)
	if err != nil {
		h.writeAccessError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, UpdateRoleResponse{
		Message: "Role pengguna berhasil diperbarui.",
		User:    user,
	})
}

func (h *Handler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	targetID := r.PathValue("id")
	if err := h.service.DeleteUser(r.Context(), actorID, targetID); err != nil {
		h.writeAccessError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, MessageResponse{
		Message: "Akun pengguna berhasil dihapus.",
	})
}

func (h *Handler) writeAccessError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.Is(err, ErrInvalidRole):
		httpx.WriteError(w, http.StatusBadRequest, ErrInvalidRole.Error())
	case errors.Is(err, auth.ErrUserNotFound):
		httpx.WriteError(w, http.StatusNotFound, "Pengguna tidak ditemukan.")
	case errors.Is(err, ErrSelfRoleChange):
		httpx.WriteError(w, http.StatusConflict, ErrSelfRoleChange.Error())
	case errors.Is(err, ErrSelfDelete):
		httpx.WriteError(w, http.StatusConflict, ErrSelfDelete.Error())
	case errors.Is(err, ErrLastAdmin):
		httpx.WriteError(w, http.StatusConflict, ErrLastAdmin.Error())
	default:
		h.logger.Error("access handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
