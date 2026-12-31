package bells

import (
	"context"
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
)

type BellPollTallyProvider func(ctx context.Context, viewerID string, bellIDs []string) map[string][]BellPollTally

type ListBellsHandler struct {
	erlang       *ErlangBellClient
	tallyLookup  BellPollTallyProvider
}

func NewListBellsHandler(erlang *ErlangBellClient) *ListBellsHandler {
	return &ListBellsHandler{erlang: erlang}
}

func (h *ListBellsHandler) SetPollTallyProvider(fn BellPollTallyProvider) {
	h.tallyLookup = fn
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
	if h.tallyLookup != nil && len(bells) > 0 {
		ids := make([]string, 0, len(bells))
		for _, b := range bells {
			if b.ID != "" {
				ids = append(ids, b.ID)
			}
		}
		if len(ids) > 0 {
			byBell := h.tallyLookup(r.Context(), userID, ids)
			for i := range bells {
				if tallies := byBell[bells[i].ID]; len(tallies) > 0 {
					bells[i].PollTallies = tallies
				}
			}
		}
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
