package shortener

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"scalable-url-shortener/backend/internal/auth"
)

const base62Alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

var (
	aliasPattern        = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	edgeSeparator       = regexp.MustCompile(`^[-_]|[-_]$`)
	repeatedSeparator   = regexp.MustCompile(`[-_]{2,}`)
	domainLabelPattern  = regexp.MustCompile(`^[a-zA-Z0-9-]+$`)
	tldPattern          = regexp.MustCompile(`^[a-zA-Z]{2,}$`)
	nonAliasCharPattern = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
	edgeSeparatorsAll   = regexp.MustCompile(`^[-_]+|[-_]+$`)

	reservedAliases = map[string]struct{}{
		"api":      {},
		"admin":    {},
		"auth":     {},
		"login":    {},
		"logout":   {},
		"register": {},
		"profile":  {},
		"access":   {},
		"guest":    {},
		"account":  {},
		"password": {},
		"health":   {},
		"status":   {},
		"assets":   {},
		"static":   {},
		"favicon":  {},
		"robots":   {},
		"sitemap":  {},
	}
)

// DomainResolver decouples shortener from internal/domain to avoid circular imports.
type DomainResolver interface {
	ValidateDomainForUser(ctx context.Context, actorID string, isAdmin bool, domainID string) (domain string, err error)
	ResolveVerifiedDomainID(ctx context.Context, host string) (domainID string, domain string, found bool, err error)
}

// ClickMeta carries sanitized redirect metadata to the optional analytics recorder.
type ClickMeta struct {
	ShortURLID     string
	OwnerID        *string
	Code           string
	DestinationURL string
	RedirectStatus int
	ClientIP       string
	UserAgent      string
	Referrer       string
	RawQuery       string
	CountryHeader  string
	CityHeader     string
	ClickedAt      time.Time
}

// ClickRecorder decouples shortener from internal/analytics.
type ClickRecorder interface {
	RecordClick(ctx context.Context, meta ClickMeta)
}

type Service struct {
	repo            Repository
	checker         LinkChecker
	domainResolver  DomainResolver
	clickRecorder   ClickRecorder
	publicBaseURL   string
	allowSimulation bool
	allowLocalhost  bool
	blockedDomains  map[string]struct{}
	selfHosts       map[string]struct{}
	cache           RedirectCache
	cacheTTL        time.Duration
	cacheKey        func(domainHost, code string) string
	enqueueBg       func(name string, fn func(context.Context)) bool
}

// SetBackgroundDispatcher routes async redirect tasks (click recording / counter increments)
// through a bounded worker pool instead of spawning unbounded goroutines.
func (s *Service) SetBackgroundDispatcher(fn func(name string, run func(context.Context)) bool) {
	s.enqueueBg = fn
}

func (s *Service) dispatchBackground(name string, run func(context.Context)) {
	if s.enqueueBg != nil {
		s.enqueueBg(name, run)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		run(ctx)
	}()
}

// SetRedirectCache enables fail-open Redis cache-aside for redirect lookups and mutation invalidation.
func (s *Service) SetRedirectCache(c RedirectCache, ttl time.Duration, keyFn func(domainHost, code string) string) {
	s.cache = c
	s.cacheTTL = ttl
	s.cacheKey = keyFn
}

func (s *Service) invalidateCache(ctx context.Context, domainHost, code string) {
	if s.cache == nil || s.cacheKey == nil || strings.TrimSpace(code) == "" {
		return
	}
	s.cache.Delete(ctx, s.cacheKey(domainHost, code))
}

func NewService(repo Repository, allowSimulation bool) *Service {
	return &Service{
		repo:            repo,
		checker:         NewHTTPLinkChecker(DefaultStatusTimeout),
		publicBaseURL:   "http://localhost:8080",
		allowSimulation: allowSimulation,
		allowLocalhost:  allowSimulation,
		selfHosts:       make(map[string]struct{}),
	}
}

// SetBlockedDomains configures additional malicious/disallowed destination domains (including subdomains).
func (s *Service) SetBlockedDomains(domains ...string) {
	s.blockedDomains = normalizeBlockedDomains(domains)
}

// SetAllowLocalhost controls whether localhost/private-IP destination URLs are permitted (typically true in dev/tests).
func (s *Service) SetAllowLocalhost(allow bool) {
	s.allowLocalhost = allow
}

func (s *Service) SetLinkChecker(checker LinkChecker) {
	if checker != nil {
		s.checker = checker
	}
}

func (s *Service) SetDomainResolver(resolver DomainResolver) {
	s.domainResolver = resolver
}

func (s *Service) SetClickRecorder(recorder ClickRecorder) {
	s.clickRecorder = recorder
}

// RecordClickAsync records a click event without blocking the HTTP redirect path.
func (s *Service) RecordClickAsync(meta ClickMeta) {
	if s.clickRecorder == nil || meta.ShortURLID == "" {
		return
	}
	if meta.ClickedAt.IsZero() {
		meta.ClickedAt = time.Now().UTC()
	}
	s.dispatchBackground("record_click", func(ctx context.Context) {
		s.clickRecorder.RecordClick(ctx, meta)
	})
}

func (s *Service) SetPublicBaseURL(raw string) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed != "" {
		s.publicBaseURL = trimmed
		if parsed, err := url.Parse(trimmed); err == nil && parsed.Host != "" {
			s.selfHosts[strings.ToLower(parsed.Host)] = struct{}{}
			s.selfHosts[strings.ToLower(parsed.Hostname())] = struct{}{}
		}
	}
}

func (s *Service) SetSelfHosts(hosts ...string) {
	s.selfHosts = make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		trimmed := strings.ToLower(strings.TrimSpace(h))
		if trimmed != "" {
			s.selfHosts[trimmed] = struct{}{}
			if host, _, err := net.SplitHostPort(trimmed); err == nil && host != "" {
				s.selfHosts[strings.ToLower(host)] = struct{}{}
			}
		}
	}
	if parsed, err := url.Parse(s.publicBaseURL); err == nil && parsed.Host != "" {
		s.selfHosts[strings.ToLower(parsed.Host)] = struct{}{}
		s.selfHosts[strings.ToLower(parsed.Hostname())] = struct{}{}
	}
}

func (s *Service) isDefaultHost(host string) bool {
	clean := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if clean == "" {
		return true
	}
	if _, ok := s.selfHosts[clean]; ok {
		return true
	}
	if h, _, err := net.SplitHostPort(clean); err == nil {
		if _, ok := s.selfHosts[strings.ToLower(h)]; ok {
			return true
		}
	}
	return false
}

// resolveHostDomain returns ("", "", nil) for default app hosts, or (domainID, hostname, nil) for verified custom domains.
func (s *Service) resolveHostDomain(ctx context.Context, host string) (string, string, error) {
	if s.isDefaultHost(host) {
		return "", "", nil
	}
	if s.domainResolver == nil {
		return "", "", nil
	}
	domainID, domainHost, found, err := s.domainResolver.ResolveVerifiedDomainID(ctx, host)
	if err != nil {
		return "", "", err
	}
	if !found {
		return "", "", ErrNotFound
	}
	return domainID, domainHost, nil
}

func GenerateRandomCode(length int) (string, error) {
	safeLen := clampCodeLength(length)
	maxIdx := big.NewInt(int64(len(base62Alphabet)))
	out := make([]byte, safeLen)
	for i := range safeLen {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", fmt.Errorf("generate random code: %w", err)
		}
		out[i] = base62Alphabet[n.Int64()]
	}
	return string(out), nil
}

func clampCodeLength(length int) int {
	if length <= 0 {
		return DefaultCodeLength
	}
	if length < MinCodeLength {
		return MinCodeLength
	}
	if length > MaxCodeLength {
		return MaxCodeLength
	}
	return length
}

func IsAliasReserved(code string) bool {
	_, ok := reservedAliases[strings.ToLower(strings.TrimSpace(code))]
	return ok
}

