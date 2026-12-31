package statusinteractions

import (
	"encoding/json"
	"fmt"
	"strings"
)

type PollInspection struct {
	Found       bool
	CanonicalID string
	Question    string
	Audience    string
	OptionLabels []string
}

func (p PollInspection) OptionLabel(idx int) string {
	if idx >= 0 && idx < len(p.OptionLabels) && p.OptionLabels[idx] != "" {
		return p.OptionLabels[idx]
	}
	return fmt.Sprintf("Option %d", idx+1)
}

func InspectPollInMeta(rawMeta json.RawMessage, requestedStickerID string) PollInspection {
	if len(rawMeta) == 0 {
		return PollInspection{}
	}
	var root map[string]any
	if err := json.Unmarshal(rawMeta, &root); err != nil {
		return PollInspection{}
	}
	rawStickers, ok := root["stickers"].([]any)
	if !ok {
		return PollInspection{}
	}
	reqID := strings.TrimSpace(requestedStickerID)
	var firstPoll *PollInspection
	for idx, item := range rawStickers {
		st, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kind := stickerKind(st)
		if kind != "poll" {
			continue
		}
		id := stickerID(st, kind, idx)
		extra, _ := parseExtraJSONMap(st["extra_json"])
		audience := strings.TrimSpace(strVal(extra["audience"]))
		question := strings.TrimSpace(strVal(st["text"]))
		if question == "" {
			question = strings.TrimSpace(strVal(st["label"]))
		}
		labels := extractOptionLabels(extra["options"])
		insp := PollInspection{
			Found:        true,
			CanonicalID:  id,
			Question:     question,
			Audience:     audience,
			OptionLabels: labels,
		}
		if id == reqID {
			return insp
		}
		if firstPoll == nil {
			cp := insp
			firstPoll = &cp
		}
	}
	if firstPoll != nil && (reqID == "" || strings.HasPrefix(reqID, "poll")) {
		return *firstPoll
	}
	return PollInspection{}
}

func InspectQuestionCanonicalID(rawMeta json.RawMessage, requestedStickerID string) string {
	reqID := strings.TrimSpace(requestedStickerID)
	if len(rawMeta) == 0 {
		return reqID
	}
	var root map[string]any
	if err := json.Unmarshal(rawMeta, &root); err != nil {
		return reqID
	}
	rawStickers, ok := root["stickers"].([]any)
	if !ok {
		return reqID
	}
	firstQ := ""
	for idx, item := range rawStickers {
		st, ok := item.(map[string]any)
		if !ok || stickerKind(st) != "question" {
			continue
		}
		id := stickerID(st, "question", idx)
		if id == reqID {
			return id
		}
		if firstQ == "" {
			firstQ = id
		}
	}
	if firstQ != "" && (reqID == "" || strings.HasPrefix(reqID, "question")) {
		return firstQ
	}
	return reqID
}

// HydrateMetaWithMaps overlays aggregated poll counts, the viewer's selected_index,
// and the viewer's submitted question answer onto meta_json.stickers in place while
// keeping every other field and coordinate untouched.
func HydrateMetaWithMaps(
	rawMeta json.RawMessage,
	pollCounts map[string]map[int]int,
	pollMine map[string]int,
	answersMine map[string]string,
) []byte {
	if len(rawMeta) == 0 {
		return rawMeta
	}
	var root map[string]any
	if err := json.Unmarshal(rawMeta, &root); err != nil {
		return rawMeta
	}
	rawStickers, ok := root["stickers"].([]any)
	if !ok || len(rawStickers) == 0 {
		return rawMeta
	}

	changed := false
	for idx, item := range rawStickers {
		st, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kind := stickerKind(st)
		id := stickerID(st, kind, idx)
		switch kind {
		case "poll":
			countsForPoll := pollCounts[id]
			selectedIdx, hasPicked := pollMine[id]
			if countsForPoll == nil && !hasPicked {
				continue
			}
			extra, wasString := parseExtraJSONMap(st["extra_json"])
			if extra == nil {
				extra = map[string]any{}
			}
			if rawOpts, ok := extra["options"].([]any); ok {
				for oIdx, rawOpt := range rawOpts {
					optMap, ok := rawOpt.(map[string]any)
					if !ok {
						continue
					}
					if countsForPoll != nil {
						optMap["votes"] = countsForPoll[oIdx]
					}
					rawOpts[oIdx] = optMap
				}
				extra["options"] = rawOpts
			}
			if hasPicked {
				extra["selected_index"] = selectedIdx
				st["selected_index"] = selectedIdx
			}
			writeExtraJSON(st, extra, wasString)
			rawStickers[idx] = st
			changed = true

		case "question":
			answer, hasAns := answersMine[id]
			if !hasAns || answer == "" {
				continue
			}
			extra, wasString := parseExtraJSONMap(st["extra_json"])
			if extra == nil {
				extra = map[string]any{}
			}
			extra["submitted_answer"] = answer
			st["submitted_answer"] = answer
			writeExtraJSON(st, extra, wasString)
			rawStickers[idx] = st
			changed = true
		}
	}
	if !changed {
		return rawMeta
	}
	root["stickers"] = rawStickers
	out, err := json.Marshal(root)
	if err != nil {
		return rawMeta
	}
	return out
}

func stickerKind(st map[string]any) string {
	k := strings.ToLower(strings.TrimSpace(strVal(st["type"])))
	if k == "" {
		k = strings.ToLower(strings.TrimSpace(strVal(st["kind"])))
	}
	return k
}

func stickerID(st map[string]any, kind string, idx int) string {
	id := strings.TrimSpace(strVal(st["id"]))
	if id == "" {
		id = fmt.Sprintf("%s_%d", kind, idx)
	}
	return id
}

func parseExtraJSONMap(raw any) (map[string]any, bool) {
	switch v := raw.(type) {
	case map[string]any:
		return v, false
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil, true
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err == nil {
			return m, true
		}
		return nil, true
	default:
		return nil, false
	}
}

func writeExtraJSON(st map[string]any, extra map[string]any, asString bool) {
	if asString {
		if b, err := json.Marshal(extra); err == nil {
			st["extra_json"] = string(b)
			return
		}
	}
	st["extra_json"] = extra
}

func extractOptionLabels(rawOpts any) []string {
	opts, ok := rawOpts.([]any)
	if !ok {
		return nil
	}
	labels := make([]string, 0, len(opts))
	for _, rawOpt := range opts {
		if m, ok := rawOpt.(map[string]any); ok {
			labels = append(labels, strings.TrimSpace(strVal(m["label"])))
		}
	}
	return labels
}

func strVal(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
