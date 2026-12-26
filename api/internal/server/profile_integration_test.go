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
	// Avatar URL must belong to caller's R2 prefix (blocks foreign or another user's URL).
	if r := patch(alice.Tokens.AccessToken, "/v1/me/avatar", `{"avatar_url":"javascript:alert(1)"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-https avatar URL, got %d", r.Code)
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/avatar", `{"avatar_url":"https://evil.example.com/tracker.jpg"}`); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign avatar URL, got %d: %s", r.Code, r.Body.String())
	}
	ownedAvatar := "https://media.billboard.app/avatars/" + alice.User.ID + "/abc-123/high.webp?w=960&h=720"
	if r := patch(alice.Tokens.AccessToken, "/v1/me/avatar", `{"avatar_url":"`+ownedAvatar+`"}`); r.Code != http.StatusOK {
		t.Fatalf("avatar failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(bob.Tokens.AccessToken, "/v1/me/avatar", `{"avatar_url":"`+ownedAvatar+`"}`); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when Bob tries to claim Alice's avatar URL, got %d", r.Code)
	}
	if r := patch(alice.Tokens.AccessToken, "/v1/me/username", `{"username":"@alice.k"}`); r.Code != http.StatusOK {
		t.Fatalf("username failed: %d %s", r.Code, r.Body.String())
	}
	if r := patch(bob.Tokens.AccessToken, "/v1/me/username", `{"username":"alice.k"}`); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 on taken username, got %d: %s", r.Code, r.Body.String())
	}

	// Avatar 3-tier presigned upload validates MIME type & per-tier sizes and signs R2 PUT URLs.
	badMimeReq := httptest.NewRequest(http.MethodPost, "/v1/me/avatar/upload-url",
		bytes.NewBufferString(`{"content_type":"application/pdf","thumb_bytes":4000,"medium_bytes":25000,"high_bytes":90000}`))
	badMimeReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	badMimeRec := httptest.NewRecorder()
	srv.ServeHTTP(badMimeRec, badMimeReq)
	if badMimeRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid avatar mime, got %d", badMimeRec.Code)
	}

	oversizeThumbReq := httptest.NewRequest(http.MethodPost, "/v1/me/avatar/upload-url",
		bytes.NewBufferString(`{"content_type":"image/webp","thumb_bytes":200000,"medium_bytes":25000,"high_bytes":90000}`))
	oversizeThumbReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	oversizeThumbRec := httptest.NewRecorder()
	srv.ServeHTTP(oversizeThumbRec, oversizeThumbReq)
	if oversizeThumbRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for oversized thumb variant, got %d", oversizeThumbRec.Code)
	}

	uploadReq := httptest.NewRequest(http.MethodPost, "/v1/me/avatar/upload-url",
		bytes.NewBufferString(`{"content_type":"image/webp","thumb_bytes":6000,"medium_bytes":32000,"high_bytes":110000,"width":960,"height":720}`))
	uploadReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	uploadRec := httptest.NewRecorder()
	srv.ServeHTTP(uploadRec, uploadReq)
	if uploadRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on avatar upload-url, got %d: %s", uploadRec.Code, uploadRec.Body.String())
	}
	var uploadResp struct {
		AvatarURL string `json:"avatar_url"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Thumb     struct {
			UploadURL string `json:"upload_url"`
		} `json:"thumb"`
		Medium struct {
			UploadURL string `json:"upload_url"`
		} `json:"medium"`
		High struct {
			UploadURL string `json:"upload_url"`
		} `json:"high"`
	}
	_ = json.Unmarshal(uploadRec.Body.Bytes(), &uploadResp)
	if uploadResp.AvatarURL == "" || uploadResp.Width != 960 || uploadResp.Height != 720 ||
		uploadResp.Thumb.UploadURL == "" || uploadResp.Medium.UploadURL == "" || uploadResp.High.UploadURL == "" {
		t.Fatalf("incomplete 3-tier upload-url response: %+v", uploadResp)
	}

	// Returning Google sign-in must NOT overwrite the user's chosen avatar.
	reLogin := signInMockUser(t, srv, "mock:alice@billboard.app:Alice")
	if reLogin.User.AvatarURL != ownedAvatar {
		t.Fatalf("expected custom avatar preserved across Google re-login, got %q", reLogin.User.AvatarURL)
	}
}
