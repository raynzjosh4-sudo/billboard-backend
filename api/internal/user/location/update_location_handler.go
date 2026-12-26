package location

import (
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type UpdateLocationHandler struct {
	users profile.UserStore
}

func NewUpdateLocationHandler(users profile.UserStore) *UpdateLocationHandler {
	return &UpdateLocationHandler{users: users}
}

func (h *UpdateLocationHandler) UpdateUserLocation(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		LocationLabel string `json:"location_label"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	cleaned, valid := ValidateLocationLabel(req.LocationLabel)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_location", "location_label must be 80 characters or fewer")
		return
	}
	user, err := h.users.UpdateUserLocation(r.Context(), userID, cleaned)
	profile.WriteUserUpdateResult(w, user, err)
}
