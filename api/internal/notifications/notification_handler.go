package notifications

import (
	"net/http"
	"strconv"
	"strings"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"github.com/go-chi/chi/v5"
)

type NotificationHandler struct {
	store NotificationStore
}

func NewNotificationHandler(store NotificationStore) *NotificationHandler {
	return &NotificationHandler{store: store}
}

func (h *NotificationHandler) ListMyNotifications(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	limit := parseBoundedInt(r, "limit", 30, 1, 50)
	offset := parseBoundedInt(r, "offset", 0, 0, 10000)
	var sinceMs int64
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			sinceMs = v
		}
	}

	items, unread, hasMore, err := h.store.ListNotifications(r.Context(), userID, limit, offset, sinceMs)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load notifications")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"notifications": items,
		"unread_count":  unread,
		"has_more":      hasMore,
		"next_offset":   offset + len(items),
	})
}

func (h *NotificationHandler) GetUnreadCount(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	unread, err := h.store.GetUnreadCount(r.Context(), userID)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not read unread count")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"unread_count": unread})
}

func (h *NotificationHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	notifID := strings.TrimSpace(chi.URLParam(r, "notifID"))
	if notifID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_id", "Notification ID is required")
		return
	}
	if err := h.store.MarkRead(r.Context(), userID, notifID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not mark notification read")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"read": true})
}

func (h *NotificationHandler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	if err := h.store.MarkAllRead(r.Context(), userID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not mark notifications read")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"read_all": true})
}

func (h *NotificationHandler) DeleteOne(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	notifID := strings.TrimSpace(chi.URLParam(r, "notifID"))
	if notifID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_id", "Notification ID is required")
		return
	}
	if err := h.store.DeleteNotification(r.Context(), userID, notifID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not delete notification")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (h *NotificationHandler) ClearAll(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	if err := h.store.ClearAllNotifications(r.Context(), userID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not clear notifications")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"cleared": true})
}

func parseBoundedInt(r *http.Request, key string, fallback, minVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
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
