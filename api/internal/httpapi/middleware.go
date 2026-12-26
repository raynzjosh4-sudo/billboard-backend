package httpapi

import (
	"context"
	"net/http"
	"strings"

	"billboard-backent/api/internal/auth"
)

type contextKey string

const claimsKey contextKey = "billboard_claims"

func ClaimsFromContext(ctx context.Context) (*auth.Claims, bool) {
	c, ok := ctx.Value(claimsKey).(*auth.Claims)
	return c, ok
}

func RequireAuth(tokens *auth.TokenManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := strings.TrimSpace(r.Header.Get("Authorization"))
			if !strings.HasPrefix(strings.ToLower(header), "bearer ") {
				writeError(w, http.StatusUnauthorized, "unauthorized", "Missing Bearer access token")
				return
			}
			raw := strings.TrimSpace(header[len("Bearer "):])
			claims, err := tokens.VerifyAccessToken(raw)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid_token", "Access token is invalid or expired")
				return
			}
			ctx := context.WithValue(r.Context(), claimsKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
