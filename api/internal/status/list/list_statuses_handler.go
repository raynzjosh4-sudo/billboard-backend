package statuslist

import (
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	statusmodel "billboard-backent/api/internal/status/model"

	"github.com/go-chi/chi/v5"
)

type ListStatusesHandler struct {
	statuses statusmodel.StatusStore
}

func NewListStatusesHandler(statuses statusmodel.StatusStore) *ListStatusesHandler {
	return &ListStatusesHandler{statuses: statuses}
}

func (h *ListStatusesHandler) GetMyStatuses(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	list, err := h.statuses.ListActiveStatusesByUser(r.Context(), userID, true, 50)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load your statuses")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"statuses": list,
	})
}

func (h *ListStatusesHandler) GetUserStatuses(w http.ResponseWriter, r *http.Request) {
	callerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetUserID := chi.URLParam(r, "userID")
	if targetUserID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_user_id", "User ID is required")
		return
	}
	includeProcessing := callerID == targetUserID
	list, err := h.statuses.ListActiveStatusesByUser(r.Context(), targetUserID, includeProcessing, 50)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load statuses")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"statuses": list,
	})
}
