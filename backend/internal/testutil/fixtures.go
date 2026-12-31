package testutil

import (
	"time"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/shortener"
)

const TestJWTSecret = "test-jwt-secret-must-be-at-least-32-characters-long"

func FixedTime() time.Time {
	return time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
}

func SampleUser(id, username, email string) auth.User {
	now := FixedTime()
	return auth.User{
		ID:        id,
		FirstName: "Test",
		LastName:  "User",
		Username:  username,
		Email:     email,
		Role:      auth.RoleUser,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func SampleAdmin(id string) auth.User {
	u := SampleUser(id, "admin_test", "admin@example.com")
	u.Role = auth.RoleAdmin
	return u
}

func SampleShortURL(id, ownerID, code, targetURL string) shortener.ShortURL {
	now := FixedTime()
	var ownerPtr *string
	if ownerID != "" {
		ownerPtr = &ownerID
	}
	return shortener.ShortURL{
		ID:            id,
		UserID:        ownerPtr,
		Code:          code,
		OriginalURL:   targetURL,
		NormalizedURL: targetURL,
		Mode:          shortener.ModeCustom,
		RedirectCode:  302,
		IsActive:      true,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}
