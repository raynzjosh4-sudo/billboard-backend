package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/user/profile"
)

func signInMockUser(t *testing.T, srv http.Handler, mockToken string) session.AuthResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/google",
		bytes.NewBufferString(`{"id_token":"`+mockToken+`","device_id":"test-dev"}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sign in failed (%d): %s", rec.Code, rec.Body.String())
	}
	var resp session.AuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode auth response: %v", err)
	}
	return resp
}

func TestPerFieldProfileEndpoints(t *testing.T) {
	srv := buildTestRouter(nil)
	alice := signInMockUser(t, srv, "mock:alice@billboard.app:Alice")
	bob := signInMockUser(t, srv, "mock:bob@billboard.app:Bob")

	patch := func(token, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, path, bytes.NewBufferString(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	if r := patch("", "/v1/me/country", `{"country_code":"UG"}`); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", r.Code)
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/country", `{"country_code":"256","extra":true}`); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown field, got %d", r.Code)
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/country", `{"country_code":"UG"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-numeric country code, got %d", r.Code)
	}

	countryRec := patch(alice.Tokens.AccessToken, "/v1/me/country", `{"country_code":"+256"}`)
	if countryRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on country update, got %d: %s", countryRec.Code, countryRec.Body.String())
	}
	var countryResp struct {
		User         profile.User `json:"user"`
		NeedsCountry bool         `json:"needs_country"`
	}
	_ = json.Unmarshal(countryRec.Body.Bytes(), &countryResp)
	if countryResp.User.CountryCode != "256" || countryResp.NeedsCountry {
		t.Fatalf("unexpected country response: %+v", countryResp)
	}

	if r := patch(alice.Tokens.AccessToken, "/v1/me/display-name", `{"display_name":"Alice K."}`); r.Code != http.StatusOK {
		t.Fatalf("display-name failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/bio", `{"bio":"Kampala vibes"}`); r.Code != http.StatusOK {
		t.Fatalf("bio failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/location", `{"location_label":"Kampala, Uganda"}`); r.Code != http.StatusOK {
		t.Fatalf("location failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/avatar", `{"avatar_url":"javascript:alert(1)"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-https avatar URL, got %d", r.Code)
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/avatar", `{"avatar_url":"https://cdn.example.com/a.jpg"}`); r.Code != http.StatusOK {
		t.Fatalf("avatar failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/username", `{"username":"@alice.k"}`); r.Code != http.StatusOK {
		t.Fatalf("username failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(bob.Tokens.AccessToken, "/v1/me/username", `{"username":"alice.k"}`); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 on taken username, got %d: %s", r.Code, r.Body.String())
	}
}