func (s *Service) ValidateOriginalURL(raw string, requestHost string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("Original URL wajib diisi.")
	}
	if strings.ContainsFunc(trimmed, unicode.IsSpace) {
		return "", errors.New("URL tidak boleh mengandung spasi.")
	}
	if len(trimmed) > MaxURLLength {
		return "", fmt.Errorf("URL terlalu panjang (maksimal %d karakter).", MaxURLLength)
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" {
		return "", errors.New("URL harus diawali dengan http:// atau https://.")
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("Protokol %q tidak didukung. Gunakan http:// atau https://.", scheme+":")
	}

	host := parsed.Hostname()
	if !hasValidHostname(host) {
		return "", errors.New("Nama domain pada URL tidak valid.")
	}
	if err := CheckURLSafety(parsed, s.allowLocalhost, s.blockedDomains); err != nil {
		return "", err
	}

	// Prevent self-looping back to this shortener's /s/ path
	if strings.HasPrefix(parsed.Path, "/s/") {
		reqHostLower := strings.ToLower(strings.TrimSpace(requestHost))
		parsedHostLower := strings.ToLower(parsed.Host)
		if reqHostLower != "" && parsedHostLower == reqHostLower {
			return "", errors.New("Tidak dapat memendekkan URL yang sudah berupa short link aplikasi ini.")
		}
		if _, isSelf := s.selfHosts[parsedHostLower]; isSelf {
			return "", errors.New("Tidak dapat memendekkan URL yang sudah berupa short link aplikasi ini.")
		}
		if _, isSelfHostOnly := s.selfHosts[strings.ToLower(host)]; isSelfHostOnly {
			return "", errors.New("Tidak dapat memendekkan URL yang sudah berupa short link aplikasi ini.")
		}
	}

	return parsed.String(), nil
}

