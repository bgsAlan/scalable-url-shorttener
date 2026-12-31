package developer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

const (
	APIKeyPrefix         = "rk_live_"
	DefaultRateLimitMin  = 60
	MaxRateLimitMin      = 10000
	DefaultDailyQuota    = 5000
	MaxDailyQuota        = 1000000
	MaxAPIKeyNameLen     = 100
	MaxActiveKeysPerUser = 20

	ScopeLinksRead     = "links:read"
	ScopeLinksWrite    = "links:write"
	ScopeAnalyticsRead = "analytics:read"
)

var (
	ValidScopes = []string{ScopeLinksRead, ScopeLinksWrite, ScopeAnalyticsRead}

	ErrAPIKeyNotFound  = errors.New("API key tidak ditemukan")
	ErrAPIKeyRevoked   = errors.New("API key sudah dicabut")
	ErrAPIKeyExpired   = errors.New("API key sudah kedaluwarsa")
	ErrAPIKeyForbidden = errors.New("anda tidak memiliki izin untuk mengelola API key ini")
	ErrAPIKeyLimit     = errors.New("batas maksimal API key aktif tercapai (maksimal 20 key)")
)

type APIKey struct {
	ID              string     `json:"id"`
	UserID          string     `json:"userId"`
	OwnerEmail      string     `json:"ownerEmail,omitempty"`
	OwnerUsername   string     `json:"ownerUsername,omitempty"`
	Name            string     `json:"name"`
	KeyPrefix       string     `json:"keyPrefix"`
	KeyHash         string     `json:"-"`
	Scopes          []string   `json:"scopes"`
	RateLimitPerMin int        `json:"rateLimitPerMin"`
	DailyQuota      int        `json:"dailyQuota"`
	RequestsCount   int64      `json:"requestsCount"`
	LastUsedAt      *time.Time `json:"lastUsedAt,omitempty"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	RevokedAt       *time.Time `json:"revokedAt,omitempty"`
	IsActive        bool       `json:"isActive"`
	CreatedAt       time.Time  `json:"createdAt"`
}

type CreateAPIKeyRequest struct {
	Name            string   `json:"name"`
	Scopes          []string `json:"scopes,omitempty"`
	RateLimitPerMin int      `json:"rateLimitPerMin,omitempty"`
	DailyQuota      int      `json:"dailyQuota,omitempty"`
	ExpiresAt       *string  `json:"expiresAt,omitempty"`
}

type CreateAPIKeyResponse struct {
	Message string `json:"message"`
	APIKey  APIKey `json:"apiKey"`
	RawKey  string `json:"key"`
}

type ListAPIKeysResponse struct {
	Keys []APIKey `json:"keys"`
}

type APIKeyRepository interface {
	Create(ctx context.Context, key APIKey) (APIKey, error)
	ListByUser(ctx context.Context, userID string) ([]APIKey, error)
	ListAll(ctx context.Context) ([]APIKey, error)
	FindByID(ctx context.Context, id string) (APIKey, error)
	FindByHash(ctx context.Context, hash string) (APIKey, error)
	Revoke(ctx context.Context, id string) (APIKey, error)
	CountActiveByUser(ctx context.Context, userID string) (int, error)
	IncrementUsage(ctx context.Context, id string) error
}

// GenerateRawAPIKey returns a cryptographically random key, its display prefix, and SHA-256 hex hash.
func GenerateRawAPIKey() (raw string, prefix string, hash string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("generate api key bytes: %w", err)
	}
	secret := base64.RawURLEncoding.EncodeToString(buf)
	raw = APIKeyPrefix + secret
	if len(raw) >= 16 {
		prefix = raw[:16] + "..."
	} else {
		prefix = raw
	}
	hash = HashAPIKey(raw)
	return raw, prefix, hash, nil
}

func HashAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func normalizeScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return append([]string(nil), ValidScopes...), nil
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, s := range raw {
		clean := strings.ToLower(strings.TrimSpace(s))
		if clean == "" {
			continue
		}
		if !slices.Contains(ValidScopes, clean) {
			return nil, fmt.Errorf("scope %q tidak valid. Gunakan: %s", clean, strings.Join(ValidScopes, ", "))
		}
		if _, dup := seen[clean]; !dup {
			seen[clean] = struct{}{}
			out = append(out, clean)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), ValidScopes...), nil
	}
	return out, nil
}

func APIKeyLimitsForRole(role auth.Role) (maxRateLimitMin int, maxDailyQuota int) {
	if role == auth.RoleAdmin {
		return MaxRateLimitMin, MaxDailyQuota
	}
	return DefaultRateLimitMin, DefaultDailyQuota
}

type APIKeyService struct {
	repo APIKeyRepository
}

func NewAPIKeyService(repo APIKeyRepository) *APIKeyService {
	return &APIKeyService{repo: repo}
}

func (s *APIKeyService) Generate(ctx context.Context, userID string, actorRole auth.Role, req CreateAPIKeyRequest) (CreateAPIKeyResponse, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return CreateAPIKeyResponse{}, &auth.ValidationError{
			Message: "Nama API key wajib diisi.",
			Fields:  map[string]string{"name": "Nama API key wajib diisi."},
		}
	}
	if len(name) > MaxAPIKeyNameLen {
		return CreateAPIKeyResponse{}, &auth.ValidationError{
			Message: fmt.Sprintf("Nama API key maksimal %d karakter.", MaxAPIKeyNameLen),
			Fields:  map[string]string{"name": "Terlalu panjang."},
		}
	}

	scopes, err := normalizeScopes(req.Scopes)
	if err != nil {
		return CreateAPIKeyResponse{}, &auth.ValidationError{
			Message: err.Error(),
			Fields:  map[string]string{"scopes": err.Error()},
		}
	}

	maxRateLimit, maxDailyQuota := APIKeyLimitsForRole(actorRole)

	rateLimit := req.RateLimitPerMin
	if rateLimit == 0 {
		rateLimit = DefaultRateLimitMin
	}
	if rateLimit < 1 || rateLimit > maxRateLimit {
		msg := fmt.Sprintf("Rate limit per menit harus antara 1 hingga %d.", maxRateLimit)
		if actorRole != auth.RoleAdmin {
			msg = fmt.Sprintf("Rate limit per menit untuk akun Anda antara 1 hingga %d (hubungi admin untuk batas lebih tinggi).", maxRateLimit)
		}
		return CreateAPIKeyResponse{}, &auth.ValidationError{
			Message: msg,
			Fields:  map[string]string{"rateLimitPerMin": "Nilai tidak valid."},
		}
	}

	dailyQuota := req.DailyQuota
	if dailyQuota == 0 {
		dailyQuota = DefaultDailyQuota
	}
	if dailyQuota < 1 || dailyQuota > maxDailyQuota {
		msg := fmt.Sprintf("Kuota harian harus antara 1 hingga %d.", maxDailyQuota)
		if actorRole != auth.RoleAdmin {
			msg = fmt.Sprintf("Kuota harian untuk akun Anda antara 1 hingga %d (hubungi admin untuk batas lebih tinggi).", maxDailyQuota)
		}
		return CreateAPIKeyResponse{}, &auth.ValidationError{
			Message: msg,
			Fields:  map[string]string{"dailyQuota": "Nilai tidak valid."},
		}
	}

	var expiresAt *time.Time
	if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ExpiresAt))
		if err != nil {
			if d, derr := time.Parse("2006-01-02", strings.TrimSpace(*req.ExpiresAt)); derr == nil {
				parsed = d.UTC().Add(23*time.Hour + 59*time.Minute + 59*time.Second)
			} else {
				return CreateAPIKeyResponse{}, &auth.ValidationError{
					Message: "Format expiresAt tidak valid (gunakan RFC3339 atau YYYY-MM-DD).",
					Fields:  map[string]string{"expiresAt": "Format tidak valid."},
				}
			}
		}
		if !parsed.After(time.Now().UTC()) {
			return CreateAPIKeyResponse{}, &auth.ValidationError{
				Message: "Waktu kedaluwarsa API key harus di masa depan.",
				Fields:  map[string]string{"expiresAt": "Harus di masa depan."},
			}
		}
		utc := parsed.UTC()
		expiresAt = &utc
	}

	activeCount, err := s.repo.CountActiveByUser(ctx, userID)
	if err != nil {
		return CreateAPIKeyResponse{}, err
	}
	if activeCount >= MaxActiveKeysPerUser {
		return CreateAPIKeyResponse{}, ErrAPIKeyLimit
	}

	raw, prefix, hash, err := GenerateRawAPIKey()
	if err != nil {
		return CreateAPIKeyResponse{}, err
	}

	created, err := s.repo.Create(ctx, APIKey{
		UserID:          userID,
		Name:            name,
		KeyPrefix:       prefix,
		KeyHash:         hash,
		Scopes:          scopes,
		RateLimitPerMin: rateLimit,
		DailyQuota:      dailyQuota,
		ExpiresAt:       expiresAt,
	})
	if err != nil {
		return CreateAPIKeyResponse{}, err
	}
	created.IsActive = true

	return CreateAPIKeyResponse{
		Message: "API key berhasil dibuat. Simpan key ini sekarang karena tidak akan ditampilkan lagi.",
		APIKey:  created,
		RawKey:  raw,
	}, nil
}

func (s *APIKeyService) List(ctx context.Context, actorID string, actorRole auth.Role, scope string) (ListAPIKeysResponse, error) {
	var (
		keys []APIKey
		err  error
	)
	if actorRole == auth.RoleAdmin && strings.EqualFold(strings.TrimSpace(scope), "all") {
		keys, err = s.repo.ListAll(ctx)
	} else {
		keys, err = s.repo.ListByUser(ctx, actorID)
	}
	if err != nil {
		return ListAPIKeysResponse{}, err
	}
	return ListAPIKeysResponse{Keys: keys}, nil
}

func (s *APIKeyService) Revoke(ctx context.Context, actorID string, actorRole auth.Role, keyID string) (APIKey, error) {
	key, err := s.repo.FindByID(ctx, strings.TrimSpace(keyID))
	if err != nil {
		return APIKey{}, err
	}
	if actorRole != auth.RoleAdmin && key.UserID != actorID {
		return APIKey{}, ErrAPIKeyForbidden
	}
	if key.RevokedAt != nil {
		return key, nil
	}
	return s.repo.Revoke(ctx, key.ID)
}

func (s *APIKeyService) AuthenticateKey(ctx context.Context, rawKey string) (APIKey, error) {
	trimmed := strings.TrimSpace(rawKey)
	if !strings.HasPrefix(trimmed, APIKeyPrefix) {
		return APIKey{}, ErrAPIKeyNotFound
	}
	hash := HashAPIKey(trimmed)
	key, err := s.repo.FindByHash(ctx, hash)
	if err != nil {
		return APIKey{}, err
	}
	if key.RevokedAt != nil {
		return APIKey{}, ErrAPIKeyRevoked
	}
	if key.ExpiresAt != nil && !key.ExpiresAt.After(time.Now().UTC()) {
		return APIKey{}, ErrAPIKeyExpired
	}
	return key, nil
}

func (k APIKey) HasScope(scope string) bool {
	return slices.Contains(k.Scopes, scope)
}

type APIKeyHandler struct {
	service *APIKeyService
	logger  *slog.Logger
}

func NewAPIKeyHandler(service *APIKeyService, logger *slog.Logger) *APIKeyHandler {
	return &APIKeyHandler{service: service, logger: logger}
}

func (h *APIKeyHandler) Create(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	var req CreateAPIKeyRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	resp, err := h.service.Generate(r.Context(), actorID, actorRole, req)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusCreated, resp)
}

func (h *APIKeyHandler) List(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	resp, err := h.service.List(r.Context(), actorID, actorRole, r.URL.Query().Get("scope"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *APIKeyHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())
	revoked, err := h.service.Revoke(r.Context(), actorID, actorRole, r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "API key berhasil dicabut.",
		"apiKey":  revoked,
	})
}

func (h *APIKeyHandler) writeError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.Is(err, ErrAPIKeyNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrAPIKeyNotFound.Error())
	case errors.Is(err, ErrAPIKeyForbidden):
		httpx.WriteError(w, http.StatusForbidden, ErrAPIKeyForbidden.Error())
	case errors.Is(err, ErrAPIKeyLimit):
		httpx.WriteError(w, http.StatusConflict, ErrAPIKeyLimit.Error())
	default:
		h.logger.Error("api key handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
