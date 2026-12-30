package shortener

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const (
	ModeAuto   Mode = "auto"
	ModeCustom Mode = "custom"

	DefaultCodeLength    = 6
	MinCodeLength        = 5
	MaxCodeLength        = 10
	MaxURLLength         = 2048
	MinAliasLength       = 3
	MaxAliasLength       = 32
	MaxCollisionRetries  = 5
	GuestGenerateLimit   = 5
	DefaultStatusTimeout = 6 * time.Second
	MaxStatusRedirects   = 5
	StatusUserAgent      = "ScalableURLShortener-LinkChecker/1.0"

	MinExpirationDuration = 1 * time.Minute
	MaxExpirationDuration = 365 * 24 * time.Hour

	MinLinkPasswordLength = 4
	MaxLinkPasswordLength = 72
	LinkPasswordCost      = 10

	DefaultRedirectCode = 302

	DefaultPage     = 1
	DefaultPageSize = 20
	MaxPageSize     = 100

	DefaultSortBy  = "created_at"
	DefaultSortDir = "desc"
)

type Mode string

type LinkStatus string

const (
	LinkStatusActive      LinkStatus = "active"
	LinkStatusRedirect    LinkStatus = "redirect"
	LinkStatusBroken      LinkStatus = "broken"
	LinkStatusTimeout     LinkStatus = "timeout"
	LinkStatusUnreachable LinkStatus = "unreachable"
	LinkStatusUnsafe      LinkStatus = "unsafe"
)

var (
	ErrNotFound            = errors.New("short URL tidak ditemukan")
	ErrExpired             = errors.New("short URL sudah kedaluwarsa")
	ErrLinkInactive        = errors.New("short URL sedang dinonaktifkan")
	ErrLinkBlocked         = errors.New("short URL ini telah diblokir karena melanggar kebijakan keamanan")
	ErrPasswordRequired    = errors.New("short URL ini dilindungi password")
	ErrInvalidPassword     = errors.New("password short URL tidak sesuai")
	ErrInvalidRedirectCode = errors.New("kode redirect tidak valid. Gunakan 301, 302, atau 307")
	ErrInvalidCode         = errors.New("format short code tidak valid")
	ErrUnsafeTarget        = errors.New("URL tujuan tidak aman untuk diarahkan")
	ErrForbidden           = errors.New("anda tidak memiliki izin untuk mengelola short URL ini")
	ErrCodeTaken           = errors.New("short code atau alias sudah digunakan")
	ErrCollisionExhaust    = errors.New("gagal menghasilkan short code unik setelah beberapa percobaan. Silakan coba lagi")
	ErrGuestLimitReached   = errors.New("batas generate untuk Guest telah tercapai (maksimal 5 kali). Silakan masuk atau daftar akun untuk membuat short URL tanpa batas")
)

type LinkOwner struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	FullName string `json:"fullName"`
}

type ShortURL struct {
	ID                 string      `json:"id"`
	UserID             *string     `json:"userId,omitempty"`
	Owner              *LinkOwner  `json:"owner,omitempty"`
	DomainID           *string     `json:"domainId,omitempty"`
	Domain             string      `json:"domain,omitempty"`
	Code               string      `json:"code"`
	OriginalURL        string      `json:"originalUrl"`
	NormalizedURL      string      `json:"normalizedUrl"`
	Mode               Mode        `json:"mode"`
	CollisionRetries   int         `json:"collisionRetries"`
	Clicks             int64       `json:"clicks"`
	LastLinkStatus     *LinkStatus `json:"lastLinkStatus,omitempty"`
	LastHTTPStatus     *int        `json:"lastHttpStatus,omitempty"`
	LastCheckedAt      *time.Time  `json:"lastCheckedAt,omitempty"`
	LastStatusError    *string     `json:"lastStatusError,omitempty"`
	LastResponseTimeMs *int        `json:"lastResponseTimeMs,omitempty"`
	ExpiresAt          *time.Time  `json:"expiresAt,omitempty"`
	IsExpired          bool        `json:"isExpired"`
	IsActive           bool        `json:"isActive"`
	IsBlocked          bool        `json:"isBlocked"`
	BlockedAt          *time.Time  `json:"blockedAt,omitempty"`
	BlockedReason      string      `json:"blockedReason,omitempty"`
	PasswordHash       *string     `json:"-"`
	HasPassword        bool        `json:"hasPassword"`
	RedirectCode       int         `json:"redirectCode"`
	LastAccessedAt     *time.Time  `json:"lastAccessedAt,omitempty"`
	Tags               []Tag       `json:"tags,omitempty"`
	CreatedAt          time.Time   `json:"createdAt"`
	UpdatedAt          time.Time   `json:"updatedAt"`
}

