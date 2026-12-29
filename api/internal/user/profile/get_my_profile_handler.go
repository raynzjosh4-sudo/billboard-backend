package profile

import (
	"errors"
	"net/http"

	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
)

type GetMyProfileHandler struct {
	users           UserStore
	readUserID      func(http.ResponseWriter, *http.Request) (string, bool)
}

func NewGetMyProfileHandler(
	users UserStore,
	readUserID func(http.ResponseWriter, *http.Request) (string, bool),
) *GetMyProfileHandler {
	return &GetMyProfileHandler{users: users, readUserID: readUserID}
}

func (h *GetMyProfileHandler) GetMyProfile(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.readUserID(w, r)
	if !ok {
		return
	}
	_ = h.users.TouchUserActivity(r.Context(), userID)
	user, err := h.users.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusNotFound, "user_not_found", "User no longer exists")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load profile")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"user":          user,
		"needs_country": user.NeedsCountry(),
		"needs_profile": user.NeedsProfile(),
	})
}
