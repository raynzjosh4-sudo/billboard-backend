package social

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type SocialActionHandler struct {
	store  SocialStore
	users  profile.UserStore
	notifs notifications.NotificationStore
}

func NewSocialActionHandler(store SocialStore, users profile.UserStore) *SocialActionHandler {
	return &SocialActionHandler{store: store, users: users}
}

func (h *SocialActionHandler) SetNotificationsStore(store notifications.NotificationStore) {
	h.notifs = store
}

func (h *SocialActionHandler) FollowUser(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if targetID == "" || targetID == viewerID {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_target", "Cannot follow yourself")
		return
	}
	if err := h.store.FollowUser(r.Context(), viewerID, targetID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not follow user")
		return
	}
	if h.notifs != nil {
		_ = h.notifs.EmitNotification(r.Context(), notifications.EmitInput{
			RecipientID: targetID,
			ActorID:     viewerID,
			Type:        "follow",
			Body:        "started following you",
		})
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"following": true, "user_id": targetID})
}

func (h *SocialActionHandler) UnfollowUser(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if err := h.store.UnfollowUser(r.Context(), viewerID, targetID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not unfollow user")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"following": false, "user_id": targetID})
}

func (h *SocialActionHandler) BlockUser(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if targetID == "" || targetID == viewerID {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_target", "Invalid target user")
		return
	}
	if err := h.store.BlockUser(r.Context(), viewerID, targetID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not block user")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"blocked": true, "user_id": targetID})
}

func (h *SocialActionHandler) UnblockUser(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if err := h.store.UnblockUser(r.Context(), viewerID, targetID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not unblock user")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"blocked": false, "user_id": targetID})
}

func (h *SocialActionHandler) MuteUser(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if targetID == "" || targetID == viewerID {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_target", "Invalid target user")
		return
	}
	if err := h.store.MuteUser(r.Context(), viewerID, targetID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not mute user")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"muted": true, "user_id": targetID})
}

func (h *SocialActionHandler) UnmuteUser(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if err := h.store.UnmuteUser(r.Context(), viewerID, targetID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not unmute user")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"muted": false, "user_id": targetID})
}

func (h *SocialActionHandler) UpdateInterests(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Interests []string `json:"interests"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	cleaned := make([]string, 0, len(req.Interests))
	seen := map[string]bool{}
	for _, raw := range req.Interests {
		t := strings.ToLower(strings.TrimSpace(raw))
		if t != "" && len([]rune(t)) <= 32 && !seen[t] && len(cleaned) < 20 {
			seen[t] = true
			cleaned = append(cleaned, t)
		}
	}
	if err := h.store.UpdateUserInterests(r.Context(), userID, cleaned); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not save interests")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"interests": cleaned})
}

func (h *SocialActionHandler) DiscoverCreators(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	viewerCountry := ""
	if h.users != nil {
		if u, err := h.users.GetUserByID(r.Context(), viewerID); err == nil {
			viewerCountry = u.CountryCode
		}
	}
	limit := parseIntParam(r, "limit", 25, 1, 60)
	offset := parseIntParam(r, "offset", 0, 0, 10000)
	creators, err := h.store.DiscoverCreators(r.Context(), viewerID, viewerCountry, limit, offset)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load suggested creators")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"creators":    creators,
		"has_more":    len(creators) == limit,
		"next_offset": offset + len(creators),
	})
}

func (h *SocialActionHandler) GetFollowers(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if targetID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_user_id", "User ID is required")
		return
	}
	limit := parseIntParam(r, "limit", 25, 1, 100)
	offset := parseIntParam(r, "offset", 0, 0, 10000)
	users, err := h.store.ListFollowers(r.Context(), viewerID, targetID, limit, offset)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load followers")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"followers":   users,
		"has_more":    len(users) == limit,
		"next_offset": offset + len(users),
	})
}

func (h *SocialActionHandler) GetFollowing(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if targetID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_user_id", "User ID is required")
		return
	}
	limit := parseIntParam(r, "limit", 25, 1, 100)
	offset := parseIntParam(r, "offset", 0, 0, 10000)
	users, err := h.store.ListFollowing(r.Context(), viewerID, targetID, limit, offset)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load following")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"following":   users,
		"has_more":    len(users) == limit,
		"next_offset": offset + len(users),
	})
}

func parseIntParam(r *http.Request, key string, fallback, minVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < minVal {
		return fallback
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func (h *SocialActionHandler) GetPublicProfile(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if targetID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_user_id", "User ID is required")
		return
	}
	p, err := h.store.GetPublicProfile(r.Context(), viewerID, targetID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpkit.WriteError(w, http.StatusNotFound, "user_not_found", "User not found")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load profile")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"profile": p})
}

func (h *SocialActionHandler) GetProfileByUsername(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	rawHandle := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(chi.URLParam(r, "username"))), "@")
	if rawHandle == "" || len(rawHandle) > 40 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_username", "Valid username is required")
		return
	}
	p, err := h.store.GetPublicProfileByUsername(r.Context(), viewerID, rawHandle)
	if err == nil && p.ID != "" {
		httpkit.WriteJSON(w, http.StatusOK, map[string]any{"profile": p})
		return
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not look up username")
		return
	}
	if finder, ok := h.users.(interface {
		FindUserByUsername(handle string) (profile.User, bool)
	}); ok {
		if u, found := finder.FindUserByUsername(rawHandle); found {
			following, _ := h.store.IsFollowing(r.Context(), viewerID, u.ID)
			httpkit.WriteJSON(w, http.StatusOK, map[string]any{
				"profile": PublicProfile{
					ID:            u.ID,
					Username:      u.Username,
					DisplayName:   u.DisplayName,
					Bio:           u.Bio,
					AvatarURL:     u.AvatarURL,
					CountryCode:   u.CountryCode,
					LocationLabel: u.LocationLabel,
					IsPublic:      u.IsPublic,
					IsFollowing:   following,
				},
			})
			return
		}
	}
	httpkit.WriteError(w, http.StatusNotFound, "user_not_found", "User not found")
}
