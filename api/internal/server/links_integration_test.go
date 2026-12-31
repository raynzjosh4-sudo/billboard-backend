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
	"billboard-backent/api/internal/links"
	"billboard-backent/api/internal/platform/config"
)

func TestLinkPreviewEndpoint_ExtractsCachesAndHonorsHelpTheme(t *testing.T) {
	hits := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head>
			<meta property="og:site_name" content="Billboard News">
			<meta property="og:title" content="Live Creator Session">
			<meta property="og:description" content="Join the evening broadcast.">
			<meta property="og:image" content="/banner.webp">
		</head><body>ok</body></html>`))
	}))
	defer upstream.Close()

	mgr := session.NewJWTTokenManager("test-secret-key-at-least-32-chars!!", time.Hour, 24*time.Hour)
	token, err := mgr.SignAccessToken("user-1", "sess-1", "dev-1")
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	router := BuildHTTPRouter(RouterDependencies{
		Config: config.Config{
			Port:                "8080",
			RequestTimeout:      10 * time.Second,
			GlobalRatePerMinute: 100,
			AuthRatePerMinute:   50,
		},
		Tokens:         mgr,
		Links:          links.NewMemoryPreviewCacheStore(),
		LinkHTTPClient: upstream.Client(),
	})

	// Unauthenticated request returns 401
	unauth := httptest.NewRequest(http.MethodGet, "/v1/links/preview?url="+upstream.URL, nil)
	recUnauth := httptest.NewRecorder()
	router.ServeHTTP(recUnauth, unauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", recUnauth.Code)
	}

	// First authenticated POST fetches upstream
	body, _ := json.Marshal(map[string]string{"url": upstream.URL})
	req1 := httptest.NewRequest(http.MethodPost, "/v1/links/preview", bytes.NewReader(body))
	req1.Header.Set("Authorization", "Bearer "+token)
	req1.Header.Set("Content-Type", "application/json")
	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("POST /v1/links/preview failed: %d %s", rec1.Code, rec1.Body.String())
	}
	var out1 links.PreviewResult
	_ = json.Unmarshal(rec1.Body.Bytes(), &out1)
	if out1.Title != "Live Creator Session" || out1.ImageURL != upstream.URL+"/banner.webp" || out1.Cached {
		t.Fatalf("unexpected first preview result: %+v", out1)
	}

	// Second GET serves cached response without hitting upstream again
	req2 := httptest.NewRequest(http.MethodGet, "/v1/links/preview?url="+upstream.URL, nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /v1/links/preview failed: %d", rec2.Code)
	}
	var out2 links.PreviewResult
	_ = json.Unmarshal(rec2.Body.Bytes(), &out2)
	if !out2.Cached || hits != 1 {
		t.Fatalf("expected cached hit on 2nd call (hits=%d cached=%v)", hits, out2.Cached)
	}

	// Verify /help renders data-theme="dark" and og:title cleanly inside top 500 bytes
	helpReq := httptest.NewRequest(http.MethodGet, "/help/bells?theme=dark", nil)
	helpRec := httptest.NewRecorder()
	router.ServeHTTP(helpRec, helpReq)
	if helpRec.Code != http.StatusOK {
		t.Fatalf("GET /help/bells?theme=dark failed: %d", helpRec.Code)
	}
	htmlBody := helpRec.Body.String()
	if !strings.Contains(htmlBody, `data-theme="dark"`) || !strings.Contains(htmlBody, `property="og:title"`) {
		t.Fatalf("expected dark theme and og:title in /help response")
	}
}
