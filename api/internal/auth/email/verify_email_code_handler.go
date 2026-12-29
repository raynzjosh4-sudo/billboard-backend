package emailauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/db"
	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type VerifyEmailCodeHandler struct {
	otps     EmailOTPStore
	users    profile.UserStore
	sessions session.SessionStore
	tokens        *session.JWTTokenManager
	sender        platformemail.EmailSender
	notifs        notifications.NotificationStore
	onNewRealUser func()
}

func NewVerifyEmailCodeHandler(
	otps EmailOTPStore,
	users profile.UserStore,
	sessions session.SessionStore,
	tokens *session.JWTTokenManager,
	sender platformemail.EmailSender,
) *VerifyEmailCodeHandler {
	return &VerifyEmailCodeHandler{
		otps:     otps,
		users:    users,
		sessions: sessions,
		tokens:   tokens,
		sender:   sender,
	}
}

func (h *VerifyEmailCodeHandler) SetNotificationsStore(store notifications.NotificationStore) {
	h.notifs = store
}

func (h *VerifyEmailCodeHandler) SetOnNewRealUser(fn func()) {
	h.onNewRealUser = fn
}

func (h *VerifyEmailCodeHandler) VerifyEmailCode(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		Email      string `json:"email"`
		Code       string `json:"code"`
		Purpose    string `json:"purpose"`
		DeviceID   string `json:"device_id"`
		DeviceName string `json:"device_name"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	emailAddr, valid := NormalizeAndValidateEmail(req.Email)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_email", "Please enter a valid email address")
		return
	}
	code := strings.TrimSpace(req.Code)
	if len(code) != 6 || !allDigits(code) {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_code", "Enter the 6-digit verification code")
		return
	}
	purpose := NormalizePurpose(req.Purpose)

	otp, err := h.otps.GetLatestActiveEmailOTP(r.Context(), emailAddr, purpose)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusUnauthorized, "code_expired", "Verification code is invalid or expired. Request a new one.")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not verify code")
		return
	}

	if otp.Attempts >= MaxVerifyTries {
		_ = h.otps.ConsumeEmailOTP(r.Context(), otp.ID)
		httpkit.WriteError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many wrong attempts. Please request a new code.")
		return
	}

	expectedHash := []byte(otp.CodeHash)
	providedHash := []byte(HashOTPCode(emailAddr, purpose, code))
	if subtle.ConstantTimeCompare(expectedHash, providedHash) != 1 {
		attempts, _ := h.otps.IncrementEmailOTPAttempts(r.Context(), otp.ID)
		if attempts >= MaxVerifyTries {
			_ = h.otps.ConsumeEmailOTP(r.Context(), otp.ID)
			httpkit.WriteError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many wrong attempts. Please request a new code.")
			return
		}
		httpkit.WriteError(w, http.StatusUnauthorized, "wrong_code", "That code is incorrect. Please try again.")
		return
	}

	_ = h.otps.ConsumeEmailOTP(r.Context(), otp.ID)

	displayName := DeriveDisplayNameFromEmail(emailAddr)
	user, isNew, err := h.users.UpsertEmailUser(r.Context(), emailAddr, displayName)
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

	// Send Welcome email asynchronously for brand-new accounts (never blocks sign-in).
	if isNew && h.sender != nil {
		go sendWelcomeEmailAsync(h.sender, emailAddr, user.DisplayName)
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
	session.DispatchLoginAlertAsync(h.sender, emitInApp, user, isNew, "Email code", deviceName, ipAddr)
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

func sendWelcomeEmailAsync(sender platformemail.EmailSender, toEmail, displayName string) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	_ = sender.SendEmail(ctx, platformemail.BuildWelcomeEmail(toEmail, displayName))
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
