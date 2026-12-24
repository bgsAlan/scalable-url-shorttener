package access

import (
	"context"
	"errors"
	"strings"

	"scalable-url-shortener/backend/internal/auth"
)

var (
	ErrInvalidRole    = errors.New("role tidak valid. Gunakan 'user' atau 'admin'.")
	ErrSelfRoleChange = errors.New("Anda tidak dapat mengubah role akun Anda sendiri.")
	ErrSelfDelete     = errors.New("Anda tidak dapat menghapus akun Anda sendiri dari panel admin.")
	ErrLastAdmin      = errors.New("Minimal harus ada satu Administrator aktif di sistem.")
)

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func RoleDefinitions() []RoleDefinition {
	roles := []auth.Role{auth.RoleGuest, auth.RoleUser, auth.RoleAdmin}
	defs := make([]RoleDefinition, 0, len(roles))
	for _, role := range roles {
		defs = append(defs, RoleDefinition{
			Role:        role,
			Label:       role.Label(),
			Description: role.Description(),
			Permissions: role.Permissions(),
		})
	}
	return defs
}

func (s *Service) ResolveRole(ctx context.Context, userID string) (auth.Role, error) {
	return s.repo.GetRoleByID(ctx, userID)
}

func (s *Service) GetOverview(ctx context.Context, userID string, role auth.Role) (AccessOverviewResponse, error) {
	defs := RoleDefinitions()
	if userID == "" || role == auth.RoleGuest {
		return AccessOverviewResponse{
			Authenticated: false,
			Role:          auth.RoleGuest,
			Label:         auth.RoleGuest.Label(),
			Permissions:   auth.RoleGuest.Permissions(),
			Roles:         defs,
		}, nil
	}

	user, err := s.repo.FindUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, auth.ErrUserNotFound) {
			return AccessOverviewResponse{
				Authenticated: false,
				Role:          auth.RoleGuest,
				Label:         auth.RoleGuest.Label(),
				Permissions:   auth.RoleGuest.Permissions(),
				Roles:         defs,
			}, nil
		}
		return AccessOverviewResponse{}, err
	}

	effectiveRole := user.Role
	if !auth.IsValidAccountRole(effectiveRole) {
		effectiveRole = auth.RoleUser
	}

	return AccessOverviewResponse{
		Authenticated: true,
		Role:          effectiveRole,
		Label:         effectiveRole.Label(),
		Permissions:   effectiveRole.Permissions(),
		User:          &user,
		Roles:         defs,
	}, nil
}

func (s *Service) ListUsers(ctx context.Context, search, roleFilter string) (ListUsersResponse, error) {
	normalizedFilter := strings.ToLower(strings.TrimSpace(roleFilter))
	if normalizedFilter != "" {
		parsed, ok := auth.ParseAccountRole(normalizedFilter)
		if !ok {
			return ListUsersResponse{}, &auth.ValidationError{
				Message: "Filter role tidak valid. Gunakan 'user' atau 'admin'.",
				Fields:  map[string]string{"role": "Filter role harus 'user' atau 'admin'."},
			}
		}
		normalizedFilter = string(parsed)
	}

	users, err := s.repo.ListUsers(ctx, search, normalizedFilter)
	if err != nil {
		return ListUsersResponse{}, err
	}
	summary, err := s.repo.CountByRole(ctx)
	if err != nil {
		return ListUsersResponse{}, err
	}

	return ListUsersResponse{
		Users:   users,
		Summary: summary,
	}, nil
}

func (s *Service) UpdateUserRole(ctx context.Context, actorID, targetID, rawRole string) (auth.User, error) {
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return auth.User{}, &auth.ValidationError{
			Message: "ID pengguna tidak valid.",
		}
	}

	role, ok := auth.ParseAccountRole(rawRole)
	if !ok {
		return auth.User{}, ErrInvalidRole
	}

	if actorID == targetID {
		return auth.User{}, ErrSelfRoleChange
	}

	return s.repo.UpdateUserRole(ctx, targetID, role)
}

func (s *Service) DeleteUser(ctx context.Context, actorID, targetID string) error {
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return &auth.ValidationError{
			Message: "ID pengguna tidak valid.",
		}
	}

	if actorID == targetID {
		return ErrSelfDelete
	}

	return s.repo.DeleteUser(ctx, targetID)
}
