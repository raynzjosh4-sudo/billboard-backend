package bells

import "strings"

const (
	KindRequest          = "request"
	KindStatusReply      = "status_reply"
	KindPing             = "ping"
	KindAcceptedResponse = "accepted_response"

	MaxNoteRunes    = 3072
	MaxPayloadRunes = 6144
)

type BellPollTally struct {
	PollID          string `json:"poll_id"`
	Counts          []int  `json:"counts"`
	SelectedIndices []int  `json:"selected_indices"`
}

type BellRecord struct {
	ID                     string          `json:"id"`
	SenderID               string          `json:"sender_id"`
	RecipientID            string          `json:"recipient_id"`
	SenderName             string          `json:"sender_name"`
	SenderHandle           string          `json:"sender_handle"`
	SenderAvatarURL        string          `json:"sender_avatar_url"`
	RecipientName          string          `json:"recipient_name"`
	RecipientHandle        string          `json:"recipient_handle"`
	RecipientAvatarURL     string          `json:"recipient_avatar_url"`
	Kind                   string          `json:"kind"`
	TargetID               string          `json:"target_id"`
	PayloadValue           string          `json:"payload_value"`
	Note                   string          `json:"note"`
	ParentBellID           string          `json:"parent_bell_id,omitempty"`
	ResponseState          string          `json:"response_state"`
	LinkedStatusID         string          `json:"linked_status_id,omitempty"`
	LinkedStatusCaption    string          `json:"linked_status_caption,omitempty"`
	LinkedStatusThumbURL   string          `json:"linked_status_thumb_url,omitempty"`
	LinkedStatusExpiresAt  int64           `json:"linked_status_expires_at_ms,omitempty"`
	IsReceived             bool            `json:"is_received"`
	CreatedAtMs            int64           `json:"created_at_ms"`
	ExpiresAtMs            int64           `json:"expires_at_ms"`
	PollTallies            []BellPollTally `json:"poll_tallies,omitempty"`
}

type CreateBellRequest struct {
	RecipientID           string `json:"recipient_id"`
	Kind                  string `json:"kind"`
	TargetID              string `json:"target_id"`
	PayloadValue          string `json:"payload_value"`
	Note                  string `json:"note"`
	LinkedStatusID        string `json:"linked_status_id"`
	LinkedStatusCaption   string `json:"linked_status_caption"`
	LinkedStatusThumbURL  string `json:"linked_status_thumb_url"`
	LinkedStatusExpiresAt int64  `json:"linked_status_expires_at_ms"`
}

type ReplyBellRequest struct {
	RecipientID  string `json:"recipient_id"`
	TargetID     string `json:"target_id"`
	PayloadValue string `json:"payload_value"`
	Note         string `json:"note"`
}

func NormalizeAndValidateCreateBell(req *CreateBellRequest) (code, msg string, ok bool) {
	req.RecipientID = strings.TrimSpace(req.RecipientID)
	if req.RecipientID == "" {
		return "missing_recipient", "Recipient user ID is required", false
	}
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	if req.Kind == "" {
		req.Kind = KindRequest
	}
	switch req.Kind {
	case KindRequest, KindStatusReply, KindPing:
	default:
		return "invalid_kind", "Bell kind must be request, status_reply, or ping", false
	}
	req.TargetID = strings.ToUpper(strings.TrimSpace(req.TargetID))
	if req.TargetID == "" {
		if req.Kind == KindPing || req.Kind == KindStatusReply {
			req.TargetID = "PING"
		} else {
			req.TargetID = "WHATSAPP"
		}
	}
	req.PayloadValue = strings.TrimSpace(req.PayloadValue)
	req.Note = strings.TrimSpace(req.Note)
	if len([]rune(req.PayloadValue)) > MaxPayloadRunes {
		return "payload_too_long", "Bell payload exceeds maximum length", false
	}
	if len([]rune(req.Note)) > MaxNoteRunes {
		return "note_too_long", "Bell note exceeds maximum length", false
	}
	if req.Kind == KindStatusReply && req.Note == "" && req.PayloadValue == "" {
		return "empty_reply", "Status reply cannot be empty", false
	}
	req.LinkedStatusID = strings.TrimSpace(req.LinkedStatusID)
	req.LinkedStatusCaption = strings.TrimSpace(req.LinkedStatusCaption)
	req.LinkedStatusThumbURL = strings.TrimSpace(req.LinkedStatusThumbURL)
	return "", "", true
}
