package auth

import (
	"context"
	"net/http"
	"strings"

	"scalable-url-shortener/backend/internal/httpx"
)

type contextKey string

const userIDContextKey contextKey = "auth_user_id"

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

			ctx := context.WithValue(r.Context(), userIDContextKey, claims.Subject)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func UserIDFromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(userIDContextKey).(string)
	return id, ok && id != ""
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
