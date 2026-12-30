package auth

import (
	"errors"
	"log/slog"
	"net/http"

	"scalable-url-shortener/backend/internal/httpx"
)

type Handler struct {
	service      *Service
	logger       *slog.Logger
	cookieName   string
	cookieSecure bool
	cookieMaxAge int
}

//dependecies injection
func NewHandler(service *Service, logger *slog.Logger, cookieName string, cookieSecure bool, cookieMaxAge int) *Handler {
	return &Handler{
		service:      service,
		logger:       logger,
		cookieName:   cookieName,
		cookieSecure: cookieSecure,
		cookieMaxAge: cookieMaxAge,
	}
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	resp, err := h.service.Register(r.Context(), req)
	if err != nil {
		h.writeAuthError(w, err)
		return
	}

	h.setAuthCookie(w, resp.Token)
	httpx.WriteJSON(w, http.StatusCreated, resp)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	resp, err := h.service.Login(r.Context(), req)
	if err != nil {
		h.writeAuthError(w, err)
		return
	}

	h.setAuthCookie(w, resp.Token)
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) Logout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]string{
		"message": "Logout berhasil.",
	})
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	user, err := h.service.GetCurrentUser(r.Context(), userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			httpx.WriteError(w, http.StatusUnauthorized, "Akun tidak ditemukan.")
			return
		}
		h.logger.Error("get current user failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]User{"user": user})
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

func (h *Handler) writeAuthError(w http.ResponseWriter, err error) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.Is(err, ErrEmailTaken):
		httpx.WriteError(w, http.StatusConflict, "Email sudah terdaftar.")
	case errors.Is(err, ErrUsernameTaken):
		httpx.WriteError(w, http.StatusConflict, "Username sudah digunakan.")
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, ErrInvalidCredentials.Error())
	case errors.Is(err, ErrUserSuspended):
		httpx.WriteError(w, http.StatusForbidden, ErrUserSuspended.Error())
	default:
		h.logger.Error("auth handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
