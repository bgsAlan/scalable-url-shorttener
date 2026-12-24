package profile

import "scalable-url-shortener/backend/internal/auth"

type UpdateProfileRequest struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Username  string `json:"username"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
	Confirmed       string `json:"confirmed"`
}

type DeleteAccountRequest struct {
	Password string `json:"password"`
}

type UpdateProfileResponse struct {
	Message string    `json:"message"`
	User    auth.User `json:"user"`
}

type MessageResponse struct {
	Message string `json:"message"`
}
