package username

import (
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type UpdateUsernameHandler struct {
	users profile.UserStore
}

func NewUpdateUsernameHandler(users profile.UserStore) *UpdateUsernameHandler {
	return &UpdateUsernameHandler{users: users}
}

func (h *UpdateUsernameHandler) UpdateUserUsername(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Username string `json:"username"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	handle, valid := ValidateUsername(req.Username)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_username", "username must be 3-24 chars using letters, numbers, dot, or underscore")
		return
	}
	user, err := h.users.UpdateUserUsername(r.Context(), userID, handle)
	profile.WriteUserUpdateResult(w, user, err)
}
