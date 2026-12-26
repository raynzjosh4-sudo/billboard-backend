package emailauth

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/platform/httpkit"
)

type SendEmailCodeHandler struct {
	otps      EmailOTPStore
	sender    platformemail.EmailSender
	allowMock bool
}

func NewSendEmailCodeHandler(
	otps EmailOTPStore,
	sender platformemail.EmailSender,
	allowMock bool,
) *SendEmailCodeHandler {
	return &SendEmailCodeHandler{
		otps:      otps,
		sender:    sender,
		allowMock: allowMock,
	}
}

func (h *SendEmailCodeHandler) SendLoginCode(w http.ResponseWriter, r *http.Request) {
	h.sendCodeForPurpose(w, r, PurposeLogin)
}

func (h *SendEmailCodeHandler) SendRecoveryCode(w http.ResponseWriter, r *http.Request) {
	h.sendCodeForPurpose(w, r, PurposeRecovery)
}

func (h *SendEmailCodeHandler) sendCodeForPurpose(w http.ResponseWriter, r *http.Request, forcedPurpose string) {
	httpkit.DisableResponseCache(w)
	var req struct {
		Email   string `json:"email"`
		Purpose string `json:"purpose"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	emailAddr, valid := NormalizeAndValidateEmail(req.Email)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_email", "Please enter a valid email address")
		return
	}

	purpose := forcedPurpose
	if purpose == "" {
		purpose = NormalizePurpose(req.Purpose)
	}

	// Enforce 30-second cooldown per email + purpose to prevent spam/email bombing.
	if lastSent, exists, err := h.otps.GetLatestCreatedAt(r.Context(), emailAddr, purpose); err == nil && exists {
		remaining := OTPCooldown - time.Since(lastSent)
		if remaining > 0 {
			secs := int(remaining.Seconds()) + 1
			w.Header().Set("Retry-After", fmt.Sprintf("%d", secs))
			httpkit.WriteError(w, http.StatusTooManyRequests, "cooldown_active", fmt.Sprintf("Please wait %d seconds before requesting another code", secs))
			return
		}
	}

	code, err := GenerateSixDigitCode()
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "code_error", "Could not generate verification code")
		return
	}

	expiresAt := time.Now().UTC().Add(OTPExpiresMin * time.Minute)
	codeHash := HashOTPCode(emailAddr, purpose, code)
	if _, err := h.otps.CreateEmailOTP(r.Context(), emailAddr, purpose, codeHash, expiresAt); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not store verification code")
		return
	}

	var msg platformemail.EmailMessage
	if purpose == PurposeRecovery {
		msg = platformemail.BuildRecoverAccountEmail(emailAddr, code, OTPExpiresMin)
	} else {
		msg = platformemail.BuildVerificationCodeEmail(emailAddr, code, OTPExpiresMin)
	}

	if h.sender != nil {
		if err := h.sender.SendEmail(r.Context(), msg); err != nil {
			slog.Error("email_delivery_failed", "error", err.Error())
			httpkit.WriteError(w, http.StatusBadGateway, "email_delivery_failed", "Could not send verification email right now. Please try again.")
			return
		}
	} else if !h.allowMock {
		httpkit.WriteError(w, http.StatusServiceUnavailable, "email_not_configured", "Email delivery is not configured yet (set RESEND_API_KEY and RESEND_FROM_EMAIL)")
		return
	}

	resp := map[string]any{
		"ok":         true,
		"purpose":    purpose,
		"expires_in": OTPExpiresMin * 60,
	}
	// Only exposed in non-production when Resend is intentionally unconfigured.
	if h.sender == nil && h.allowMock {
		resp["dev_code"] = code
	}
	httpkit.WriteJSON(w, http.StatusOK, resp)
}
