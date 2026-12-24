package auth

import (
	"slices"
	"strings"
)

type Role string

const (
	RoleGuest Role = "guest"
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

const (
	PermPublicRead       = "public:read"
	PermAuthAccess       = "auth:access"
	PermProfileRead      = "profile:read"
	PermProfileWrite     = "profile:write"
	PermAdminUsersRead   = "admin:users:read"
	PermAdminUsersManage = "admin:users:manage"
)

var (
	guestPermissions = []string{
		PermPublicRead,
		PermAuthAccess,
	}
	userPermissions = []string{
		PermPublicRead,
		PermProfileRead,
		PermProfileWrite,
	}
	adminPermissions = []string{
		PermPublicRead,
		PermProfileRead,
		PermProfileWrite,
		PermAdminUsersRead,
		PermAdminUsersManage,
	}
)

func IsValidAccountRole(role Role) bool {
	return role == RoleUser || role == RoleAdmin
}

func ParseAccountRole(raw string) (Role, bool) {
	role := Role(strings.ToLower(strings.TrimSpace(raw)))
	if !IsValidAccountRole(role) {
		return "", false
	}
	return role, true
}

func (r Role) Normalize() Role {
	switch Role(strings.ToLower(strings.TrimSpace(string(r)))) {
	case RoleAdmin:
		return RoleAdmin
	case RoleUser:
		return RoleUser
	default:
		return RoleGuest
	}
}

func (r Role) Label() string {
	switch r {
	case RoleAdmin:
		return "Administrator"
	case RoleUser:
		return "User"
	default:
		return "Guest"
	}
}

func (r Role) Description() string {
	switch r {
	case RoleAdmin:
		return "Akses penuh untuk mengelola profil sendiri, melihat daftar pengguna, mengubah hak akses, dan menghapus akun pengguna lain."
	case RoleUser:
		return "Akses pengguna terdaftar untuk mengelola profil pribadi, mengganti password, dan menghapus akun sendiri."
	default:
		return "Akses tamu tanpa login untuk melihat informasi publik dan melakukan registrasi atau login ke akun."
	}
}

func (r Role) Permissions() []string {
	switch r {
	case RoleAdmin:
		return slices.Clone(adminPermissions)
	case RoleUser:
		return slices.Clone(userPermissions)
	default:
		return slices.Clone(guestPermissions)
	}
}

func (r Role) HasPermission(permission string) bool {
	return slices.Contains(r.Permissions(), permission)
}
