package session

import (
	"context"
	"net/http"
	"strings"

	"billboard-backent/api/internal/platform/httpkit"
)

type claimsContextKeyType string

const claimsContextKey claimsContextKeyType = "billboard_token_claims"

func ReadAuthenticatedClaims(ctx context.Context) (*TokenClaims, bool) {
	c, ok := ctx.Value(claimsContextKey).(*TokenClaims)
	return c, ok
}

func RequireAuthenticatedUserID(w http.ResponseWriter, r *http.Request) (string, bool) {
	claims, ok := ReadAuthenticatedClaims(r.Context())
	if !ok || claims.UserID == "" {
		httpkit.WriteError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return "", false
	}
	return claims.UserID, true
}

func RequireAccessToken(tokens *JWTTokenManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := strings.TrimSpace(r.Header.Get("Authorization"))
			if len(header) < 8 || !strings.EqualFold(header[:7], "bearer ") {
				httpkit.WriteError(w, http.StatusUnauthorized, "unauthorized", "Missing Bearer access token")
				return
			}
			raw := strings.TrimSpace(header[7:])
			claims, err := tokens.VerifyAccessToken(raw)
			if err != nil {
				httpkit.WriteError(w, http.StatusUnauthorized, "invalid_token", "Access token is invalid or expired")
				return
			}
			ctx := context.WithValue(r.Context(), claimsContextKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
