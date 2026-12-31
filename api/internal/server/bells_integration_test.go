package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/google"
	phoneauth "billboard-backent/api/internal/auth/phone"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/bells"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/storage"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
)

func TestBellsEndpointsAndErlangHMAC(t *testing.T) {
	const secret = "test-internal-secret-32-characters-min"
	var mu sync.Mutex
	stored := map[string]bells.BellRecord{}

	mockErlang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		wantSig := hex.EncodeToString(mac.Sum(nil))
		if r.Header.Get("X-Billboard-Signature") != wantSig {
			http.Error(w, "bad sig", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/internal/bells":
			var b bells.BellRecord
			_ = json.Unmarshal(body, &b)
			b.ID = "bell-1"
			b.ResponseState = "pending"
			stored[b.ID] = b
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"bell": b})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/unread-count"):
			_ = json.NewEncoder(w).Encode(map[string]any{"unread_count": len(stored)})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/bells"):
			list := make([]bells.BellRecord, 0, len(stored))
			for _, b := range stored {
				list = append(list, b)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"bells": list})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/accept"):
			b := stored["bell-1"]
			b.ResponseState = "accepted"
			stored["bell-1"] = b
			_ = json.NewEncoder(w).Encode(map[string]any{"bell": b, "confirmation": b})
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"removed":1}`))
		}
	}))
	defer mockErlang.Close()

	cfg := config.Config{
		Env:                 "development",
		DevMemoryDB:         true,
		DevAllowMockGoogle:  true,
		JWTSecret:           "unit-test-secret-key-at-least-32-chars",
		InternalSecret:      secret,
		VideoWorkerSecret:   secret,
		ErlangRealtimeURL:   mockErlang.URL,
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
		Statuses:       statusmodel.NewMemoryStatusStore(),
		EmailOTPs:      emailauth.NewMemoryEmailOTPStore(),
		PhoneOTPs:      phoneauth.NewMemoryPhoneOTPStore(),
		Tokens:         session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL),
		GoogleVerifier: google.NewGoogleTokenVerifier("", true),
	})

	alice := signInMockUser(t, srv, "mock:alice.bell@billboard.app:Alice")
	bob := signInMockUser(t, srv, "mock:bob.bell@billboard.app:Bob")

	// Unauthenticated blocked.
	unauth := httptest.NewRequest(http.MethodGet, "/v1/me/bells", nil)
	unauthRec := httptest.NewRecorder()
	srv.ServeHTTP(unauthRec, unauth)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthRec.Code)
	}

	// Self-bell rejected with 400.
	selfReq := httptest.NewRequest(http.MethodPost, "/v1/bells",
		bytes.NewBufferString(`{"recipient_id":"`+alice.User.ID+`","kind":"ping","note":"hi"}`))
	selfReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	selfRec := httptest.NewRecorder()
	srv.ServeHTTP(selfRec, selfReq)
	if selfRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on self-bell, got %d: %s", selfRec.Code, selfRec.Body.String())
	}

	// Alice rings Bob's bell -> 201 via HMAC-signed Erlang call.
	ringReq := httptest.NewRequest(http.MethodPost, "/v1/bells",
		bytes.NewBufferString(`{"recipient_id":"`+bob.User.ID+`","kind":"request","target_id":"WHATSAPP","payload_value":"+256700000000","note":"Connect?"}`))
	ringReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	ringRec := httptest.NewRecorder()
	srv.ServeHTTP(ringRec, ringReq)
	if ringRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create bell, got %d: %s", ringRec.Code, ringRec.Body.String())
	}

	// Bob checks unread count.
	unreadReq := httptest.NewRequest(http.MethodGet, "/v1/me/bells/unread-count", nil)
	unreadReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	unreadRec := httptest.NewRecorder()
	srv.ServeHTTP(unreadRec, unreadReq)
	if unreadRec.Code != http.StatusOK || !strings.Contains(unreadRec.Body.String(), `"unread_count":1`) {
		t.Fatalf("expected unread_count=1, got %d: %s", unreadRec.Code, unreadRec.Body.String())
	}

	// Bob accepts the bell.
	acceptReq := httptest.NewRequest(http.MethodPost, "/v1/bells/bell-1/accept", nil)
	acceptReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	acceptRec := httptest.NewRecorder()
	srv.ServeHTTP(acceptRec, acceptReq)
	if acceptRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on accept bell, got %d: %s", acceptRec.Code, acceptRec.Body.String())
	}
}

func TestBellMediaUploadURLValidationAndPresign(t *testing.T) {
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
		Statuses:       statusmodel.NewMemoryStatusStore(),
		EmailOTPs:      emailauth.NewMemoryEmailOTPStore(),
		PhoneOTPs:      phoneauth.NewMemoryPhoneOTPStore(),
		Tokens:         session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL),
		GoogleVerifier: google.NewGoogleTokenVerifier("", true),
		R2Presigner:    storage.NewR2Presigner("acct123", "key123", "secret123", "billboard-media", "https://cdn.example.com"),
	})
	user := signInMockUser(t, srv, "mock:media.bell@billboard.app:Media")

	badReq := httptest.NewRequest(http.MethodPost, "/v1/bells/media/upload",
		bytes.NewBufferString(`{"content_type":"application/x-msdownload","size_bytes":100,"file_name":"bad.exe"}`))
	badReq.Header.Set("Authorization", "Bearer "+user.Tokens.AccessToken)
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported bell file type, got %d: %s", badRec.Code, badRec.Body.String())
	}

	pdfReq := httptest.NewRequest(http.MethodPost, "/v1/bells/media/upload",
		bytes.NewBufferString(`{"content_type":"application/pdf","size_bytes":4096,"file_name":"invoice.pdf"}`))
	pdfReq.Header.Set("Authorization", "Bearer "+user.Tokens.AccessToken)
	pdfRec := httptest.NewRecorder()
	srv.ServeHTTP(pdfRec, pdfReq)
	if pdfRec.Code != http.StatusOK || !strings.Contains(pdfRec.Body.String(), `"media_url":"https://cdn.example.com/bells/`) {
		t.Fatalf("expected 200 with CDN URL, got %d: %s", pdfRec.Code, pdfRec.Body.String())
	}
}