type LinkStatusUpdate struct {
	Status         LinkStatus
	HTTPStatus     *int
	CheckedAt      time.Time
	Error          *string
	ResponseTimeMs int
}

type LinkStatusResponse struct {
	ID             string     `json:"id,omitempty"`
	Code           string     `json:"code"`
	OriginalURL    string     `json:"originalUrl"`
	NormalizedURL  string     `json:"normalizedUrl"`
	FinalURL       string     `json:"finalUrl,omitempty"`
	Status         LinkStatus `json:"status"`
	Healthy        bool       `json:"healthy"`
	HTTPStatus     *int       `json:"httpStatus,omitempty"`
	Redirected     bool       `json:"redirected"`
	RedirectCount  int        `json:"redirectCount"`
	ResponseTimeMs int        `json:"responseTimeMs"`
	MethodUsed     string     `json:"methodUsed,omitempty"`
	Error          string     `json:"error,omitempty"`
	CheckedAt      time.Time  `json:"checkedAt"`
}

type URLSummary struct {
	Total     int   `json:"total"`
	Active    int   `json:"active"`
	Inactive  int   `json:"inactive"`
	Expired   int   `json:"expired"`
	Protected int   `json:"protected"`
	Auto      int   `json:"auto"`
	Custom    int   `json:"custom"`
	Clicks    int64 `json:"clicks"`
	Filtered  int   `json:"filtered"`
}

type Pagination struct {
	Page       int  `json:"page"`
	PageSize   int  `json:"pageSize"`
	TotalItems int  `json:"totalItems"`
	TotalPages int  `json:"totalPages"`
	HasNext    bool `json:"hasNext"`
	HasPrev    bool `json:"hasPrev"`
}

type SortInfo struct {
	By  string `json:"by"`
	Dir string `json:"dir"`
}

type CreateRequest struct {
	OriginalURL        string  `json:"originalUrl"`
	Mode               string  `json:"mode"`
	CustomAlias        string  `json:"customAlias"`
	CodeLength         int     `json:"codeLength"`
	PreferredCode      string  `json:"preferredCode"`
	SimulateCollisions bool    `json:"simulateCollisions"`
	ExpiresAt          *string  `json:"expiresAt,omitempty"`    // RFC3339, null/kosong = tidak kedaluwarsa
	Password           *string  `json:"password,omitempty"`     // null/kosong = publik (tanpa password)
	RedirectCode       int      `json:"redirectCode,omitempty"` // 0 = default 302; boleh 301, 302, atau 307
	DomainID           *string  `json:"domainId,omitempty"`     // null/kosong = domain default aplikasi
	Tags               []string `json:"tags,omitempty"`
}

// PatchString membedakan field JSON yang tidak dikirim (Set=false)
// dari field yang dikirim bernilai null atau string (Set=true).
type PatchString struct {
	Set   bool
	Value *string
}

