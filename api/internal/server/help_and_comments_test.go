package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/config"
)

func TestHelpCenterRoutes(t *testing.T) {
	router := BuildHTTPRouter(RouterDependencies{
		Config: config.Config{
			Port:                "8080",
			RequestTimeout:      10 * time.Second,
			GlobalRatePerMinute: 100,
			AuthRatePerMinute:   50,
		},
		Tokens: session.NewJWTTokenManager("test-secret-key-at-least-32-chars!!", time.Hour, 24*time.Hour),
	})

	for _, tc := range []struct {
		path     string
		contains string
	}{
		{"/help", "Billboard Help Center"},
		{"/help/bells", "How Bells Work"},
		{"/help/status-privacy", "Status Privacy"},
		{"/help/contact-sync", "SHA-256"},
		{"/help/unknown-topic", "Billboard Help Center"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d", tc.path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), tc.contains) {
			t.Fatalf("GET %s: expected body to contain %q", tc.path, tc.contains)
		}
	}
}

func TestCommentsLifecycleMemoryStore(t *testing.T) {
	mgr := session.NewJWTTokenManager("test-secret-key-at-least-32-chars!!", time.Hour, 24*time.Hour)
	token, err := mgr.SignAccessToken("user-1", "session-1", "dev-1")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	router := BuildHTTPRouter(RouterDependencies{
		Config: config.Config{
			Port:                "8080",
			RequestTimeout:      10 * time.Second,
			GlobalRatePerMinute: 100,
			AuthRatePerMinute:   50,
		},
		Tokens: mgr,
	})

	body, _ := json.Marshal(map[string]string{"body": "Great status!"})
	postReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/st-1/comments", bytes.NewReader(body))
	postReq.Header.Set("Authorization", "Bearer "+token)
	postReq.Header.Set("Content-Type", "application/json")
	postRec := httptest.NewRecorder()
	router.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusCreated {
		t.Fatalf("POST comment: expected 201, got %d (%s)", postRec.Code, postRec.Body.String())
	}

	getReq := httptest.NewRequest(http.MethodGet, "/v1/statuses/st-1/comments?sort=newest&limit=10&offset=0", nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET comments: expected 200, got %d", getRec.Code)
	}
	if !strings.Contains(getRec.Body.String(), "Great status!") {
		t.Fatalf("GET comments: missing created comment: %s", getRec.Body.String())
	}
}
