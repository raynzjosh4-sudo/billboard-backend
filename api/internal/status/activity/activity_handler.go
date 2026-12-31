package statusactivity

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	"github.com/go-chi/chi/v5"
)

type ActivityHandler struct {
	store ActivityStore
}

func NewActivityHandler(store ActivityStore) *ActivityHandler {
	return &ActivityHandler{store: store}
}

func (h *ActivityHandler) GetStatusActivity(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	statusID := strings.TrimSpace(chi.URLParam(r, "statusID"))
	if statusID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_status_id", "Status ID is required")
		return
	}
	filter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("filter")))
	if !isAllowedFilter(filter) {
		filter = "all"
	}
	limit := parseBoundInt(r.URL.Query().Get("limit"), 20, 1, 50)
	offset := parseBoundInt(r.URL.Query().Get("offset"), 0, 0, 10000)

	items, topViewers, hasMore, err := h.store.ListStatusActivity(r.Context(), ownerID, statusID, filter, limit, offset)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "status_not_found", "Status not found")
		return
	}
	if errors.Is(err, ErrForbidden) {
		httpkit.WriteError(w, http.StatusForbidden, "forbidden", "Only the status owner can view activity")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load status activity")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"items":       items,
		"top_viewers": topViewers,
		"has_more":    hasMore,
		"next_offset": offset + len(items),
	})
}

func (h *ActivityHandler) GetMyActiveViewers(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	filter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("filter")))
	if !isAllowedFilter(filter) {
		filter = "all"
	}
	limit := parseBoundInt(r.URL.Query().Get("limit"), 25, 1, 50)
	offset := parseBoundInt(r.URL.Query().Get("offset"), 0, 0, 10000)

	viewers, hasMore, err := h.store.ListMyActiveViewers(r.Context(), ownerID, filter, limit, offset)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load status viewers")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"viewers":     viewers,
		"has_more":    hasMore,
		"next_offset": offset + len(viewers),
	})
}

func isAllowedFilter(filter string) bool {
	switch filter {
	case "", "all", "view", "reaction", "comment", "reply", "share", "save":
		return true
	default:
		return false
	}
}

func parseBoundInt(raw string, fallback, minVal, maxVal int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
