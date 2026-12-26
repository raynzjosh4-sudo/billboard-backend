package google

import (
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type GoogleSignInHandler struct {
	users    profile.UserStore
	sessions session.SessionStore
	verifier *GoogleTokenVerifier
	tokens   *session.JWTTokenManager
}

func NewGoogleSignInHandler(
	users profile.UserStore,
	sessions session.SessionStore,
	verifier *GoogleTokenVerifier,
	tokens *session.JWTTokenManager,
) *GoogleSignInHandler {
	return &GoogleSignInHandler{
		users:    users,
		sessions: sessions,
		verifier: verifier,
		tokens:   tokens,
	}
}

func (h *GoogleSignInHandler) SignInWithGoogle(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		IDToken  string `json:"id_token"`
		DeviceID string `json:"device_id"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	identity, err := h.verifier.VerifyGoogleIDToken(r.Context(), req.IDToken)
	if err != nil {
		httpkit.WriteError(w, http.StatusUnauthorized, "invalid_google_token", err.Error())
		return
	}

	user, isNew, err := h.users.UpsertGoogleUser(r.Context(), *identity)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not sign in user")
		return
	}

	plainRefresh, refreshHash, err := session.GenerateRefreshToken()
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "token_error", "Could not issue refresh token")
		return
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if len(deviceID) > 128 {
		deviceID = deviceID[:128]
	}

	expiresAt := time.Now().UTC().Add(h.tokens.RefreshTTL())
	sess, err := h.sessions.CreateSession(r.Context(), user.ID, deviceID, refreshHash, expiresAt)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "session_error", "Could not create session")
		return
	}

	accessToken, err := h.tokens.SignAccessToken(user.ID, sess.ID, sess.DeviceID)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "token_error", "Could not sign access token")
		return
	}

	httpkit.WriteJSON(w, http.StatusOK, session.AuthResponse{
		User: user,
		Tokens: session.AuthTokens{
			AccessToken:      accessToken,
			RefreshToken:     plainRefresh,
			TokenType:        "Bearer",
			ExpiresInSeconds: int64(h.tokens.AccessTTL().Seconds()),
		},
		IsNewUser:    isNew,
		NeedsCountry: user.NeedsCountry(),
		NeedsProfile: user.NeedsProfile(),
	})
}
