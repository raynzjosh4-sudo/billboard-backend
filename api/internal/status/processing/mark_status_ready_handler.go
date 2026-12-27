package statusprocessing

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	statusmodel "billboard-backent/api/internal/status/model"
	"github.com/go-chi/chi/v5"
)

const maxCallbackBodyBytes = 16 * 1024

type MarkStatusReadyHandler struct {
	statuses      statusmodel.StatusStore
	signingSecret string
}

func NewMarkStatusReadyHandler(statuses statusmodel.StatusStore, signingSecret string) *MarkStatusReadyHandler {
	return &MarkStatusReadyHandler{
		statuses:      statuses,
		signingSecret: strings.TrimSpace(signingSecret),
	}
}

func (h *MarkStatusReadyHandler) MarkStatusHLSReady(w http.ResponseWriter, r *http.Request) {
	statusID := strings.TrimSpace(chi.URLParam(r, "statusID"))
	if statusID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_status_id", "Status ID is required")
		return
	}

	rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCallbackBodyBytes))
	if err != nil {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_body", "Could not read callback payload")
		return
	}
	sig := r.Header.Get("X-Billboard-Signature")
	if !VerifyHMACSignature(h.signingSecret, rawBody, sig) {
		httpkit.WriteError(w, http.StatusUnauthorized, "invalid_signature", "Invalid worker signature")
		return
	}

	var req struct {
		HLSURL          string `json:"hls_url"`
		ThumbURL        string `json:"thumb_url"`
		ProcessingState string `json:"processing_state"`
	}
	dec := json.NewDecoder(strings.NewReader(string(rawBody)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_json", "Invalid callback JSON")
		return
	}

	state := strings.ToLower(strings.TrimSpace(req.ProcessingState))
	if state == "" {
		state = statusmodel.ProcessingReady
	}
	if state != statusmodel.ProcessingReady && state != statusmodel.ProcessingFailed {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_state", "processing_state must be ready or failed")
		return
	}
	hlsURL := strings.TrimSpace(req.HLSURL)
	if hlsURL != "" && !strings.HasPrefix(hlsURL, "https://") {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_hls_url", "hls_url must be an https:// URL")
		return
	}
	thumbURL := strings.TrimSpace(req.ThumbURL)
	if thumbURL != "" && !strings.HasPrefix(thumbURL, "https://") {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_thumb_url", "thumb_url must be an https:// URL")
		return
	}

	updated, err := h.statuses.MarkStatusHLSReady(r.Context(), statusID, hlsURL, thumbURL, state)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			httpkit.WriteError(w, http.StatusNotFound, "not_found", "Status not found")
			return
		}
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not update status processing state")
		return
	}

	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"status": updated})
}