func hasValidHostname(hostname string) bool {
	if hostname == "" {
		return false
	}
	if strings.EqualFold(hostname, "localhost") {
		return true
	}
	if strings.ContainsFunc(hostname, unicode.IsSpace) {
		return false
	}
	if strings.HasPrefix(hostname, ".") || strings.HasSuffix(hostname, ".") || strings.Contains(hostname, "..") {
		return false
	}
	if ip := net.ParseIP(hostname); ip != nil {
		return ip.To4() != nil || ip.To16() != nil
	}

	parts := strings.Split(hostname, ".")
	if len(parts) < 2 {
		return false
	}
	if !tldPattern.MatchString(parts[len(parts)-1]) {
		return false
	}
	for _, label := range parts {
		if label == "" || !domainLabelPattern.MatchString(label) || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

func validateAliasFormat(raw string) (string, string) {
	normalized := strings.TrimSpace(raw)
	if normalized == "" {
		return "", ""
	}
	if len(normalized) < MinAliasLength {
		return normalized, fmt.Sprintf("Custom alias minimal %d karakter.", MinAliasLength)
	}
	if len(normalized) > MaxAliasLength {
		return normalized, fmt.Sprintf("Custom alias maksimal %d karakter.", MaxAliasLength)
	}
	if !aliasPattern.MatchString(normalized) {
		return normalized, "Alias hanya boleh berisi huruf, angka, tanda hubung (-), atau garis bawah (_)."
	}
	if edgeSeparator.MatchString(normalized) {
		return normalized, "Alias tidak boleh diawali atau diakhiri tanda (-) atau (_)."
	}
	if repeatedSeparator.MatchString(normalized) {
		return normalized, "Alias tidak boleh memiliki tanda (-) atau (_) berurutan."
	}
	return normalized, ""
}

func (s *Service) CheckAlias(ctx context.Context, rawAlias string) (AliasCheckResponse, error) {
	return s.CheckAliasInDomain(ctx, rawAlias, "")
}

func (s *Service) CheckAliasInDomain(ctx context.Context, rawAlias string, domainID string) (AliasCheckResponse, error) {
	normalized, formatErr := validateAliasFormat(rawAlias)
	if normalized == "" {
		return AliasCheckResponse{
			Alias:     "",
			Available: false,
			Status:    "empty",
		}, nil
	}
	if formatErr != "" {
		return AliasCheckResponse{
			Alias:     normalized,
			Available: false,
			Status:    "invalid",
			Error:     formatErr,
		}, nil
	}

	if IsAliasReserved(normalized) {
		suggestions, err := s.SuggestAlternativeAliasesInDomain(ctx, normalized, domainID, 3)
		if err != nil {
			return AliasCheckResponse{}, err
		}
		return AliasCheckResponse{
			Alias:       normalized,
			Available:   false,
			Status:      "reserved",
			Error:       fmt.Sprintf("Alias %q dicadangkan oleh sistem dan tidak dapat digunakan.", normalized),
			Suggestions: suggestions,
		}, nil
	}

	exists, err := s.repo.ExistsByCodeInDomain(ctx, normalized, domainID)
	if err != nil {
		return AliasCheckResponse{}, err
	}
	if exists {
		suggestions, err := s.SuggestAlternativeAliasesInDomain(ctx, normalized, domainID, 3)
		if err != nil {
			return AliasCheckResponse{}, err
		}
		return AliasCheckResponse{
			Alias:       normalized,
			Available:   false,
			Status:      "taken",
			Error:       fmt.Sprintf("Alias %q sudah digunakan oleh tautan lain (collision).", normalized),
			Suggestions: suggestions,
		}, nil
	}

	return AliasCheckResponse{
		Alias:     normalized,
		Available: true,
		Status:    "valid",
	}, nil
}

func (s *Service) SuggestAlternativeAliases(ctx context.Context, baseAlias string, count int) ([]string, error) {
	return s.SuggestAlternativeAliasesInDomain(ctx, baseAlias, "", count)
}

func (s *Service) SuggestAlternativeAliasesInDomain(ctx context.Context, baseAlias string, domainID string, count int) ([]string, error) {
	if count <= 0 {
		count = 3
	}
	sanitized := nonAliasCharPattern.ReplaceAllString(strings.TrimSpace(baseAlias), "")
	sanitized = edgeSeparatorsAll.ReplaceAllString(sanitized, "")
	if len(sanitized) > MaxAliasLength-5 {
		sanitized = sanitized[:MaxAliasLength-5]
	}
	if sanitized == "" {
		sanitized = "link"
	}

	year := time.Now().Year()
	randSuffix1, err := GenerateRandomCode(3)
	if err != nil {
		return nil, err
	}
	randSuffix2, err := GenerateRandomCode(4)
	if err != nil {
		return nil, err
	}

	candidates := []string{
		fmt.Sprintf("%s-%d", sanitized, year),
		fmt.Sprintf("%s-1", sanitized),
		fmt.Sprintf("%s-2", sanitized),
		fmt.Sprintf("%s-%s", sanitized, strings.ToLower(randSuffix1)),
		fmt.Sprintf("%s-%s", sanitized, strings.ToLower(randSuffix2)),
		fmt.Sprintf("%s-app", sanitized),
	}

	results := make([]string, 0, count)
	seen := make(map[string]struct{}, count)

	for _, candidate := range candidates {
		key := strings.ToLower(candidate)
		if len(candidate) < MinAliasLength || len(candidate) > MaxAliasLength {
			continue
		}
		if _, dup := seen[key]; dup || IsAliasReserved(candidate) {
			continue
		}
		exists, err := s.repo.ExistsByCodeInDomain(ctx, candidate, domainID)
		if err != nil {
			return nil, err
		}
		if exists {
			continue
		}
		seen[key] = struct{}{}
		results = append(results, candidate)
		if len(results) >= count {
			return results, nil
		}
	}

	for attempt := 0; attempt < 10 && len(results) < count; attempt++ {
		suffix, err := GenerateRandomCode(4)
		if err != nil {
			return nil, err
		}
		candidate := fmt.Sprintf("%s-%s", sanitized, strings.ToLower(suffix))
		key := strings.ToLower(candidate)
		if _, dup := seen[key]; dup || IsAliasReserved(candidate) {
			continue
		}
		exists, err := s.repo.ExistsByCodeInDomain(ctx, candidate, domainID)
		if err != nil {
			return nil, err
		}
		if exists {
			continue
		}
		seen[key] = struct{}{}
		results = append(results, candidate)
	}

	return results, nil
}

func (s *Service) GenerateUniquePreviewCode(ctx context.Context, length int) (string, int, error) {
	safeLen := clampCodeLength(length)
	for attempt := 0; attempt <= MaxCollisionRetries; attempt++ {
		candidate, err := GenerateRandomCode(safeLen)
		if err != nil {
			return "", 0, err
		}
		if IsAliasReserved(candidate) {
			continue
		}
		exists, err := s.repo.ExistsByCode(ctx, candidate)
		if err != nil {
			return "", 0, err
		}
		if !exists {
			return candidate, safeLen, nil
		}
		if attempt >= 2 && safeLen < MaxCodeLength {
			safeLen++
		}
	}
	return "", 0, ErrCollisionExhaust
}

func buildGuestQuota(used int) GuestQuota {
	if used < 0 {
		used = 0
	}
	remaining := GuestGenerateLimit - used
	if remaining < 0 {
		remaining = 0
	}
	return GuestQuota{
		Limited:   true,
		Limit:     GuestGenerateLimit,
		Used:      used,
		Remaining: remaining,
	}
}

func (s *Service) GetGuestQuota(ctx context.Context, userID string, guestKey string) (GuestQuota, error) {
	if strings.TrimSpace(userID) != "" {
		return GuestQuota{
			Limited:   false,
			Limit:     0,
			Used:      0,
			Remaining: -1,
		}, nil
	}

	key := strings.TrimSpace(guestKey)
	if key == "" {
		return buildGuestQuota(0), nil
	}

	used, err := s.repo.GetGuestUsage(ctx, key)
	if err != nil {
		return GuestQuota{}, err
	}
	return buildGuestQuota(used), nil
}

func (s *Service) Create(ctx context.Context, userID string, guestKey string, req CreateRequest, requestHost string) (CreateResponse, error) {
	return s.CreateWithRole(ctx, userID, auth.RoleUser, guestKey, req, requestHost)
}

func (s *Service) CreateWithRole(ctx context.Context, userID string, actorRole auth.Role, guestKey string, req CreateRequest, requestHost string) (CreateResponse, error) {
	normalizedURL, err := s.ValidateOriginalURL(req.OriginalURL, requestHost)
	if err != nil {
		return CreateResponse{}, &auth.ValidationError{
			Message: err.Error(),
			Fields: map[string]string{
				"originalUrl": err.Error(),
			},
		}
	}

	mode := Mode(strings.ToLower(strings.TrimSpace(req.Mode)))
	if mode == "" {
		mode = ModeAuto
	}
	if mode != ModeAuto && mode != ModeCustom {
		return CreateResponse{}, &auth.ValidationError{
			Message: "Mode short code tidak valid. Gunakan auto atau custom.",
			Fields: map[string]string{
				"mode": "Mode harus bernilai auto atau custom.",
			},
		}
	}

	expiresAt, err := ParseAndValidateExpiration(req.ExpiresAt, time.Now().UTC())
	if err != nil {
		return CreateResponse{}, &auth.ValidationError{
			Message: err.Error(),
			Fields: map[string]string{
				"expiresAt": err.Error(),
			},
		}
	}

	passwordHash, err := ValidateAndHashLinkPassword(req.Password)
	if err != nil {
		return CreateResponse{}, &auth.ValidationError{
			Message: err.Error(),
			Fields: map[string]string{
				"password": err.Error(),
			},
		}
	}

	redirectCode, err := NormalizeRedirectCode(req.RedirectCode)
	if err != nil {
		return CreateResponse{}, &auth.ValidationError{
			Message: err.Error(),
			Fields: map[string]string{
				"redirectCode": err.Error(),
			},
		}
	}

	var ownerID *string
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		ownerID = &trimmed
	}

	isGuest := ownerID == nil
	normalizedGuestKey := strings.TrimSpace(guestKey)
	if isGuest && normalizedGuestKey == "" {
		normalizedGuestKey = "ip:unknown"
	}

	// Validate optional custom domain.
	var (
		domainIDPtr *string
		domainIDVal string
		domainHost  string
	)
	if req.DomainID != nil && strings.TrimSpace(*req.DomainID) != "" {
		if isGuest {
			return CreateResponse{}, &auth.ValidationError{
				Message: "Silakan masuk untuk menggunakan custom domain.",
				Fields:  map[string]string{"domainId": "Custom domain hanya tersedia untuk pengguna yang masuk."},
			}
		}
		if s.domainResolver == nil {
			return CreateResponse{}, &auth.ValidationError{
				Message: "Fitur custom domain belum diaktifkan.",
				Fields:  map[string]string{"domainId": "Fitur custom domain belum diaktifkan."},
			}
		}
		trimmedDomainID := strings.TrimSpace(*req.DomainID)
		resolvedHost, err := s.domainResolver.ValidateDomainForUser(ctx, *ownerID, actorRole == auth.RoleAdmin, trimmedDomainID)
		if err != nil {
			return CreateResponse{}, &auth.ValidationError{
				Message: err.Error(),
				Fields:  map[string]string{"domainId": err.Error()},
			}
		}
		domainIDVal = trimmedDomainID
		domainIDPtr = &domainIDVal
		domainHost = resolvedHost
	}

	// Validate optional tags.
	var normalizedTags []Tag
	if len(req.Tags) > 0 {
		if isGuest {
			return CreateResponse{}, &auth.ValidationError{
				Message: "Silakan masuk untuk menambahkan tag pada short URL.",
				Fields:  map[string]string{"tags": "Link tagging hanya tersedia untuk pengguna yang masuk."},
			}
		}
		normalizedTags, err = NormalizeTagInputs(req.Tags)
		if err != nil {
			return CreateResponse{}, &auth.ValidationError{
				Message: err.Error(),
				Fields:  map[string]string{"tags": err.Error()},
			}
		}
	}

	// Pre-check custom alias before reserving guest quota so obvious invalid/colliding inputs don't fail awkwardly
	if mode == ModeCustom {
		if strings.TrimSpace(req.CustomAlias) == "" {
			msg := "Custom alias wajib diisi jika mode Custom Alias dipilih."
			return CreateResponse{}, &auth.ValidationError{
				Message: msg,
				Fields:  map[string]string{"customAlias": msg},
			}
		}
		check, err := s.CheckAliasInDomain(ctx, req.CustomAlias, domainIDVal)
		if err != nil {
			return CreateResponse{}, err
		}
		if !check.Available {
			switch check.Status {
			case "reserved", "taken":
				return CreateResponse{}, &CollisionError{
					Message:     check.Error,
					Field:       "customAlias",
					Reason:      check.Status,
					Suggestions: check.Suggestions,
					RetryLog:    []string{fmt.Sprintf("Collision terdeteksi pada alias %q.", check.Alias)},
				}
			default:
				return CreateResponse{}, &auth.ValidationError{
					Message: check.Error,
					Fields:  map[string]string{"customAlias": check.Error},
				}
			}
		}
	}

	var reservedQuota *GuestQuota
	if isGuest {
		used, err := s.repo.ConsumeGuestQuota(ctx, normalizedGuestKey, GuestGenerateLimit)
		if err != nil {
			if errors.Is(err, ErrGuestLimitReached) {
				return CreateResponse{}, &GuestLimitError{
					Message: ErrGuestLimitReached.Error(),
					Quota:   buildGuestQuota(GuestGenerateLimit),
				}
			}
			return CreateResponse{}, err
		}
		q := buildGuestQuota(used)
		reservedQuota = &q
	}

	var resp CreateResponse
	if mode == ModeCustom {
		resp, err = s.createCustom(ctx, ownerID, domainIDPtr, domainHost, strings.TrimSpace(req.OriginalURL), normalizedURL, req.CustomAlias, expiresAt, passwordHash, redirectCode)
	} else {
		resp, err = s.createAuto(ctx, ownerID, domainIDPtr, domainHost, strings.TrimSpace(req.OriginalURL), normalizedURL, req, expiresAt, passwordHash, redirectCode)
	}
	if err != nil {
		if isGuest {
			_ = s.repo.ReleaseGuestQuota(ctx, normalizedGuestKey)
		}
		return CreateResponse{}, err
	}

	if len(normalizedTags) > 0 && ownerID != nil {
		savedTags, err := s.repo.SetTagsForLink(ctx, *ownerID, resp.URL.ID, normalizedTags)
		if err != nil {
			return CreateResponse{}, err
		}
		resp.URL.Tags = savedTags
	}

	resp.GuestQuota = reservedQuota
	return resp, nil
}

func (s *Service) createCustom(ctx context.Context, ownerID *string, domainID *string, domainHost, originalURL, normalizedURL, rawAlias string, expiresAt *time.Time, passwordHash *string, redirectCode int) (CreateResponse, error) {
	if strings.TrimSpace(rawAlias) == "" {
		msg := "Custom alias wajib diisi jika mode Custom Alias dipilih."
		return CreateResponse{}, &auth.ValidationError{
			Message: msg,
			Fields:  map[string]string{"customAlias": msg},
		}
	}

	domainIDVal := ""
	if domainID != nil {
		domainIDVal = *domainID
	}

	check, err := s.CheckAliasInDomain(ctx, rawAlias, domainIDVal)
	if err != nil {
		return CreateResponse{}, err
	}
	if !check.Available {
		switch check.Status {
		case "reserved", "taken":
			return CreateResponse{}, &CollisionError{
				Message:     check.Error,
				Field:       "customAlias",
				Reason:      check.Status,
				Suggestions: check.Suggestions,
				RetryLog:    []string{fmt.Sprintf("Collision terdeteksi pada alias %q.", check.Alias)},
			}
		default:
			return CreateResponse{}, &auth.ValidationError{
				Message: check.Error,
				Fields:  map[string]string{"customAlias": check.Error},
			}
		}
	}

	created, err := s.repo.Create(ctx, ShortURL{
		UserID:           ownerID,
		DomainID:         domainID,
		Domain:           domainHost,
		Code:             check.Alias,
		OriginalURL:      originalURL,
		NormalizedURL:    normalizedURL,
		Mode:             ModeCustom,
		CollisionRetries: 0,
		ExpiresAt:        expiresAt,
		PasswordHash:     passwordHash,
		RedirectCode:     redirectCode,
	})
	if err != nil {
		// Race-condition safety: another concurrent request inserted the same alias
		if errors.Is(err, ErrCodeTaken) {
			suggestions, _ := s.SuggestAlternativeAliasesInDomain(ctx, check.Alias, domainIDVal, 3)
			return CreateResponse{}, &CollisionError{
				Message:     fmt.Sprintf("Alias %q sudah digunakan oleh tautan lain (collision).", check.Alias),
				Field:       "customAlias",
				Reason:      "taken",
				Suggestions: suggestions,
				RetryLog:    []string{fmt.Sprintf("Collision terdeteksi pada alias %q saat menyimpan ke database.", check.Alias)},
			}
		}
		return CreateResponse{}, err
	}
	if created.Domain == "" {
		created.Domain = domainHost
	}

	return CreateResponse{
		Message: "Short URL berhasil dibuat.",
		URL:     created,
	}, nil
}

func (s *Service) createAuto(ctx context.Context, ownerID *string, domainID *string, domainHost, originalURL, normalizedURL string, req CreateRequest, expiresAt *time.Time, passwordHash *string, redirectCode int) (CreateResponse, error) {
	currentLen := clampCodeLength(req.CodeLength)
	retryLog := make([]string, 0)
	retries := 0

	var simulatedPool []string
	if s.allowSimulation && req.SimulateCollisions {
		samples, err := s.repo.SampleExistingCodes(ctx, 2)
		if err != nil {
			return CreateResponse{}, err
		}
		simulatedPool = append(simulatedPool, samples...)
		for len(simulatedPool) < 2 {
			if len(simulatedPool) == 0 {
				simulatedPool = append(simulatedPool, "docs")
			} else {
				simulatedPool = append(simulatedPool, "promo")
			}
		}
	}

	preferred := strings.TrimSpace(req.PreferredCode)
	if preferred != "" {
		if _, formatErr := validateAliasFormat(preferred); formatErr != "" {
			preferred = ""
		}
	}

	for attempt := 0; attempt <= MaxCollisionRetries; attempt++ {
		var candidate string
		if attempt < len(simulatedPool) {
			candidate = simulatedPool[attempt]
			retries++
			retryLog = append(retryLog, fmt.Sprintf("Percobaan %d: kode %q bentrok (simulasi collision) → membuat ulang kode...", attempt+1, candidate))
			if attempt >= 2 && currentLen < MaxCodeLength {
				currentLen++
				retryLog = append(retryLog, fmt.Sprintf("Panjang kode dinaikkan menjadi %d karakter untuk memperkecil risiko bentrok.", currentLen))
			}
			continue
		}

		if attempt == len(simulatedPool) && preferred != "" {
			candidate = preferred
			preferred = ""
		} else {
			gen, err := GenerateRandomCode(currentLen)
			if err != nil {
				return CreateResponse{}, err
			}
			candidate = gen
		}

		if IsAliasReserved(candidate) {
			retries++
			retryLog = append(retryLog, fmt.Sprintf("Percobaan %d: kode %q dicadangkan sistem → membuat ulang kode...", attempt+1, candidate))
			continue
		}

		created, err := s.repo.Create(ctx, ShortURL{
			UserID:           ownerID,
			DomainID:         domainID,
			Domain:           domainHost,
			Code:             candidate,
			OriginalURL:      originalURL,
			NormalizedURL:    normalizedURL,
			Mode:             ModeAuto,
			CollisionRetries: retries,
			ExpiresAt:        expiresAt,
			PasswordHash:     passwordHash,
			RedirectCode:     redirectCode,
		})
		if err != nil {
			if errors.Is(err, ErrCodeTaken) {
				retries++
				retryLog = append(retryLog, fmt.Sprintf("Percobaan %d: kode %q bentrok (collision) → membuat ulang kode...", attempt+1, candidate))
				if attempt >= 2 && currentLen < MaxCodeLength {
					currentLen++
					retryLog = append(retryLog, fmt.Sprintf("Panjang kode dinaikkan menjadi %d karakter untuk memperkecil risiko bentrok.", currentLen))
				}
				continue
			}
			return CreateResponse{}, err
		}
		if created.Domain == "" {
			created.Domain = domainHost
		}

		if retries > 0 {
			retryLog = append(retryLog, fmt.Sprintf("Percobaan %d: kode %q tersedia dan berhasil digunakan.", attempt+1, candidate))
		}

		return CreateResponse{
			Message:  "Short URL berhasil dibuat.",
			URL:      created,
			RetryLog: retryLog,
		}, nil
	}

	return CreateResponse{}, &CollisionError{
		Message:  ErrCollisionExhaust.Error(),
		Field:    "code",
		Reason:   "exhausted",
		RetryLog: retryLog,
	}
}

func normalizeSortBy(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "created_at", "createdat":
		return "created_at", true
	case "updated_at", "updatedat":
		return "updated_at", true
	case "clicks":
		return "clicks", true
	case "code":
		return "code", true
	case "expires_at", "expiresat":
		return "expires_at", true
	case "last_accessed_at", "lastaccessedat":
		return "last_accessed_at", true
	default:
		return "", false
	}
}

