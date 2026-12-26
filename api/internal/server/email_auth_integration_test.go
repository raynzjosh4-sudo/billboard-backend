package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/google"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/config"
	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/platform/storage"
	"billboard-backent/api/internal/user/profile"
)

type fakeEmailSender struct {
	mu   sync.Mutex
	sent []platformemail.EmailMessage
}

func (f *fakeEmailSender) SendEmail(_ context.Context, msg platformemail.EmailMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, msg)
	return nil
}

func (f *fakeEmailSender) waitCount(target int) []platformemail.EmailMessage {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		n := len(f.sent)
		if n >= target {
			out := append([]platformemail.EmailMessage(nil), f.sent...)
			f.mu.Unlock()
			return out
		}
		f.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]platformemail.EmailMessage(nil), f.sent...)
}

func extractSixDigits(text string) string {
	for i := 0; i+6 <= len(text); i++ {
		sub := text[i : i+6]
		allNum := true
		for j := 0; j < 6; j++ {
			if sub[j] < '0' || sub[j] > '9' {
				allNum = false
				break
			}
		}
		if allNum {
			return sub
		}
	}
	return ""
}

func TestEmailAuthTemplatesAndOTPFlow(t *testing.T) {
	sender := &fakeEmailSender{}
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
		Tokens:         session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL),
		GoogleVerifier: google.NewGoogleTokenVerifier("", true),
		EmailSender:    sender,
		R2Presigner:    storage.NewR2Presigner("acct", "key", "secret", "billboard-media", "https://media.billboard.app"),
	})

	// 1. Send verification code -> uses CodeBannerURL.
	sendReq := httptest.NewRequest(http.MethodPost, "/v1/auth/email/send-code",
		bytes.NewBufferString(`{"email":"ray@billboard.app"}`))
	sendRec := httptest.NewRecorder()
	srv.ServeHTTP(sendRec, sendReq)
	if sendRec.Code != http.StatusOK {
		t.Fatalf("expected 200 sending code, got %d: %s", sendRec.Code, sendRec.Body.String())
	}

	sent := sender.waitCount(1)
	if len(sent) < 1 || !strings.Contains(sent[0].HTML, platformemail.CodeBannerURL) {
		t.Fatalf("expected code email with Supabase banner URL, got %+v", sent)
	}
	code := extractSixDigits(sent[0].Text)
	if len(code) != 6 {
		t.Fatalf("could not extract 6-digit OTP from email text: %q", sent[0].Text)
	}

	// 2. Immediate resend hits 30s cooldown (429).
	coolReq := httptest.NewRequest(http.MethodPost, "/v1/auth/email/send-code",
		bytes.NewBufferString(`{"email":"ray@billboard.app"}`))
	coolRec := httptest.NewRecorder()
	srv.ServeHTTP(coolRec, coolReq)
	if coolRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 cooldown on immediate resend, got %d", coolRec.Code)
	}

	// 3. Wrong code returns 401.
	badReq := httptest.NewRequest(http.MethodPost, "/v1/auth/email/verify-code",
		bytes.NewBufferString(`{"email":"ray@billboard.app","code":"000000"}`))
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong code, got %d", badRec.Code)
	}

	// 4. Correct code creates user, issues JWT, and triggers Welcome email with WelcomeBannerURL.
	okReq := httptest.NewRequest(http.MethodPost, "/v1/auth/email/verify-code",
		bytes.NewBufferString(`{"email":"ray@billboard.app","code":"`+code+`","device_id":"pixel-9"}`))
	okRec := httptest.NewRecorder()
	srv.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 verifying code, got %d: %s", okRec.Code, okRec.Body.String())
	}
	var authResp session.AuthResponse
	_ = json.Unmarshal(okRec.Body.Bytes(), &authResp)
	if !authResp.IsNewUser || authResp.Tokens.AccessToken == "" {
		t.Fatalf("unexpected verify response: %+v", authResp)
	}

	sent = sender.waitCount(2)
	if len(sent) < 2 || !strings.Contains(sent[1].HTML, platformemail.WelcomeBannerURL) {
		t.Fatalf("expected welcome email with Supabase banner URL, got %+v", sent)
	}

	// 5. Recovery email uses RecoverBannerURL.
	recReq := httptest.NewRequest(http.MethodPost, "/v1/auth/email/recover",
		bytes.NewBufferString(`{"email":"ray@billboard.app"}`))
	recRec := httptest.NewRecorder()
	srv.ServeHTTP(recRec, recReq)
	if recRec.Code != http.StatusOK {
		t.Fatalf("expected 200 sending recovery email, got %d: %s", recRec.Code, recRec.Body.String())
	}
	sent = sender.waitCount(3)
	if len(sent) < 3 || !strings.Contains(sent[2].HTML, platformemail.RecoverBannerURL) {
		t.Fatalf("expected recovery email with Supabase banner URL, got %+v", sent)
	}
}
