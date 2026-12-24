package access

import "scalable-url-shortener/backend/internal/auth"

type RoleDefinition struct {
	Role        auth.Role `json:"role"`
	Label       string    `json:"label"`
	Description string    `json:"description"`
	Permissions []string  `json:"permissions"`
}

type AccessOverviewResponse struct {
	Authenticated bool             `json:"authenticated"`
	Role          auth.Role        `json:"role"`
	Label         string           `json:"label"`
	Permissions   []string         `json:"permissions"`
	User          *auth.User       `json:"user,omitempty"`
	Roles         []RoleDefinition `json:"roles"`
}

type UserSummary struct {
	Total  int `json:"total"`
	Admins int `json:"admins"`
	Users  int `json:"users"`
}

type ListUsersResponse struct {
	Users   []auth.User `json:"users"`
	Summary UserSummary `json:"summary"`
}

type UpdateRoleRequest struct {
	Role string `json:"role"`
}

type UpdateRoleResponse struct {
	Message string    `json:"message"`
	User    auth.User `json:"user"`
}

type MessageResponse struct {
	Message string `json:"message"`
}
