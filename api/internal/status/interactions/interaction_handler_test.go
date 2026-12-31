package statusinteractions

import (
	"context"
	"encoding/json"
	"testing"
)

func TestHydrateMetaWithMaps_SupportsStringAndObjectExtraJSON(t *testing.T) {
	raw := json.RawMessage(`{
		"stickers": [
			{
				"id": "poll-abc",
				"type": "poll",
				"text": "Coffee or Tea?",
				"extra_json": "{\"audience\":\"FOLLOWERS\",\"options\":[{\"label\":\"Coffee\",\"votes\":0},{\"label\":\"Tea\",\"votes\":0}]}"
			},
			{
				"id": "q-xyz",
				"kind": "question",
				"text": "Ask me anything",
				"extra_json": {"prompt": "Ask me anything"}
			}
		]
	}`)

	insp := InspectPollInMeta(raw, "poll-abc")
	if !insp.Found || insp.CanonicalID != "poll-abc" || insp.Audience != "FOLLOWERS" || len(insp.OptionLabels) != 2 {
		t.Fatalf("unexpected poll inspection: %+v", insp)
	}
	if insp.OptionLabel(1) != "Tea" {
		t.Fatalf("expected Tea option label, got %q", insp.OptionLabel(1))
	}

	hydrated := HydrateMetaWithMaps(
		raw,
		map[string]map[int]int{"poll-abc": {0: 3, 1: 7}},
		map[string]int{"poll-abc": 1},
		map[string]string{"q-xyz": "Building Billboard!"},
	)

	var out struct {
		Stickers []map[string]any `json:"stickers"`
	}
	if err := json.Unmarshal(hydrated, &out); err != nil {
		t.Fatalf("unmarshal hydrated meta: %v", err)
	}
	if len(out.Stickers) != 2 {
		t.Fatalf("expected 2 stickers, got %d", len(out.Stickers))
	}

	// Poll extra_json started as a JSON string; verify votes + selected_index survived inside it.
	pollExtraStr, ok := out.Stickers[0]["extra_json"].(string)
	if !ok {
		t.Fatalf("expected string extra_json on poll, got %T", out.Stickers[0]["extra_json"])
	}
	var pollExtra map[string]any
	_ = json.Unmarshal([]byte(pollExtraStr), &pollExtra)
	if int(pollExtra["selected_index"].(float64)) != 1 {
		t.Fatalf("expected selected_index=1 in poll extra_json, got %v", pollExtra["selected_index"])
	}
	opts := pollExtra["options"].([]any)
	if int(opts[0].(map[string]any)["votes"].(float64)) != 3 || int(opts[1].(map[string]any)["votes"].(float64)) != 7 {
		t.Fatalf("unexpected poll option counts: %v", opts)
	}

	if out.Stickers[1]["submitted_answer"] != "Building Billboard!" {
		t.Fatalf("expected submitted_answer hydrated on question sticker, got %v", out.Stickers[1]["submitted_answer"])
	}
}

func TestMemoryInteractionStore_BellPollSingleAndMultiChoice(t *testing.T) {
	store := NewMemoryInteractionStore()
	ctx := context.Background()

	// Single choice: u1 picks 0 then switches to 1, then taps 1 again to unvote.
	t1, _ := store.ToggleBellPollVote(ctx, "bell-1", "p-single", "u1", 0, false)
	if len(t1.SelectedIndices) != 1 || t1.SelectedIndices[0] != 0 || t1.Counts[0] != 1 {
		t.Fatalf("unexpected single vote pick 0: %+v", t1)
	}
	t2, _ := store.ToggleBellPollVote(ctx, "bell-1", "p-single", "u1", 1, false)
	if len(t2.SelectedIndices) != 1 || t2.SelectedIndices[0] != 1 || t2.Counts[0] != 0 || t2.Counts[1] != 1 {
		t.Fatalf("expected single choice switch 0->1: %+v", t2)
	}
	t3, _ := store.ToggleBellPollVote(ctx, "bell-1", "p-single", "u1", 1, false)
	if len(t3.SelectedIndices) != 0 || t3.Counts[1] != 0 {
		t.Fatalf("expected unvote on second tap of option 1: %+v", t3)
	}

	// Multi-choice: u1 picks 0 & 2, u2 picks 2 -> counts [1, 0, 2].
	_, _ = store.ToggleBellPollVote(ctx, "bell-1", "p-multi", "u1", 0, true)
	_, _ = store.ToggleBellPollVote(ctx, "bell-1", "p-multi", "u1", 2, true)
	resU2, _ := store.ToggleBellPollVote(ctx, "bell-1", "p-multi", "u2", 2, true)
	if len(resU2.Counts) < 3 || resU2.Counts[0] != 1 || resU2.Counts[2] != 2 {
		t.Fatalf("unexpected multi-choice counts: %+v", resU2)
	}
	tallies, _ := store.ListBellPollTallies(ctx, "u1", []string{"bell-1"})
	if len(tallies["bell-1"]) != 2 {
		t.Fatalf("expected 2 poll tallies on bell-1, got %+v", tallies["bell-1"])
	}
}
