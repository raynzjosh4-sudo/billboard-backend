package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/google"
	phoneauth "billboard-backent/api/internal/auth/phone"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/storage"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
)

func buildProductionFeaturesTestRouter(sender *fakeEmailSender, notifStore notifications.NotificationStore) http.Handler {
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
	return BuildHTTPRouter(RouterDependencies{
		Config:         cfg,
		Users:          profile.NewMemoryUserStore(),
		Sessions:       session.NewMemorySessionStore(),
		Statuses:       statusmodel.NewMemoryStatusStore(),
		Notifications:  notifStore,
		EmailOTPs:      emailauth.NewMemoryEmailOTPStore(),
		PhoneOTPs:      phoneauth.NewMemoryPhoneOTPStore(),
		Tokens:         session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL),
		GoogleVerifier: google.NewGoogleTokenVerifier("", true),
		EmailSender:    sender,
		R2Presigner:    storage.NewR2Presigner("acct", "key", "secret", "billboard-media", "https://media.billboard.app"),
	})
}

func TestPrivacySettingsLoginAlertsSessionsAccountDataAndNotifDeletion(t *testing.T) {
	sender := &fakeEmailSender{}
	notifStore := notifications.NewMemoryNotificationStore()
	srv := buildProductionFeaturesTestRouter(sender, notifStore)

	// 1. First Google sign-in creates account (no login alert for brand-new user).
	signIn1 := httptest.NewRequest(
		http.MethodPost,
		"/v1/auth/google",
		bytes.NewBufferString(`{"id_token":"mock:alerts@billboard.app:Alert Tester","device_id":"dev-1","device_name":"Pixel 9 Pro"}`),
	)
	signIn1.Header.Set("X-Forwarded-For", "197.157.1.2")
	rec1 := httptest.NewRecorder()
	srv.ServeHTTP(rec1, signIn1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on first sign-in, got %d: %s", rec1.Code, rec1.Body.String())
	}
	var auth1 session.AuthResponse
	_ = json.Unmarshal(rec1.Body.Bytes(), &auth1)

	// 2. Returning Google sign-in from second device triggers email + login_alert notification.
	signIn2 := httptest.NewRequest(
		http.MethodPost,
		"/v1/auth/google",
		bytes.NewBufferString(`{"id_token":"mock:alerts@billboard.app:Alert Tester","device_id":"dev-2","device_name":"Galaxy S24"}`),
	)
	signIn2.Header.Set("X-Forwarded-For", "41.210.10.5")
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, signIn2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on second sign-in, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var auth2 session.AuthResponse
	_ = json.Unmarshal(rec2.Body.Bytes(), &auth2)

	sent := sender.waitCount(1)
	if len(sent) < 1 {
		t.Fatalf("expected login alert email to be sent on returning login")
	}

	// Poll /v1/me/notifications until async login_alert arrives, then test DELETE one & clear all.
	var notifID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		nReq := httptest.NewRequest(http.MethodGet, "/v1/me/notifications", nil)
		nReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
		nRec := httptest.NewRecorder()
		srv.ServeHTTP(nRec, nReq)
		if nRec.Code == http.StatusOK {
			var payload struct {
				Notifications []notifications.Notification `json:"notifications"`
			}
			_ = json.Unmarshal(nRec.Body.Bytes(), &payload)
			if len(payload.Notifications) > 0 {
				notifID = payload.Notifications[0].ID
				if payload.Notifications[0].Type != "login_alert" {
					t.Fatalf("expected login_alert notification type, got %s", payload.Notifications[0].Type)
				}
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if notifID == "" {
		t.Fatal("expected async login_alert notification in /v1/me/notifications")
	}

	delReq := httptest.NewRequest(http.MethodDelete, "/v1/me/notifications/"+notifID, nil)
	delReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting notification, got %d: %s", delRec.Code, delRec.Body.String())
	}

	// Re-emit via ClearAll check
	clearReq := httptest.NewRequest(http.MethodDelete, "/v1/me/notifications", nil)
	clearReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
	clearRec := httptest.NewRecorder()
	srv.ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("expected 200 clearing notifications, got %d: %s", clearRec.Code, clearRec.Body.String())
	}

	// 3. Privacy settings update + persistence on /v1/me.
	privReq := httptest.NewRequest(
		http.MethodPatch,
		"/v1/me/privacy",
		bytes.NewBufferString(`{"is_public":false,"default_audience":"close_friends","allow_comments":false,"allow_reactions":true,"show_location":false}`),
	)
	privReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
	privRec := httptest.NewRecorder()
	srv.ServeHTTP(privRec, privReq)
	if privRec.Code != http.StatusOK {
		t.Fatalf("expected 200 updating privacy, got %d: %s", privRec.Code, privRec.Body.String())
	}
	var privResp struct {
		User profile.User `json:"user"`
	}
	_ = json.Unmarshal(privRec.Body.Bytes(), &privResp)
	if privResp.User.IsPublic || privResp.User.DefaultAudience != "close_friends" || privResp.User.AllowComments || privResp.User.ShowLocation {
		t.Fatalf("privacy fields not persisted accurately: %+v", privResp.User)
	}

	// 4. Disable login alerts and verify /v1/me/sessions lists 2 active devices + revokes other.
	laReq := httptest.NewRequest(http.MethodPatch, "/v1/me/security/login-alerts", bytes.NewBufferString(`{"enabled":false}`))
	laReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
	laRec := httptest.NewRecorder()
	srv.ServeHTTP(laRec, laReq)
	if laRec.Code != http.StatusOK {
		t.Fatalf("expected 200 toggling login alerts, got %d: %s", laRec.Code, laRec.Body.String())
	}

	sessReq := httptest.NewRequest(http.MethodGet, "/v1/me/sessions", nil)
	sessReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
	sessRec := httptest.NewRecorder()
	srv.ServeHTTP(sessRec, sessReq)
	if sessRec.Code != http.StatusOK {
		t.Fatalf("expected 200 listing sessions, got %d: %s", sessRec.Code, sessRec.Body.String())
	}
	var sessResp struct {
		Sessions []session.SessionInfo `json:"sessions"`
	}
	_ = json.Unmarshal(sessRec.Body.Bytes(), &sessResp)
	if len(sessResp.Sessions) != 2 {
		t.Fatalf("expected 2 active sessions, got %d", len(sessResp.Sessions))
	}

	revokeOthersReq := httptest.NewRequest(http.MethodPost, "/v1/me/sessions/revoke-others", nil)
	revokeOthersReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
	revokeOthersRec := httptest.NewRecorder()
	srv.ServeHTTP(revokeOthersRec, revokeOthersReq)
	if revokeOthersRec.Code != http.StatusOK {
		t.Fatalf("expected 200 revoking other sessions, got %d", revokeOthersRec.Code)
	}

	// 5. Account data export & presence heartbeat.
	exportReq := httptest.NewRequest(http.MethodGet, "/v1/me/account-data", nil)
	exportReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
	exportRec := httptest.NewRecorder()
	srv.ServeHTTP(exportRec, exportReq)
	if exportRec.Code != http.StatusOK {
		t.Fatalf("expected 200 exporting account data, got %d: %s", exportRec.Code, exportRec.Body.String())
	}

	presReq := httptest.NewRequest(http.MethodPost, "/v1/me/presence", nil)
	presReq.Header.Set("Authorization", "Bearer "+auth2.Tokens.AccessToken)
	presRec := httptest.NewRecorder()
	srv.ServeHTTP(presRec, presReq)
	if presRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on presence heartbeat, got %d: %s", presRec.Code, presRec.Body.String())
	}
}

