package domain

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"scalable-url-shortener/backend/internal/auth"
)

var (
	domainLabelPattern = regexp.MustCompile(`^[a-z0-9-]+$`)
	tldPattern         = regexp.MustCompile(`^[a-z]{2,}$`)
)

// DNSVerifier abstracts TXT lookups so unit tests don't perform real DNS queries.
type DNSVerifier interface {
	LookupTXT(ctx context.Context, host string) ([]string, error)
}

type netDNSVerifier struct{}

func (netDNSVerifier) LookupTXT(ctx context.Context, host string) ([]string, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return net.DefaultResolver.LookupTXT(lookupCtx, host)
}

type Service struct {
	repo          Repository
	verifier      DNSVerifier
	reservedHosts map[string]struct{}
}

func NewService(repo Repository) *Service {
	return &Service{
		repo:          repo,
		verifier:      netDNSVerifier{},
		reservedHosts: make(map[string]struct{}),
	}
}

func (s *Service) SetDNSVerifier(verifier DNSVerifier) {
	if verifier != nil {
		s.verifier = verifier
	}
}

func (s *Service) SetReservedHosts(hosts ...string) {
	s.reservedHosts = make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		host := StripPort(h)
		if host != "" {
			s.reservedHosts[host] = struct{}{}
		}
	}
}

// StripPort extracts a lowercased hostname without port or trailing dot.
func StripPort(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "://") {
		if parsed, err := url.Parse(trimmed); err == nil {
			trimmed = strings.ToLower(parsed.Hostname())
		}
	} else if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = strings.ToLower(host)
	}
	return strings.TrimSuffix(trimmed, ".")
}

// NormalizeDomain cleans and validates a custom hostname (e.g. "go.example.com").
func NormalizeDomain(raw string) (string, error) {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" {
		return "", errors.New("Nama domain wajib diisi.")
	}
	if strings.ContainsFunc(trimmed, unicode.IsSpace) {
		return "", errors.New("Nama domain tidak boleh mengandung spasi.")
	}

	// Allow users pasting "https://go.example.com" by stripping only scheme, but reject paths/queries/fragments.
	if strings.Contains(trimmed, "://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return "", ErrInvalidDomain
		}
		if (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", errors.New("Masukkan nama domain saja tanpa path atau query.")
		}
		if parsed.Port() != "" {
			return "", errors.New("Nama domain tidak boleh menyertakan port.")
		}
		trimmed = strings.ToLower(parsed.Hostname())
	} else {
		if strings.ContainsAny(trimmed, "/?#") {
			return "", errors.New("Masukkan nama domain saja tanpa path atau query.")
		}
		if strings.Contains(trimmed, ":") {
			return "", errors.New("Nama domain tidak boleh menyertakan port.")
		}
	}

	trimmed = strings.TrimSuffix(trimmed, ".")
	if len(trimmed) < 3 || len(trimmed) > MaxDomainLength {
		return "", fmt.Errorf("Panjang nama domain harus antara 3 hingga %d karakter.", MaxDomainLength)
	}
	if trimmed == "localhost" || strings.HasSuffix(trimmed, ".localhost") {
		return "", errors.New("Localhost tidak dapat digunakan sebagai custom domain.")
	}
	if net.ParseIP(trimmed) != nil {
		return "", errors.New("Alamat IP tidak dapat digunakan sebagai custom domain.")
	}
	if strings.HasPrefix(trimmed, ".") || strings.Contains(trimmed, "..") {
		return "", ErrInvalidDomain
	}

	labels := strings.Split(trimmed, ".")
	if len(labels) < 2 {
		return "", errors.New("Domain harus memiliki subdomain/nama dan TLD yang valid (contoh: go.example.com).")
	}
	if !tldPattern.MatchString(labels[len(labels)-1]) {
		return "", errors.New("TLD domain tidak valid.")
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || !domainLabelPattern.MatchString(label) || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", ErrInvalidDomain
		}
	}
	return trimmed, nil
}

func generateVerificationToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate verification token: %w", err)
	}
	return VerificationTokenPrefix + hex.EncodeToString(buf), nil
}

func (s *Service) isReserved(host string) bool {
	_, ok := s.reservedHosts[strings.ToLower(strings.TrimSuffix(host, "."))]
	return ok
}

