package bio

import (
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type UpdateBioHandler struct {
	users profile.UserStore
}

func NewUpdateBioHandler(users profile.UserStore) *UpdateBioHandler {
	return &UpdateBioHandler{users: users}
}

func (h *UpdateBioHandler) UpdateUserBio(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Bio string `json:"bio"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	cleaned, valid := ValidateBio(req.Bio)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_bio", "bio must be 160 characters or fewer")
		return
	}
	user, err := h.users.UpdateUserBio(r.Context(), userID, cleaned)
	profile.WriteUserUpdateResult(w, user, err)
}
