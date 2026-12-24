package profile

import (
	"errors"
	"log/slog"
	"net/http"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

type Handler struct {
	service      *Service
	logger       *slog.Logger
	cookieName   string
	cookieSecure bool
	cookieMaxAge int
}

// Dependencies Injection
func NewHandler(service *Service, logger *slog.Logger, cookieName string, cookieSecure bool, cookieMaxAge int) *Handler {
	return &Handler{
		service:      service,
		logger:       logger,
		cookieName:   cookieName,
		cookieSecure: cookieSecure,
		cookieMaxAge: cookieMaxAge,
	}
}

func (h *Handler) GetProfile(w http.ResponseWriter, r *http.Request) {
	//cek user id llewat context auth
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan")
		return
	}
	//ambil profile dari userID valid lewat service
	user, err := h.service.GetProfile(r.Context(), userID)
	if err != nil {
		h.writeProfileError(w, err)
		return
	}

	//return
	httpx.WriteJSON(w, http.StatusOK,  map[string]auth.User{"user": user})

}

func (h *Handler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	var req UpdateProfileRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, token, err := h.service.UpdateProfile(r.Context(), userID, req)
	if err != nil {
		h.writeProfileError(w, err)
		return
	}

	h.setAuthCookie(w, token)
	httpx.WriteJSON(w, http.StatusOK, UpdateProfileResponse{
		Message: "Profil berhasil diperbarui.",
		User:    user,
	})
}

func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	var req ChangePasswordRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.service.ChangePassword(r.Context(), userID, req); err != nil {
		h.writeProfileError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, MessageResponse{
		Message: "Password berhasil diperbarui.",
	})
}

func (h *Handler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	var req DeleteAccountRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.service.DeleteAccount(r.Context(), userID, req); err != nil {
		h.writeProfileError(w, err)
		return
	}

	h.clearAuthCookie(w)
	httpx.WriteJSON(w, http.StatusOK, MessageResponse{
		Message: "Akun berhasil dihapus.",
	})
}

func (h *Handler) setAuthCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   h.cookieMaxAge,
	})
}

func (h *Handler) clearAuthCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (h *Handler) writeProfileError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.Is(err, auth.ErrEmailTaken):
		httpx.WriteError(w, http.StatusConflict, "Email sudah terdaftar.")
	case errors.Is(err, auth.ErrUsernameTaken):
		httpx.WriteError(w, http.StatusConflict, "Username sudah digunakan.")
	case errors.Is(err, auth.ErrUserNotFound):
		httpx.WriteError(w, http.StatusUnauthorized, "Akun tidak ditemukan.")
	default:
		h.logger.Error("profile handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
