package statuscreate

import (
	"encoding/json"
	"strings"

	statusmodel "billboard-backent/api/internal/status/model"
)

const (
	MaxCaptionRunes     = 700
	MaxLocationRunes    = 120
	MaxIdempotencyRunes = 80
	MaxMetaBytes        = 16 * 1024
)

type CreateStatusRequest struct {
	Kind           string          `json:"kind"`
	Caption        string          `json:"caption"`
	MediaURL       string          `json:"media_url"`
	ThumbURL       string          `json:"thumb_url"`
	DominantColor  string          `json:"dominant_color"`
	MediaWidth     int             `json:"media_width"`
	MediaHeight    int             `json:"media_height"`
	DurationMs     int             `json:"duration_ms"`
	Audience       string          `json:"audience"`
	PollScope      string          `json:"poll_scope"`
	LocationLabel  string          `json:"location_label"`
	MetaJSON       json.RawMessage `json:"meta_json"`
	MediaItemsJSON json.RawMessage `json:"media_items_json"`
	IdempotencyKey string          `json:"idempotency_key"`
}

func ValidateAndNormalizeRequest(req *CreateStatusRequest) (code, msg string, ok bool) {
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	switch req.Kind {
	case statusmodel.KindText, statusmodel.KindPhoto, statusmodel.KindVideo,
		statusmodel.KindVoice, statusmodel.KindCollage, statusmodel.KindPoll:
	default:
		return "invalid_kind", "Status kind must be text, photo, video, voice, collage, or poll", false
	}

	req.Caption = strings.TrimSpace(req.Caption)
	if len([]rune(req.Caption)) > MaxCaptionRunes {
		return "caption_too_long", "Caption exceeds maximum allowed length", false
	}

	if req.Kind == statusmodel.KindText && req.Caption == "" && len(req.MetaJSON) == 0 {
		return "empty_text_status", "Text status cannot be empty", false
	}

	req.Audience = strings.ToLower(strings.TrimSpace(req.Audience))
	if req.Audience == "" {
		req.Audience = statusmodel.AudiencePublic
	}
	switch req.Audience {
	case statusmodel.AudiencePublic, statusmodel.AudienceFollowersExcept, statusmodel.AudienceCloseFriends:
	default:
		return "invalid_audience", "Audience must be public, followers_except, or close_friends", false
	}

	req.LocationLabel = strings.TrimSpace(req.LocationLabel)
	if len([]rune(req.LocationLabel)) > MaxLocationRunes {
		return "location_too_long", "Location label exceeds maximum length", false
	}

	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	if len([]rune(req.IdempotencyKey)) > MaxIdempotencyRunes {
		return "invalid_idempotency_key", "Idempotency key is too long", false
	}

	req.DominantColor = strings.TrimSpace(req.DominantColor)
	if req.DominantColor != "" && !strings.HasPrefix(req.DominantColor, "#") {
		return "invalid_color", "Dominant color must be a hex string like #1877F2", false
	}

	if len(req.MetaJSON) > MaxMetaBytes {
		return "meta_too_large", "Status metadata exceeds allowed size", false
	}
	if len(req.MetaJSON) > 0 && !json.Valid(req.MetaJSON) {
		return "invalid_meta_json", "meta_json must be valid JSON", false
	}
	if len(req.MediaItemsJSON) > 0 && !json.Valid(req.MediaItemsJSON) {
		return "invalid_media_items", "media_items_json must be valid JSON", false
	}
	if req.MediaWidth < 0 || req.MediaHeight < 0 || req.DurationMs < 0 {
		return "invalid_dimensions", "Media dimensions and duration must be non-negative", false
	}
	return "", "", true
}
