package agents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPTextLLMClientGeminiAuthHeader(t *testing.T) {
	var gotHeaderKey, gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaderKey = r.Header.Get("x-goog-api-key")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"Kampala vibes tonight!"}]}}]}`))
	}))
	defer srv.Close()

	client := NewHTTPTextLLMClient("", "AQ.test-auth-key-123", "")
	client.geminiBaseURL = srv.URL
	text, err := client.GenerateText(context.Background(), "sys", "usr", 60)
	if err != nil {
		t.Fatalf("expected gemini call success, got %v", err)
	}
	if text != "Kampala vibes tonight!" {
		t.Fatalf("unexpected text %q", text)
	}
	if gotHeaderKey != "AQ.test-auth-key-123" || gotQuery != "" {
		t.Fatalf("expected key only in x-goog-api-key header, got header=%q query=%q", gotHeaderKey, gotQuery)
	}
	if gotPath != "/v1beta/models/gemini-3.5-flash-lite:generateContent" {
		t.Fatalf("expected gemini-3.5-flash-lite endpoint, got %q", gotPath)
	}
}

func TestBuildDefault1000Personas(t *testing.T) {
	list := BuildDefault1000Personas("https://media.example.com/agent-avatars")
	if len(list) != 1000 {
		t.Fatalf("expected 1000 personas, got %d", len(list))
	}

	seenUsers := map[string]bool{}
	seenSlots := map[int]bool{}
	counts := map[string]int{}
	for _, p := range list {
		if seenSlots[p.SlotOrder] {
			t.Fatalf("duplicate slot %d", p.SlotOrder)
		}
		seenSlots[p.SlotOrder] = true
		if seenUsers[p.Username] {
			t.Fatalf("duplicate username %s", p.Username)
		}
		seenUsers[p.Username] = true
		if !strings.HasPrefix(p.AvatarURL, "https://media.example.com/agent-avatars/slot-") {
			t.Fatalf("unexpected avatar url: %s", p.AvatarURL)
		}
		if p.ActiveStartHour < 0 || p.ActiveEndHour > 23 || p.ActiveEndHour <= p.ActiveStartHour {
			t.Fatalf("invalid active hours for slot %d: %d..%d", p.SlotOrder, p.ActiveStartHour, p.ActiveEndHour)
		}
		counts[p.ActivityTier]++
	}

	if counts[TierCreator] != 75 || counts[TierChatter] != 240 || counts[TierQuiet] != 685 {
		t.Fatalf("unexpected power-law distribution: %+v", counts)
	}
}

func TestMemoryAgentStorePoolScalingAndBudget(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryAgentStore()
	store.SetConfig(AgentConfig{
		SimulationEnabled: true,
		TargetPopulation:  4,
		QuotaMode:         "total_real",
		MaxLLMCallsPerDay: 2,
		MaxBotThreadDepth: 3,
	})

	for slot := 1; slot <= 5; slot++ {
		store.RegisterPersona(AgentPersona{
			UserID:          "bot-" + string(rune('0'+slot)),
			SlotOrder:       slot,
			Username:        "bot" + string(rune('0'+slot)),
			DisplayName:     "Bot",
			ActivityTier:    TierChatter,
			ActiveStartHour: 0,
			ActiveEndHour:   23,
		})
	}

	stats, err := store.SyncAgentPool(ctx)
	if err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	if stats.ActiveAgents != 4 || stats.RetiredAgents != 1 {
		t.Fatalf("expected 4 active / 1 retired, got %+v", stats)
	}

	// Real user signs up + interacted recently with slot 5: slot 5 must stay active while total quota drops to 3.
	store.RegisterRealUser("real-1")
	_ = store.TouchRealInteraction(ctx, "bot-5")
	stats, _ = store.SyncAgentPool(ctx)
	if stats.RealUsers != 1 || stats.ActiveAgents != 3 || stats.RetiredAgents != 2 {
		t.Fatalf("expected 1 real / 3 active / 2 retired, got %+v", stats)
	}
	p5, _ := store.GetPersona(ctx, "bot-5")
	if p5.IsRetired {
		t.Fatalf("expected bot-5 with recent real interaction to stay active")
	}

	// Atomic LLM daily cap enforcement.
	for i := 0; i < 2; i++ {
		ok, err := store.ReserveLLMBudget(ctx)
		if err != nil || !ok {
			t.Fatalf("expected reservation %d to succeed, got ok=%v err=%v", i+1, ok, err)
		}
	}
	ok, err := store.ReserveLLMBudget(ctx)
	if err != nil || ok {
		t.Fatalf("expected 3rd LLM reservation to hit daily cap, got ok=%v err=%v", ok, err)
	}

	_ = time.Second
}
