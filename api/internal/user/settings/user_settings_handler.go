package settings

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/social"
	"billboard-backent/api/internal/user/profile"
)

type UserSettingsHandler struct {
	users    profile.UserStore
	sessions session.SessionStore
	social   social.SocialStore
}

func NewUserSettingsHandler(users profile.UserStore, sessions session.SessionStore, socialStore social.SocialStore) *UserSettingsHandler {
	return &UserSettingsHandler{users: users, sessions: sessions, social: socialStore}
}

func (h *UserSettingsHandler) UpdatePrivacy(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		IsPublic        *bool  `json:"is_public"`
		DefaultAudience string `json:"default_audience"`
		AllowComments   *bool  `json:"allow_comments"`
		AllowReactions  *bool  `json:"allow_reactions"`
		ShowLocation    *bool  `json:"show_location"`
		SaveAudience    string `json:"save_audience"`
		AllowSharing    *bool  `json:"allow_sharing"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	current, err := h.users.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusNotFound, "user_not_found", "Account not found")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load account")
		return
	}

	aud := strings.ToLower(strings.TrimSpace(req.DefaultAudience))
	switch aud {
	case "":
		aud = current.DefaultAudience
	case "public", "followers_except", "close_friends":
	case "followers":
		aud = "followers_except"
	default:
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_audience", "Audience must be public, followers_except, or close_friends")
		return
	}

	isPub := current.IsPublic
	if req.IsPublic != nil {
		isPub = *req.IsPublic
	} else if req.DefaultAudience != "" {
		isPub = aud == "public"
	}
	allowComments := current.AllowComments
	if req.AllowComments != nil {
		allowComments = *req.AllowComments
	}
	allowReactions := current.AllowReactions
	if req.AllowReactions != nil {
		allowReactions = *req.AllowReactions
	}
	showLoc := current.ShowLocation
	if req.ShowLocation != nil {
		showLoc = *req.ShowLocation
	}
	allowSharing := current.AllowSharing
	if req.AllowSharing != nil {
		allowSharing = *req.AllowSharing
	}
	saveAud := strings.ToLower(strings.TrimSpace(req.SaveAudience))
	switch saveAud {
	case "":
		saveAud = strings.ToLower(strings.TrimSpace(current.SaveAudience))
		if saveAud == "" {
			saveAud = "everyone"
		}
	case "nobody", "only_me", "off", "none":
		saveAud = "nobody"
	case "close_friends":
	case "followers", "followers_except":
		saveAud = "followers"
	case "everyone", "public", "all":
		saveAud = "everyone"
	default:
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_save_audience", "Save permission must be nobody, close_friends, followers, or everyone")
		return
	}

	updated, err := h.users.UpdateUserPrivacySettings(r.Context(), userID, profile.PrivacySettingsInput{
		IsPublic:        isPub,
		DefaultAudience: aud,
		AllowComments:   allowComments,
		AllowReactions:  allowReactions,
		ShowLocation:    showLoc,
		SaveAudience:    saveAud,
		AllowSharing:    allowSharing,
	})
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not save privacy settings")
		return
	}
	_ = h.users.TouchUserActivity(r.Context(), userID)
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (h *UserSettingsHandler) UpdateLoginAlerts(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	updated, err := h.users.UpdateLoginAlerts(r.Context(), userID, req.Enabled)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not update login alerts setting")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"user": updated, "login_alerts_enabled": updated.LoginAlertsEnabled})
}

func (h *UserSettingsHandler) HeartbeatPresence(w http.ResponseWriter, r *http.Request) {
	claims, ok := session.ReadAuthenticatedClaims(r.Context())
	if !ok || claims.UserID == "" {
		httpkit.WriteError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	_ = h.users.TouchUserActivity(r.Context(), claims.UserID)
	if h.sessions != nil && claims.SessionID != "" {
		_ = h.sessions.TouchSession(r.Context(), claims.SessionID, session.ExtractClientIP(r))
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"active": true})
}

func (h *UserSettingsHandler) GetAccountData(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	user, err := h.users.GetUserByID(r.Context(), userID)
	if err != nil {
		httpkit.WriteError(w, http.StatusNotFound, "user_not_found", "Account not found")
		return
	}
	sessionsCount := 0
	if h.sessions != nil {
		if rows, err := h.sessions.ListActiveSessions(r.Context(), userID); err == nil {
			sessionsCount = len(rows)
		}
	}
	var pub social.PublicProfile
	if h.social != nil {
		pub, _ = h.social.GetPublicProfile(r.Context(), userID, userID)
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"exported_at": time.Now().UTC(),
		"account":     user,
		"stats": map[string]any{
			"followers_count":       pub.FollowersCount,
			"following_count":       pub.FollowingCount,
			"active_statuses_count": pub.ActiveStatuses,
			"active_sessions_count": sessionsCount,
		},
	})
}
