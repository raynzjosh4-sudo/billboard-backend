package deletion

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/db"
	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type AccountDeletionHandler struct {
	users     profile.UserStore
	otps      emailauth.EmailOTPStore
	deletions AccountDeletionStore
	sender    platformemail.EmailSender
	allowMock bool
}

func NewAccountDeletionHandler(
	users profile.UserStore,
	otps emailauth.EmailOTPStore,
	deletions AccountDeletionStore,
	sender platformemail.EmailSender,
	allowMock bool,
) *AccountDeletionHandler {
	if users == nil {
		users = profile.NewMemoryUserStore()
	}
	if otps == nil {
		otps = emailauth.NewMemoryEmailOTPStore()
	}
	if deletions == nil {
		deletions = NewMemoryAccountDeletionStore()
	}
	return &AccountDeletionHandler{
		users:     users,
		otps:      otps,
		deletions: deletions,
		sender:    sender,
		allowMock: allowMock,
	}
}

func (h *AccountDeletionHandler) SendWebDeletionCode(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		Email string `json:"email"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	emailAddr, valid := emailauth.NormalizeAndValidateEmail(req.Email)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_email", "Please enter a valid email address")
		return
	}

	user, err := h.users.GetUserByEmail(r.Context(), emailAddr)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusNotFound, "account_not_found", "No Billboard account is linked to this email address. Try your Google email or switch to the Username / Phone request option.")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not look up account")
		return
	}

	if lastSent, exists, err := h.otps.GetLatestCreatedAt(r.Context(), emailAddr, emailauth.PurposeDeleteAccount); err == nil && exists {
		remaining := emailauth.OTPCooldown - time.Since(lastSent)
		if remaining > 0 {
			secs := int(remaining.Seconds()) + 1
			w.Header().Set("Retry-After", fmt.Sprintf("%d", secs))
			httpkit.WriteError(w, http.StatusTooManyRequests, "cooldown_active", fmt.Sprintf("Please wait %d seconds before requesting another deletion code", secs))
			return
		}
	}

	code, err := emailauth.GenerateSixDigitCode()
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "code_error", "Could not generate deletion code")
		return
	}

	expiresAt := time.Now().UTC().Add(emailauth.OTPExpiresMin * time.Minute)
	codeHash := emailauth.HashOTPCode(emailAddr, emailauth.PurposeDeleteAccount, code)
	if _, err := h.otps.CreateEmailOTP(r.Context(), emailAddr, emailauth.PurposeDeleteAccount, codeHash, expiresAt); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not save verification code")
		return
	}

	if h.sender != nil {
		msg := platformemail.BuildAccountDeletionCodeEmail(emailAddr, user.Username, code, emailauth.OTPExpiresMin)
		if err := h.sender.SendEmail(r.Context(), msg); err != nil {
			slog.Warn("account_deletion_email_failed", "error", err.Error())
			if !h.allowMock {
				httpkit.WriteError(w, http.StatusBadGateway, "email_delivery_failed", "Could not send confirmation email right now. Try again shortly or email privacy@alphacloudes.com.")
				return
			}
		}
	} else if !h.allowMock {
		httpkit.WriteError(w, http.StatusServiceUnavailable, "email_not_configured", "Email verification is temporarily unavailable. Please submit via privacy@alphacloudes.com.")
		return
	}

	resp := map[string]any{
		"sent":               true,
		"email":              MaskEmail(emailAddr),
		"username":           user.Username,
		"expires_in_seconds": emailauth.OTPExpiresMin * 60,
	}
	if h.allowMock {
		resp["dev_code"] = code
	}
	httpkit.WriteJSON(w, http.StatusOK, resp)
}

func (h *AccountDeletionHandler) ConfirmWebDeletion(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		Email  string `json:"email"`
		Code   string `json:"code"`
		Reason string `json:"reason"`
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
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_code", "Enter the 6-digit verification code sent to your email")
		return
	}

	otpRec, err := h.otps.GetLatestActiveEmailOTP(r.Context(), emailAddr, emailauth.PurposeDeleteAccount)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusUnauthorized, "code_expired", "Deletion code expired or not found. Please request a new code.")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not verify deletion code")
		return
	}

	if otpRec.Attempts >= emailauth.MaxVerifyTries {
		httpkit.WriteError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many incorrect attempts. Request a fresh deletion code.")
		return
	}
	expectedHash := emailauth.HashOTPCode(emailAddr, emailauth.PurposeDeleteAccount, code)
	if expectedHash != otpRec.CodeHash {
		_, _ = h.otps.IncrementEmailOTPAttempts(r.Context(), otpRec.ID)
		httpkit.WriteError(w, http.StatusUnauthorized, "wrong_code", "The 6-digit verification code does not match")
		return
	}

	user, err := h.users.GetUserByEmail(r.Context(), emailAddr)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusNotFound, "account_not_found", "Account has already been removed")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load account")
		return
	}

	if _, err := h.users.DeleteUserByID(r.Context(), user.ID); err != nil && !errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusInternalServerError, "delete_failed", "Could not complete account deletion")
		return
	}
	_ = h.otps.ConsumeEmailOTP(r.Context(), otpRec.ID)

	refCode, _ := GenerateReferenceCode()
	now := time.Now().UTC()
	reason := sanitizeReason(req.Reason)
	_, _ = h.deletions.CreateDeletionRequest(r.Context(), DeletionRequest{
		ReferenceCode:  refCode,
		IdentifierHash: HashIdentifier(emailAddr),
		IdentifierMask: MaskEmail(emailAddr),
		IdentifierType: "email",
		Reason:         reason,
		Method:         "web_email_otp",
		Status:         "completed",
		VerifiedAt:     &now,
		CompletedAt:    &now,
	})

	if h.sender != nil {
		msg := platformemail.BuildAccountDeletionConfirmedEmail(emailAddr, user.Username, refCode)
		if sendErr := h.sender.SendEmail(context.Background(), msg); sendErr != nil {
			slog.Warn("account_deletion_confirmation_email_failed", "error", sendErr.Error())
		}
	}

	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"deleted":        true,
		"reference_code": refCode,
		"username":       user.Username,
		"completed_at":   now.Format(time.RFC3339),
	})
}

func (h *AccountDeletionHandler) SubmitManualRequest(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		Identifier   string `json:"identifier"`
		ContactEmail string `json:"contact_email"`
		Reason       string `json:"reason"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	identifier := strings.TrimSpace(req.Identifier)
	if len(identifier) < 2 || len(identifier) > 120 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_identifier", "Enter your Billboard @username or registered phone number")
		return
	}
	contactEmail, valid := emailauth.NormalizeAndValidateEmail(req.ContactEmail)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_email", "Enter a valid contact email where we can confirm verification")
		return
	}

	idType := "username"
	var matchedUserID string
	if strings.HasPrefix(identifier, "+") || strings.IndexFunc(identifier, func(r rune) bool { return r >= '0' && r <= '9' }) == 0 {
		idType = "phone"
		if u, err := h.users.GetUserByPhone(r.Context(), identifier); err == nil {
			matchedUserID = u.ID
		}
	} else if u, err := h.users.GetUserByUsername(r.Context(), identifier); err == nil {
		matchedUserID = u.ID
	}

	refCode, _ := GenerateReferenceCode()
	saved, err := h.deletions.CreateDeletionRequest(r.Context(), DeletionRequest{
		ReferenceCode:  refCode,
		MatchedUserID:  matchedUserID,
		IdentifierHash: HashIdentifier(identifier),
		IdentifierMask: MaskGenericIdentifier(identifier),
		IdentifierType: idType,
		ContactEmail:   contactEmail,
		Reason:         sanitizeReason(req.Reason),
		Method:         "web_manual_request",
		Status:         "pending_verification",
	})
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not submit deletion request")
		return
	}

	if h.sender != nil {
		msg := platformemail.BuildAccountDeletionRequestReceivedEmail(contactEmail, identifier, refCode)
		if sendErr := h.sender.SendEmail(context.Background(), msg); sendErr != nil {
			slog.Warn("account_deletion_request_email_failed", "error", sendErr.Error())
		}
	}

	httpkit.WriteJSON(w, http.StatusAccepted, map[string]any{
		"submitted":      true,
		"reference_code": saved.ReferenceCode,
		"status":         saved.Status,
	})
}

