package phoneauth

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

type VerifyPhoneCodeHandler struct {
	otps     PhoneOTPStore
	users    profile.UserStore
	sessions session.SessionStore
	tokens        *session.JWTTokenManager
	sender        platformemail.EmailSender
	notifs        notifications.NotificationStore
	onNewRealUser func()
}

func NewVerifyPhoneCodeHandler(
	otps PhoneOTPStore,
	users profile.UserStore,
	sessions session.SessionStore,
	tokens *session.JWTTokenManager,
) *VerifyPhoneCodeHandler {
	return &VerifyPhoneCodeHandler{
		otps:     otps,
		users:    users,
		sessions: sessions,
		tokens:   tokens,
	}
}

func (h *VerifyPhoneCodeHandler) SetLoginAlerts(sender platformemail.EmailSender, notifs notifications.NotificationStore) {
	h.sender = sender
	h.notifs = notifs
}

func (h *VerifyPhoneCodeHandler) SetOnNewRealUser(fn func()) {
	h.onNewRealUser = fn
}

func (h *VerifyPhoneCodeHandler) VerifyPhoneCode(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		Phone       string `json:"phone"`
		Code        string `json:"code"`
		CountryCode string `json:"country_code"`
		DeviceID    string `json:"device_id"`
		DeviceName  string `json:"device_name"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	phoneE164, valid := NormalizeAndValidateE164Phone(req.Phone)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_phone", "Enter a valid phone number with country code")
		return
	}
	code := strings.TrimSpace(req.Code)
	if len(code) != 6 || !allDigits(code) {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_code", "Enter the 6-digit SMS code")
		return
	}

	otp, err := h.otps.GetLatestActivePhoneOTP(r.Context(), phoneE164)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusUnauthorized, "code_expired", "SMS code is invalid or expired. Request a new one.")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not verify SMS code")
		return
	}

	if otp.Attempts >= MaxVerifyTries {
		_ = h.otps.ConsumePhoneOTP(r.Context(), otp.ID)
		httpkit.WriteError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many wrong attempts. Please request a new code.")
		return
	}

	expectedHash := []byte(otp.CodeHash)
	providedHash := []byte(HashPhoneOTPCode(phoneE164, code))
	if subtle.ConstantTimeCompare(expectedHash, providedHash) != 1 {
		attempts, _ := h.otps.IncrementPhoneOTPAttempts(r.Context(), otp.ID)
		if attempts >= MaxVerifyTries {
			_ = h.otps.ConsumePhoneOTP(r.Context(), otp.ID)
			httpkit.WriteError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many wrong attempts. Please request a new code.")
			return
		}
		httpkit.WriteError(w, http.StatusUnauthorized, "wrong_code", "That code is incorrect. Please try again.")
		return
	}

	_ = h.otps.ConsumePhoneOTP(r.Context(), otp.ID)

	countryDigits := normalizeCallingDigits(req.CountryCode)
	user, isNew, err := h.users.UpsertPhoneUser(r.Context(), phoneE164, countryDigits, DerivePhoneDisplayName(phoneE164))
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
	session.DispatchLoginAlertAsync(h.sender, emitInApp, user, isNew, "Phone SMS", deviceName, ipAddr)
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

func normalizeCallingDigits(raw string) string {
	trimmed := strings.TrimPrefix(strings.TrimSpace(raw), "+")
	if len(trimmed) >= 1 && len(trimmed) <= 4 && allDigits(trimmed) {
		return trimmed
	}
	return ""
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
