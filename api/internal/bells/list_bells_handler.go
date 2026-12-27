package bells

import (
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
)

type ListBellsHandler struct {
	erlang *ErlangBellClient
}

func NewListBellsHandler(erlang *ErlangBellClient) *ListBellsHandler {
	return &ListBellsHandler{erlang: erlang}
}

func (h *ListBellsHandler) GetMyBells(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	bells, err := h.erlang.ListUserBells(r.Context(), userID)
	if err != nil {
		writeRealtimeError(w, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"bells": bells})
}

func (h *ListBellsHandler) GetMyUnreadCount(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	count, err := h.erlang.GetUnreadCount(r.Context(), userID)
	if err != nil {
		writeRealtimeError(w, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"unread_count": count})
}