func normalizeSortDir(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "desc":
		return "desc", true
	case "asc":
		return "asc", true
	default:
		return "", false
	}
}

func isValidListLinkStatus(status string) bool {
	switch status {
	case "", "unchecked",
		string(LinkStatusActive),
		string(LinkStatusRedirect),
		string(LinkStatusBroken),
		string(LinkStatusTimeout),
		string(LinkStatusUnreachable),
		string(LinkStatusUnsafe):
		return true
	default:
		return false
	}
}

func buildPagination(page, pageSize, totalItems int) Pagination {
	totalPages := 0
	if totalItems > 0 {
		totalPages = (totalItems + pageSize - 1) / pageSize
	}
	return Pagination{
		Page:       page,
		PageSize:   pageSize,
		TotalItems: totalItems,
		TotalPages: totalPages,
		HasNext:    totalPages > 0 && page < totalPages,
		HasPrev:    page > 1,
	}
}

func (s *Service) List(ctx context.Context, actorID string, actorRole auth.Role, query ListQuery) (ListResponse, error) {
	modeClean := strings.ToLower(strings.TrimSpace(query.Mode))
	if modeClean != "" && modeClean != string(ModeAuto) && modeClean != string(ModeCustom) {
		return ListResponse{}, &auth.ValidationError{
			Message: "Filter mode tidak valid.",
			Fields:  map[string]string{"mode": "Filter mode hanya mendukung auto atau custom."},
		}
	}

	statusClean := strings.ToLower(strings.TrimSpace(query.Status))
	switch statusClean {
	case "", "active", "inactive", "expired", "protected", "public":
	default:
		return ListResponse{}, &auth.ValidationError{
			Message: "Filter status tidak valid.",
			Fields:  map[string]string{"status": "Filter status hanya mendukung active, inactive, expired, protected, atau public."},
		}
	}

	linkStatusClean := strings.ToLower(strings.TrimSpace(query.LinkStatus))
	if !isValidListLinkStatus(linkStatusClean) {
		return ListResponse{}, &auth.ValidationError{
			Message: "Filter linkStatus tidak valid.",
			Fields:  map[string]string{"linkStatus": "Filter linkStatus hanya mendukung active, redirect, broken, timeout, unreachable, unsafe, atau unchecked."},
		}
	}

	if query.RedirectCode != 0 && !IsValidRedirectCode(query.RedirectCode) {
		return ListResponse{}, &auth.ValidationError{
			Message: "Filter redirectCode tidak valid. Gunakan 301, 302, atau 307.",
			Fields:  map[string]string{"redirectCode": "Filter redirectCode hanya mendukung 301, 302, atau 307."},
		}
	}

	sortBy, ok := normalizeSortBy(query.SortBy)
	if !ok {
		return ListResponse{}, &auth.ValidationError{
			Message: "Parameter sortBy tidak valid.",
			Fields:  map[string]string{"sortBy": "Parameter sortBy hanya mendukung created_at, updated_at, clicks, code, expires_at, atau last_accessed_at."},
		}
	}

	sortDir, ok := normalizeSortDir(query.SortDir)
	if !ok {
		return ListResponse{}, &auth.ValidationError{
			Message: "Parameter sortDir tidak valid.",
			Fields:  map[string]string{"sortDir": "Parameter sortDir hanya mendukung asc atau desc."},
		}
	}

	page := query.Page
	if page == 0 {
		page = DefaultPage
	}
	if page < 1 {
		return ListResponse{}, &auth.ValidationError{
			Message: "Parameter page minimal 1.",
			Fields:  map[string]string{"page": "Parameter page minimal 1."},
		}
	}

	pageSize := query.PageSize
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	if pageSize < 1 || pageSize > MaxPageSize {
		return ListResponse{}, &auth.ValidationError{
			Message: fmt.Sprintf("Parameter pageSize harus di antara 1 sampai %d.", MaxPageSize),
			Fields:  map[string]string{"pageSize": fmt.Sprintf("Parameter pageSize harus di antara 1 sampai %d.", MaxPageSize)},
		}
	}

	filterUserID := actorID
	if actorRole == auth.RoleAdmin && strings.EqualFold(strings.TrimSpace(query.Scope), "all") {
		filterUserID = ""
	}

	urls, summary, err := s.repo.List(ctx, ListFilter{
		UserID:       filterUserID,
		Search:       query.Search,
		ModeFilter:   modeClean,
		StatusFilter: statusClean,
		LinkStatus:   linkStatusClean,
		RedirectCode: query.RedirectCode,
		Tag:          query.Tag,
		DomainID:     query.DomainID,
		SortBy:       sortBy,
		SortDir:      sortDir,
		Page:         page,
		PageSize:     pageSize,
	})
	if err != nil {
		return ListResponse{}, err
	}

	if urls == nil {
		urls = []ShortURL{}
	}

	return ListResponse{
		URLs:       urls,
		Summary:    summary,
		Pagination: buildPagination(page, pageSize, summary.Filtered),
		Sort: SortInfo{
			By:  sortBy,
			Dir: sortDir,
		},
	}, nil
}

