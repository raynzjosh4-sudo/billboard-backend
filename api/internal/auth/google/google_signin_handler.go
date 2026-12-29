package google

import (
	"context"
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/notifications"
	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type GoogleSignInHandler struct {
	users    profile.UserStore
	sessions session.SessionStore
	verifier      *GoogleTokenVerifier
	tokens        *session.JWTTokenManager
	sender        platformemail.EmailSender
	notifs        notifications.NotificationStore
	onNewRealUser func()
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

func (h *GoogleSignInHandler) SetLoginAlerts(sender platformemail.EmailSender, notifs notifications.NotificationStore) {
	h.sender = sender
	h.notifs = notifs
}

func (h *GoogleSignInHandler) SetOnNewRealUser(fn func()) {
	h.onNewRealUser = fn
}

func (h *GoogleSignInHandler) SignInWithGoogle(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		IDToken    string `json:"id_token"`
		DeviceID   string `json:"device_id"`
		DeviceName string `json:"device_name"`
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
	deviceName := session.ExtractDeviceName(req.DeviceName, r)
	ipAddr := session.ExtractClientIP(r)

	expiresAt := time.Now().UTC().Add(h.tokens.RefreshTTL())
	sess, err := h.sessions.CreateSessionWithMeta(r.Context(), user.ID, deviceID, deviceName, ipAddr, refreshHash, expiresAt)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "session_error", "Could not create session")
		return
	}

	accessToken, err := h.tokens.SignAccessToken(user.ID, sess.ID, sess.DeviceID)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "token_error", "Could not sign access token")
		return
	}
	var emitInApp func(context.Context, string, string, string) error
	if h.notifs != nil {
		store := h.notifs
		emitInApp = func(ctx context.Context, uid, title, body string) error {
			return store.EmitNotification(ctx, notifications.EmitInput{
				RecipientID: uid, ActorID: uid, Type: "login_alert", Title: title, Body: body,
			})
		}
	}
	session.DispatchLoginAlertAsync(h.sender, emitInApp, user, isNew, "Google", deviceName, ipAddr)
	if isNew && !user.IsAgent && h.onNewRealUser != nil {
		h.onNewRealUser()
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
