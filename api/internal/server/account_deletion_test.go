package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/db"
	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/user/deletion"
	"billboard-backent/api/internal/user/profile"
)

type spyEmailSender struct {
	sent []platformemail.EmailMessage
}

func (s *spyEmailSender) SendEmail(_ context.Context, msg platformemail.EmailMessage) error {
	s.sent = append(s.sent, msg)
	return nil
}

func TestAccountDeletionWebAndAuthenticatedFlows(t *testing.T) {
	ctx := context.Background()
	users := profile.NewMemoryUserStore()
	otps := emailauth.NewMemoryEmailOTPStore()
	deletions := deletion.NewMemoryAccountDeletionStore()
	sender := &spyEmailSender{}
	tokens := session.NewJWTTokenManager("test-secret-key-at-least-32-chars!!", time.Hour, 24*time.Hour)

	alice, _, err := users.UpsertEmailUser(ctx, "alice@example.com", "Alice")
	if err != nil {
		t.Fatalf("seed alice: %v", err)
	}
	bob, _, err := users.UpsertPhoneUser(ctx, "+256700111222", "UG", "Bob")
	if err != nil {
		t.Fatalf("seed bob: %v", err)
	}

	router := BuildHTTPRouter(RouterDependencies{
		Config: config.Config{
			Port:                "8080",
			RequestTimeout:      10 * time.Second,
			GlobalRatePerMinute: 100,
			AuthRatePerMinute:   50,
			DevAllowMockEmail:   true,
		},
		Users:       users,
		EmailOTPs:   otps,
		Deletions:   deletions,
		EmailSender: sender,
		Tokens:      tokens,
	})

	postJSON := func(path string, body any, tok string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Unknown email gets crisp 404
	missRec := postJSON("/v1/public/account-deletion/send-code", map[string]string{"email": "nobody@example.com"}, "")
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown email, got %d (%s)", missRec.Code, missRec.Body.String())
	}

	// 2. Known email receives 6-digit OTP code
	sendRec := postJSON("/v1/public/account-deletion/send-code", map[string]string{"email": "alice@example.com"}, "")
	if sendRec.Code != http.StatusOK {
		t.Fatalf("expected 200 sending deletion code, got %d (%s)", sendRec.Code, sendRec.Body.String())
	}
	var sendPayload struct {
		Sent    bool   `json:"sent"`
		DevCode string `json:"dev_code"`
	}
	if err := json.Unmarshal(sendRec.Body.Bytes(), &sendPayload); err != nil || !sendPayload.Sent || len(sendPayload.DevCode) != 6 {
		t.Fatalf("unexpected send payload: %s", sendRec.Body.String())
	}

	// 3. Wrong code is rejected cleanly
	wrongRec := postJSON("/v1/public/account-deletion/confirm", map[string]string{
		"email": "alice@example.com",
		"code":  "000000",
	}, "")
	if wrongRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong code, got %d (%s)", wrongRec.Code, wrongRec.Body.String())
	}

	// 4. Correct code permanently removes Alice and emails receipt
	confirmRec := postJSON("/v1/public/account-deletion/confirm", map[string]string{
		"email":  "alice@example.com",
		"code":   sendPayload.DevCode,
		"reason": "Taking a break",
	}, "")
	if confirmRec.Code != http.StatusOK {
		t.Fatalf("expected 200 confirming deletion, got %d (%s)", confirmRec.Code, confirmRec.Body.String())
	}
	if _, err := users.GetUserByID(ctx, alice.ID); err != db.ErrNotFound {
		t.Fatalf("expected alice to be deleted, err=%v", err)
	}

	// 5. Phone / @username request logs verification ticket
	manualRec := postJSON("/v1/public/account-deletion/request", map[string]string{
		"identifier":    "@" + bob.Username,
		"contact_email": "bob-recovery@example.com",
		"reason":        "Phone lost",
	}, "")
	if manualRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for manual request, got %d (%s)", manualRec.Code, manualRec.Body.String())
	}

	// 6. Authenticated DELETE /v1/me removes Bob immediately
	bobToken, err := tokens.SignAccessToken(bob.ID, "sess-bob", "dev-bob")
	if err != nil {
		t.Fatalf("sign bob token: %v", err)
	}
	delReq := httptest.NewRequest(http.MethodDelete, "/v1/me", nil)
	delReq.Header.Set("Authorization", "Bearer "+bobToken)
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on DELETE /v1/me, got %d (%s)", delRec.Code, delRec.Body.String())
	}
	if _, err := users.GetUserByID(ctx, bob.ID); err != db.ErrNotFound {
		t.Fatalf("expected bob to be deleted, err=%v", err)
	}
}
