package avatar

import (
	"context"
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/platform/storage"
	"billboard-backent/api/internal/user/profile"
)

type UpdateAvatarHandler struct {
	users     profile.UserStore
	presigner *storage.R2Presigner
}

func NewUpdateAvatarHandler(users profile.UserStore, presigner *storage.R2Presigner) *UpdateAvatarHandler {
	return &UpdateAvatarHandler{users: users, presigner: presigner}
}

func (h *UpdateAvatarHandler) UpdateUserAvatar(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		AvatarURL string `json:"avatar_url"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	cleaned, valid := ValidateAvatarURL(req.AvatarURL)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_avatar", "avatar_url must be empty or a valid https:// URL (max 500 chars)")
		return
	}

	// Ownership guard: when R2 storage is configured, custom avatars must live under
	// `<R2_PUBLIC_BASE_URL>/avatars/<callerUserID>/` so users cannot inject foreign URLs.
	if cleaned != "" && h.presigner != nil && h.presigner.PublicBaseURL() != "" {
		allowedPrefix := h.presigner.PublicBaseURL() + "/avatars/" + userID + "/"
		if !strings.HasPrefix(cleaned, allowedPrefix) {
			httpkit.WriteError(w, http.StatusForbidden, "invalid_avatar_owner", "avatar_url must belong to your uploaded Billboard media")
			return
		}
	}

	var previousURL string
	if prev, err := h.users.GetUserByID(r.Context(), userID); err == nil {
		previousURL = prev.AvatarURL
	}

	user, err := h.users.UpdateUserAvatar(r.Context(), userID, cleaned)
	if err == nil && h.presigner != nil && previousURL != "" && previousURL != cleaned {
		go deleteReplacedAvatarAsync(h.presigner, previousURL)
	}
	profile.WriteUserUpdateResult(w, user, err)
}

func deleteReplacedAvatarAsync(presigner *storage.R2Presigner, previousURL string) {
	if presigner.ExtractObjectKey(previousURL) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	presigner.DeleteThreeTierImageVariants(ctx, previousURL)
}
