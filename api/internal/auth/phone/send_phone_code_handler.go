package phoneauth

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/platform/sms"
)

type SendPhoneCodeHandler struct {
	otps      PhoneOTPStore
	sender    sms.SMSSender
	allowMock bool
}

func NewSendPhoneCodeHandler(
	otps PhoneOTPStore,
	sender sms.SMSSender,
	allowMock bool,
) *SendPhoneCodeHandler {
	return &SendPhoneCodeHandler{
		otps:      otps,
		sender:    sender,
		allowMock: allowMock,
	}
}

func (h *SendPhoneCodeHandler) SendPhoneCode(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		Phone string `json:"phone"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	phoneE164, valid := NormalizeAndValidateE164Phone(req.Phone)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_phone", "Enter a valid phone number with country code (e.g. +256700123456)")
		return
	}

	// Enforce 30-second cooldown per phone number to protect SMS balance & stop abuse.
	if lastSent, exists, err := h.otps.GetLatestCreatedAt(r.Context(), phoneE164); err == nil && exists {
		remaining := OTPCooldown - time.Since(lastSent)
		if remaining > 0 {
			secs := int(remaining.Seconds()) + 1
			w.Header().Set("Retry-After", fmt.Sprintf("%d", secs))
			httpkit.WriteError(w, http.StatusTooManyRequests, "cooldown_active", fmt.Sprintf("Please wait %d seconds before requesting another SMS code", secs))
			return
		}
	}

	code, err := GenerateSixDigitCode()
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "code_error", "Could not generate verification code")
		return
	}

	expiresAt := time.Now().UTC().Add(OTPExpiresMin * time.Minute)
	codeHash := HashPhoneOTPCode(phoneE164, code)
	if _, err := h.otps.CreatePhoneOTP(r.Context(), phoneE164, codeHash, expiresAt); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not store verification code")
		return
	}

	message := fmt.Sprintf("Your Billboard code is %s. Expires in %d min. Never share this code with anyone.", code, OTPExpiresMin)
	if h.sender != nil {
		if err := h.sender.SendSMS(r.Context(), phoneE164, message); err != nil {
			slog.Error("sms_delivery_failed", "error", err.Error())
			httpkit.WriteError(w, http.StatusBadGateway, "sms_delivery_failed", "Could not send SMS code right now. Please try again.")
			return
		}
	} else if !h.allowMock {
		httpkit.WriteError(w, http.StatusServiceUnavailable, "sms_not_configured", "SMS delivery is not configured yet (set AFRICASTALKING_API_KEY and AFRICASTALKING_USERNAME)")
		return
	}

	resp := map[string]any{
		"ok":         true,
		"phone":      phoneE164,
		"expires_in": OTPExpiresMin * 60,
	}
	if h.sender == nil && h.allowMock {
		resp["dev_code"] = code
	}
	httpkit.WriteJSON(w, http.StatusOK, resp)
}
