package bells

import (
	"net/http"
	"strings"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
	"github.com/go-chi/chi/v5"
)

type RespondBellHandler struct {
	users          profile.UserStore
	erlang         *ErlangBellClient
	onBellActivity func(senderID, recipientID, bellID, note string)
}

func (h *RespondBellHandler) SetOnBellActivity(fn func(senderID, recipientID, bellID, note string)) {
	h.onBellActivity = fn
}

func NewRespondBellHandler(users profile.UserStore, erlang *ErlangBellClient) *RespondBellHandler {
	return &RespondBellHandler{users: users, erlang: erlang}
}

func (h *RespondBellHandler) AcceptBell(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	bellID := strings.TrimSpace(chi.URLParam(r, "bellID"))
	if bellID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_bell_id", "Bell ID is required")
		return
	}
	updated, confirm, err := h.erlang.AcceptBell(r.Context(), bellID, userID)
	if err != nil {
		writeRealtimeError(w, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"bell":         updated,
		"confirmation": confirm,
	})
}

func (h *RespondBellHandler) ReplyBell(w http.ResponseWriter, r *http.Request) {
	senderID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	bellID := strings.TrimSpace(chi.URLParam(r, "bellID"))
	if bellID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_bell_id", "Bell ID is required")
		return
	}
	var req ReplyBellRequest
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	req.RecipientID = strings.TrimSpace(req.RecipientID)
	req.TargetID = strings.ToUpper(strings.TrimSpace(req.TargetID))
	if req.TargetID == "" {
		req.TargetID = "PING"
	}
	req.PayloadValue = strings.TrimSpace(req.PayloadValue)
	req.Note = strings.TrimSpace(req.Note)
	if req.RecipientID == "" || (req.PayloadValue == "" && req.Note == "") {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_reply", "recipient_id and reply text or payload are required")
		return
	}
	if len([]rune(req.Note)) > MaxNoteRunes || len([]rune(req.PayloadValue)) > MaxPayloadRunes {
		httpkit.WriteError(w, http.StatusBadRequest, "reply_too_long", "Reply exceeds maximum length")
		return
	}

	sender, err := h.users.GetUserByID(r.Context(), senderID)
	if err != nil {
		httpkit.WriteError(w, http.StatusUnauthorized, "user_not_found", "Signed-in account not found")
		return
	}
	recipient, err := h.users.GetUserByID(r.Context(), req.RecipientID)
	if err != nil {
		httpkit.WriteError(w, http.StatusNotFound, "recipient_not_found", "Recipient account not found")
		return
	}

	kind := KindPing
	if req.TargetID != "PING" {
		kind = KindRequest
	}
	parent, child, err := h.erlang.ReplyBell(r.Context(), bellID, map[string]any{
		"sender_id":            sender.ID,
		"recipient_id":         recipient.ID,
		"sender_name":          displayOrUsername(sender),
		"sender_handle":        formatHandle(sender.Username),
		"sender_avatar_url":    sender.AvatarURL,
		"recipient_name":       displayOrUsername(recipient),
		"recipient_handle":     formatHandle(recipient.Username),
		"recipient_avatar_url": recipient.AvatarURL,
		"kind":                 kind,
		"target_id":            req.TargetID,
		"payload_value":        req.PayloadValue,
		"note":                 req.Note,
	})
	if err != nil {
		writeRealtimeError(w, err)
		return
	}
	if h.onBellActivity != nil {
		h.onBellActivity(sender.ID, recipient.ID, child.ID, req.Note)
	}
	httpkit.WriteJSON(w, http.StatusCreated, map[string]any{
		"parent": parent,
		"bell":   child,
	})
}
