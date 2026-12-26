package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/google"
	phoneauth "billboard-backent/api/internal/auth/phone"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/user/profile"
)

func TestLinkedIdentitiesFlowAndConflict(t *testing.T) {
	emailSender := &fakeEmailSender{}
	smsSender := &fakeSMSSender{}
	cfg := config.Config{
		Env:                 "development",
		DevMemoryDB:         true,
		DevAllowMockGoogle:  true,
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
		EmailSender:    emailSender,
		SMSSender:      smsSender,
	})

	// 1. Alice signs in with Google.
	alice := signInMockUser(t, srv, "mock:alice@billboard.app:Alice")
	if !alice.User.HasGoogle {
		t.Fatal("expected has_google=true for Google user")
	}

	// 2. Alice links a phone number via SMS OTP.
	sendPhone := httptest.NewRequest(http.MethodPost, "/v1/auth/phone/send-code",
		bytes.NewBufferString(`{"phone":"+256700111222"}`))
	sendPhoneRec := httptest.NewRecorder()
	srv.ServeHTTP(sendPhoneRec, sendPhone)
	smsCode := extractSixDigits(smsSender.lastMsg)

	linkPhone := httptest.NewRequest(http.MethodPost, "/v1/me/link/phone/verify",
		bytes.NewBufferString(`{"phone":"+256700111222","code":"`+smsCode+`"}`))
	linkPhone.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	linkPhoneRec := httptest.NewRecorder()
	srv.ServeHTTP(linkPhoneRec, linkPhone)
	if linkPhoneRec.Code != http.StatusOK {
		t.Fatalf("expected 200 linking phone, got %d: %s", linkPhoneRec.Code, linkPhoneRec.Body.String())
	}

	// 3. Bob signs in with Google and cannot steal Alice's linked phone (409).
	bob := signInMockUser(t, srv, "mock:bob@billboard.app:Bob")
	sendEmail := httptest.NewRequest(http.MethodPost, "/v1/auth/email/send-code",
		bytes.NewBufferString(`{"email":"bob.backup@billboard.app"}`))
	srv.ServeHTTP(httptest.NewRecorder(), sendEmail)
	sentEmails := emailSender.waitCount(1)
	emailCode := extractSixDigits(sentEmails[0].Text)

	linkEmail := httptest.NewRequest(http.MethodPost, "/v1/me/link/email/verify",
		bytes.NewBufferString(`{"email":"bob.backup@billboard.app","code":"`+emailCode+`"}`))
	linkEmail.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	linkEmailRec := httptest.NewRecorder()
	srv.ServeHTTP(linkEmailRec, linkEmail)
	if linkEmailRec.Code != http.StatusOK {
		t.Fatalf("expected 200 linking backup email, got %d: %s", linkEmailRec.Code, linkEmailRec.Body.String())
	}
	var linkedResp struct {
		User profile.User `json:"user"`
	}
	_ = json.Unmarshal(linkEmailRec.Body.Bytes(), &linkedResp)
	if linkedResp.User.Email != "bob.backup@billboard.app" {
		t.Fatalf("expected updated email, got %q", linkedResp.User.Email)
	}

	// 4. Bob tries linking Alice's Google account -> 409 conflict.
	stealGoogle := httptest.NewRequest(http.MethodPost, "/v1/me/link/google",
		bytes.NewBufferString(`{"id_token":"mock:alice@billboard.app:Alice"}`))
	stealGoogle.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	stealGoogleRec := httptest.NewRecorder()
	srv.ServeHTTP(stealGoogleRec, stealGoogle)
	if stealGoogleRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when linking already-used Google account, got %d", stealGoogleRec.Code)
	}
}
