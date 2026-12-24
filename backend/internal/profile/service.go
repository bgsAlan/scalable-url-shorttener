package profile

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"scalable-url-shortener/backend/internal/auth"
)

type Service struct {
	repo       Repository
	tokens     *auth.TokenManager
	bcryptCost int
}


func NewService(repo Repository, tokens *auth.TokenManager) *Service {
	return NewServiceWithCost(repo, tokens, bcrypt.DefaultCost)
}

func NewServiceWithCost(repo Repository, tokens *auth.TokenManager, bcryptCost int) *Service {
	return &Service{
		repo:       repo,
		tokens:     tokens,
		bcryptCost: bcryptCost,
	}
}

func (s *Service) GetProfile(ctx context.Context, userID string) (auth.User, error) {
	return s.repo.FindByID(ctx, userID)
}

func (s *Service) UpdateProfile(ctx context.Context, userID string, req UpdateProfileRequest) (auth.User, string, error) {
	normalized, err := validateUpdateProfileRequest(req)
	if err != nil {
		return auth.User{}, "", err
	}

	user, err := s.repo.UpdateUser(ctx, userID, normalized)
	if err != nil {
		return auth.User{}, "", err
	}

	// Generated ulang token
	token, err := s.tokens.Generate(user)
	if err != nil {
		return auth.User{}, "", fmt.Errorf("generate token: %w", err)
	}

	return user, token, nil
}

func (s *Service) ChangePassword(ctx context.Context, userID string, req ChangePasswordRequest) error {
	if err := validateChangePasswordRequest(req); err != nil {
		return err
	}

	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return err
	}

	if !auth.CheckPassword(user.PasswordHash, req.CurrentPassword) {
		return &auth.ValidationError{
			Message: "Password saat ini salah.",
			Fields: map[string]string{
				"currentPassword": "Password saat ini salah.",
			},
		}
	}

	hash, err := auth.HashPassword(req.NewPassword, s.bcryptCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	return s.repo.UpdatePassword(ctx, userID, hash)
}

func (s *Service) DeleteAccount(ctx context.Context, userID string, req DeleteAccountRequest) error {
	if req.Password == "" {
		return &auth.ValidationError{
			Message: "Password wajib diisi untuk menghapus akun.",
			Fields: map[string]string{
				"password": "Password wajib diisi untuk menghapus akun.",
			},
		}
	}

	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return err
	}

	if !auth.CheckPassword(user.PasswordHash, req.Password) {
		return &auth.ValidationError{
			Message: "Password salah.",
			Fields: map[string]string{
				"password": "Password salah.",
			},
		}
	}

	return s.repo.DeleteUser(ctx, userID)
}

func validateUpdateProfileRequest(req UpdateProfileRequest) (UpdateProfileRequest, error) {
	normalized := UpdateProfileRequest{
		FirstName: strings.TrimSpace(req.FirstName),
		LastName:  strings.TrimSpace(req.LastName),
		Email:     strings.ToLower(strings.TrimSpace(req.Email)),
		Username:  strings.ToLower(strings.TrimSpace(req.Username)),
	}

	fields := make(map[string]string)

	if normalized.FirstName == "" {
		fields["firstName"] = "Nama depan wajib diisi."
	} else if utf8.RuneCountInString(normalized.FirstName) > auth.MaxNameLength {
		fields["firstName"] = "Nama depan maksimal 100 karakter."
	}

	if normalized.LastName == "" {
		fields["lastName"] = "Nama belakang wajib diisi."
	} else if utf8.RuneCountInString(normalized.LastName) > auth.MaxNameLength {
		fields["lastName"] = "Nama belakang maksimal 100 karakter."
	}

	if normalized.Email == "" {
		fields["email"] = "Email wajib diisi."
	} else if !auth.IsValidEmail(normalized.Email) {
		fields["email"] = "Format email tidak valid."
	}

	if normalized.Username == "" {
		fields["username"] = "Username wajib diisi."
	} else if !auth.UsernamePattern.MatchString(normalized.Username) {
		fields["username"] = "Username harus 3-30 karakter (huruf kecil, angka, titik, underscore, atau strip)."
	}

	if len(fields) > 0 {
		msg := "Data profil tidak valid."
		for _, fieldMsg := range fields {
			msg = fieldMsg
			break
		}
		if len(fields) > 1 {
			msg = "Periksa kembali data profil Anda."
		}
		return UpdateProfileRequest{}, &auth.ValidationError{
			Message: msg,
			Fields:  fields,
		}
	}

	return normalized, nil
}

func validateChangePasswordRequest(req ChangePasswordRequest) error {
	fields := make(map[string]string)

	if req.CurrentPassword == "" {
		fields["currentPassword"] = "Password saat ini wajib diisi."
	}

	if req.NewPassword == "" {
		fields["newPassword"] = "Password baru wajib diisi."
	} else if utf8.RuneCountInString(req.NewPassword) < auth.MinPasswordLength {
		fields["newPassword"] = "Password baru minimal 8 karakter."
	} else if len(req.NewPassword) > auth.MaxPasswordBytes {
		fields["newPassword"] = "Password baru maksimal 72 byte."
	} else if req.NewPassword == req.CurrentPassword {
		fields["newPassword"] = "Password baru harus berbeda dari password saat ini."
	}

	if req.Confirmed == "" {
		fields["confirmed"] = "Konfirmasi password baru wajib diisi."
	} else if req.NewPassword != req.Confirmed {
		fields["confirmed"] = "Konfirmasi password tidak sama."
	}

	if len(fields) > 0 {
		msg := "Data password tidak valid."
		for _, fieldMsg := range fields {
			msg = fieldMsg
			break
		}
		if len(fields) > 1 {
			msg = "Periksa kembali input password Anda."
		}
		return &auth.ValidationError{
			Message: msg,
			Fields:  fields,
		}
	}

	return nil
}
