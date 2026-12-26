package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"billboard-backent/api/internal/model"
)

func signInTestUser(t *testing.T, srv http.Handler, mockToken string) model.AuthResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/google",
		bytes.NewBufferString(`{"id_token":"`+mockToken+`","device_id":"test-dev"}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sign in failed (%d): %s", rec.Code, rec.Body.String())
	}
	var resp model.AuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode auth response: %v", err)
	}
	return resp
}

func TestPerFieldProfileUpdates(t *testing.T) {
	srv := setupTestServer()
	a := signInTestUser(t, srv, "mock:alice@billboard.app:Alice")
	b := signInTestUser(t, srv, "mock:bob@billboard.app:Bob")

	patch := func(token, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, path, bytes.NewBufferString(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// Unauthenticated PATCH fails with 401.
	if rec := patch("", "/v1/me/country", `{"country_code":"UG"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// Invalid country code fails with 400.
	if rec := patch(a.Tokens.AccessToken, "/v1/me/country", `{"country_code":"UGA"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid country, got %d", rec.Code)
	}

	// Valid country update sets country_code and clears needs_country.
	rec := patch(a.Tokens.AccessToken, "/v1/me/country", `{"country_code":"ug"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on country patch, got %d: %s", rec.Code, rec.Body.String())
	}
	var countryResp struct {
		User         model.User `json:"user"`
		NeedsCountry bool       `json:"needs_country"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &countryResp)
	if countryResp.User.CountryCode != "UG" || countryResp.NeedsCountry {
		t.Fatalf("unexpected country response: %+v", countryResp)
	}

	// Display name, bio, location, avatar updates all succeed independently.
	if r := patch(a.Tokens.AccessToken, "/v1/me/display-name", `{"display_name":"Alice K."}`); r.Code != http.StatusOK {
		t.Fatalf("display-name failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(a.Tokens.AccessToken, "/v1/me/bio", `{"bio":"Kampala vibes"}`); r.Code != http.StatusOK {
		t.Fatalf("bio failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(a.Tokens.AccessToken, "/v1/me/location", `{"location_label":"Kampala, Uganda"}`); r.Code != http.StatusOK {
		t.Fatalf("location failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(a.Tokens.AccessToken, "/v1/me/avatar", `{"avatar_url":"https://cdn.example.com/a.jpg"}`); r.Code != http.StatusOK {
		t.Fatalf("avatar failed: %d %s", r.Code, r.Body.String())
	}

	// Username update works, and duplicate username returns 409 Conflict.
	if r := patch(a.Tokens.AccessToken, "/v1/me/username", `{"username":"@alice.k"}`); r.Code != http.StatusOK {
		t.Fatalf("username update failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(b.Tokens.AccessToken, "/v1/me/username", `{"username":"alice.k"}`); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 on taken username, got %d: %s", r.Code, r.Body.String())
	}
}
