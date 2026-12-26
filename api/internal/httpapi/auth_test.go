package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"billboard-backent/api/internal/auth"
	"billboard-backent/api/internal/config"
	"billboard-backent/api/internal/model"
	"billboard-backent/api/internal/store"
)

func setupTestServer() http.Handler {
	cfg := config.Config{
		Env:                "development",
		DevMemoryDB:        true,
		DevAllowMockGoogle: true,
		JWTSecret:          "unit-test-secret-key-at-least-32-chars",
		AccessTokenTTL:     15 * time.Minute,
		RefreshTokenTTL:    24 * time.Hour,
	}
	mem := store.NewMemoryStore()
	tokens := auth.NewTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	google := auth.NewGoogleVerifier("", true)
	return NewRouter(cfg, mem, tokens, google)
}

func TestGoogleAuthFlow(t *testing.T) {
	srv := setupTestServer()

	// 1. First Google sign-in creates a new user requiring country & profile setup.
	body := bytes.NewBufferString(`{"id_token":"mock:josh@billboard.app:Josh R.","device_id":"pixel-9"}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/google", body)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on first sign-in, got %d: %s", rec.Code, rec.Body.String())
	}

	var first model.AuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode first response: %v", err)
	}
	if !first.IsNewUser || !first.NeedsCountry || !first.NeedsProfile {
		t.Fatalf("expected new user needing country & profile, got %+v", first)
	}
	if first.User.Username != "josh" || first.Tokens.AccessToken == "" || first.Tokens.RefreshToken == "" {
		t.Fatalf("unexpected user/tokens: %+v", first)
	}

	// 2. Second sign-in with same Google account returns existing user (is_new_user=false).
	req2 := httptest.NewRequest(http.MethodPost, "/v1/auth/google",
		bytes.NewBufferString(`{"id_token":"mock:josh@billboard.app:Josh R.","device_id":"pixel-9"}`))
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, req2)
	var second model.AuthResponse
	_ = json.Unmarshal(rec2.Body.Bytes(), &second)
	if second.IsNewUser || second.User.ID != first.User.ID {
		t.Fatalf("expected returning user %s, got %+v", first.User.ID, second)
	}

	// 3. /v1/me succeeds with valid Bearer access token.
	meReq := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+first.Tokens.AccessToken)
	meRec := httptest.NewRecorder()
	srv.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /v1/me, got %d: %s", meRec.Code, meRec.Body.String())
	}

	// 4. Refresh rotates the refresh token; reusing the old refresh token fails.
	refReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh",
		bytes.NewBufferString(`{"refresh_token":"`+first.Tokens.RefreshToken+`"}`))
	refRec := httptest.NewRecorder()
	srv.ServeHTTP(refRec, refReq)
	if refRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on refresh, got %d: %s", refRec.Code, refRec.Body.String())
	}

	var refreshed model.AuthResponse
	_ = json.Unmarshal(refRec.Body.Bytes(), &refreshed)
	if refreshed.Tokens.RefreshToken == first.Tokens.RefreshToken {
		t.Fatal("expected rotated refresh token to differ from old token")
	}

	reuseReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh",
		bytes.NewBufferString(`{"refresh_token":"`+first.Tokens.RefreshToken+`"}`))
	reuseRec := httptest.NewRecorder()
	srv.ServeHTTP(reuseRec, reuseReq)
	if reuseRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when reusing rotated refresh token, got %d", reuseRec.Code)
	}

	// 5. Logout revokes the active refresh token.
	outReq := httptest.NewRequest(http.MethodPost, "/v1/auth/logout",
		bytes.NewBufferString(`{"refresh_token":"`+refreshed.Tokens.RefreshToken+`"}`))
	outRec := httptest.NewRecorder()
	srv.ServeHTTP(outRec, outReq)
	if outRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", outRec.Code)
	}
	afterOutReq := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh",
		bytes.NewBufferString(`{"refresh_token":"`+refreshed.Tokens.RefreshToken+`"}`))
	afterOutRec := httptest.NewRecorder()
	srv.ServeHTTP(afterOutRec, afterOutReq)
	if afterOutRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", afterOutRec.Code)
	}
}

func TestGoogleAuthRejectsMissingToken(t *testing.T) {
	srv := setupTestServer()
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/google", bytes.NewBufferString(`{"id_token":""}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for empty id_token, got %d", rec.Code)
	}
}
