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

type Service struct {
	repo            Repository
	checker         LinkChecker
	allowSimulation bool
	selfHosts       map[string]struct{}
}

func NewService(repo Repository, allowSimulation bool) *Service {
	return &Service{
		repo:            repo,
		checker:         NewHTTPLinkChecker(DefaultStatusTimeout),
		allowSimulation: allowSimulation,
		selfHosts:       make(map[string]struct{}),
	}
}

func (s *Service) SetLinkChecker(checker LinkChecker) {
	if checker != nil {
		s.checker = checker
	}
}

func (s *Service) SetSelfHosts(hosts ...string) {
	s.selfHosts = make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		trimmed := strings.ToLower(strings.TrimSpace(h))
		if trimmed != "" {
			s.selfHosts[trimmed] = struct{}{}
		}
	}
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
		suggestions, err := s.SuggestAlternativeAliases(ctx, normalized, 3)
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

	exists, err := s.repo.ExistsByCode(ctx, normalized)
	if err != nil {
		return AliasCheckResponse{}, err
	}
	if exists {
		suggestions, err := s.SuggestAlternativeAliases(ctx, normalized, 3)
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
		exists, err := s.repo.ExistsByCode(ctx, candidate)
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
		exists, err := s.repo.ExistsByCode(ctx, candidate)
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

	var ownerID *string
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		ownerID = &trimmed
	}

	isGuest := ownerID == nil
	normalizedGuestKey := strings.TrimSpace(guestKey)
	if isGuest && normalizedGuestKey == "" {
		normalizedGuestKey = "ip:unknown"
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
		check, err := s.CheckAlias(ctx, req.CustomAlias)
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
		resp, err = s.createCustom(ctx, ownerID, strings.TrimSpace(req.OriginalURL), normalizedURL, req.CustomAlias)
	} else {
		resp, err = s.createAuto(ctx, ownerID, strings.TrimSpace(req.OriginalURL), normalizedURL, req)
	}
	if err != nil {
		if isGuest {
			_ = s.repo.ReleaseGuestQuota(ctx, normalizedGuestKey)
		}
		return CreateResponse{}, err
	}

	resp.GuestQuota = reservedQuota
	return resp, nil
}

func (s *Service) createCustom(ctx context.Context, ownerID *string, originalURL, normalizedURL, rawAlias string) (CreateResponse, error) {
	if strings.TrimSpace(rawAlias) == "" {
		msg := "Custom alias wajib diisi jika mode Custom Alias dipilih."
		return CreateResponse{}, &auth.ValidationError{
			Message: msg,
			Fields:  map[string]string{"customAlias": msg},
		}
	}

	check, err := s.CheckAlias(ctx, rawAlias)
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
		Code:             check.Alias,
		OriginalURL:      originalURL,
		NormalizedURL:    normalizedURL,
		Mode:             ModeCustom,
		CollisionRetries: 0,
	})
	if err != nil {
		// Race-condition safety: another concurrent request inserted the same alias
		if errors.Is(err, ErrCodeTaken) {
			suggestions, _ := s.SuggestAlternativeAliases(ctx, check.Alias, 3)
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

	return CreateResponse{
		Message: "Short URL berhasil dibuat.",
		URL:     created,
	}, nil
}

func (s *Service) createAuto(ctx context.Context, ownerID *string, originalURL, normalizedURL string, req CreateRequest) (CreateResponse, error) {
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
			Code:             candidate,
			OriginalURL:      originalURL,
			NormalizedURL:    normalizedURL,
			Mode:             ModeAuto,
			CollisionRetries: retries,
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

func (s *Service) List(ctx context.Context, actorID string, actorRole auth.Role, search, modeFilter, scope string) (ListResponse, error) {
	modeClean := strings.ToLower(strings.TrimSpace(modeFilter))
	if modeClean != "" && modeClean != string(ModeAuto) && modeClean != string(ModeCustom) {
		return ListResponse{}, &auth.ValidationError{
			Message: "Filter mode tidak valid.",
			Fields:  map[string]string{"mode": "Filter mode hanya mendukung auto atau custom."},
		}
	}

	filterUserID := actorID
	if actorRole == auth.RoleAdmin && strings.EqualFold(strings.TrimSpace(scope), "all") {
		filterUserID = ""
	}

	urls, summary, err := s.repo.List(ctx, ListFilter{
		UserID:     filterUserID,
		Search:     search,
		ModeFilter: modeClean,
	})
	if err != nil {
		return ListResponse{}, err
	}

	return ListResponse{
		URLs:    urls,
		Summary: summary,
	}, nil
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

	return s.repo.DeleteByID(ctx, trimmedID)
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

	return ResolveResponse{
		Code:            item.Code,
		OriginalURL:     item.OriginalURL,
		NormalizedURL:   parsedTarget.String(),
		DestinationHost: parsedTarget.Hostname(),
		Mode:            item.Mode,
		Clicks:          item.Clicks,
		CreatedAt:       item.CreatedAt,
		RedirectPath:    "/s/" + item.Code,
	}, nil
}

func (s *Service) ResolveForRedirect(ctx context.Context, code string) (ShortURL, error) {
	normalized, formatErr := validateAliasFormat(code)
	if normalized == "" || formatErr != "" {
		return ShortURL{}, ErrNotFound
	}

	item, err := s.repo.ResolveAndIncrementClicks(ctx, normalized)
	if err != nil {
		return ShortURL{}, err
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
