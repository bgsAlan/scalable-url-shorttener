package developer

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"scalable-url-shortener/backend/internal/analytics"
	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
	"scalable-url-shortener/backend/internal/shortener"
)

type apiKeyContextKey string

const keyCtxKey apiKeyContextKey = "developer_api_key"

// APIKeyFromContext returns the authenticated API key attached by RequireAPIKey.
func APIKeyFromContext(ctx context.Context) (APIKey, bool) {
	k, ok := ctx.Value(keyCtxKey).(APIKey)
	return k, ok && k.ID != ""
}

// UserStatusChecker validates that the API key owner is active (not suspended/deleted).
type UserStatusChecker func(ctx context.Context, userID string) (auth.Role, bool, error)

// UsageMiddlewareHook enforces rate limits/quotas and records usage metrics.
type UsageMiddlewareHook interface {
	CheckLimit(ctx context.Context, key APIKey, ownerRole auth.Role) (allowed bool, retryAfterSec int, remainingDay int, reason string, err error)
	RecordAsync(key APIKey, method, path string, statusCode int, latencyMs int, ipAddress string)
}

// LinkEventEmitter dispatches webhook notifications for link mutations.
type LinkEventEmitter func(userID string, eventType string, payload map[string]any)

// PublicAPIHandler serves the versioned /api/v1 REST API authenticated by API keys.
type PublicAPIHandler struct {
	keyService    *APIKeyService
	shortenerSvc  *shortener.Service
	analyticsSvc  *analytics.Service
	checkUser     UserStatusChecker
	usageHook     UsageMiddlewareHook
	eventEmitter  LinkEventEmitter
	logger        *slog.Logger
}

func NewPublicAPIHandler(
	keyService *APIKeyService,
	shortenerSvc *shortener.Service,
	analyticsSvc *analytics.Service,
	logger *slog.Logger,
) *PublicAPIHandler {
	return &PublicAPIHandler{
		keyService:   keyService,
		shortenerSvc: shortenerSvc,
		analyticsSvc: analyticsSvc,
		logger:       logger,
	}
}

func (h *PublicAPIHandler) SetUserStatusChecker(fn UserStatusChecker) {
	h.checkUser = fn
}

func (h *PublicAPIHandler) SetUsageHook(hook UsageMiddlewareHook) {
	h.usageHook = hook
}

func (h *PublicAPIHandler) SetEventEmitter(fn LinkEventEmitter) {
	h.eventEmitter = fn
}

func extractAPIKey(r *http.Request) string {
	if xk := strings.TrimSpace(r.Header.Get("X-API-Key")); xk != "" {
		return xk
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		token := strings.TrimSpace(authHeader[7:])
		if strings.HasPrefix(token, APIKeyPrefix) {
			return token
		}
	}
	return ""
}