func (s *Service) Create(ctx context.Context, actorID string, req CreateRequest) (CustomDomain, error) {
	normalized, err := NormalizeDomain(req.Domain)
	if err != nil {
		return CustomDomain{}, &auth.ValidationError{
			Message: err.Error(),
			Fields:  map[string]string{"domain": err.Error()},
		}
	}
	if s.isReserved(normalized) {
		return CustomDomain{}, ErrReservedDomain
	}

	token, err := generateVerificationToken()
	if err != nil {
		return CustomDomain{}, err
	}

	return s.repo.Create(ctx, CustomDomain{
		UserID:            actorID,
		Domain:            normalized,
		Status:            StatusPending,
		VerificationToken: token,
	})
}

func (s *Service) List(ctx context.Context, actorID string, actorRole auth.Role, scopeAll bool) ([]CustomDomain, error) {
	filterUser := actorID
	if actorRole == auth.RoleAdmin && scopeAll {
		filterUser = ""
	}
	return s.repo.List(ctx, filterUser)
}

func (s *Service) GetByID(ctx context.Context, actorID string, actorRole auth.Role, id string) (CustomDomain, error) {
	item, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return CustomDomain{}, err
	}
	if actorRole != auth.RoleAdmin && item.UserID != actorID {
		return CustomDomain{}, ErrForbidden
	}
	return item, nil
}

func (s *Service) Verify(ctx context.Context, actorID string, actorRole auth.Role, id string) (VerifyResponse, error) {
	item, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return VerifyResponse{}, err
	}
	if actorRole != auth.RoleAdmin && item.UserID != actorID {
		return VerifyResponse{}, ErrForbidden
	}

	now := time.Now().UTC()
	if item.Status == StatusVerified {
		return VerifyResponse{
			Message:  "Custom domain sudah terverifikasi.",
			Verified: true,
			Domain:   item,
		}, nil
	}

	records, lookupErr := s.verifier.LookupTXT(ctx, item.VerificationHost)
	matched := containsToken(records, item.VerificationToken)
	if !matched {
		// Fallback: allow TXT placed on the domain root itself.
		if apexRecords, apexErr := s.verifier.LookupTXT(ctx, item.Domain); apexErr == nil {
			matched = containsToken(apexRecords, item.VerificationToken)
		} else if lookupErr == nil {
			lookupErr = apexErr
		}
	}

	if matched {
		updated, err := s.repo.UpdateVerification(ctx, item.ID, StatusVerified, &now, now, nil)
		if err != nil {
			return VerifyResponse{}, err
		}
		return VerifyResponse{
			Message:  "Custom domain berhasil diverifikasi.",
			Verified: true,
			Domain:   updated,
		}, nil
	}

	errMsg := fmt.Sprintf("Record TXT dengan nilai %q belum ditemukan pada %s.", item.VerificationToken, item.VerificationHost)
	if lookupErr != nil {
		errMsg = fmt.Sprintf("Gagal memverifikasi DNS TXT pada %s: %v", item.VerificationHost, lookupErr)
	}
	updated, err := s.repo.UpdateVerification(ctx, item.ID, StatusFailed, nil, now, &errMsg)
	if err != nil {
		return VerifyResponse{}, err
	}
	return VerifyResponse{
		Message:  errMsg,
		Verified: false,
		Domain:   updated,
	}, nil
}

func containsToken(records []string, token string) bool {
	for _, rec := range records {
		if strings.TrimSpace(rec) == token {
			return true
		}
	}
	return false
}

func (s *Service) Delete(ctx context.Context, actorID string, actorRole auth.Role, id string) error {
	item, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if actorRole != auth.RoleAdmin && item.UserID != actorID {
		return ErrForbidden
	}
	return s.repo.DeleteByID(ctx, item.ID)
}

// ValidateDomainForUser verifies that domainID exists, belongs to actor (or actor is admin), and is verified.
func (s *Service) ValidateDomainForUser(ctx context.Context, actorID string, isAdmin bool, domainID string) (string, error) {
	item, err := s.repo.FindByID(ctx, domainID)
	if err != nil {
		return "", err
	}
	if !isAdmin && item.UserID != actorID {
		return "", ErrForbidden
	}
	if item.Status != StatusVerified {
		return "", ErrNotVerified
	}
	return item.Domain, nil
}

// ResolveVerifiedDomainID looks up a verified custom domain by HTTP Host header.
func (s *Service) ResolveVerifiedDomainID(ctx context.Context, host string) (string, string, bool, error) {
	cleanHost := StripPort(host)
	if cleanHost == "" {
		return "", "", false, nil
	}
	item, err := s.repo.FindVerifiedByDomain(ctx, cleanHost)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", "", false, nil
		}
		return "", "", false, err
	}
	return item.ID, item.Domain, true, nil
}
