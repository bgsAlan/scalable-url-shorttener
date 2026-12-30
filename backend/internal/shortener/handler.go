package shortener

import (
	"errors"
	"log/slog"
	"net"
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

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req CreateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	userID, _ := auth.UserIDFromContext(r.Context())
	resp, err := h.service.Create(r.Context(), userID, guestKeyFromRequest(r), req, r.Host)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, resp)
}

func (h *Handler) Quota(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	quota, err := h.service.GetGuestQuota(r.Context(), userID, guestKeyFromRequest(r))
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, quota)
}

func clientIPFromRequest(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if trimmed := strings.TrimSpace(first); trimmed != "" {
			return trimmed
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	remote := strings.TrimSpace(r.RemoteAddr)
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return remote
	}
	return strings.TrimSpace(host)
}

func firstNonEmptyHeader(r *http.Request, names ...string) string {
	for _, name := range names {
		if v := strings.TrimSpace(r.Header.Get(name)); v != "" {
			return v
		}
	}
	return ""
}

func buildClickMeta(r *http.Request, shortURLID string, ownerID *string, code, destinationURL string, redirectStatus int) ClickMeta {
	return ClickMeta{
		ShortURLID:     shortURLID,
		OwnerID:        ownerID,
		Code:           code,
		DestinationURL: destinationURL,
		RedirectStatus: redirectStatus,
		ClientIP:       clientIPFromRequest(r),
		UserAgent:      r.UserAgent(),
		Referrer:       r.Referer(),
		RawQuery:       r.URL.RawQuery,
		CountryHeader:  firstNonEmptyHeader(r, "CF-IPCountry", "X-Vercel-IP-Country", "X-Country-Code", "X-Geo-Country"),
		CityHeader:     firstNonEmptyHeader(r, "CF-IPCity", "X-Vercel-IP-City", "X-City", "X-Geo-City"),
		ClickedAt:      time.Now().UTC(),
	}
}

func guestKeyFromRequest(r *http.Request) string {
	remote := strings.TrimSpace(r.RemoteAddr)
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	host = strings.TrimSpace(host)
	if host == "::1" {
		host = "127.0.0.1"
	}
	if host == "" {
		host = "unknown"
	}
	return "ip:" + host
}

func (h *Handler) CheckAlias(w http.ResponseWriter, r *http.Request) {
	alias := r.URL.Query().Get("alias")
	resp, err := h.service.CheckAlias(r.Context(), alias)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) GenerateCode(w http.ResponseWriter, r *http.Request) {
	length := DefaultCodeLength
	if raw := r.URL.Query().Get("length"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			httpx.WriteValidationError(w, "Parameter length harus berupa angka.", map[string]string{
				"length": "Parameter length harus berupa angka.",
			})
			return
		}
		length = parsed
	}

	code, usedLen, err := h.service.GenerateUniquePreviewCode(r.Context(), length)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, GenerateCodeResponse{
		Code:   code,
		Length: usedLen,
	})
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	query := r.URL.Query()
	var (
		redirectCode int
		page         int
		pageSize     int
	)

	if raw := strings.TrimSpace(query.Get("redirectCode")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			httpx.WriteValidationError(w, "Parameter redirectCode harus berupa angka (301, 302, atau 307).", map[string]string{
				"redirectCode": "Parameter redirectCode harus berupa angka.",
			})
			return
		}
		redirectCode = parsed
	}

	if raw := strings.TrimSpace(query.Get("page")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			httpx.WriteValidationError(w, "Parameter page harus berupa angka minimal 1.", map[string]string{
				"page": "Parameter page harus berupa angka minimal 1.",
			})
			return
		}
		page = parsed
	}

	if raw := strings.TrimSpace(query.Get("pageSize")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			httpx.WriteValidationError(w, "Parameter pageSize harus berupa angka minimal 1.", map[string]string{
				"pageSize": "Parameter pageSize harus berupa angka minimal 1.",
			})
			return
		}
		pageSize = parsed
	}

	resp, err := h.service.List(r.Context(), actorID, actorRole, ListQuery{
		Search:       query.Get("search"),
		Mode:         query.Get("mode"),
		Scope:        query.Get("scope"),
		Status:       query.Get("status"),
		LinkStatus:   query.Get("linkStatus"),
		RedirectCode: redirectCode,
		Tag:          query.Get("tag"),
		DomainID:     query.Get("domainId"),
		SortBy:       query.Get("sortBy"),
		SortDir:      query.Get("sortDir"),
		Page:         page,
		PageSize:     pageSize,
	})
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) GetByID(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	targetID := r.PathValue("id")
	response, err := h.service.GetByID(r.Context(), actorID, actorRole, targetID)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, response)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	targetID := r.PathValue("id")

	var req UpdateLinkRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.service.Update(r.Context(), actorID, actorRole, targetID, req, r.Host)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, UpdateLinkResponse{
		Message: "Short URL berhasil diperbarui.",
		URL:     updated,
	})
}

