package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAudienceListsAndSyncedContactsMatchesEndpoints(t *testing.T) {
	srv := buildTestRouter(nil)
	alice := signInMockUser(t, srv, "mock:alice.audience@billboard.app:Alice")
	bob := signInMockUser(t, srv, "mock:bob.audience@billboard.app:Bob")
	carol := signInMockUser(t, srv, "mock:carol.audience@billboard.app:Carol")

	// Empty synced contact matches endpoint succeeds cleanly.
	matchesReq := httptest.NewRequest(http.MethodGet, "/v1/contacts/matches", nil)
	matchesReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	matchesRec := httptest.NewRecorder()
	srv.ServeHTTP(matchesRec, matchesReq)
	if matchesRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /v1/contacts/matches, got %d: %s", matchesRec.Code, matchesRec.Body.String())
	}

	// Update excluded users (self and duplicate IDs must be stripped).
	exReq := httptest.NewRequest(
		http.MethodPut,
		"/v1/me/privacy/exclusions",
		bytes.NewBufferString(`{"user_ids":["`+alice.User.ID+`","`+bob.User.ID+`","`+bob.User.ID+`"]}`),
	)
	exReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	exRec := httptest.NewRecorder()
	srv.ServeHTTP(exRec, exReq)
	if exRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on PUT exclusions, got %d: %s", exRec.Code, exRec.Body.String())
	}

	// Update close friends list.
	cfReq := httptest.NewRequest(
		http.MethodPut,
		"/v1/me/privacy/close-friends",
		bytes.NewBufferString(`{"user_ids":["`+carol.User.ID+`"]}`),
	)
	cfReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	cfRec := httptest.NewRecorder()
	srv.ServeHTTP(cfRec, cfReq)
	if cfRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on PUT close-friends, got %d: %s", cfRec.Code, cfRec.Body.String())
	}

	// Verify both lists read back cleanly.
	listReq := httptest.NewRequest(http.MethodGet, "/v1/me/privacy/audience-lists", nil)
	listReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET audience-lists, got %d: %s", listRec.Code, listRec.Body.String())
	}
	var parsed struct {
		ExcludedIDs    []string `json:"excluded_ids"`
		CloseFriendIDs []string `json:"close_friend_ids"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("decode audience-lists: %v", err)
	}
	if len(parsed.ExcludedIDs) != 1 || parsed.ExcludedIDs[0] != bob.User.ID {
		t.Fatalf("unexpected excluded_ids: %+v", parsed.ExcludedIDs)
	}
	if len(parsed.CloseFriendIDs) != 1 || parsed.CloseFriendIDs[0] != carol.User.ID {
		t.Fatalf("unexpected close_friend_ids: %+v", parsed.CloseFriendIDs)
	}
}
