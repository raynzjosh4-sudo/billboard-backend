package statusfeed

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/social"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
	"github.com/go-chi/chi/v5"
)

type FeedMetaHydrator func(ctx context.Context, viewerID string, groups []FeedAuthorGroup)

type StatusFeedHandler struct {
	feed     FeedStore
	social   social.SocialStore
	users    profile.UserStore
	statuses statusmodel.StatusStore
	notifs   notifications.NotificationStore
	hydrator FeedMetaHydrator
}

func NewStatusFeedHandler(feed FeedStore, socialStore social.SocialStore, users profile.UserStore) *StatusFeedHandler {
	return &StatusFeedHandler{feed: feed, social: socialStore, users: users}
}

func (h *StatusFeedHandler) SetInteractionHydrator(fn FeedMetaHydrator) {
	h.hydrator = fn
}

func (h *StatusFeedHandler) SetStatusStore(store statusmodel.StatusStore) {
	h.statuses = store
}

func (h *StatusFeedHandler) SetNotificationsStore(store notifications.NotificationStore) {
	h.notifs = store
}

func (h *StatusFeedHandler) GetUpdatesFeed(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	tab := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tab")))
	switch tab {
	case "", "for_you":
		tab = "for_you"
	case "following", "nearby", "trending":
	default:
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_tab", "tab must be for_you, following, nearby, or trending")
		return
	}

	viewerCountry := ""
	if h.users != nil {
		_ = h.users.TouchUserActivity(r.Context(), viewerID)
		if u, err := h.users.GetUserByID(r.Context(), viewerID); err == nil {
			viewerCountry = u.CountryCode
		}
	}
	interests := []string{}
	if h.social != nil {
		if list, err := h.social.GetUserInterests(r.Context(), viewerID); err == nil {
			interests = list
		}
	}

	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 40 {
			limit = v
		}
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 1000 {
			offset = v
		}
	}

	groups, hasMore, err := h.feed.ListFeedGroups(r.Context(), viewerID, viewerCountry, tab, interests, limit, offset)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load status feed")
		return
	}
	if h.hydrator != nil && len(groups) > 0 {
		h.hydrator(r.Context(), viewerID, groups)
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"tab":         tab,
		"groups":      groups,
		"has_more":    hasMore,
		"next_offset": offset + len(groups),
	})
}

func (h *StatusFeedHandler) RecordStatusSignal(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	statusID := strings.TrimSpace(chi.URLParam(r, "statusID"))
	if statusID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_status_id", "Status ID is required")
		return
	}
	var req struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "view", "complete", "rewatch", "reaction", "unreaction", "share", "save", "profile_visit", "fast_skip", "not_interested", "show_fewer", "report":
	default:
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_action", "Unsupported status signal action")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) > 200 {
		reason = string([]rune(reason)[:200])
	}
	if h.users != nil {
		_ = h.users.TouchUserActivity(r.Context(), viewerID)
	}
	var saveOwnerID string
	if action == "save" {
		ownerID, allowed := h.checkViewerCanSave(r.Context(), viewerID, statusID)
		if !allowed {
			httpkit.WriteError(w, http.StatusForbidden, "save_disabled", "This creator does not allow saving their statuses")
			return
		}
		saveOwnerID = ownerID
	}
	if err := h.feed.RecordSignal(r.Context(), viewerID, statusID, action, reason); err != nil {
		if errors.Is(err, ErrSaveNotAllowed) {
			httpkit.WriteError(w, http.StatusForbidden, "save_disabled", "This creator does not allow saving their statuses")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not record signal")
		return
	}
	if action == "save" && saveOwnerID != "" && saveOwnerID != viewerID && h.notifs != nil {
		if _, isMem := h.feed.(*MemoryFeedStore); isMem {
			_ = h.notifs.EmitNotification(r.Context(), notifications.EmitInput{
				RecipientID: saveOwnerID,
				ActorID:     viewerID,
				Type:        "status_save",
				StatusID:    statusID,
				Body:        "saved your status to gallery",
			})
		}
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"recorded": true, "action": action})
}

func (h *StatusFeedHandler) checkViewerCanSave(ctx context.Context, viewerID, statusID string) (string, bool) {
	if h.statuses == nil || h.users == nil {
		return "", true
	}
	st, err := h.statuses.GetStatusByID(ctx, statusID)
	if err != nil {
		return "", true
	}
	if st.UserID == viewerID {
		return st.UserID, true
	}
	owner, err := h.users.GetUserByID(ctx, st.UserID)
	if err != nil {
		return st.UserID, true
	}
	var isFollowing, isCloseFriend, isExcluded bool
	if h.social != nil {
		isFollowing, _ = h.social.IsFollowing(ctx, viewerID, st.UserID)
		excluded, closeFriends, listErr := h.social.GetAudienceLists(ctx, st.UserID)
		if listErr == nil {
			isExcluded = slices.Contains(excluded, viewerID)
			isCloseFriend = slices.Contains(closeFriends, viewerID)
		}
	}
	return st.UserID, statusmodel.ComputeCanSave(
		st.UserID,
		viewerID,
		owner.SaveAudience,
		isFollowing,
		isCloseFriend,
		isExcluded,
	)
}