func (s *Service) GetByID(ctx context.Context, actorID string, actorRole auth.Role, targetID string) (DetailResponse, error) {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return DetailResponse{}, ErrNotFound
	}
	data, err := s.repo.FindByIDWithOwner(ctx, trimmedID)
	if err != nil {
		return DetailResponse{}, err
	}
	if actorRole != auth.RoleAdmin {
		if data.UserID == nil || *data.UserID != actorID {
			return DetailResponse{}, ErrForbidden
		}
	}
	data.IsExpired = IsExpired(data.ExpiresAt, time.Now().UTC())
	return DetailResponse{URL: data}, nil
}

// Update memperbarui field short URL (originalUrl, customAlias, expiresAt, password, redirectCode)
// secara atomik. Hanya pemilik link atau admin yang diizinkan.
func (s *Service) Update(ctx context.Context, actorID string, actorRole auth.Role, targetID string, req UpdateLinkRequest, requestHost string) (ShortURL, error) {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return ShortURL{}, ErrNotFound
	}

	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return ShortURL{}, err
	}

	if actorRole != auth.RoleAdmin && (item.UserID == nil || *item.UserID != actorID) {
		return ShortURL{}, ErrForbidden
	}

	hasChanges := req.OriginalURL != nil ||
		req.CustomAlias != nil ||
		req.ExpiresAt.Set ||
		req.Password.Set ||
		req.RedirectCode != nil ||
		req.DomainID.Set ||
		req.Tags != nil
	if !hasChanges {
		return ShortURL{}, &auth.ValidationError{
			Message: "Tidak ada perubahan yang dikirim.",
		}
	}

	params := LinkUpdateParams{
		OriginalURL:   item.OriginalURL,
		NormalizedURL: item.NormalizedURL,
		Code:          item.Code,
		Mode:          item.Mode,
	}

	targetDomainID := ""
	targetDomainHost := item.Domain
	if item.DomainID != nil {
		targetDomainID = *item.DomainID
	}

	if req.DomainID.Set {
		params.UpdateDomain = true
		if req.DomainID.Value == nil || strings.TrimSpace(*req.DomainID.Value) == "" {
			params.DomainID = nil
			targetDomainID = ""
			targetDomainHost = ""
		} else {
			if s.domainResolver == nil {
				return ShortURL{}, &auth.ValidationError{
					Message: "Fitur custom domain belum diaktifkan.",
					Fields:  map[string]string{"domainId": "Fitur custom domain belum diaktifkan."},
				}
			}
			newDomainID := strings.TrimSpace(*req.DomainID.Value)
			resolvedHost, err := s.domainResolver.ValidateDomainForUser(ctx, actorID, actorRole == auth.RoleAdmin, newDomainID)
			if err != nil {
				return ShortURL{}, &auth.ValidationError{
					Message: err.Error(),
					Fields:  map[string]string{"domainId": err.Error()},
				}
			}
			params.DomainID = &newDomainID
			targetDomainID = newDomainID
			targetDomainHost = resolvedHost
		}
	}

	var normalizedTags []Tag
	if req.Tags != nil {
		var err error
		normalizedTags, err = NormalizeTagInputs(*req.Tags)
		if err != nil {
			return ShortURL{}, &auth.ValidationError{
				Message: err.Error(),
				Fields:  map[string]string{"tags": err.Error()},
			}
		}
	}

	if req.OriginalURL != nil {
		normalizedURL, err := s.ValidateOriginalURL(*req.OriginalURL, requestHost)
		if err != nil {
			return ShortURL{}, &auth.ValidationError{
				Message: err.Error(),
				Fields:  map[string]string{"originalUrl": err.Error()},
			}
		}
		params.OriginalURL = strings.TrimSpace(*req.OriginalURL)
		params.NormalizedURL = normalizedURL
	}

	if req.CustomAlias != nil {
		trimmedAlias := strings.TrimSpace(*req.CustomAlias)
		if trimmedAlias == "" {
			msg := "Custom alias tidak boleh kosong."
			return ShortURL{}, &auth.ValidationError{
				Message: msg,
				Fields:  map[string]string{"customAlias": msg},
			}
		}

		if !strings.EqualFold(trimmedAlias, item.Code) {
			check, err := s.CheckAliasInDomain(ctx, trimmedAlias, targetDomainID)
			if err != nil {
				return ShortURL{}, err
			}
			if !check.Available {
				switch check.Status {
				case "reserved", "taken":
					return ShortURL{}, &CollisionError{
						Message:     check.Error,
						Field:       "customAlias",
						Reason:      check.Status,
						Suggestions: check.Suggestions,
					}
				default:
					return ShortURL{}, &auth.ValidationError{
						Message: check.Error,
						Fields:  map[string]string{"customAlias": check.Error},
					}
				}
			}
			params.Code = check.Alias
			params.Mode = ModeCustom
		} else {
			params.Code = trimmedAlias
		}
	}

	if req.ExpiresAt.Set {
		expiresAt, err := ParseAndValidateExpiration(req.ExpiresAt.Value, time.Now().UTC())
		if err != nil {
			return ShortURL{}, &auth.ValidationError{
				Message: err.Error(),
				Fields:  map[string]string{"expiresAt": err.Error()},
			}
		}
		params.UpdateExpiresAt = true
		params.ExpiresAt = expiresAt
	}

	if req.Password.Set {
		hash, err := ValidateAndHashLinkPassword(req.Password.Value)
		if err != nil {
			return ShortURL{}, &auth.ValidationError{
				Message: err.Error(),
				Fields:  map[string]string{"password": err.Error()},
			}
		}
		params.UpdatePassword = true
		params.PasswordHash = hash
	}

	if req.RedirectCode != nil {
		normalized, err := NormalizeRedirectCode(*req.RedirectCode)
		if err != nil {
			return ShortURL{}, &auth.ValidationError{
				Message: err.Error(),
				Fields:  map[string]string{"redirectCode": err.Error()},
			}
		}
		params.UpdateRedirect = true
		params.RedirectCode = normalized
	}

	updated, err := s.repo.Update(ctx, item.ID, params)
	if err != nil {
		if errors.Is(err, ErrCodeTaken) {
			suggestions, _ := s.SuggestAlternativeAliasesInDomain(ctx, params.Code, targetDomainID, 3)
			return ShortURL{}, &CollisionError{
				Message:     fmt.Sprintf("Alias %q sudah digunakan oleh tautan lain (collision).", params.Code),
				Field:       "customAlias",
				Reason:      "taken",
				Suggestions: suggestions,
			}
		}
		return ShortURL{}, err
	}
	updated.Domain = targetDomainHost

	if req.Tags != nil {
		tagOwnerID := actorID
		if item.UserID != nil && *item.UserID != "" {
			tagOwnerID = *item.UserID
		}
		savedTags, err := s.repo.SetTagsForLink(ctx, tagOwnerID, updated.ID, normalizedTags)
		if err != nil {
			return ShortURL{}, err
		}
		updated.Tags = savedTags
	}

	s.invalidateCache(ctx, item.Domain, item.Code)
	if updated.Domain != item.Domain || !strings.EqualFold(updated.Code, item.Code) {
		s.invalidateCache(ctx, updated.Domain, updated.Code)
	}
	return updated, nil
}