func (h *Handler) Activate(w http.ResponseWriter, r *http.Request) {
	h.setActive(w, r, true, "Short URL berhasil diaktifkan.")
}

func (h *Handler) Deactivate(w http.ResponseWriter, r *http.Request) {
	h.setActive(w, r, false, "Short URL berhasil dinonaktifkan.")
}

func (h *Handler) setActive(w http.ResponseWriter, r *http.Request, active bool, message string) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	targetID := r.PathValue("id")

	updated, err := h.service.SetActive(r.Context(), actorID, actorRole, targetID, active)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, SetActiveResponse{
		Message: message,
		URL:     updated,
	})
}

func (h *Handler) UpdateExpiration(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	targetID := r.PathValue("id")

	var req UpdateExpirationRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.service.UpdateExpiration(r.Context(), actorID, actorRole, targetID, req.ExpiresAt)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, UpdateExpirationResponse{
		Message: "Waktu kedaluwarsa short URL berhasil diperbarui.",
		URL:     updated,
	})
}

func (h *Handler) UpdatePassword(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	targetID := r.PathValue("id")

	var req UpdatePasswordRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.service.UpdatePassword(r.Context(), actorID, actorRole, targetID, req.Password)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, UpdatePasswordResponse{
		Message: "Password short URL berhasil diperbarui.",
		URL:     updated,
	})
}

func (h *Handler) UpdateRedirectCode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actorID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}

	actorRole := auth.UserRoleFromContext(ctx)
	targetID := r.PathValue("id")

	var req UpdateRedirectCodeRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.service.UpdateRedirectCode(ctx, actorID, actorRole, targetID, req.RedirectCode)
	if err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, UpdateRedirectCodeResponse{
		Message: "Kode redirect short URL berhasil diperbarui.",
		URL:     updated,
	})
}

func redirectCacheControl(statusCode int) string {
	if statusCode == http.StatusMovedPermanently {
		return "public, max-age=60"
	}
	return "no-store"
}

func (h *Handler) Unlock(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	var req UnlockRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	resp, err := h.service.UnlockByCodeWithHost(r.Context(), code, req.Password, r.Host)
	if err != nil {
		h.writeError(w, err)
		return
	}

	h.service.RecordClickAsync(buildClickMeta(r, resp.ShortURLID, resp.OwnerID, resp.Code, resp.NormalizedURL, http.StatusOK))

	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	targetID := r.PathValue("id")

	if err := h.service.Delete(r.Context(), actorID, actorRole, targetID); err != nil {
		h.writeError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, MessageResponse{
		Message: "Short URL berhasil dihapus.",
	})
}

