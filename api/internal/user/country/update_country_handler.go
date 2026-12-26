package country

import (
	"net/http"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/user/profile"
)

type UpdateCountryHandler struct {
	users profile.UserStore
}

func NewUpdateCountryHandler(users profile.UserStore) *UpdateCountryHandler {
	return &UpdateCountryHandler{users: users}
}

func (h *UpdateCountryHandler) UpdateUserCountry(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		CountryCode string `json:"country_code"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	code, valid := ValidateCountryCode(req.CountryCode)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_country", "country_code must be a 1 to 4 digit calling code (e.g. 256)")
		return
	}
	user, err := h.users.UpdateUserCountry(r.Context(), userID, code)
	profile.WriteUserUpdateResult(w, user, err)
}