func (h *AccountDeletionHandler) DeleteAuthenticatedAccount(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}

	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 {
		_ = httpkit.DecodeJSON(w, r, &req)
	}

	deletedUser, err := h.users.DeleteUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusNotFound, "account_not_found", "Account not found")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "delete_failed", "Could not delete account")
		return
	}

	refCode, _ := GenerateReferenceCode()
	now := time.Now().UTC()
	mask := deletedUser.Username
	if deletedUser.Email != "" {
		mask = MaskEmail(deletedUser.Email)
	}
	_, _ = h.deletions.CreateDeletionRequest(r.Context(), DeletionRequest{
		ReferenceCode:  refCode,
		IdentifierHash: HashIdentifier(userID),
		IdentifierMask: mask,
		IdentifierType: "authenticated_user",
		Reason:         sanitizeReason(req.Reason),
		Method:         "in_app",
		Status:         "completed",
		VerifiedAt:     &now,
		CompletedAt:    &now,
	})

	if h.sender != nil && deletedUser.Email != "" {
		msg := platformemail.BuildAccountDeletionConfirmedEmail(deletedUser.Email, deletedUser.Username, refCode)
		if sendErr := h.sender.SendEmail(context.Background(), msg); sendErr != nil {
			slog.Warn("in_app_account_deletion_email_failed", "error", sendErr.Error())
		}
	}

	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"deleted":        true,
		"reference_code": refCode,
		"completed_at":   now.Format(time.RFC3339),
	})
}

func sanitizeReason(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 500 {
		return trimmed[:500]
	}
	return trimmed
}