// SetActive mengaktifkan atau menonaktifkan short URL (idempotent; hanya pemilik atau admin).
func (s *Service) SetActive(ctx context.Context, actorID string, actorRole auth.Role, targetID string, isActive bool) (ShortURL, error) {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return ShortURL{}, ErrNotFound
	}

	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return ShortURL{}, err
	}

	if actorRole != auth.RoleAdmin && (item.UserID == nil || *item.UserID != actorID) {
		return ShortURL{}, ErrForbidden
	}

	if item.IsActive == isActive {
		item.IsExpired = IsExpired(item.ExpiresAt, time.Now().UTC())
		return item, nil
	}

	updated, err := s.repo.SetActive(ctx, item.ID, isActive)
	if err != nil {
		return ShortURL{}, err
	}
	s.invalidateCache(ctx, item.Domain, item.Code)
	return updated, nil
}

func (s *Service) Delete(ctx context.Context, actorID string, actorRole auth.Role, targetID string) error {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return ErrNotFound
	}

	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return err
	}

	if actorRole != auth.RoleAdmin {
		if item.UserID == nil || *item.UserID != actorID {
			return ErrForbidden
		}
	}

	if err := s.repo.DeleteByID(ctx, trimmedID); err != nil {
		return err
	}
	s.invalidateCache(ctx, item.Domain, item.Code)
	return nil
}

func parseSafeTarget(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, ErrUnsafeTarget
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, ErrUnsafeTarget
	}
	if !hasValidHostname(parsed.Hostname()) {
		return nil, ErrUnsafeTarget
	}
	return parsed, nil
}

// IsExpired memeriksa apakah short URL sudah kedaluwarsa pada waktu `now`.
//
// Parameter `now` sengaja di-inject (bukan panggil time.Now() di dalam) supaya fungsi ini
// pure dan gampang di-unit test dengan timestamp tetap.
func IsExpired(expiresAt *time.Time, now time.Time) bool {
	if expiresAt == nil {
		return false
	}
	return !now.UTC().Before(expiresAt.UTC())
}

// ParseAndValidateExpiration mem-parse string RFC3339 menjadi *time.Time (UTC) dan memvalidasi rentang waktunya.
// Mengembalikan (nil, nil) jika raw kosong/nil (artinya link tidak kedaluwarsa).
func ParseAndValidateExpiration(raw *string, now time.Time) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}

	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}

	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return nil, errors.New("Format waktu kedaluwarsa tidak valid. Gunakan format ISO 8601 / RFC3339.")
	}

	exp := parsed.UTC()
	nowUTC := now.UTC()
	if !exp.After(nowUTC) {
		return nil, errors.New("Waktu kedaluwarsa harus di masa depan.")
	}

	duration := exp.Sub(nowUTC)
	if duration < MinExpirationDuration {
		return nil, fmt.Errorf("Waktu kedaluwarsa minimal %s dari sekarang.", MinExpirationDuration)
	}
	if duration > MaxExpirationDuration {
		return nil, fmt.Errorf("Waktu kedaluwarsa maksimal %s dari sekarang.", MaxExpirationDuration)
	}

	return &exp, nil
}

// UpdateExpiration memperbarui atau menghapus waktu kedaluwarsa milik short URL yang sudah ada (hanya pemilik atau admin).
func (s *Service) UpdateExpiration(ctx context.Context, actorID string, actorRole auth.Role, targetID string, rawExpiresAt *string) (ShortURL, error) {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return ShortURL{}, ErrNotFound
	}

	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return ShortURL{}, err
	}

	if actorRole != auth.RoleAdmin {
		if item.UserID == nil || *item.UserID != actorID {
			return ShortURL{}, ErrForbidden
		}
	}

	expiresAt, err := ParseAndValidateExpiration(rawExpiresAt, time.Now().UTC())
	if err != nil {
		return ShortURL{}, &auth.ValidationError{
			Message: err.Error(),
			Fields:  map[string]string{"expiresAt": err.Error()},
		}
	}

	updated, err := s.repo.UpdateExpiration(ctx, item.ID, expiresAt)
	if err != nil {
		return ShortURL{}, err
	}
	s.invalidateCache(ctx, item.Domain, item.Code)
	return updated, nil
}

