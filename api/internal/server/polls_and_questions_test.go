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
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/social"
	statusinteractions "billboard-backent/api/internal/status/interactions"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
)

func TestStatusPollsQuestionsBellVotesAndUsernameLookup(t *testing.T) {
	const secret = "test-internal-secret-32-characters-min"
	var mu sync.Mutex
	storedBells := map[string]bells.BellRecord{}

	mockErlang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		if r.Header.Get("X-Billboard-Signature") != hex.EncodeToString(mac.Sum(nil)) {
			http.Error(w, "bad sig", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/internal/bells":
			var b bells.BellRecord
			_ = json.Unmarshal(body, &b)
			b.ID = "bell-poll-1"
			b.ResponseState = "pending"
			storedBells[b.ID] = b
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"bell": b})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/bells"):
			list := make([]bells.BellRecord, 0, len(storedBells))
			for _, b := range storedBells {
				list = append(list, b)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"bells": list})
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer mockErlang.Close()

	users := profile.NewMemoryUserStore()
	socialStore := social.NewMemorySocialStore()
	statusStore := statusmodel.NewMemoryStatusStore()
	notifStore := notifications.NewMemoryNotificationStore()
	interactions := statusinteractions.NewMemoryInteractionStore()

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
		Users:          users,
		Sessions:       session.NewMemorySessionStore(),
		Statuses:       statusStore,
		Social:         socialStore,
		Interactions:   interactions,
		Notifications:  notifStore,
		EmailOTPs:      emailauth.NewMemoryEmailOTPStore(),
		PhoneOTPs:      phoneauth.NewMemoryPhoneOTPStore(),
		Tokens:         session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL),
		GoogleVerifier: google.NewGoogleTokenVerifier("", true),
	})

	alice := signInMockUser(t, srv, "mock:alice.polls@billboard.app:Alice")
	bob := signInMockUser(t, srv, "mock:bob.polls@billboard.app:Bob")

	// 1. Resolve Alice by @username
	lookupReq := httptest.NewRequest(http.MethodGet, "/v1/users/by-username/@"+alice.User.Username, nil)
	lookupReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	lookupRec := httptest.NewRecorder()
	srv.ServeHTTP(lookupRec, lookupReq)
	if lookupRec.Code != http.StatusOK {
		t.Fatalf("GET by-username failed: %d %s", lookupRec.Code, lookupRec.Body.String())
	}
	var lookupResp struct {
		Profile struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"profile"`
	}
	_ = json.Unmarshal(lookupRec.Body.Bytes(), &lookupResp)
	if lookupResp.Profile.ID != alice.User.ID {
		t.Fatalf("expected Alice ID %s, got %+v", alice.User.ID, lookupResp.Profile)
	}

	// 2. Alice publishes a status containing a Followers-only Poll and a Question sticker
	createBody := `{
		"kind": "text",
		"caption": "Weekend plans?",
		"audience": "public",
		"idempotency_key": "poll-q-1",
		"meta_json": {
			"stickers": [
				{
					"id": "poll-1",
					"type": "poll",
					"text": "Saturday vibe?",
					"extra_json": "{\"audience\":\"FOLLOWERS\",\"audience_label\":\"Followers only\",\"options\":[{\"label\":\"Football\",\"votes\":0},{\"label\":\"Concert\",\"votes\":0}]}"
				},
				{
					"id": "q-1",
					"type": "question",
					"text": "Drop a song!",
					"extra_json": "{}"
				}
			]
		}
	}`
	stReq := httptest.NewRequest(http.MethodPost, "/v1/statuses", bytes.NewBufferString(createBody))
	stReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	stRec := httptest.NewRecorder()
	srv.ServeHTTP(stRec, stReq)
	if stRec.Code != http.StatusCreated {
		t.Fatalf("create status failed: %d %s", stRec.Code, stRec.Body.String())
	}
	var stResp struct {
		Status statusmodel.Status `json:"status"`
	}
	_ = json.Unmarshal(stRec.Body.Bytes(), &stResp)
	statusID := stResp.Status.ID

	// 3. Bob is NOT following Alice -> voting returns 403 poll_restricted
	voteForbiddenReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/"+statusID+"/polls/poll-1/vote", bytes.NewBufferString(`{"option_index":1}`))
	voteForbiddenReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	voteForbiddenRec := httptest.NewRecorder()
	srv.ServeHTTP(voteForbiddenRec, voteForbiddenReq)
	if voteForbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 before following, got %d: %s", voteForbiddenRec.Code, voteForbiddenRec.Body.String())
	}

	// Bob follows Alice -> voting succeeds and returns updated counts [0, 1]
	followReq := httptest.NewRequest(http.MethodPost, "/v1/users/"+alice.User.ID+"/follow", nil)
	followReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	followRec := httptest.NewRecorder()
	srv.ServeHTTP(followRec, followReq)
	if followRec.Code != http.StatusOK {
		t.Fatalf("follow failed: %d", followRec.Code)
	}

	voteReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/"+statusID+"/polls/poll-1/vote", bytes.NewBufferString(`{"option_index":1}`))
	voteReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	voteRec := httptest.NewRecorder()
	srv.ServeHTTP(voteRec, voteReq)
	if voteRec.Code != http.StatusOK {
		t.Fatalf("poll vote failed: %d %s", voteRec.Code, voteRec.Body.String())
	}
	var voteOut statusinteractions.PollVoteResult
	_ = json.Unmarshal(voteRec.Body.Bytes(), &voteOut)
	if voteOut.SelectedIndex != 1 || len(voteOut.Counts) != 2 || voteOut.Counts[1] != 1 {
		t.Fatalf("unexpected vote result: %+v", voteOut)
	}

	// 4. Bob answers Question sticker -> saved & retrievable by Alice + hydrated in Bob's list
	ansReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/"+statusID+"/questions/q-1/answer", bytes.NewBufferString(`{"prompt":"Drop a song!","answer":"Kampala Nights"}`))
	ansReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	ansRec := httptest.NewRecorder()
	srv.ServeHTTP(ansRec, ansReq)
	if ansRec.Code != http.StatusCreated {
		t.Fatalf("question answer failed: %d %s", ansRec.Code, ansRec.Body.String())
	}

	listAnsReq := httptest.NewRequest(http.MethodGet, "/v1/statuses/"+statusID+"/questions/q-1/answers", nil)
	listAnsReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	listAnsRec := httptest.NewRecorder()
	srv.ServeHTTP(listAnsRec, listAnsReq)
	if listAnsRec.Code != http.StatusOK || !strings.Contains(listAnsRec.Body.String(), "Kampala Nights") {
		t.Fatalf("expected Alice to see saved answer, got %d %s", listAnsRec.Code, listAnsRec.Body.String())
	}

	bobViewReq := httptest.NewRequest(http.MethodGet, "/v1/users/"+alice.User.ID+"/statuses", nil)
	bobViewReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	bobViewRec := httptest.NewRecorder()
	srv.ServeHTTP(bobViewRec, bobViewReq)
	if bobViewRec.Code != http.StatusOK || !strings.Contains(bobViewRec.Body.String(), `"submitted_answer":"Kampala Nights"`) {
		t.Fatalf("expected hydrated submitted_answer in status list, got %d %s", bobViewRec.Code, bobViewRec.Body.String())
	}

	// 5. Alice creates a Bell & Bob votes on Bell poll -> GET /v1/me/bells returns poll_tallies
	bellReq := httptest.NewRequest(http.MethodPost, "/v1/bells", bytes.NewBufferString(`{"recipient_id":"`+bob.User.ID+`","kind":"request","target_id":"POLL","payload_value":"{}"}`))
	bellReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	bellRec := httptest.NewRecorder()
	srv.ServeHTTP(bellRec, bellReq)
	if bellRec.Code != http.StatusCreated {
		t.Fatalf("create bell failed: %d %s", bellRec.Code, bellRec.Body.String())
	}

	bellVoteReq := httptest.NewRequest(http.MethodPost, "/v1/bells/bell-poll-1/vote", bytes.NewBufferString(`{"poll_id":"lunch-poll","option_index":0,"allow_multi":false}`))
	bellVoteReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	bellVoteRec := httptest.NewRecorder()
	srv.ServeHTTP(bellVoteRec, bellVoteReq)
	if bellVoteRec.Code != http.StatusOK {
		t.Fatalf("bell poll vote failed: %d %s", bellVoteRec.Code, bellVoteRec.Body.String())
	}

	myBellsReq := httptest.NewRequest(http.MethodGet, "/v1/me/bells", nil)
	myBellsReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	myBellsRec := httptest.NewRecorder()
	srv.ServeHTTP(myBellsRec, myBellsReq)
	if myBellsRec.Code != http.StatusOK || !strings.Contains(myBellsRec.Body.String(), `"lunch-poll"`) {
		t.Fatalf("expected poll_tallies hydrated on GET /v1/me/bells, got %d %s", myBellsRec.Code, myBellsRec.Body.String())
	}
}
