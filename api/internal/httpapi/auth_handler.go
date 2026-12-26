package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth"
	"billboard-backent/api/internal/model"
	"billboard-backent/api/internal/store"
)

type AuthHandler struct {
	store  store.AuthStore
	google *auth.GoogleVerifier
	tokens *auth.TokenManager
}

func NewAuthHandler(s store.AuthStore, g *auth.GoogleVerifier, t *auth.TokenManager) *AuthHandler {
	return &AuthHandler{store: s, google: g, tokens: t}
}

type googleAuthRequest struct {
	IDToken  string `json:"id_token"`
	DeviceID string `json:"device_id"`
}

func (h *AuthHandler) GoogleSignIn(w http.ResponseWriter, r *http.Request) {
	var req googleAuthRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body")
		return
	}

	identity, err := h.google.Verify(r.Context(), req.IDToken)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_google_token", err.Error())
		return
	}

	user, isNew, err := h.store.UpsertGoogleUser(r.Context(), *identity)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "Could not sign in user")
		return
	}

	plainRefresh, refreshHash, err := auth.NewRefreshToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token_error", "Could not issue refresh token")
		return
	}
	expiresAt := time.Now().UTC().Add(h.tokens.RefreshTTL())
	sess, err := h.store.CreateSession(r.Context(), user.ID, strings.TrimSpace(req.DeviceID), refreshHash, expiresAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "Could not create session")
		return
	}

	accessToken, err := h.tokens.SignAccessToken(user.ID, sess.ID, sess.DeviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token_error", "Could not sign access token")
		return
	}

	writeJSON(w, http.StatusOK, model.AuthResponse{
		User: user,
		Tokens: model.AuthTokens{
			AccessToken:      accessToken,
			RefreshToken:     plainRefresh,
			TokenType:        "Bearer",
			ExpiresInSeconds: int64(h.tokens.AccessTTL().Seconds()),
		},
		IsNewUser:    isNew,
		NeedsCountry: user.NeedsCountry(),
		NeedsProfile: user.NeedsProfile(),
	})
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.RefreshToken) == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "refresh_token is required")
		return
	}

	oldHash := auth.HashToken(strings.TrimSpace(req.RefreshToken))
	newPlain, newHash, err := auth.NewRefreshToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token_error", "Could not generate token")
		return
	}
	newExpires := time.Now().UTC().Add(h.tokens.RefreshTTL())
	sess, user, err := h.store.RotateSession(r.Context(), oldHash, newHash, newExpires)
	if err != nil {
		if errors.Is(err, store.ErrInvalidToken) {
			writeError(w, http.StatusUnauthorized, "invalid_refresh_token", "Refresh token is invalid or expired")
			return
		}
		writeError(w, http.StatusInternalServerError, "db_error", "Could not refresh session")
		return
	}

	accessToken, err := h.tokens.SignAccessToken(user.ID, sess.ID, sess.DeviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token_error", "Could not sign access token")
		return
	}

	writeJSON(w, http.StatusOK, model.AuthResponse{
		User: user,
		Tokens: model.AuthTokens{
			AccessToken:      accessToken,
			RefreshToken:     newPlain,
			TokenType:        "Bearer",
			ExpiresInSeconds: int64(h.tokens.AccessTTL().Seconds()),
		},
		IsNewUser:    false,
		NeedsCountry: user.NeedsCountry(),
		NeedsProfile: user.NeedsProfile(),
	})
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.RefreshToken) == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "refresh_token is required")
		return
	}
	_ = h.store.RevokeSessionByHash(r.Context(), auth.HashToken(strings.TrimSpace(req.RefreshToken)))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	user, err := h.store.GetUserByID(r.Context(), claims.UserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user_not_found", "User no longer exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "db_error", "Could not load profile")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":          user,
		"needs_country": user.NeedsCountry(),
		"needs_profile": user.NeedsProfile(),
	})
}