// ValidateAndHashLinkPassword memvalidasi password link opsional lalu melakukan hash bcrypt.
// Mengembalikan (nil, nil) jika raw nil atau kosong setelah di-trim (link publik tanpa password).
func ValidateAndHashLinkPassword(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}

	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}

	if len(trimmed) < MinLinkPasswordLength {
		return nil, fmt.Errorf("Password minimal %d karakter.", MinLinkPasswordLength)
	}
	if len(trimmed) > MaxLinkPasswordLength {
		return nil, fmt.Errorf("Password maksimal %d byte.", MaxLinkPasswordLength)
	}

	hash, err := auth.HashPassword(trimmed, LinkPasswordCost)
	if err != nil {
		return nil, err
	}
	return &hash, nil
}

// VerifyLinkPassword memverifikasi apakah candidate cocok dengan passwordHash bcrypt yang tersimpan.
func VerifyLinkPassword(passwordHash *string, candidate string) bool {
	if passwordHash == nil || *passwordHash == "" {
		return true
	}

	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return false
	}

	return auth.CheckPassword(*passwordHash, trimmed)
}

// UpdatePassword mengatur, mengganti, atau menghapus password short URL (hanya pemilik atau admin).
func (s *Service) UpdatePassword(ctx context.Context, actorID string, actorRole auth.Role, targetID string, rawPassword *string) (ShortURL, error) {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return ShortURL{}, ErrNotFound
	}

	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return ShortURL{}, err
	}

	if actorRole != auth.RoleAdmin && (item.UserID == nil || *item.UserID != actorID) {
		return ShortURL{}, ErrForbidden
	}

	hash, err := ValidateAndHashLinkPassword(rawPassword)
	if err != nil {
		return ShortURL{}, &auth.ValidationError{
			Message: err.Error(),
			Fields:  map[string]string{"password": err.Error()},
		}
	}

	updated, err := s.repo.UpdatePassword(ctx, item.ID, hash)
	if err != nil {
		return ShortURL{}, err
	}
	s.invalidateCache(ctx, item.Domain, item.Code)
	return updated, nil
}

// UnlockByCode memvalidasi password short URL, menambah jumlah klik secara atomic, lalu mengembalikan URL tujuan.
func (s *Service) UnlockByCode(ctx context.Context, code string, password string) (UnlockResponse, error) {
	return s.UnlockByCodeWithHost(ctx, code, password, "")
}

// UnlockByCodeWithHost memvalidasi password short URL dalam scope host (domain default atau custom domain terverifikasi).
func (s *Service) UnlockByCodeWithHost(ctx context.Context, code string, password string, host string) (UnlockResponse, error) {
	normalized, errMsg := validateAliasFormat(code)
	if normalized == "" || errMsg != "" {
		return UnlockResponse{}, ErrInvalidCode
	}

	domainID, _, err := s.resolveHostDomain(ctx, host)
	if err != nil {
		return UnlockResponse{}, err
	}

	item, err := s.repo.FindByCodeInDomain(ctx, normalized, domainID)
	if err != nil {
		return UnlockResponse{}, err
	}

	if item.IsBlocked {
		return UnlockResponse{}, ErrLinkBlocked
	}
	if !item.IsActive {
		return UnlockResponse{}, ErrLinkInactive
	}

	if IsExpired(item.ExpiresAt, time.Now().UTC()) {
		return UnlockResponse{}, ErrExpired
	}

	if item.HasPassword || (item.PasswordHash != nil && *item.PasswordHash != "") {
		if strings.TrimSpace(password) == "" {
			return UnlockResponse{}, ErrPasswordRequired
		}
		if !VerifyLinkPassword(item.PasswordHash, password) {
			return UnlockResponse{}, ErrInvalidPassword
		}
	}

	validated, err := parseSafeTarget(item.NormalizedURL)
	if err != nil {
		return UnlockResponse{}, err
	}

	updated, err := s.repo.IncrementClicksIfNotExpiredInDomain(ctx, normalized, domainID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return UnlockResponse{}, ErrExpired
		}
		return UnlockResponse{}, err
	}

	return UnlockResponse{
		ShortURLID:      updated.ID,
		OwnerID:         updated.UserID,
		Code:            updated.Code,
		OriginalURL:     updated.OriginalURL,
		NormalizedURL:   validated.String(),
		DestinationHost: validated.Hostname(),
		Clicks:          updated.Clicks,
		RedirectPath:    "/s/" + updated.Code,
	}, nil
}

// ResolveByCode performs a read-only lookup for a short URL without incrementing clicks.
func (s *Service) ResolveByCode(ctx context.Context, code string) (ResolveResponse, error) {
	normalized, formatErr := validateAliasFormat(code)
	if normalized == "" || formatErr != "" {
		return ResolveResponse{}, ErrInvalidCode
	}

	item, err := s.repo.FindByCode(ctx, normalized)
	if err != nil {
		return ResolveResponse{}, err
	}

	parsedTarget, err := parseSafeTarget(item.NormalizedURL)
	if err != nil {
		return ResolveResponse{}, err
	}

	expired := IsExpired(item.ExpiresAt, time.Now().UTC())

	if item.HasPassword {
		return ResolveResponse{
			Code:            item.Code,
			OriginalURL:     "",
			NormalizedURL:   "",
			DestinationHost: "",
			Mode:            item.Mode,
			Clicks:          item.Clicks,
			ExpiresAt:       item.ExpiresAt,
			IsExpired:       expired,
			IsActive:        item.IsActive,
			HasPassword:     item.HasPassword,
			CreatedAt:       item.CreatedAt,
			RedirectPath:    "/s/" + item.Code,
		}, nil
	}

	return ResolveResponse{
		Code:            item.Code,
		OriginalURL:     item.OriginalURL,
		NormalizedURL:   parsedTarget.String(),
		DestinationHost: parsedTarget.Hostname(),
		Mode:            item.Mode,
		Clicks:          item.Clicks,
		ExpiresAt:       item.ExpiresAt,
		IsExpired:       expired,
		IsActive:        item.IsActive,
		HasPassword:     item.HasPassword,
		CreatedAt:       item.CreatedAt,
		RedirectPath:    "/s/" + item.Code,
	}, nil
}

// NormalizeRedirectCode memvalidasi dan menormalisasi HTTP redirect status code (0 -> 302).
func NormalizeRedirectCode(code int) (int, error) {
	if code == 0 {
		return DefaultRedirectCode, nil
	}
	if !IsValidRedirectCode(code) {
		return 0, ErrInvalidRedirectCode
	}
	return code, nil
}

// UpdateRedirectCode mengubah kode status HTTP redirect (301/302/307) milik short URL (hanya pemilik atau admin).
func (s *Service) UpdateRedirectCode(ctx context.Context, actorID string, actorRole auth.Role, targetID string, redirectCode int) (ShortURL, error) {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return ShortURL{}, ErrNotFound
	}

	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return ShortURL{}, err
	}

	isAdmin := actorRole == auth.RoleAdmin
	isOwner := item.UserID != nil && *item.UserID == actorID
	if !isAdmin && !isOwner {
		return ShortURL{}, ErrForbidden
	}

	normalized, err := NormalizeRedirectCode(redirectCode)
	if err != nil {
		return ShortURL{}, &auth.ValidationError{
			Message: err.Error(),
			Fields:  map[string]string{"redirectCode": err.Error()},
		}
	}

	updated, err := s.repo.UpdateRedirectCode(ctx, item.ID, normalized)
	if err != nil {
		return ShortURL{}, err
	}
	s.invalidateCache(ctx, item.Domain, item.Code)
	return updated, nil
}

// ResolveForHead melakukan lookup read-only untuk request HEAD /s/{code} TANPA menambah jumlah klik atau mengubah last_accessed_at.
func (s *Service) ResolveForHead(ctx context.Context, code string) (ShortURL, error) {
	return s.ResolveForHeadWithHost(ctx, code, "")
}

