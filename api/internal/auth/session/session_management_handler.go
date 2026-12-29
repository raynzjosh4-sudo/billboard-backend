package session

import (
	"errors"
	"net/http"
	"strings"

	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	"github.com/go-chi/chi/v5"
)

type SessionManagementHandler struct {
	sessions SessionStore
}

func NewSessionManagementHandler(sessions SessionStore) *SessionManagementHandler {
	return &SessionManagementHandler{sessions: sessions}
}

func (h *SessionManagementHandler) ListMySessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := ReadAuthenticatedClaims(r.Context())
	if !ok || claims.UserID == "" {
		httpkit.WriteError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	_ = h.sessions.TouchSession(r.Context(), claims.SessionID, ExtractClientIP(r))
	rows, err := h.sessions.ListActiveSessions(r.Context(), claims.UserID)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load active sessions")
		return
	}
	out := make([]SessionInfo, 0, len(rows))
	for _, s := range rows {
		dev := s.DeviceName
		if dev == "" {
			dev = "Billboard Android"
		}
		out = append(out, SessionInfo{
			ID:         s.ID,
			DeviceID:   s.DeviceID,
			DeviceName: dev,
			IPAddress:  s.IPAddress,
			IsCurrent:  s.ID == claims.SessionID,
			LastSeenAt: s.LastSeenAt,
			CreatedAt:  s.CreatedAt,
			ExpiresAt:  s.ExpiresAt,
		})
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

func (h *SessionManagementHandler) RevokeSingleSession(w http.ResponseWriter, r *http.Request) {
	claims, ok := ReadAuthenticatedClaims(r.Context())
	if !ok || claims.UserID == "" {
		httpkit.WriteError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	sessID := strings.TrimSpace(chi.URLParam(r, "sessionID"))
	if sessID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_id", "Session ID is required")
		return
	}
	if err := h.sessions.RevokeSessionByID(r.Context(), claims.UserID, sessID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusNotFound, "session_not_found", "Session not found")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not revoke session")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": sessID})
}

func (h *SessionManagementHandler) RevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := ReadAuthenticatedClaims(r.Context())
	if !ok || claims.UserID == "" {
		httpkit.WriteError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	revokedCount, err := h.sessions.RevokeOtherSessions(r.Context(), claims.UserID, claims.SessionID)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not revoke other sessions")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"revoked_count": revokedCount})
}
