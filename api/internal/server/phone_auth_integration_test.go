package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/google"
	phoneauth "billboard-backent/api/internal/auth/phone"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/user/profile"
)

type fakeSMSSender struct {
	mu      sync.Mutex
	lastTo  string
	lastMsg string
}

func (f *fakeSMSSender) SendSMS(_ context.Context, toE164, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastTo = toE164
	f.lastMsg = message
	return nil
}

func TestPhoneAuthOTPFlow(t *testing.T) {
	sender := &fakeSMSSender{}
	cfg := config.Config{
		Env:                 "development",
		DevMemoryDB:         true,
		JWTSecret:           "unit-test-secret-key-at-least-32-chars",
		AccessTokenTTL:      15 * time.Minute,
		RefreshTokenTTL:     24 * time.Hour,
		RequestTimeout:      10 * time.Second,
		GlobalRatePerMinute: 300,
		AuthRatePerMinute:   60,
	}
	srv := BuildHTTPRouter(RouterDependencies{
		Config:         cfg,
		Users:          profile.NewMemoryUserStore(),
		Sessions:       session.NewMemorySessionStore(),
		EmailOTPs:      emailauth.NewMemoryEmailOTPStore(),
		PhoneOTPs:      phoneauth.NewMemoryPhoneOTPStore(),
		Tokens:         session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL),
		GoogleVerifier: google.NewGoogleTokenVerifier("", true),
		SMSSender:      sender,
	})

	// 1. Invalid phone rejected.
	badPhone := httptest.NewRequest(http.MethodPost, "/v1/auth/phone/send-code",
		bytes.NewBufferString(`{"phone":"0700123456"}`))
	badPhoneRec := httptest.NewRecorder()
	srv.ServeHTTP(badPhoneRec, badPhone)
	if badPhoneRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-E.164 phone, got %d", badPhoneRec.Code)
	}

	// 2. Valid E.164 phone sends SMS code.
	sendReq := httptest.NewRequest(http.MethodPost, "/v1/auth/phone/send-code",
		bytes.NewBufferString(`{"phone":"+256 700 123 456"}`))
	sendRec := httptest.NewRecorder()
	srv.ServeHTTP(sendRec, sendReq)
	if sendRec.Code != http.StatusOK {
		t.Fatalf("expected 200 sending SMS, got %d: %s", sendRec.Code, sendRec.Body.String())
	}
	if sender.lastTo != "+256700123456" {
		t.Fatalf("expected normalized E.164 +256700123456, got %q", sender.lastTo)
	}
	code := extractSixDigits(sender.lastMsg)
	if len(code) != 6 {
		t.Fatalf("could not extract 6-digit OTP from SMS: %q", sender.lastMsg)
	}

	// 3. Immediate resend hits cooldown (429).
	coolReq := httptest.NewRequest(http.MethodPost, "/v1/auth/phone/send-code",
		bytes.NewBufferString(`{"phone":"+256700123456"}`))
	coolRec := httptest.NewRecorder()
	srv.ServeHTTP(coolRec, coolReq)
	if coolRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 cooldown on resend, got %d", coolRec.Code)
	}

	// 4. Correct code verifies, stores country_code="256", returns JWT.
	verifyReq := httptest.NewRequest(http.MethodPost, "/v1/auth/phone/verify-code",
		bytes.NewBufferString(`{"phone":"+256700123456","code":"`+code+`","country_code":"256","device_id":"pixel-9"}`))
	verifyRec := httptest.NewRecorder()
	srv.ServeHTTP(verifyRec, verifyReq)
	if verifyRec.Code != http.StatusOK {
		t.Fatalf("expected 200 verifying phone OTP, got %d: %s", verifyRec.Code, verifyRec.Body.String())
	}
	var resp session.AuthResponse
	_ = json.Unmarshal(verifyRec.Body.Bytes(), &resp)
	if !resp.IsNewUser || resp.User.CountryCode != "256" || resp.NeedsCountry || resp.Tokens.AccessToken == "" {
		t.Fatalf("unexpected phone verify response: %+v", resp)
	}
}
