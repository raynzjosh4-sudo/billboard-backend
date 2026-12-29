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
		{"/help", "billboard.alphacloudes.com"},
		{"/help/bells", "How Bells Work"},
		{"/help/status-privacy", "Status Privacy"},
		{"/help/contact-sync", "SHA-256"},
		{"/help/comments", "Comments &amp; Replies"},
		{"/help/about", "AlphaCloudes"},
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
	token1, err := mgr.SignAccessToken("user-1", "session-1", "dev-1")
	if err != nil {
		t.Fatalf("issue token1: %v", err)
	}
	token2, err := mgr.SignAccessToken("user-2", "session-2", "dev-2")
	if err != nil {
		t.Fatalf("issue token2: %v", err)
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

	doJSON := func(method, path, tok string, payload any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if payload != nil {
			_ = json.NewEncoder(&buf).Encode(payload)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer "+tok)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create root comment
	postRec := doJSON(http.MethodPost, "/v1/statuses/st-1/comments", token1, map[string]string{"body": "Great status!"})
	if postRec.Code != http.StatusCreated {
		t.Fatalf("POST root comment: expected 201, got %d (%s)", postRec.Code, postRec.Body.String())
	}
	var postResp struct {
		Comment struct {
			ID string `json:"id"`
		} `json:"comment"`
		TotalCount int `json:"total_count"`
	}
	if err := json.Unmarshal(postRec.Body.Bytes(), &postResp); err != nil {
		t.Fatalf("decode root comment: %v", err)
	}
	rootID := postResp.Comment.ID

	// 2. Create reply referencing root
	replyRec := doJSON(http.MethodPost, "/v1/statuses/st-1/comments", token2, map[string]string{
		"body":              "Totally agree!",
		"parent_comment_id": rootID,
	})
	if replyRec.Code != http.StatusCreated {
		t.Fatalf("POST reply: expected 201, got %d (%s)", replyRec.Code, replyRec.Body.String())
	}
	var replyResp struct {
		Comment struct {
			ID          string `json:"id"`
			ReplyToBody string `json:"reply_to_body"`
		} `json:"comment"`
		TotalCount int `json:"total_count"`
	}
	if err := json.Unmarshal(replyRec.Body.Bytes(), &replyResp); err != nil {
		t.Fatalf("decode reply: %v", err)
	}
	if replyResp.Comment.ReplyToBody != "Great status!" || replyResp.TotalCount != 2 {
		t.Fatalf("unexpected reply metadata: %+v", replyResp)
	}

	// 3. Edit by author succeeds; edit by non-author returns 403
	editRec := doJSON(http.MethodPatch, "/v1/comments/"+rootID, token1, map[string]string{"body": "Amazing status!"})
	if editRec.Code != http.StatusOK || !strings.Contains(editRec.Body.String(), `"is_edited":true`) {
		t.Fatalf("PATCH edit by author failed: %d %s", editRec.Code, editRec.Body.String())
	}
	forbidRec := doJSON(http.MethodPatch, "/v1/comments/"+rootID, token2, map[string]string{"body": "Hacked"})
	if forbidRec.Code != http.StatusForbidden {
		t.Fatalf("PATCH edit by non-author: expected 403, got %d", forbidRec.Code)
	}

	// 4. Like and report reply
	likeRec := doJSON(http.MethodPost, "/v1/comments/"+rootID+"/like", token2, nil)
	if likeRec.Code != http.StatusOK || !strings.Contains(likeRec.Body.String(), `"likes_count":1`) {
		t.Fatalf("POST like failed: %d %s", likeRec.Code, likeRec.Body.String())
	}
	repRec := doJSON(http.MethodPost, "/v1/comments/"+replyResp.Comment.ID+"/report", token1, map[string]string{"reason": "spam"})
	if repRec.Code != http.StatusOK {
		t.Fatalf("POST report failed: %d %s", repRec.Code, repRec.Body.String())
	}
	listAfterReport := doJSON(http.MethodGet, "/v1/statuses/st-1/comments?sort=newest&limit=20&offset=0", token1, nil)
	if strings.Contains(listAfterReport.Body.String(), "Totally agree!") {
		t.Fatalf("reported reply should be hidden for reporter: %s", listAfterReport.Body.String())
	}

	// 5. List for user-2 shows root followed directly by reply
	listRec := doJSON(http.MethodGet, "/v1/statuses/st-1/comments?sort=newest&limit=20&offset=0", token2, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET comments: expected 200, got %d", listRec.Code)
	}
	rootPos := strings.Index(listRec.Body.String(), "Amazing status!")
	replyPos := strings.Index(listRec.Body.String(), "Totally agree!")
	if rootPos < 0 || replyPos < 0 || replyPos < rootPos {
		t.Fatalf("expected root before reply, got: %s", listRec.Body.String())
	}

	// 6. Delete root cascades reply and returns total_count: 0
	delRec := doJSON(http.MethodDelete, "/v1/comments/"+rootID, token1, nil)
	if delRec.Code != http.StatusOK || !strings.Contains(delRec.Body.String(), `"total_count":0`) {
		t.Fatalf("DELETE root cascade failed: %d %s", delRec.Code, delRec.Body.String())
	}
}

func TestNotificationsRoutesMemoryStore(t *testing.T) {
	mgr := session.NewJWTTokenManager("test-secret-key-at-least-32-chars!!", time.Hour, 24*time.Hour)
	token1, err := mgr.SignAccessToken("user-1", "session-1", "dev-1")
	if err != nil {
		t.Fatalf("issue token1: %v", err)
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

	req := httptest.NewRequest(http.MethodGet, "/v1/me/notifications?limit=20&offset=0", nil)
	req.Header.Set("Authorization", "Bearer "+token1)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unread_count":0`) {
		t.Fatalf("GET notifications failed: %d %s", rec.Code, rec.Body.String())
	}

	cntReq := httptest.NewRequest(http.MethodGet, "/v1/me/notifications/unread-count", nil)
	cntReq.Header.Set("Authorization", "Bearer "+token1)
	cntRec := httptest.NewRecorder()
	router.ServeHTTP(cntRec, cntReq)
	if cntRec.Code != http.StatusOK || !strings.Contains(cntRec.Body.String(), `"unread_count":0`) {
		t.Fatalf("GET unread-count failed: %d %s", cntRec.Code, cntRec.Body.String())
	}

	readAllReq := httptest.NewRequest(http.MethodPost, "/v1/me/notifications/read-all", nil)
	readAllReq.Header.Set("Authorization", "Bearer "+token1)
	readAllRec := httptest.NewRecorder()
	router.ServeHTTP(readAllRec, readAllReq)
	if readAllRec.Code != http.StatusOK || !strings.Contains(readAllRec.Body.String(), `"read_all":true`) {
		t.Fatalf("POST read-all failed: %d %s", readAllRec.Code, readAllRec.Body.String())
	}
}
