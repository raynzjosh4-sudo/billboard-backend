package session

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type RefreshSessionHandler struct {
	sessions SessionStore
	users    profile.UserStore
	tokens   *JWTTokenManager
}

func NewRefreshSessionHandler(sessions SessionStore, users profile.UserStore, tokens *JWTTokenManager) *RefreshSessionHandler {
	return &RefreshSessionHandler{sessions: sessions, users: users, tokens: tokens}
}

func (h *RefreshSessionHandler) RotateSession(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	rawRefresh := strings.TrimSpace(req.RefreshToken)
	if rawRefresh == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "bad_request", "refresh_token is required")
		return
	}

	oldHash := HashRefreshToken(rawRefresh)
	newPlain, newHash, err := GenerateRefreshToken()
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "token_error", "Could not generate refresh token")
		return
	}
	newExpires := time.Now().UTC().Add(h.tokens.RefreshTTL())
	sess, err := h.sessions.RotateRefreshSession(r.Context(), oldHash, newHash, newExpires)
	if err != nil {
		if errors.Is(err, db.ErrInvalidToken) {
			httpkit.WriteError(w, http.StatusUnauthorized, "invalid_refresh_token", "Refresh token is invalid or expired")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not refresh session")
		return
	}

	user, err := h.users.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		httpkit.WriteError(w, http.StatusUnauthorized, "user_not_found", "User account no longer exists")
		return
	}
	_ = h.sessions.TouchSession(r.Context(), sess.ID, ExtractClientIP(r))
	_ = h.users.TouchUserActivity(r.Context(), user.ID)

	accessToken, err := h.tokens.SignAccessToken(user.ID, sess.ID, sess.DeviceID)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "token_error", "Could not sign access token")
		return
	}

	httpkit.WriteJSON(w, http.StatusOK, AuthResponse{
		User: user,
		Tokens: AuthTokens{
			AccessToken:      accessToken,
			RefreshToken:     newPlain,
			TokenType:        "Bearer",
			ExpiresInSeconds: int64(h.tokens.AccessTTL().Seconds()),
		},
		IsNewUser:    false,
		NeedsCountry: user.NeedsCountry(),
		NeedsProfile: user.NeedsProfile(),
	})
}