func requestIP(r *http.Request) string {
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

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// RequireAPIKey authenticates requests using X-API-Key or Bearer rk_live_... token, verifies scope, and records usage.
func (h *PublicAPIHandler) RequireAPIKey(requiredScope string, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rawKey := extractAPIKey(r)
		if rawKey == "" {
			httpx.WriteError(w, http.StatusUnauthorized, "API key diperlukan. Kirim melalui header X-API-Key atau Authorization: Bearer rk_live_...")
			return
		}

		key, err := h.keyService.AuthenticateKey(r.Context(), rawKey)
		if err != nil {
			switch {
			case errors.Is(err, ErrAPIKeyRevoked):
				httpx.WriteError(w, http.StatusUnauthorized, "API key sudah dicabut.")
			case errors.Is(err, ErrAPIKeyExpired):
				httpx.WriteError(w, http.StatusUnauthorized, "API key sudah kedaluwarsa.")
			default:
				httpx.WriteError(w, http.StatusUnauthorized, "API key tidak valid.")
			}
			return
		}

		role := auth.RoleUser
		if h.checkUser != nil {
			resolvedRole, suspended, err := h.checkUser(r.Context(), key.UserID)
			if err != nil {
				if errors.Is(err, auth.ErrUserNotFound) {
					httpx.WriteError(w, http.StatusUnauthorized, "Pemilik API key tidak ditemukan.")
					return
				}
				h.logger.Error("check api key owner failed", "error", err)
				httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
				return
			}
			if suspended {
				httpx.WriteError(w, http.StatusForbidden, "Akun pemilik API key sedang ditangguhkan.")
				return
			}
			if auth.IsValidAccountRole(resolvedRole) {
				role = resolvedRole
			}
		}

		if requiredScope != "" && !key.HasScope(requiredScope) {
			httpx.WriteError(w, http.StatusForbidden, "API key tidak memiliki scope '"+requiredScope+"'.")
			return
		}

		if h.usageHook != nil {
			allowed, retryAfter, remainingDay, reason, err := h.usageHook.CheckLimit(r.Context(), key, role)
			if err != nil {
				h.logger.Error("api usage check failed", "error", err)
			} else {
				w.Header().Set("X-RateLimit-Limit", strconv.Itoa(key.RateLimitPerMin))
				w.Header().Set("X-Daily-Quota-Limit", strconv.Itoa(key.DailyQuota))
				w.Header().Set("X-Daily-Quota-Remaining", strconv.Itoa(remainingDay))
				if !allowed {
					if retryAfter > 0 {
						w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
					}
					h.usageHook.RecordAsync(key, r.Method, r.URL.Path, http.StatusTooManyRequests, int(time.Since(start).Milliseconds()), requestIP(r))
					httpx.WriteError(w, http.StatusTooManyRequests, reason)
					return
				}
			}
		}

		ctx := context.WithValue(r.Context(), keyCtxKey, key)
		sw := &statusCaptureWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r.WithContext(ctx))

		if h.usageHook != nil {
			h.usageHook.RecordAsync(key, r.Method, r.URL.Path, sw.status, int(time.Since(start).Milliseconds()), requestIP(r))
		} else {
			go func(id string) {
				bg, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = h.keyService.repo.IncrementUsage(bg, id)
			}(key.ID)
		}

		_ = role // role is stored cleanly if needed in future handlers
	})
}

func (h *PublicAPIHandler) CreateLink(w http.ResponseWriter, r *http.Request) {
	key, ok := APIKeyFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "API key tidak valid.")
		return
	}

	var req shortener.CreateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	role := h.resolveRole(r.Context(), key.UserID)
	resp, err := h.shortenerSvc.CreateWithRole(r.Context(), key.UserID, role, "", req, r.Host)
	if err != nil {
		h.writeShortenerError(w, err)
		return
	}

	if h.eventEmitter != nil {
		h.eventEmitter(key.UserID, EventLinkCreated, map[string]any{
			"id":          resp.URL.ID,
			"code":        resp.URL.Code,
			"originalUrl": resp.URL.OriginalURL,
			"mode":        resp.URL.Mode,
			"createdAt":   resp.URL.CreatedAt,
		})
	}

	httpx.WriteJSON(w, http.StatusCreated, resp)
}

func (h *PublicAPIHandler) ListLinks(w http.ResponseWriter, r *http.Request) {
	key, ok := APIKeyFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "API key tidak valid.")
		return
	}

	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	redirectCode, _ := strconv.Atoi(q.Get("redirectCode"))

	role := h.resolveRole(r.Context(), key.UserID)
	resp, err := h.shortenerSvc.List(r.Context(), key.UserID, role, shortener.ListQuery{
		Search:       q.Get("search"),
		Mode:         q.Get("mode"),
		Status:       q.Get("status"),
		LinkStatus:   q.Get("linkStatus"),
		RedirectCode: redirectCode,
		Tag:          q.Get("tag"),
		DomainID:     q.Get("domainId"),
		SortBy:       q.Get("sortBy"),
		SortDir:      q.Get("sortDir"),
		Page:         page,
		PageSize:     pageSize,
	})
	if err != nil {
		h.writeShortenerError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *PublicAPIHandler) GetLink(w http.ResponseWriter, r *http.Request) {
	key, ok := APIKeyFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "API key tidak valid.")
		return
	}
	role := h.resolveRole(r.Context(), key.UserID)
	resp, err := h.shortenerSvc.GetByID(r.Context(), key.UserID, role, r.PathValue("id"))
	if err != nil {
		h.writeShortenerError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *PublicAPIHandler) UpdateLink(w http.ResponseWriter, r *http.Request) {
	key, ok := APIKeyFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "API key tidak valid.")
		return
	}

	var req shortener.UpdateLinkRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	role := h.resolveRole(r.Context(), key.UserID)
	updated, err := h.shortenerSvc.Update(r.Context(), key.UserID, role, r.PathValue("id"), req, r.Host)
	if err != nil {
		h.writeShortenerError(w, err)
		return
	}

	if h.eventEmitter != nil {
		h.eventEmitter(key.UserID, EventLinkUpdated, map[string]any{
			"id":          updated.ID,
			"code":        updated.Code,
			"originalUrl": updated.OriginalURL,
			"updatedAt":   updated.UpdatedAt,
		})
	}

	httpx.WriteJSON(w, http.StatusOK, shortener.UpdateLinkResponse{
		Message: "Short URL berhasil diperbarui.",
		URL:     updated,
	})
}

