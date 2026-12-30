package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"scalable-url-shortener/backend/internal/httpx"
)

type contextKey string

const (
	userIDContextKey   contextKey = "auth_user_id"
	userRoleContextKey contextKey = "auth_user_role"
)

// RoleResolver resolves the authoritative role for an authenticated user ID.
// Returning ErrUserNotFound indicates the account no longer exists.
type RoleResolver func(ctx context.Context, userID string) (Role, error)

func RequireAuth(tokens *TokenManager, cookieName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenString := extractToken(r, cookieName)
			if tokenString == "" {
				httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
				return
			}

			claims, err := tokens.Verify(tokenString)
			if err != nil {
				httpx.WriteError(w, http.StatusUnauthorized, "Sesi tidak valid atau sudah kedaluwarsa.")
				return
			}

			role := claims.Role
			if !IsValidAccountRole(role) {
				role = RoleUser
			}

			ctx := context.WithValue(r.Context(), userIDContextKey, claims.Subject)
			ctx = context.WithValue(ctx, userRoleContextKey, role)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// OptionalAuth identifies the caller if a valid token is present; otherwise it assigns Guest access.
func OptionalAuth(tokens *TokenManager, cookieName string, resolveRole RoleResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenString := extractToken(r, cookieName)
			if tokenString == "" {
				ctx := context.WithValue(r.Context(), userRoleContextKey, RoleGuest)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			claims, err := tokens.Verify(tokenString)
			if err != nil {
				ctx := context.WithValue(r.Context(), userRoleContextKey, RoleGuest)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			role := claims.Role
			if !IsValidAccountRole(role) {
				role = RoleUser
			}

			if resolveRole != nil {
				resolved, err := resolveRole(r.Context(), claims.Subject)
				if err != nil {
					if errors.Is(err, ErrUserNotFound) || errors.Is(err, ErrUserSuspended) {
						ctx := context.WithValue(r.Context(), userRoleContextKey, RoleGuest)
						next.ServeHTTP(w, r.WithContext(ctx))
						return
					}
					httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
					return
				}
				if IsValidAccountRole(resolved) {
					role = resolved
				}
			}

			ctx := context.WithValue(r.Context(), userIDContextKey, claims.Subject)
			ctx = context.WithValue(ctx, userRoleContextKey, role)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireRole enforces authentication and checks that the caller holds one of allowedRoles.
// When resolveRole is provided, role checks always reflect the live database state.
func RequireRole(tokens *TokenManager, cookieName string, resolveRole RoleResolver, allowedRoles ...Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenString := extractToken(r, cookieName)
			if tokenString == "" {
				httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
				return
			}

			claims, err := tokens.Verify(tokenString)
			if err != nil {
				httpx.WriteError(w, http.StatusUnauthorized, "Sesi tidak valid atau sudah kedaluwarsa.")
				return
			}

			role := claims.Role
			if !IsValidAccountRole(role) {
				role = RoleUser
			}

			if resolveRole != nil {
				resolved, err := resolveRole(r.Context(), claims.Subject)
				if err != nil {
					if errors.Is(err, ErrUserNotFound) {
						httpx.WriteError(w, http.StatusUnauthorized, "Akun tidak ditemukan.")
						return
					}
					if errors.Is(err, ErrUserSuspended) {
						httpx.WriteError(w, http.StatusForbidden, ErrUserSuspended.Error())
						return
					}
					httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
					return
				}
				role = resolved
			}

			if !slices.Contains(allowedRoles, role) {
				httpx.WriteError(w, http.StatusForbidden, "Anda tidak memiliki izin untuk mengakses sumber daya ini.")
				return
			}

			ctx := context.WithValue(r.Context(), userIDContextKey, claims.Subject)
			ctx = context.WithValue(ctx, userRoleContextKey, role)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func UserIDFromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(userIDContextKey).(string)
	return id, ok && id != ""
}

func UserRoleFromContext(ctx context.Context) Role {
	role, ok := ctx.Value(userRoleContextKey).(Role)
	if !ok || role == "" {
		return RoleGuest
	}
	return role
}

func extractToken(r *http.Request, cookieName string) string {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		if token := strings.TrimSpace(authHeader[7:]); token != "" {
			return token
		}
	}

	if cookieName != "" {
		if cookie, err := r.Cookie(cookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
			return strings.TrimSpace(cookie.Value)
		}
	}

	return ""
}