func TestStatusSavePermissionAndNotification(t *testing.T) {
	sender := &fakeEmailSender{}
	notifStore := notifications.NewMemoryNotificationStore()
	srv := buildProductionFeaturesTestRouter(sender, notifStore)

	signInOwner := httptest.NewRequest(
		http.MethodPost,
		"/v1/auth/google",
		bytes.NewBufferString(`{"id_token":"mock:owner@billboard.app:Owner","device_id":"dev-o"}`),
	)
	recOwner := httptest.NewRecorder()
	srv.ServeHTTP(recOwner, signInOwner)
	var ownerAuth session.AuthResponse
	_ = json.Unmarshal(recOwner.Body.Bytes(), &ownerAuth)

	signInViewer := httptest.NewRequest(
		http.MethodPost,
		"/v1/auth/google",
		bytes.NewBufferString(`{"id_token":"mock:viewer@billboard.app:Viewer","device_id":"dev-v"}`),
	)
	recViewer := httptest.NewRecorder()
	srv.ServeHTTP(recViewer, signInViewer)
	var viewerAuth session.AuthResponse
	_ = json.Unmarshal(recViewer.Body.Bytes(), &viewerAuth)

	// Owner creates a status.
	stReq := httptest.NewRequest(
		http.MethodPost,
		"/v1/statuses",
		bytes.NewBufferString(`{"kind":"text","caption":"Hello world","audience":"public","dominant_color":"#1877F2","meta_json":{"bg_color":"#1877F2"}}`),
	)
	stReq.Header.Set("Authorization", "Bearer "+ownerAuth.Tokens.AccessToken)
	stRec := httptest.NewRecorder()
	srv.ServeHTTP(stRec, stReq)
	if stRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating status, got %d: %s", stRec.Code, stRec.Body.String())
	}
	var stResp struct {
		Status statusmodel.Status `json:"status"`
	}
	_ = json.Unmarshal(stRec.Body.Bytes(), &stResp)

	// 1. Invalid save_audience returns 400.
	badPriv := httptest.NewRequest(
		http.MethodPatch,
		"/v1/me/privacy",
		bytes.NewBufferString(`{"save_audience":"invalid_mode"}`),
	)
	badPriv.Header.Set("Authorization", "Bearer "+ownerAuth.Tokens.AccessToken)
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badPriv)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid save_audience, got %d", badRec.Code)
	}

	// 2. Owner sets save_audience=nobody & allow_sharing=false; viewer sees can_save=false, allow_sharing=false, save signal returns 403.
	nobodyReq := httptest.NewRequest(
		http.MethodPatch,
		"/v1/me/privacy",
		bytes.NewBufferString(`{"save_audience":"nobody","allow_sharing":false}`),
	)
	nobodyReq.Header.Set("Authorization", "Bearer "+ownerAuth.Tokens.AccessToken)
	srv.ServeHTTP(httptest.NewRecorder(), nobodyReq)

	listReq := httptest.NewRequest(http.MethodGet, "/v1/users/"+ownerAuth.User.ID+"/statuses", nil)
	listReq.Header.Set("Authorization", "Bearer "+viewerAuth.Tokens.AccessToken)
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	var listResp struct {
		Statuses []statusmodel.Status `json:"statuses"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listResp)
	if len(listResp.Statuses) != 1 || listResp.Statuses[0].CanSave || listResp.Statuses[0].SaveAudience != "nobody" || listResp.Statuses[0].AllowSharing {
		t.Fatalf("expected can_save=false, allow_sharing=false & save_audience=nobody, got %+v", listResp.Statuses)
	}

	saveDenied := httptest.NewRequest(
		http.MethodPost,
		"/v1/statuses/"+stResp.Status.ID+"/signal",
		bytes.NewBufferString(`{"action":"save"}`),
	)
	saveDenied.Header.Set("Authorization", "Bearer "+viewerAuth.Tokens.AccessToken)
	saveDeniedRec := httptest.NewRecorder()
	srv.ServeHTTP(saveDeniedRec, saveDenied)
	if saveDeniedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when save_audience=nobody, got %d: %s", saveDeniedRec.Code, saveDeniedRec.Body.String())
	}

	// 3. Owner sets save_audience=followers, viewer follows owner -> save succeeds & emits status_save notification.
	followersReq := httptest.NewRequest(
		http.MethodPatch,
		"/v1/me/privacy",
		bytes.NewBufferString(`{"save_audience":"followers"}`),
	)
	followersReq.Header.Set("Authorization", "Bearer "+ownerAuth.Tokens.AccessToken)
	srv.ServeHTTP(httptest.NewRecorder(), followersReq)

	followReq := httptest.NewRequest(http.MethodPost, "/v1/users/"+ownerAuth.User.ID+"/follow", nil)
	followReq.Header.Set("Authorization", "Bearer "+viewerAuth.Tokens.AccessToken)
	srv.ServeHTTP(httptest.NewRecorder(), followReq)

	saveAllowed := httptest.NewRequest(
		http.MethodPost,
		"/v1/statuses/"+stResp.Status.ID+"/signal",
		bytes.NewBufferString(`{"action":"save"}`),
	)
	saveAllowed.Header.Set("Authorization", "Bearer "+viewerAuth.Tokens.AccessToken)
	saveAllowedRec := httptest.NewRecorder()
	srv.ServeHTTP(saveAllowedRec, saveAllowed)
	if saveAllowedRec.Code != http.StatusOK {
		t.Fatalf("expected 200 saving status for follower, got %d: %s", saveAllowedRec.Code, saveAllowedRec.Body.String())
	}

	ownerNotifs := httptest.NewRequest(http.MethodGet, "/v1/me/notifications", nil)
	ownerNotifs.Header.Set("Authorization", "Bearer "+ownerAuth.Tokens.AccessToken)
	ownerNotifsRec := httptest.NewRecorder()
	srv.ServeHTTP(ownerNotifsRec, ownerNotifs)
	var notifResp struct {
		Notifications []notifications.Notification `json:"notifications"`
	}
	_ = json.Unmarshal(ownerNotifsRec.Body.Bytes(), &notifResp)
	foundSave := false
	for _, n := range notifResp.Notifications {
		if n.Type == "status_save" && n.StatusID == stResp.Status.ID && n.ActorID == viewerAuth.User.ID {
			foundSave = true
			break
		}
	}
	if !foundSave {
		t.Fatalf("expected status_save notification for owner, got %+v", notifResp.Notifications)
	}
}