func (h *Handler) Resolve(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	resp, err := h.service.ResolveByCode(r.Context(), code)
	if err != nil {
		h.writeError(w, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) ValidateStatusByCode(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	resp, err := h.service.ValidateLinkStatusByCode(r.Context(), code)
	if err != nil {
		h.writeError(w, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) ValidateStatusByID(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	targetID := r.PathValue("id")

	resp, err := h.service.ValidateLinkStatusByID(r.Context(), actorID, actorRole, targetID)
	if err != nil {
		h.writeError(w, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) Redirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	var (
		item ShortURL
		err  error
	)
	if r.Method == http.MethodHead {
		item, err = h.service.ResolveForHeadWithHost(r.Context(), code, r.Host)
	} else {
		item, err = h.service.ResolveForRedirectWithHost(r.Context(), code, r.Host)
	}
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
			return
		}
		if errors.Is(err, ErrLinkBlocked) {
			httpx.WriteError(w, http.StatusUnavailableForLegalReasons, ErrLinkBlocked.Error())
			return
		}
		if errors.Is(err, ErrLinkInactive) {
			httpx.WriteError(w, http.StatusLocked, ErrLinkInactive.Error())
			return
		}
		if errors.Is(err, ErrExpired) {
			httpx.WriteError(w, http.StatusGone, ErrExpired.Error())
			return
		}
		if errors.Is(err, ErrPasswordRequired) {
			if wantsHTML(r) {
				renderUnlockPage(w, http.StatusUnauthorized, unlockPageData{
					Code:   code,
					Locked: true,
				})
				return
			}
			httpx.WriteError(w, http.StatusUnauthorized, ErrPasswordRequired.Error())
			return
		}
		if errors.Is(err, ErrUnsafeTarget) {
			httpx.WriteError(w, http.StatusUnprocessableEntity, ErrUnsafeTarget.Error())
			return
		}
		h.logger.Error("short url redirect error", "code", code, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		return
	}

	statusCode := item.RedirectCode
	if statusCode == 0 {
		statusCode = DefaultRedirectCode
	}

	w.Header().Set("Cache-Control", redirectCacheControl(statusCode))
	w.Header().Set("Referrer-Policy", "no-referrer-when-downgrade")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if r.Method == http.MethodHead {
		w.Header().Set("Location", item.NormalizedURL)
		w.WriteHeader(statusCode)
		return
	}

	h.service.RecordClickAsync(buildClickMeta(r, item.ID, item.UserID, item.Code, item.NormalizedURL, statusCode))
	http.Redirect(w, r, item.NormalizedURL, statusCode)
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	var collisionErr *CollisionError
	var guestLimitErr *GuestLimitError

	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.As(err, &guestLimitErr):
		httpx.WriteJSON(w, http.StatusTooManyRequests, guestLimitErrorResponse{
			Error:      guestLimitErr.Message,
			GuestQuota: guestLimitErr.Quota,
		})
	case errors.As(err, &collisionErr):
		httpx.WriteJSON(w, http.StatusConflict, collisionErrorResponse{
			Error:       collisionErr.Message,
			Field:       collisionErr.Field,
			Collision:   true,
			Reason:      collisionErr.Reason,
			Suggestions: collisionErr.Suggestions,
			RetryLog:    collisionErr.RetryLog,
		})
	case errors.Is(err, ErrInvalidCode):
		httpx.WriteError(w, http.StatusBadRequest, ErrInvalidCode.Error())
	case errors.Is(err, ErrInvalidRedirectCode):
		httpx.WriteError(w, http.StatusBadRequest, ErrInvalidRedirectCode.Error())
	case errors.Is(err, ErrUnsafeTarget):
		httpx.WriteError(w, http.StatusUnprocessableEntity, ErrUnsafeTarget.Error())
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrTagNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrTagTaken):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrInvalidTag):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrLinkBlocked):
		httpx.WriteError(w, http.StatusUnavailableForLegalReasons, ErrLinkBlocked.Error())
	case errors.Is(err, ErrLinkInactive):
		httpx.WriteError(w, http.StatusLocked, ErrLinkInactive.Error())
	case errors.Is(err, ErrExpired):
		httpx.WriteError(w, http.StatusGone, ErrExpired.Error())
	case errors.Is(err, ErrPasswordRequired):
		httpx.WriteError(w, http.StatusUnauthorized, ErrPasswordRequired.Error())
	case errors.Is(err, ErrInvalidPassword):
		httpx.WriteError(w, http.StatusUnauthorized, ErrInvalidPassword.Error())
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, ErrForbidden.Error())
	case errors.Is(err, ErrCodeTaken):
		httpx.WriteJSON(w, http.StatusConflict, collisionErrorResponse{
			Error:     ErrCodeTaken.Error(),
			Field:     "customAlias",
			Collision: true,
			Reason:    "taken",
		})
	case errors.Is(err, ErrCollisionExhaust):
		httpx.WriteJSON(w, http.StatusConflict, collisionErrorResponse{
			Error:     ErrCollisionExhaust.Error(),
			Field:     "code",
			Collision: true,
			Reason:    "exhausted",
		})
	default:
		h.logger.Error("shortener handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