// ResolveForHeadWithHost melakukan lookup read-only dalam scope domain berdasarkan HTTP Host.
func (s *Service) ResolveForHeadWithHost(ctx context.Context, code string, host string) (ShortURL, error) {
	normalized, formatErr := validateAliasFormat(code)
	if normalized == "" || formatErr != "" {
		return ShortURL{}, ErrNotFound
	}

	domainID, domainHost, err := s.resolveHostDomain(ctx, host)
	if err != nil {
		return ShortURL{}, err
	}

	var item ShortURL
	cacheHit := false
	if s.cache != nil && s.cacheKey != nil {
		if raw, ok := s.cache.Get(ctx, s.cacheKey(domainHost, normalized)); ok {
			if cached, valid := fromCachedRedirect(raw); valid {
				item = cached
				cacheHit = true
			}
		}
	}

	if !cacheHit {
		item, err = s.repo.FindByCodeInDomain(ctx, normalized, domainID)
		if err != nil {
			return ShortURL{}, err
		}
		if s.cache != nil && s.cacheKey != nil {
			if payload, mErr := toCachedRedirect(item); mErr == nil {
				s.cache.Set(ctx, s.cacheKey(domainHost, item.Code), payload, s.cacheTTL)
			}
		}
	}

	if item.IsBlocked {
		return ShortURL{}, ErrLinkBlocked
	}
	if !item.IsActive {
		return ShortURL{}, ErrLinkInactive
	}
	if IsExpired(item.ExpiresAt, time.Now().UTC()) {
		return ShortURL{}, ErrExpired
	}
	if item.HasPassword || (item.PasswordHash != nil && *item.PasswordHash != "") {
		return ShortURL{}, ErrPasswordRequired
	}

	parsedTarget, err := parseSafeTarget(item.NormalizedURL)
	if err != nil {
		return ShortURL{}, err
	}
	item.NormalizedURL = parsedTarget.String()
	if item.RedirectCode == 0 {
		item.RedirectCode = DefaultRedirectCode
	}

	return item, nil
}

func (s *Service) ResolveForRedirect(ctx context.Context, code string) (ShortURL, error) {
	return s.ResolveForRedirectWithHost(ctx, code, "")
}

// ResolveForRedirectWithHost mencari short URL sesuai host (default atau custom domain terverifikasi) dan menambah klik secara atomik.
func (s *Service) ResolveForRedirectWithHost(ctx context.Context, code string, host string) (ShortURL, error) {
	normalized, formatErr := validateAliasFormat(code)
	if normalized == "" || formatErr != "" {
		return ShortURL{}, ErrNotFound
	}

	domainID, domainHost, err := s.resolveHostDomain(ctx, host)
	if err != nil {
		return ShortURL{}, err
	}

	// Fast cache-aside path for GET redirects; click counter increments asynchronously to keep latency low.
	if s.cache != nil && s.cacheKey != nil {
		if raw, ok := s.cache.Get(ctx, s.cacheKey(domainHost, normalized)); ok {
			if cached, valid := fromCachedRedirect(raw); valid {
				if cached.IsBlocked {
					return ShortURL{}, ErrLinkBlocked
				}
				if !cached.IsActive {
					return ShortURL{}, ErrLinkInactive
				}
				if IsExpired(cached.ExpiresAt, time.Now().UTC()) {
					return ShortURL{}, ErrExpired
				}
				if cached.HasPassword {
					return ShortURL{}, ErrPasswordRequired
				}
				parsedTarget, pErr := parseSafeTarget(cached.NormalizedURL)
				if pErr != nil {
					return ShortURL{}, pErr
				}
				cached.NormalizedURL = parsedTarget.String()
				if cached.RedirectCode == 0 {
					cached.RedirectCode = DefaultRedirectCode
				}
				s.dispatchBackground("increment_clicks", func(bg context.Context) {
					_, _ = s.repo.ResolveAndIncrementClicksInDomain(bg, cached.Code, domainID)
				})
				return cached, nil
			}
		}
	}

	item, err := s.repo.ResolveAndIncrementClicksInDomain(ctx, normalized, domainID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			if existing, findErr := s.repo.FindByCodeInDomain(ctx, normalized, domainID); findErr == nil {
				if s.cache != nil && s.cacheKey != nil {
					if payload, mErr := toCachedRedirect(existing); mErr == nil {
						s.cache.Set(ctx, s.cacheKey(domainHost, existing.Code), payload, s.cacheTTL)
					}
				}
				if existing.IsBlocked {
					return ShortURL{}, ErrLinkBlocked
				}
				if !existing.IsActive {
					return ShortURL{}, ErrLinkInactive
				}
				if IsExpired(existing.ExpiresAt, time.Now().UTC()) {
					return ShortURL{}, ErrExpired
				}
				if existing.HasPassword || (existing.PasswordHash != nil && *existing.PasswordHash != "") {
					return ShortURL{}, ErrPasswordRequired
				}
				return ShortURL{}, ErrNotFound
			} else if !errors.Is(findErr, ErrNotFound) {
				return ShortURL{}, findErr
			}
		}
		return ShortURL{}, err
	}

	if s.cache != nil && s.cacheKey != nil {
		if payload, mErr := toCachedRedirect(item); mErr == nil {
			s.cache.Set(ctx, s.cacheKey(domainHost, item.Code), payload, s.cacheTTL)
		}
	}

	parsedTarget, err := parseSafeTarget(item.NormalizedURL)
	if err != nil {
		return ShortURL{}, err
	}
	item.NormalizedURL = parsedTarget.String()
	return item, nil
}

// ValidateLinkStatusByCode checks the live HTTP status of a short URL's destination without incrementing clicks or mutating DB state.
func (s *Service) ValidateLinkStatusByCode(ctx context.Context, code string) (LinkStatusResponse, error) {
	normalized, formatErr := validateAliasFormat(code)
	if normalized == "" || formatErr != "" {
		return LinkStatusResponse{}, ErrInvalidCode
	}

	item, err := s.repo.FindByCode(ctx, normalized)
	if err != nil {
		return LinkStatusResponse{}, err
	}

	result := s.checker.Check(ctx, item.NormalizedURL)
	return buildLinkStatusResponse(item, result, false), nil
}

// ValidateLinkStatusByID checks the live HTTP status of a saved short URL (owner or admin) and persists the latest result.
func (s *Service) ValidateLinkStatusByID(ctx context.Context, actorID string, actorRole auth.Role, targetID string) (LinkStatusResponse, error) {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return LinkStatusResponse{}, ErrNotFound
	}

	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return LinkStatusResponse{}, err
	}

	if actorRole != auth.RoleAdmin {
		if item.UserID == nil || *item.UserID != actorID {
			return LinkStatusResponse{}, ErrForbidden
		}
	}

	result := s.checker.Check(ctx, item.NormalizedURL)

	var errPtr *string
	if result.Error != "" {
		errCopy := result.Error
		errPtr = &errCopy
	}
	if _, err := s.repo.UpdateLinkStatus(ctx, item.ID, LinkStatusUpdate{
		Status:         result.Status,
		HTTPStatus:     result.HTTPStatus,
		CheckedAt:      result.CheckedAt,
		Error:          errPtr,
		ResponseTimeMs: result.ResponseTimeMs,
	}); err != nil {
		return LinkStatusResponse{}, err
	}

	return buildLinkStatusResponse(item, result, true), nil
}

func buildLinkStatusResponse(item ShortURL, result LinkStatusResult, includeID bool) LinkStatusResponse {
	resp := LinkStatusResponse{
		Code:           item.Code,
		OriginalURL:    item.OriginalURL,
		NormalizedURL:  item.NormalizedURL,
		FinalURL:       result.FinalURL,
		Status:         result.Status,
		Healthy:        result.Healthy,
		HTTPStatus:     result.HTTPStatus,
		Redirected:     result.Redirected,
		RedirectCount:  result.RedirectCount,
		ResponseTimeMs: result.ResponseTimeMs,
		MethodUsed:     result.MethodUsed,
		Error:          result.Error,
		CheckedAt:      result.CheckedAt,
	}
	if includeID {
		resp.ID = item.ID
	}
	return resp
}
