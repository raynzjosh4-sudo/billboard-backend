package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"billboard-backent/api/internal/model"
	"billboard-backent/api/internal/store"
)

var (
	countryCodeRe = regexp.MustCompile(`^[A-Z]{2}$`)
	usernameRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9._]{1,22}[a-z0-9]$`)
)

// ProfileHandler exposes per-field PATCH endpoints (never one giant update-all API).
type ProfileHandler struct {
	store store.AuthStore
}

func NewProfileHandler(s store.AuthStore) *ProfileHandler {
	return &ProfileHandler{store: s}
}

func (h *ProfileHandler) UpdateCountry(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireClaims(w, r)
	if !ok {
		return
	}
	var req struct {
		CountryCode string `json:"country_code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.CountryCode))
	if !countryCodeRe.MatchString(code) {
		writeError(w, http.StatusBadRequest, "invalid_country", "country_code must be a 2-letter ISO code (e.g. UG)")
		return
	}
	user, err := h.store.UpdateUserCountry(r.Context(), claims.UserID, code)
	writeProfileUpdate(w, user, err)
}

func (h *ProfileHandler) UpdateDisplayName(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireClaims(w, r)
	if !ok {
		return
	}
	var req struct {
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body")
		return
	}
	name := strings.TrimSpace(req.DisplayName)
	length := utf8.RuneCountInString(name)
	if length < 1 || length > 50 {
		writeError(w, http.StatusBadRequest, "invalid_display_name", "display_name must be 1 to 50 characters")
		return
	}
	user, err := h.store.UpdateUserDisplayName(r.Context(), claims.UserID, name)
	writeProfileUpdate(w, user, err)
}

func (h *ProfileHandler) UpdateUsername(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireClaims(w, r)
	if !ok {
		return
	}
	var req struct {
		Username string `json:"username"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body")
		return
	}
	username := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(req.Username)), "@")
	if !usernameRe.MatchString(username) {
		writeError(w, http.StatusBadRequest, "invalid_username", "username must be 3-24 chars using letters, numbers, dot, or underscore")
		return
	}
	user, err := h.store.UpdateUserUsername(r.Context(), claims.UserID, username)
	writeProfileUpdate(w, user, err)
}

func (h *ProfileHandler) UpdateBio(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireClaims(w, r)
	if !ok {
		return
	}
	var req struct {
		Bio string `json:"bio"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body")
		return
	}
	bio := strings.TrimSpace(req.Bio)
	if utf8.RuneCountInString(bio) > 160 {
		writeError(w, http.StatusBadRequest, "invalid_bio", "bio must be 160 characters or fewer")
		return
	}
	user, err := h.store.UpdateUserBio(r.Context(), claims.UserID, bio)
	writeProfileUpdate(w, user, err)
}

func (h *ProfileHandler) UpdateLocation(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireClaims(w, r)
	if !ok {
		return
	}
	var req struct {
		LocationLabel string `json:"location_label"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body")
		return
	}
	loc := strings.TrimSpace(req.LocationLabel)
	if utf8.RuneCountInString(loc) > 80 {
		writeError(w, http.StatusBadRequest, "invalid_location", "location_label must be 80 characters or fewer")
		return
	}
	user, err := h.store.UpdateUserLocation(r.Context(), claims.UserID, loc)
	writeProfileUpdate(w, user, err)
}

func (h *ProfileHandler) UpdateAvatar(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireClaims(w, r)
	if !ok {
		return
	}
	var req struct {
		AvatarURL string `json:"avatar_url"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body")
		return
	}
	avatar := strings.TrimSpace(req.AvatarURL)
	if utf8.RuneCountInString(avatar) > 500 {
		writeError(w, http.StatusBadRequest, "invalid_avatar", "avatar_url is too long")
		return
	}
	user, err := h.store.UpdateUserAvatar(r.Context(), claims.UserID, avatar)
	writeProfileUpdate(w, user, err)
}

func requireClaims(w http.ResponseWriter, r *http.Request) (userClaims, bool) {
	c, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return userClaims{}, false
	}
	return userClaims{UserID: c.UserID}, true
}

type userClaims struct{ UserID string }

func writeProfileUpdate(w http.ResponseWriter, user model.User, err error) {
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "user_not_found", "User no longer exists")
		case errors.Is(err, store.ErrUsernameTaken):
			writeError(w, http.StatusConflict, "username_taken", "That username is already taken")
		default:
			writeError(w, http.StatusInternalServerError, "db_error", "Could not update profile")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":          user,
		"needs_country": user.NeedsCountry(),
		"needs_profile": user.NeedsProfile(),
	})
}
