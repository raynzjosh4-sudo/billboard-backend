package statuslist

import (
	"context"
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	statusmodel "billboard-backent/api/internal/status/model"

	"github.com/go-chi/chi/v5"
)

type StatusMetaHydrator func(ctx context.Context, viewerID string, statuses []statusmodel.Status)
type StatusSavePolicyHydrator func(ctx context.Context, viewerID, ownerID string, statuses []statusmodel.Status)

type ListStatusesHandler struct {
	statuses     statusmodel.StatusStore
	hydrator     StatusMetaHydrator
	saveHydrator StatusSavePolicyHydrator
}

func NewListStatusesHandler(statuses statusmodel.StatusStore) *ListStatusesHandler {
	return &ListStatusesHandler{statuses: statuses}
}

func (h *ListStatusesHandler) SetInteractionHydrator(fn StatusMetaHydrator) {
	h.hydrator = fn
}

func (h *ListStatusesHandler) SetSavePolicyHydrator(fn StatusSavePolicyHydrator) {
	h.saveHydrator = fn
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
	if h.hydrator != nil && len(list) > 0 {
		h.hydrator(r.Context(), userID, list)
	}
	if h.saveHydrator != nil && len(list) > 0 {
		h.saveHydrator(r.Context(), userID, userID, list)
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
	if h.hydrator != nil && len(list) > 0 {
		h.hydrator(r.Context(), callerID, list)
	}
	if h.saveHydrator != nil && len(list) > 0 {
		h.saveHydrator(r.Context(), callerID, targetUserID, list)
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"statuses": list,
	})
}
