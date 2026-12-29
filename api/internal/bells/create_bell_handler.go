package bells

import (
	"errors"
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type CreateBellHandler struct {
	users          profile.UserStore
	erlang         *ErlangBellClient
	notifs         notifications.NotificationStore
	onStatusReply  func(statusID string)
	onBellActivity func(senderID, recipientID, bellID, note string)
}

func (h *CreateBellHandler) SetOnBellActivity(fn func(senderID, recipientID, bellID, note string)) {
	h.onBellActivity = fn
}

func (h *CreateBellHandler) SetOnStatusReply(fn func(statusID string)) {
	h.onStatusReply = fn
}

func (h *CreateBellHandler) SetNotificationsStore(store notifications.NotificationStore) {
	h.notifs = store
}

func NewCreateBellHandler(users profile.UserStore, erlang *ErlangBellClient) *CreateBellHandler {
	return &CreateBellHandler{users: users, erlang: erlang}
}

func (h *CreateBellHandler) CreateBell(w http.ResponseWriter, r *http.Request) {
	senderID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req CreateBellRequest
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	if code, msg, valid := NormalizeAndValidateCreateBell(&req); !valid {
		httpkit.WriteError(w, http.StatusBadRequest, code, msg)
		return
	}
	if req.RecipientID == senderID {
		httpkit.WriteError(w, http.StatusBadRequest, "self_bell_not_allowed", "You cannot ring your own bell")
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

	payload := map[string]any{
		"sender_id":            sender.ID,
		"recipient_id":         recipient.ID,
		"sender_name":          displayOrUsername(sender),
		"sender_handle":        formatHandle(sender.Username),
		"sender_avatar_url":    sender.AvatarURL,
		"recipient_name":       displayOrUsername(recipient),
		"recipient_handle":     formatHandle(recipient.Username),
		"recipient_avatar_url": recipient.AvatarURL,
		"kind":                 req.Kind,
		"target_id":            req.TargetID,
		"payload_value":        req.PayloadValue,
		"note":                 req.Note,
	}
	if req.LinkedStatusID != "" {
		payload["linked_status_id"] = req.LinkedStatusID
		payload["linked_status_caption"] = req.LinkedStatusCaption
		payload["linked_status_thumb_url"] = req.LinkedStatusThumbURL
	}
	if req.LinkedStatusExpiresAt > 0 {
		payload["linked_status_expires_at_ms"] = req.LinkedStatusExpiresAt
	}

	created, err := h.erlang.CreateBell(r.Context(), payload)
	if err != nil {
		writeRealtimeError(w, err)
		return
	}
	if req.Kind == "status_reply" && req.LinkedStatusID != "" && h.onStatusReply != nil {
		h.onStatusReply(req.LinkedStatusID)
	}
	if h.onBellActivity != nil {
		h.onBellActivity(sender.ID, recipient.ID, created.ID, req.Note)
	}
	if h.notifs != nil {
		notifType := "bell"
		if req.Kind == "status_reply" {
			notifType = "status_reply"
		}
		_ = h.notifs.EmitNotification(r.Context(), notifications.EmitInput{
			RecipientID: recipient.ID,
			ActorID:     sender.ID,
			Type:        notifType,
			StatusID:    req.LinkedStatusID,
			BellID:      created.ID,
			Body:        req.Note,
		})
	}
	httpkit.WriteJSON(w, http.StatusCreated, map[string]any{"bell": created})
}

func displayOrUsername(u profile.User) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

func formatHandle(username string) string {
	if username == "" {
		return ""
	}
	if username[0] == '@' {
		return username
	}
	return "@" + username
}

func writeRealtimeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrBellNotFound):
		httpkit.WriteError(w, http.StatusNotFound, "bell_not_found", "Bell not found")
	case errors.Is(err, ErrBellExpired):
		httpkit.WriteError(w, http.StatusGone, "bell_expired", "This bell has expired")
	case errors.Is(err, ErrBellForbidden):
		httpkit.WriteError(w, http.StatusForbidden, "forbidden", "You are not allowed to perform this action on this bell")
	default:
		httpkit.WriteError(w, http.StatusServiceUnavailable, "realtime_unavailable", "Bells service is temporarily unavailable")
	}
}