func (p *PatchString) UnmarshalJSON(data []byte) error {
	p.Set = true
	if string(data) == "null" {
		p.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	p.Value = &s
	return nil
}

type UpdateLinkRequest struct {
	OriginalURL  *string     `json:"originalUrl,omitempty"`
	CustomAlias  *string     `json:"customAlias,omitempty"`
	ExpiresAt    PatchString `json:"expiresAt"`
	Password     PatchString `json:"password"`
	RedirectCode *int        `json:"redirectCode,omitempty"`
	DomainID     PatchString `json:"domainId"`
	Tags         *[]string   `json:"tags,omitempty"` // nil = tidak diubah, [] = hapus semua tag
}

type UpdateLinkResponse struct {
	Message string   `json:"message"`
	URL     ShortURL `json:"url"`
}

type LinkUpdateParams struct {
	OriginalURL     string
	NormalizedURL   string
	Code            string
	Mode            Mode
	UpdateExpiresAt bool
	ExpiresAt       *time.Time
	UpdatePassword  bool
	PasswordHash    *string
	UpdateRedirect  bool
	RedirectCode    int
	UpdateDomain    bool
	DomainID        *string
}

type SetActiveResponse struct {
	Message string   `json:"message"`
	URL     ShortURL `json:"url"`
}

type UpdateRedirectCodeRequest struct {
	RedirectCode int `json:"redirectCode"`
}

type UpdateRedirectCodeResponse struct {
	Message string   `json:"message"`
	URL     ShortURL `json:"url"`
}

type UpdateExpirationRequest struct {
	ExpiresAt *string `json:"expiresAt"` // RFC3339, null/kosong = hapus expiration (permanen)
}

type UpdateExpirationResponse struct {
	Message string   `json:"message"`
	URL     ShortURL `json:"url"`
}

type UpdatePasswordRequest struct {
	Password *string `json:"password"` // null/kosong = hapus password (publik)
}

type UpdatePasswordResponse struct {
	Message string   `json:"message"`
	URL     ShortURL `json:"url"`
}

type UnlockRequest struct {
	Password string `json:"password"`
}

type UnlockResponse struct {
	ShortURLID      string  `json:"-"`
	OwnerID         *string `json:"-"`
	Code            string  `json:"code"`
	OriginalURL     string  `json:"originalUrl"`
	NormalizedURL   string  `json:"normalizedUrl"`
	DestinationHost string  `json:"destinationHost"`
	Clicks          int64   `json:"clicks"`
	RedirectPath    string  `json:"redirectPath"`
}

type GuestQuota struct {
	Limited   bool `json:"limited"`
	Limit     int  `json:"limit"`
	Used      int  `json:"used"`
	Remaining int  `json:"remaining"`
}

type CreateResponse struct {
	Message    string      `json:"message"`
	URL        ShortURL    `json:"url"`
	RetryLog   []string    `json:"retryLog,omitempty"`
	GuestQuota *GuestQuota `json:"guestQuota,omitempty"`
}

type AliasCheckResponse struct {
	Alias       string   `json:"alias"`
	Available   bool     `json:"available"`
	Status      string   `json:"status"` // "empty" | "valid" | "invalid" | "reserved" | "taken"
	Error       string   `json:"error,omitempty"`
	Suggestions []string `json:"suggestions,omitempty"`
}

type GenerateCodeResponse struct {
	Code   string `json:"code"`
	Length int    `json:"length"`
}

type ResolveResponse struct {
	Code            string     `json:"code"`
	OriginalURL     string     `json:"originalUrl"`
	NormalizedURL   string     `json:"normalizedUrl"`
	DestinationHost string     `json:"destinationHost"`
	Mode            Mode       `json:"mode"`
	Clicks          int64      `json:"clicks"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	IsExpired       bool       `json:"isExpired"`
	IsActive        bool       `json:"isActive"`
	HasPassword     bool       `json:"hasPassword"`
	CreatedAt       time.Time  `json:"createdAt"`
	RedirectPath    string     `json:"redirectPath"`
}

type ListResponse struct {
	URLs       []ShortURL `json:"urls"`
	Summary    URLSummary `json:"summary"`
	Pagination Pagination `json:"pagination"`
	Sort       SortInfo   `json:"sort"`
}

type DetailResponse struct {
	URL ShortURL `json:"url"`
}

type MessageResponse struct {
	Message string `json:"message"`
}

type CollisionError struct {
	Message     string
	Field       string
	Reason      string // "taken" | "reserved" | "exhausted"
	Suggestions []string
	RetryLog    []string
}

func (e *CollisionError) Error() string {
	return e.Message
}

type collisionErrorResponse struct {
	Error       string   `json:"error"`
	Field       string   `json:"field,omitempty"`
	Collision   bool     `json:"collision"`
	Reason      string   `json:"reason,omitempty"`
	Suggestions []string `json:"suggestions,omitempty"`
	RetryLog    []string `json:"retryLog,omitempty"`
}

type GuestLimitError struct {
	Message string
	Quota   GuestQuota
}

func (e *GuestLimitError) Error() string {
	return e.Message
}

type guestLimitErrorResponse struct {
	Error      string     `json:"error"`
	GuestQuota GuestQuota `json:"guestQuota"`
}

type ListFilter struct {
	UserID       string // Empty means all users (admin scope=all)
	Search       string
	ModeFilter   string // "" | "auto" | "custom"
	StatusFilter string // "" | "active" | "expired" | "protected" | "public"
	LinkStatus   string // "" | "active" | "redirect" | "broken" | "timeout" | "unreachable" | "unsafe" | "unchecked"
	RedirectCode int    // 0 means any; otherwise 301 | 302 | 307
	Tag          string // filter by tag slug
	DomainID     string // "" = any, "default" = default domain (NULL), otherwise custom domain UUID
	SortBy       string // created_at | updated_at | clicks | code | expires_at | last_accessed_at
	SortDir      string // asc | desc
	Page         int
	PageSize     int
}

type ListQuery struct {
	Search       string
	Mode         string
	Scope        string
	Status       string
	LinkStatus   string
	RedirectCode int
	Tag          string
	DomainID     string
	SortBy       string
	SortDir      string
	Page         int
	PageSize     int
}

// IsValidRedirectCode memeriksa apakah HTTP redirect status code didukung (301, 302, atau 307).
func IsValidRedirectCode(code int) bool {
	return code == http.StatusMovedPermanently || code == http.StatusFound || code == http.StatusTemporaryRedirect
}
