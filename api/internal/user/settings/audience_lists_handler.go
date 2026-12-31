package settings

import (
	"net/http"
	"strings"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
)

func (h *UserSettingsHandler) GetAudienceLists(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	if h.social == nil {
		httpkit.WriteJSON(w, http.StatusOK, map[string]any{
			"excluded_ids":     []string{},
			"close_friend_ids": []string{},
		})
		return
	}
	excluded, friends, err := h.social.GetAudienceLists(r.Context(), userID)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load audience lists")
		return
	}
	if excluded == nil {
		excluded = []string{}
	}
	if friends == nil {
		friends = []string{}
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"excluded_ids":     excluded,
		"close_friend_ids": friends,
	})
}

func (h *UserSettingsHandler) UpdateAudienceExclusions(w http.ResponseWriter, r *http.Request) {
	h.saveAudienceList(w, r, "excluded_ids", true)
}

func (h *UserSettingsHandler) UpdateCloseFriends(w http.ResponseWriter, r *http.Request) {
	h.saveAudienceList(w, r, "close_friend_ids", false)
}

func (h *UserSettingsHandler) saveAudienceList(
	w http.ResponseWriter,
	r *http.Request,
	responseKey string,
	isExclusion bool,
) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		UserIDs []string `json:"user_ids"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	cleaned := sanitizeDistinctUserIDs(userID, req.UserIDs)
	if h.social != nil {
		var err error
		if isExclusion {
			err = h.social.ReplaceAudienceExclusions(r.Context(), userID, cleaned)
		} else {
			err = h.social.ReplaceCloseFriends(r.Context(), userID, cleaned)
		}
		if err != nil {
			httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not update audience list")
			return
		}
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{responseKey: cleaned})
}

func sanitizeDistinctUserIDs(ownerID string, raw []string) []string {
	if len(raw) > 500 {
		raw = raw[:500]
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		uid := strings.TrimSpace(item)
		if uid == "" || uid == ownerID || seen[uid] {
			continue
		}
		seen[uid] = true
		out = append(out, uid)
	}
	return out
}
