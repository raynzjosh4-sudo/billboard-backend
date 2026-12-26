package session

import (
	"net/http"
	"strings"

	"billboard-backent/api/internal/platform/httpkit"
)

type LogoutSessionHandler struct {
	sessions SessionStore
}

func NewLogoutSessionHandler(sessions SessionStore) *LogoutSessionHandler {
	return &LogoutSessionHandler{sessions: sessions}
}

func (h *LogoutSessionHandler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	httpkit.DisableResponseCache(w)
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	rawRefresh := strings.TrimSpace(req.RefreshToken)
	if rawRefresh == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "bad_request", "refresh_token is required")
		return
	}
	_ = h.sessions.RevokeSessionByHash(r.Context(), HashRefreshToken(rawRefresh))
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
