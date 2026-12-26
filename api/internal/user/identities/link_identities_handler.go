package identities

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/google"
	phoneauth "billboard-backent/api/internal/auth/phone"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type LinkIdentitiesHandler struct {
	users          profile.UserStore
	googleVerifier *google.GoogleTokenVerifier
	emailOTPs      emailauth.EmailOTPStore
	phoneOTPs      phoneauth.PhoneOTPStore
}

func NewLinkIdentitiesHandler(
	users profile.UserStore,
	googleVerifier *google.GoogleTokenVerifier,
	emailOTPs emailauth.EmailOTPStore,
	phoneOTPs phoneauth.PhoneOTPStore,
) *LinkIdentitiesHandler {
	return &LinkIdentitiesHandler{
		users:          users,
		googleVerifier: googleVerifier,
		emailOTPs:      emailOTPs,
		phoneOTPs:      phoneOTPs,
	}
}

func (h *LinkIdentitiesHandler) LinkGoogle(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		IDToken string `json:"id_token"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	identity, err := h.googleVerifier.VerifyGoogleIDToken(r.Context(), req.IDToken)
	if err != nil {
		httpkit.WriteError(w, http.StatusUnauthorized, "invalid_google_token", err.Error())
		return
	}
	user, err := h.users.LinkGoogleToUser(r.Context(), userID, identity.Sub, identity.Email)
	writeLinkResult(w, user, err)
}

func (h *LinkIdentitiesHandler) LinkEmailWithOTP(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	emailAddr, valid := emailauth.NormalizeAndValidateEmail(req.Email)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_email", "Please enter a valid email address")
		return
	}
	code := strings.TrimSpace(req.Code)
	if len(code) != 6 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_code", "Enter the 6-digit verification code")
		return
	}

	otp, err := h.emailOTPs.GetLatestActiveEmailOTP(r.Context(), emailAddr, emailauth.PurposeLogin)
	if err != nil {
		httpkit.WriteError(w, http.StatusUnauthorized, "code_expired", "Verification code is invalid or expired")
		return
	}
	expected := []byte(otp.CodeHash)
	actual := []byte(emailauth.HashOTPCode(emailAddr, emailauth.PurposeLogin, code))
	if subtle.ConstantTimeCompare(expected, actual) != 1 {
		attempts, _ := h.emailOTPs.IncrementEmailOTPAttempts(r.Context(), otp.ID)
		if attempts >= emailauth.MaxVerifyTries {
			_ = h.emailOTPs.ConsumeEmailOTP(r.Context(), otp.ID)
			httpkit.WriteError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many wrong attempts. Request a new code.")
			return
		}
		httpkit.WriteError(w, http.StatusUnauthorized, "wrong_code", "That code is incorrect")
		return
	}
	_ = h.emailOTPs.ConsumeEmailOTP(r.Context(), otp.ID)

	user, err := h.users.LinkEmailToUser(r.Context(), userID, emailAddr)
	writeLinkResult(w, user, err)
}

func (h *LinkIdentitiesHandler) LinkPhoneWithOTP(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	phoneE164, valid := phoneauth.NormalizeAndValidateE164Phone(req.Phone)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_phone", "Enter a valid phone number with country code")
		return
	}
	code := strings.TrimSpace(req.Code)
	if len(code) != 6 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_code", "Enter the 6-digit SMS code")
		return
	}

	otp, err := h.phoneOTPs.GetLatestActivePhoneOTP(r.Context(), phoneE164)
	if err != nil {
		httpkit.WriteError(w, http.StatusUnauthorized, "code_expired", "SMS code is invalid or expired")
		return
	}
	expected := []byte(otp.CodeHash)
	actual := []byte(phoneauth.HashPhoneOTPCode(phoneE164, code))
	if subtle.ConstantTimeCompare(expected, actual) != 1 {
		attempts, _ := h.phoneOTPs.IncrementPhoneOTPAttempts(r.Context(), otp.ID)
		if attempts >= phoneauth.MaxVerifyTries {
			_ = h.phoneOTPs.ConsumePhoneOTP(r.Context(), otp.ID)
			httpkit.WriteError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many wrong attempts. Request a new code.")
			return
		}
		httpkit.WriteError(w, http.StatusUnauthorized, "wrong_code", "That code is incorrect")
		return
	}
	_ = h.phoneOTPs.ConsumePhoneOTP(r.Context(), otp.ID)

	user, err := h.users.LinkPhoneToUser(r.Context(), userID, phoneE164)
	writeLinkResult(w, user, err)
}

func writeLinkResult(w http.ResponseWriter, user profile.User, err error) {
	if err != nil {
		switch {
		case errors.Is(err, db.ErrIdentityInUse):
			httpkit.WriteError(w, http.StatusConflict, "identity_in_use", "That sign-in method is already linked to another Billboard account")
		case errors.Is(err, db.ErrNotFound):
			httpkit.WriteError(w, http.StatusNotFound, "user_not_found", "User account no longer exists")
		default:
			httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not link sign-in method")
		}
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"user":          user,
		"needs_country": user.NeedsCountry(),
		"needs_profile": user.NeedsProfile(),
	})
}
