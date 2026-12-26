package profile

import (
	"errors"
	"net/http"

	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
)

// WriteUserUpdateResult writes a consistent JSON response for every per-field PATCH endpoint.
func WriteUserUpdateResult(w http.ResponseWriter, user User, err error) {
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			httpkit.WriteError(w, http.StatusNotFound, "user_not_found", "User no longer exists")
		case errors.Is(err, db.ErrUsernameTaken):
			httpkit.WriteError(w, http.StatusConflict, "username_taken", "That username is already taken")
		default:
			httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not update profile")
		}
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"user":          user,
		"needs_country": user.NeedsCountry(),
		"needs_profile": user.NeedsProfile(),
	})
}
