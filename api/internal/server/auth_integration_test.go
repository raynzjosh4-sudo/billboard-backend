package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/google"
	phoneauth "billboard-backent/api/internal/auth/phone"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/storage"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
)

func buildTestRouter(ping func(context.Context) error) http.Handler {
	cfg := config.Config{
		Env:                 "development",
		DevMemoryDB:         true,
		DevAllowMockGoogle:  true,
		JWTSecret:           "unit-test-secret-key-at-least-32-chars",
		VideoWorkerSecret:   "test-internal-secret-32-characters-min",
		AccessTokenTTL:      15 * time.Minute,
		RefreshTokenTTL:     24 * time.Hour,
		RequestTimeout:      10 * time.Second,
		GlobalRatePerMinute: 300,
		AuthRatePerMinute:   60,
	}
	return BuildHTTPRouter(RouterDependencies{
		Config:         cfg,
		Users:          profile.NewMemoryUserStore(),
		Sessions:       session.NewMemorySessionStore(),
		Statuses:       statusmodel.NewMemoryStatusStore(),
		EmailOTPs:      emailauth.NewMemoryEmailOTPStore(),
		PhoneOTPs:      phoneauth.NewMemoryPhoneOTPStore(),
		Tokens:         session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL),
		GoogleVerifier: google.NewGoogleTokenVerifier("", true),
		R2Presigner:    storage.NewR2Presigner("acct123", "key123", "secret123", "billboard-media", "https://media.billboard.app"),
		PingDatabase:   ping,
	})
}

func TestGoogleAuthFlowAndSecurityHeaders(t *testing.T) {
	srv := buildTestRouter(nil)

	body := bytes.NewBufferString(`{"id_token":"mock:josh@billboard.app:Josh R.","device_id":"pixel-9"}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/google", body)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on first sign-in, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing security/cache headers: %v", rec.Header())
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID header on response")
	}

	var first session.AuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode first response: %v", err)
	}
	if !first.IsNewUser || !first.NeedsCountry || !first.NeedsProfile {
		t.Fatalf("expected new user needing country & profile, got %+v", first)
	}

	// Returning user check.
	req2 := httptest.NewRequest(http.MethodPost, "/v1/auth/google",
		bytes.NewBufferString(`{"id_token":"mock:josh@billboard.app:Josh R.","device_id":"pixel-9"}`))
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, req2)
	var second session.AuthResponse
	_ = json.Unmarshal(rec2.Body.Bytes(), &second)
	if second.IsNewUser || second.User.ID != first.User.ID {
		t.Fatalf("expected returning user %s, got %+v", first.User.ID, second)
	}

	// /v1/me succeeds.
	meReq := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+first.Tokens.AccessToken)
	meRec := httptest.NewRecorder()
	srv.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /v1/me, got %d: %s", meRec.Code, meRec.Body.String())
	}

	// Refresh rotates token; reusing old token fails.
	refReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh",
		bytes.NewBufferString(`{"refresh_token":"`+first.Tokens.RefreshToken+`"}`))
	refRec := httptest.NewRecorder()
	srv.ServeHTTP(refRec, refReq)
	if refRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on refresh, got %d: %s", refRec.Code, refRec.Body.String())
	}
	var refreshed session.AuthResponse
	_ = json.Unmarshal(refRec.Body.Bytes(), &refreshed)
	if refreshed.Tokens.RefreshToken == first.Tokens.RefreshToken {
		t.Fatal("expected rotated refresh token")
	}

	reuseReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh",
		bytes.NewBufferString(`{"refresh_token":"`+first.Tokens.RefreshToken+`"}`))
	reuseRec := httptest.NewRecorder()
	srv.ServeHTTP(reuseRec, reuseReq)
	if reuseRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when reusing old refresh token, got %d", reuseRec.Code)
	}

	// Logout revokes active token.
	outReq := httptest.NewRequest(http.MethodPost, "/v1/auth/logout",
		bytes.NewBufferString(`{"refresh_token":"`+refreshed.Tokens.RefreshToken+`"}`))
	outRec := httptest.NewRecorder()
	srv.ServeHTTP(outRec, outReq)
	if outRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", outRec.Code)
	}
}

func TestOversizedPayloadAndReadinessProbe(t *testing.T) {
	srv := buildTestRouter(func(context.Context) error {
		return errors.New("db down")
	})

	readyReq := httptest.NewRequest(http.MethodGet, "/ready", nil)
	readyRec := httptest.NewRecorder()
	srv.ServeHTTP(readyRec, readyReq)
	if readyRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when db down, got %d", readyRec.Code)
	}

	huge := `{"id_token":"` + strings.Repeat("a", 70*1024) + `"}`
	bigReq := httptest.NewRequest(http.MethodPost, "/v1/auth/google", bytes.NewBufferString(huge))
	bigRec := httptest.NewRecorder()
	srv.ServeHTTP(bigRec, bigReq)
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized payload, got %d", bigRec.Code)
	}
}
