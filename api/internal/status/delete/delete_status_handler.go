package statusdelete

import (
	"errors"
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	statusmodel "billboard-backent/api/internal/status/model"
	"github.com/go-chi/chi/v5"
)

type DeleteStatusHandler struct {
	statuses        statusmodel.StatusStore
	onStatusDeleted func(statusID string)
	onOwnerCountDec func(userID string)
}

func (h *DeleteStatusHandler) SetOnOwnerCountDec(fn func(userID string)) {
	h.onOwnerCountDec = fn
}

func NewDeleteStatusHandler(statuses statusmodel.StatusStore, onStatusDeleted func(statusID string)) *DeleteStatusHandler {
	return &DeleteStatusHandler{statuses: statuses, onStatusDeleted: onStatusDeleted}
}

func (h *DeleteStatusHandler) DeleteStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	statusID := chi.URLParam(r, "statusID")
	if statusID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_status_id", "Status ID is required")
		return
	}
	deleted, err := h.statuses.DeleteStatusOwned(r.Context(), statusID, userID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusNotFound, "status_not_found", "Status not found")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not delete status")
		return
	}
	if h.onStatusDeleted != nil {
		h.onStatusDeleted(deleted.ID)
	}
	if h.onOwnerCountDec != nil {
		h.onOwnerCountDec(userID)
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"id":      deleted.ID,
	})
}
