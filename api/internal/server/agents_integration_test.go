package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"billboard-backent/api/internal/agents"
	"billboard-backent/api/internal/auth/google"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/config"
	statuscomments "billboard-backent/api/internal/status/comments"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
)

type stubLLMGenerator struct {
	calls atomic.Int32
}

func (s *stubLLMGenerator) IsConfigured() bool { return true }

func (s *stubLLMGenerator) GenerateText(_ context.Context, _ string, _ string, _ int) (string, error) {
	s.calls.Add(1)
	return "Kampala evenings always hit different when the breeze kicks in!", nil
}

func TestAgentSimulationTickAndGuardrails(t *testing.T) {
	ctx := context.Background()
	agentStore := agents.NewMemoryAgentStore()
	agentStore.SetConfig(agents.AgentConfig{
		SimulationEnabled: true,
		TargetPopulation:  3,
		QuotaMode:         "total_real",
		MaxLLMCallsPerDay: 5,
		MaxBotThreadDepth: 2,
	})

	bot1ID := "00000000-0000-0000-0000-000000000101"
	bot2ID := "00000000-0000-0000-0000-000000000102"
	bot3ID := "00000000-0000-0000-0000-000000000103"
	realID := "00000000-0000-0000-0000-000000000901"

	agentStore.RegisterRealUser(realID)
	for idx, bid := range []string{bot1ID, bot2ID, bot3ID} {
		agentStore.RegisterPersona(agents.AgentPersona{
			UserID:          bid,
			SlotOrder:       idx + 1,
			Username:        "creator_" + string(rune('a'+idx)),
			DisplayName:     "Creator " + string(rune('A'+idx)),
			LocationLabel:   "Kampala",
			ActivityTier:    agents.TierCreator,
			Topics:          []string{"music", "lifestyle"},
			TonePrompt:      "Warm and friendly local creator.",
			ActiveStartHour: 0,
			ActiveEndHour:   23,
		})
	}

	userStore := profile.NewMemoryUserStore()
	statusStore := statusmodel.NewMemoryStatusStore()
	commentStore := statuscomments.NewMemoryCommentStore()
	notifStore := notifications.NewMemoryNotificationStore()
	llmStub := &stubLLMGenerator{}

	const internalSecret = "super-secret-scheduler-token-123"
	tokens := session.NewJWTTokenManager("test-secret-key-at-least-32-chars!!", time.Hour, 24*time.Hour)

	router := BuildHTTPRouter(RouterDependencies{
		Config: config.Config{
			Port:                "8080",
			InternalSecret:      internalSecret,
			DevAllowMockGoogle:  true,
			RequestTimeout:      10 * time.Second,
			GlobalRatePerMinute: 200,
			AuthRatePerMinute:   100,
		},
		Users:          userStore,
		Sessions:       session.NewMemorySessionStore(),
		Statuses:       statusStore,
		Comments:       commentStore,
		Notifications:  notifStore,
		AgentStore:     agentStore,
		AgentLLM:       llmStub,
		Tokens:         tokens,
		GoogleVerifier: google.NewGoogleTokenVerifier("", true),
	})

	// 1. Unauthorized scheduler call must fail with 401.
	unauthReq := httptest.NewRequest(http.MethodPost, "/internal/agents/tick", nil)
	unauthRec := httptest.NewRecorder()
	router.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing internal secret, got %d", unauthRec.Code)
	}

	// 2. Seed one post_status job for bot1 and verify tick executes it and increments LLM usage.
	_ = agentStore.EnqueueJob(ctx, agents.EnqueueJobInput{
		JobType:  agents.JobPostStatus,
		ActorID:  bot1ID,
		RunAfter: time.Now().UTC().Add(-time.Second),
	})

	tickReq := httptest.NewRequest(http.MethodPost, "/internal/agents/tick?sync=true", nil)
	tickReq.Header.Set("X-Internal-Secret", internalSecret)
	tickRec := httptest.NewRecorder()
	router.ServeHTTP(tickRec, tickReq)
	if tickRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from agent tick, got %d: %s", tickRec.Code, tickRec.Body.String())
	}

	var tickResp struct {
		OK            bool                   `json:"ok"`
		Executed      int                    `json:"executed"`
		LLMCallsToday int                    `json:"llm_calls_today"`
		Pool          agents.AgentPoolStats  `json:"pool"`
	}
	if err := json.Unmarshal(tickRec.Body.Bytes(), &tickResp); err != nil {
		t.Fatalf("decode tick response: %v", err)
	}
	if !tickResp.OK || tickResp.Executed < 1 || tickResp.LLMCallsToday < 1 {
		t.Fatalf("unexpected tick response: %+v", tickResp)
	}
	if tickResp.Pool.RealUsers != 1 || tickResp.Pool.ActiveAgents != 2 || tickResp.Pool.RetiredAgents != 1 {
		t.Fatalf("expected 1 real user -> 2 active / 1 retired bots, got %+v", tickResp.Pool)
	}

	botStatuses, err := statusStore.ListActiveStatusesByUser(ctx, bot1ID, false, 10)
	if err != nil || len(botStatuses) != 1 {
		t.Fatalf("expected 1 status posted by bot1, got len=%d err=%v", len(botStatuses), err)
	}
	statusID := botStatuses[0].ID

	// 3. Zero-LLM reaction job creates view/reaction without burning LLM budget.
	llmBefore := tickResp.LLMCallsToday
	_ = agentStore.EnqueueJob(ctx, agents.EnqueueJobInput{
		JobType:        agents.JobReactView,
		ActorID:        bot2ID,
		TargetUserID:   &bot1ID,
		TargetStatusID: &statusID,
		RunAfter:       time.Now().UTC().Add(-time.Second),
	})
	tickReq2 := httptest.NewRequest(http.MethodPost, "/internal/agents/tick", nil)
	tickReq2.Header.Set("Authorization", "Bearer "+internalSecret)
	tickRec2 := httptest.NewRecorder()
	router.ServeHTTP(tickRec2, tickReq2)
	if tickRec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on bearer tick, got %d", tickRec2.Code)
	}
	var tickResp2 struct {
		LLMCallsToday int `json:"llm_calls_today"`
	}
	_ = json.Unmarshal(tickRec2.Body.Bytes(), &tickResp2)
	if tickResp2.LLMCallsToday != llmBefore {
		t.Fatalf("expected zero-LLM reaction to keep llm_calls_today=%d, got %d", llmBefore, tickResp2.LLMCallsToday)
	}

	// 4. Real user commenting on bot status schedules an automatic reply job from bot1.
	realToken, _ := tokens.SignAccessToken(realID, "sess-real", "dev-real")
	commentBody := bytes.NewBufferString(`{"body":"Which spot in Kampala did you visit?"}`)
	cmtReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/"+statusID+"/comments", commentBody)
	cmtReq.Header.Set("Authorization", "Bearer "+realToken)
	cmtReq.Header.Set("Content-Type", "application/json")
	cmtRec := httptest.NewRecorder()
	router.ServeHTTP(cmtRec, cmtReq)
	if cmtRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 comment created, got %d: %s", cmtRec.Code, cmtRec.Body.String())
	}

	deadline := time.Now().Add(2 * time.Second)
	foundReplyJob := false
	for time.Now().Before(deadline) {
		for _, jb := range agentStore.ListJobs() {
			if jb.JobType == agents.JobReplyComment && jb.ActorID == bot1ID && jb.TargetUserID != nil && *jb.TargetUserID == realID {
				foundReplyJob = true
				break
			}
		}
		if foundReplyJob {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !foundReplyJob {
		t.Fatalf("expected real-user comment to enqueue reply_comment job for bot1")
	}

	// 5. Real user signup via Google triggers 1-for-1 simulation pool shrink.
	googleBody := bytes.NewBufferString(`{"id_token":"mock:newreal@example.com:New Real User","device_id":"dev-new"}`)
	gReq := httptest.NewRequest(http.MethodPost, "/v1/auth/google", googleBody)
	gReq.Header.Set("Content-Type", "application/json")
	gRec := httptest.NewRecorder()
	router.ServeHTTP(gRec, gReq)
	if gRec.Code != http.StatusOK {
		t.Fatalf("expected 200 google signup, got %d: %s", gRec.Code, gRec.Body.String())
	}
	var authResp session.AuthResponse
	_ = json.Unmarshal(gRec.Body.Bytes(), &authResp)
	agentStore.RegisterRealUser(authResp.User.ID)

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		stats, _ := agentStore.SyncAgentPool(ctx)
		if stats.ActiveAgents == 1 && stats.RetiredAgents == 2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	stats, _ := agentStore.SyncAgentPool(ctx)
	t.Fatalf("expected 1-for-1 scaling to shrink active agents to 1, got %+v", stats)
}
