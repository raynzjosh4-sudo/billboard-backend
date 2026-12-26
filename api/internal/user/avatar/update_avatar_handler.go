package avatar

import (
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type UpdateAvatarHandler struct {
	users profile.UserStore
}

func NewUpdateAvatarHandler(users profile.UserStore) *UpdateAvatarHandler {
	return &UpdateAvatarHandler{users: users}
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
	user, err := h.users.UpdateUserAvatar(r.Context(), userID, cleaned)
	profile.WriteUserUpdateResult(w, user, err)
}
