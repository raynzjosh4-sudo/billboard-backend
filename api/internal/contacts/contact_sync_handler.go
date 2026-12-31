package contacts

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/social"
)

const (
	MaxContactHashesPerSync = 2000
	MaxSyncBodyBytes        = 256 * 1024
)

type ContactSyncHandler struct {
	socialStore social.SocialStore
}

func NewContactSyncHandler(socialStore social.SocialStore) *ContactSyncHandler {
	return &ContactSyncHandler{socialStore: socialStore}
}

func (h *ContactSyncHandler) SyncHashedContacts(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxSyncBodyBytes)
	var req struct {
		Hashes []social.ContactHashEntry `json:"hashes"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_json", "Invalid contact hash payload")
		return
	}
	if len(req.Hashes) > MaxContactHashesPerSync {
		httpkit.WriteError(w, http.StatusBadRequest, "too_many_contacts", "Maximum 2000 contact hashes per batch")
		return
	}

	seen := make(map[string]bool, len(req.Hashes))
	validEntries := make([]social.ContactHashEntry, 0, len(req.Hashes))
	rawHashes := make([]string, 0, len(req.Hashes))
	for _, entry := range req.Hashes {
		hStr := strings.ToLower(strings.TrimSpace(entry.Hash))
		if !IsValidSHA256Hex(hStr) || seen[hStr] {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(entry.Kind))
		if kind != "email" {
			kind = "phone"
		}
		seen[hStr] = true
		validEntries = append(validEntries, social.ContactHashEntry{Hash: hStr, Kind: kind})
		rawHashes = append(rawHashes, hStr)
	}

	if len(validEntries) > 0 {
		if err := h.socialStore.ReplaceContactHashes(r.Context(), ownerID, validEntries); err != nil {
			log.Printf("ERROR contact_sync_save_failed user=%s count=%d error=%v", ownerID, len(validEntries), err)
			msg := "Could not save contact hashes"
			if strings.Contains(err.Error(), "user_contact_hashes") && strings.Contains(err.Error(), "does not exist") {
				msg = "Contact sync table missing — run migration 006 in Supabase"
			}
			httpkit.WriteError(w, http.StatusInternalServerError, "db_error", msg)
			return
		}
	}
	matches, err := h.socialStore.MatchContactUsers(r.Context(), ownerID, rawHashes)
	if err != nil {
		log.Printf("ERROR contact_sync_match_failed user=%s count=%d error=%v", ownerID, len(rawHashes), err)
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not match contacts")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"synced_count": len(validEntries),
		"matches":      matches,
	})
}

func (h *ContactSyncHandler) ClearSyncedContacts(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	if err := h.socialStore.DeleteContactHashes(r.Context(), ownerID); err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not clear contacts")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"cleared": true})
}

func (h *ContactSyncHandler) ListSyncedContacts(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	matches, err := h.socialStore.ListSyncedContactMatches(r.Context(), ownerID)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load synced contacts")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"matches": matches})
}
