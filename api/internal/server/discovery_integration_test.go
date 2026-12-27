package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"billboard-backent/api/internal/contacts"
)

func TestContactsSocialAndFeedEndpoints(t *testing.T) {
	srv := buildTestRouter(nil)
	alice := signInMockUser(t, srv, "mock:alice.feed@billboard.app:Alice")
	bob := signInMockUser(t, srv, "mock:bob.feed@billboard.app:Bob")

	// Hashed contact sync rejects malformed hashes silently and returns 200.
	phoneHash := contacts.HashNormalizedPhone("+256 772 123 456")
	syncReq := httptest.NewRequest(http.MethodPost, "/v1/contacts/sync",
		bytes.NewBufferString(`{"hashes":[{"hash":"`+phoneHash+`","kind":"phone"},{"hash":"not-a-hash","kind":"phone"}]}`))
	syncReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	syncRec := httptest.NewRecorder()
	srv.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on contact sync, got %d: %s", syncRec.Code, syncRec.Body.String())
	}

	// Self-follow rejected with 400.
	selfFollow := httptest.NewRequest(http.MethodPost, "/v1/users/"+alice.User.ID+"/follow", nil)
	selfFollow.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	selfFollowRec := httptest.NewRecorder()
	srv.ServeHTTP(selfFollowRec, selfFollow)
	if selfFollowRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on self-follow, got %d", selfFollowRec.Code)
	}

	// Alice follows Bob.
	followReq := httptest.NewRequest(http.MethodPost, "/v1/users/"+bob.User.ID+"/follow", nil)
	followReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	followRec := httptest.NewRecorder()
	srv.ServeHTTP(followRec, followReq)
	if followRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on follow, got %d: %s", followRec.Code, followRec.Body.String())
	}

	// Optional interests update.
	intReq := httptest.NewRequest(http.MethodPatch, "/v1/me/interests",
		bytes.NewBufferString(`{"interests":["Music","Comedy","music"]}`))
	intReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	intRec := httptest.NewRecorder()
	srv.ServeHTTP(intRec, intReq)
	if intRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on interests update, got %d: %s", intRec.Code, intRec.Body.String())
	}

	// Feed endpoint validates tab parameter.
	badTab := httptest.NewRequest(http.MethodGet, "/v1/statuses/feed?tab=invalid", nil)
	badTab.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	badTabRec := httptest.NewRecorder()
	srv.ServeHTTP(badTabRec, badTab)
	if badTabRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid feed tab, got %d", badTabRec.Code)
	}

	feedReq := httptest.NewRequest(http.MethodGet, "/v1/statuses/feed?tab=for_you", nil)
	feedReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	feedRec := httptest.NewRecorder()
	srv.ServeHTTP(feedRec, feedReq)
	if feedRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on statuses feed, got %d: %s", feedRec.Code, feedRec.Body.String())
	}

	// Signal recording validates action.
	badSig := httptest.NewRequest(http.MethodPost, "/v1/statuses/st-1/signal",
		bytes.NewBufferString(`{"action":"hack_views"}`))
	badSig.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	badSigRec := httptest.NewRecorder()
	srv.ServeHTTP(badSigRec, badSig)
	if badSigRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid signal action, got %d", badSigRec.Code)
	}
	goodSig := httptest.NewRequest(http.MethodPost, "/v1/statuses/st-1/signal",
		bytes.NewBufferString(`{"action":"complete"}`))
	goodSig.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	goodSigRec := httptest.NewRecorder()
	srv.ServeHTTP(goodSigRec, goodSig)
	if goodSigRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid signal, got %d: %s", goodSigRec.Code, goodSigRec.Body.String())
	}
}