func (h *PublicAPIHandler) DeleteLink(w http.ResponseWriter, r *http.Request) {
	key, ok := APIKeyFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "API key tidak valid.")
		return
	}
	linkID := r.PathValue("id")
	role := h.resolveRole(r.Context(), key.UserID)
	if err := h.shortenerSvc.Delete(r.Context(), key.UserID, role, linkID); err != nil {
		h.writeShortenerError(w, err)
		return
	}

	if h.eventEmitter != nil {
		h.eventEmitter(key.UserID, EventLinkDeleted, map[string]any{
			"id":        linkID,
			"deletedAt": time.Now().UTC(),
		})
	}

	httpx.WriteJSON(w, http.StatusOK, shortener.MessageResponse{
		Message: "Short URL berhasil dihapus.",
	})
}

func (h *PublicAPIHandler) GetLinkAnalytics(w http.ResponseWriter, r *http.Request) {
	key, ok := APIKeyFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "API key tidak valid.")
		return
	}

	q := r.URL.Query()
	includeBots, _ := strconv.ParseBool(q.Get("includeBots"))
	role := h.resolveRole(r.Context(), key.UserID)
	resp, err := h.analyticsSvc.GetLinkAnalytics(r.Context(), key.UserID, role, r.PathValue("id"), analytics.Query{
		Range:       q.Get("range"),
		From:        q.Get("from"),
		To:          q.Get("to"),
		IncludeBots: includeBots,
	})
	if err != nil {
		var validationErr *auth.ValidationError
		switch {
		case errors.As(err, &validationErr):
			httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
		case errors.Is(err, analytics.ErrLinkNotFound):
			httpx.WriteError(w, http.StatusNotFound, analytics.ErrLinkNotFound.Error())
		case errors.Is(err, analytics.ErrForbidden):
			httpx.WriteError(w, http.StatusForbidden, analytics.ErrForbidden.Error())
		default:
			h.logger.Error("public api analytics error", "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *PublicAPIHandler) resolveRole(ctx context.Context, userID string) auth.Role {
	if h.checkUser == nil {
		return auth.RoleUser
	}
	role, _, err := h.checkUser(ctx, userID)
	if err != nil || !auth.IsValidAccountRole(role) {
		return auth.RoleUser
	}
	return role
}

func (h *PublicAPIHandler) writeShortenerError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	var collisionErr *shortener.CollisionError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.As(err, &collisionErr):
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{
			"error":       collisionErr.Message,
			"collision":   true,
			"reason":      collisionErr.Reason,
			"suggestions": collisionErr.Suggestions,
		})
	case errors.Is(err, shortener.ErrNotFound), errors.Is(err, shortener.ErrTagNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, shortener.ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, shortener.ErrInvalidCode), errors.Is(err, shortener.ErrInvalidRedirectCode), errors.Is(err, shortener.ErrInvalidTag):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, shortener.ErrUnsafeTarget):
		httpx.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, shortener.ErrCodeTaken):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		h.logger.Error("public api shortener error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
