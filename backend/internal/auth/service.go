package auth

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	MinPasswordLength = 8
	MaxPasswordBytes  = 72 // bcrypt limit
	MaxNameLength     = 100
	MaxEmailLength    = 254
)

var (
	UsernamePattern       = regexp.MustCompile(`^[a-z0-9._-]{3,30}$`)
	ErrInvalidCredentials = errors.New("Username/email atau password salah.")
)

type ValidationError struct {
	Message string
	Fields  map[string]string
}

func (e *ValidationError) Error() string {
	return e.Message
}

type Service struct {
	repo                 Repository
	tokens               *TokenManager
	bcryptCost           int
	dummyHash            string
	bootstrapAdminEmails map[string]struct{}
}

func NewService(repo Repository, tokens *TokenManager) (*Service, error) {
	return NewServiceWithCost(repo, tokens, bcrypt.DefaultCost)
}

func NewServiceWithCost(repo Repository, tokens *TokenManager, bcryptCost int) (*Service, error) {
	dummyHash, err := HashPassword("dummy-password-for-timing", bcryptCost)
	if err != nil {
		return nil, err
	}
	return &Service{
		repo:                 repo,
		tokens:               tokens,
		bcryptCost:           bcryptCost,
		dummyHash:            dummyHash,
		bootstrapAdminEmails: make(map[string]struct{}),
	}, nil
}

// SetBootstrapAdminEmails configures server-trusted emails that receive administrator access on registration.
func (s *Service) SetBootstrapAdminEmails(emails []string) {
	m := make(map[string]struct{}, len(emails))
	for _, email := range emails {
		normalized := strings.ToLower(strings.TrimSpace(email))
		if normalized != "" {
			m[normalized] = struct{}{}
		}
	}
	s.bootstrapAdminEmails = m
}

func (s *Service) resolveInitialRole(email string) Role {
	if _, ok := s.bootstrapAdminEmails[strings.ToLower(strings.TrimSpace(email))]; ok {
		return RoleAdmin
	}
	return RoleUser
}

func (s *Service) Register(ctx context.Context, req RegisterRequest) (AuthResponse, error) {
	//Normalize
	normalized, err := validateRegisterRequest(req)
	if err != nil {
		return AuthResponse{}, err
	}
	// hashing
	hash, err := HashPassword(normalized.Password, s.bcryptCost)
	if err != nil {
		return AuthResponse{}, err
	}
	// created user
	user, err := s.repo.CreateUser(ctx, User{
		FirstName:    normalized.FirstName,
		LastName:     normalized.LastName,
		Email:        normalized.Email,
		Username:     normalized.Username,
		Role:         s.resolveInitialRole(normalized.Email),
		PasswordHash: hash,
	})

	if err != nil {
		return AuthResponse{}, err
	}

	//token
	token, err := s.tokens.Generate(user)
	if err != nil {
		return AuthResponse{}, err
	}
	// response
	return AuthResponse{
		Message: "Akun berhasil di buat",
		User:    user,
		Token:   token,
	}, nil
}
func (s *Service) Login(ctx context.Context, req LoginRequest) (AuthResponse, error) {
	identifier := strings.ToLower(strings.TrimSpace(req.Identifier))
	if identifier == "" || req.Password == "" {
		return AuthResponse{}, &ValidationError{
			Message: "Username/email dan password wajib diisi.",
		}
	}

	var (
		user User
		err  error
	)
	if strings.Contains(identifier, "@") {
		user, err = s.repo.FindByEmail(ctx, identifier)
	} else {
		user, err = s.repo.FindByUsername(ctx, identifier)
	}
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			_ = CheckPassword(s.dummyHash, req.Password)
			return AuthResponse{}, ErrInvalidCredentials
		}
		return AuthResponse{}, err
	}

	if !CheckPassword(user.PasswordHash, req.Password) {
		return AuthResponse{}, ErrInvalidCredentials
	}
	if user.IsSuspended {
		return AuthResponse{}, ErrUserSuspended
	}

	token, err := s.tokens.Generate(user)
	if err != nil {
		return AuthResponse{}, fmt.Errorf("generate token: %w", err)
	}

	return AuthResponse{
		Message: "Login berhasil.",
		Token:   token,
		User:    user,
	}, nil
}

func (s *Service) GetCurrentUser(ctx context.Context, userID string) (User, error) {
	return s.repo.FindByID(ctx, userID)
}

func validateRegisterRequest(req RegisterRequest) (RegisterRequest, error) {
	normalized := RegisterRequest{
		FirstName: strings.TrimSpace(req.FirstName),
		LastName:  strings.TrimSpace(req.LastName),
		Email:     strings.ToLower(strings.TrimSpace(req.Email)),
		Username:  strings.ToLower(strings.TrimSpace(req.Username)),
		Password:  req.Password,
		Confirmed: req.Confirmed,
	}

	fields := make(map[string]string)

	if normalized.FirstName == "" {
		fields["firstName"] = "Nama depan wajib diisi."
	} else if utf8.RuneCountInString(normalized.FirstName) > MaxNameLength {
		fields["firstName"] = "Nama depan maksimal 100 karakter."
	}

	if normalized.LastName == "" {
		fields["lastName"] = "Nama belakang wajib diisi."
	} else if utf8.RuneCountInString(normalized.LastName) > MaxNameLength {
		fields["lastName"] = "Nama belakang maksimal 100 karakter."
	}

	if normalized.Email == "" {
		fields["email"] = "Email wajib diisi."
	} else if !IsValidEmail(normalized.Email) {
		fields["email"] = "Format email tidak valid."
	}

	if normalized.Username == "" {
		fields["username"] = "Username wajib diisi."
	} else if !UsernamePattern.MatchString(normalized.Username) {
		fields["username"] = "Username harus 3-30 karakter (huruf kecil, angka, titik, underscore, atau strip)."
	}

	if normalized.Password == "" {
		fields["password"] = "Password wajib diisi."
	} else if utf8.RuneCountInString(normalized.Password) < MinPasswordLength {
		fields["password"] = "Password minimal 8 karakter."
	} else if len(normalized.Password) > MaxPasswordBytes {
		fields["password"] = "Password maksimal 72 byte."
	}

	if normalized.Confirmed == "" {
		fields["confirmed"] = "Konfirmasi password wajib diisi."
	} else if normalized.Password != normalized.Confirmed {
		fields["confirmed"] = "Konfirmasi password tidak sama."
	}

	if len(fields) > 0 {
		msg := "Data registrasi tidak valid."
		for _, fieldMsg := range fields {
			msg = fieldMsg
			break
		}
		if len(fields) > 1 {
			msg = "Periksa kembali data registrasi Anda."
		}
		return RegisterRequest{}, &ValidationError{
			Message: msg,
			Fields:  fields,
		}
	}

	return normalized, nil
}

func IsValidEmail(email string) bool {
	if len(email) > MaxEmailLength || strings.ContainsAny(email, " \t\n\r") {
		return false
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return false
	}
	_, domain, ok := strings.Cut(email, "@")
	if !ok || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return false
	}
	return true
}
