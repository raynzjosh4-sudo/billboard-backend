package displayname

import (
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type UpdateDisplayNameHandler struct {
	users profile.UserStore
}

func NewUpdateDisplayNameHandler(users profile.UserStore) *UpdateDisplayNameHandler {
	return &UpdateDisplayNameHandler{users: users}
}

func (h *UpdateDisplayNameHandler) UpdateUserDisplayName(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		DisplayName string `json:"display_name"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	name, valid := ValidateDisplayName(req.DisplayName)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_display_name", "display_name must be 1 to 50 characters")
		return
	}
	user, err := h.users.UpdateUserDisplayName(r.Context(), userID, name)
	profile.WriteUserUpdateResult(w, user, err)
}
