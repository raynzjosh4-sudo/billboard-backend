package statuscreate

import (
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/platform/storage"
	statusmodel "billboard-backent/api/internal/status/model"
	statusprocessing "billboard-backent/api/internal/status/processing"
)

type CreateStatusHandler struct {
	statuses        statusmodel.StatusStore
	r2              *storage.R2Presigner
	dispatcher      *statusprocessing.VideoTranscodeDispatcher
	onStatusCreated func(userID, statusID, caption string)
}

func (h *CreateStatusHandler) SetOnStatusCreated(fn func(userID, statusID, caption string)) {
	h.onStatusCreated = fn
}

func NewCreateStatusHandler(
	statuses statusmodel.StatusStore,
	r2 *storage.R2Presigner,
	dispatcher *statusprocessing.VideoTranscodeDispatcher,
) *CreateStatusHandler {
	return &CreateStatusHandler{statuses: statuses, r2: r2, dispatcher: dispatcher}
}

func (h *CreateStatusHandler) CreateStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	var req CreateStatusRequest
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	if code, msg, valid := ValidateAndNormalizeRequest(&req); !valid {
		httpkit.WriteError(w, http.StatusBadRequest, code, msg)
		return
	}

	// Verify any supplied media URLs belong to this caller's R2 statuses prefix.
	if req.MediaURL != "" && !h.isOwnedStatusURL(userID, req.MediaURL) {
		httpkit.WriteError(w, http.StatusForbidden, "invalid_media_owner", "Media URL does not belong to your account")
		return
	}
	if req.ThumbURL != "" && !h.isOwnedStatusURL(userID, req.ThumbURL) {
		httpkit.WriteError(w, http.StatusForbidden, "invalid_media_owner", "Thumbnail URL does not belong to your account")
		return
	}

	procState := statusmodel.ProcessingReady
	shouldDispatchVideo := false
	if req.Kind == statusmodel.KindVideo {
		if req.MediaURL == "" {
			procState = statusmodel.ProcessingUploading
		} else if h.dispatcher != nil && h.dispatcher.IsEnabled() {
			procState = statusmodel.ProcessingTranscode
			shouldDispatchVideo = true
		}
	}

	created, wasDuplicate, err := h.statuses.CreateStatus(r.Context(), statusmodel.CreateStatusInput{
		UserID:          userID,
		Kind:            req.Kind,
		Caption:         req.Caption,
		MediaURL:        req.MediaURL,
		ThumbURL:        req.ThumbURL,
		ProcessingState: procState,
		DominantColor:   req.DominantColor,
		MediaWidth:      req.MediaWidth,
		MediaHeight:     req.MediaHeight,
		DurationMs:      req.DurationMs,
		Audience:        req.Audience,
		PollScope:       req.PollScope,
		LocationLabel:   req.LocationLabel,
		MetaJSON:        req.MetaJSON,
		MediaItemsJSON:  req.MediaItemsJSON,
		IdempotencyKey:  req.IdempotencyKey,
		ExpiresAt:       time.Now().UTC().Add(statusmodel.StatusTTL),
	})
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not create status")
		return
	}

	if shouldDispatchVideo && !wasDuplicate && h.r2 != nil {
		sourceKey := h.r2.ExtractObjectKey(req.MediaURL)
		thumbKey := h.r2.ExtractObjectKey(req.ThumbURL)
		h.dispatcher.DispatchAsync(created.ID, userID, sourceKey, thumbKey)
	}
	if !wasDuplicate && h.onStatusCreated != nil {
		h.onStatusCreated(userID, created.ID, created.Caption)
	}

	statusCode := http.StatusCreated
	if wasDuplicate {
		statusCode = http.StatusOK
	}
	httpkit.WriteJSON(w, statusCode, map[string]any{
		"status":    created,
		"duplicate": wasDuplicate,
	})
}

func (h *CreateStatusHandler) isOwnedStatusURL(userID, rawURL string) bool {
	if h.r2 == nil {
		return strings.HasPrefix(rawURL, "https://")
	}
	base := strings.TrimRight(h.r2.PublicBaseURL(), "/")
	prefix := base + "/statuses/" + userID + "/"
	return strings.HasPrefix(rawURL, prefix)
}
