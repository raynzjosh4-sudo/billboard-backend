package statusmedia

import (
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/platform/storage"
	"github.com/google/uuid"
)

const (
	MaxStatusVideoBytes      = 25 * 1024 * 1024 // 25 MiB max after on-device 720p compression
	MaxStatusVideoDurationMs = 90_000           // 90 seconds max (WhatsApp-style status cap)
	MaxStatusThumbBytes      = 512 * 1024       // 512 KiB max for poster frame thumb.webp
)

type CreateStatusVideoUploadHandler struct {
	presigner *storage.R2Presigner
}

func NewCreateStatusVideoUploadHandler(presigner *storage.R2Presigner) *CreateStatusVideoUploadHandler {
	return &CreateStatusVideoUploadHandler{presigner: presigner}
}

func (h *CreateStatusVideoUploadHandler) CreateStatusVideoUploadURL(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	if h.presigner == nil {
		httpkit.WriteError(w, http.StatusServiceUnavailable, "storage_not_configured", "Status media storage is not configured yet")
		return
	}

	var req struct {
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
		ThumbBytes  int64  `json:"thumb_bytes"`
		DurationMs  int    `json:"duration_ms"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	canonicalType, ext, valid := normalizeVideoContentType(req.ContentType)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_content_type",
			"Video must be video/mp4, video/quicktime, or video/webm")
		return
	}
	if req.SizeBytes <= 0 || req.SizeBytes > MaxStatusVideoBytes {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_file_size",
			"Video file size must be between 1 byte and 25 MB")
		return
	}
	if req.ThumbBytes < 0 || req.ThumbBytes > MaxStatusThumbBytes {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_thumb_size",
			"Video thumbnail must be 512 KB or smaller")
		return
	}
	if req.DurationMs < 0 || req.DurationMs > MaxStatusVideoDurationMs {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_duration",
			"Video status duration must be 90 seconds or less")
		return
	}
	if req.Width < 0 || req.Height < 0 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_dimensions",
			"Video dimensions must be non-negative")
		return
	}

	videoID := uuid.NewString()
	baseKey := "statuses/" + userID + "/" + videoID
	videoKey := baseKey + "/source" + ext
	thumbKey := baseKey + "/thumb.webp"

	videoUpload, err := h.presigner.PresignPutObject(videoKey, canonicalType, 15*time.Minute)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "presign_failed", "Could not prepare video upload URL")
		return
	}
	thumbUpload, err := h.presigner.PresignPutObject(thumbKey, "image/webp", 15*time.Minute)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "presign_failed", "Could not prepare video thumbnail upload URL")
		return
	}

	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"video_id":         videoID,
		"base_key":         baseKey,
		"object_key":       videoUpload.ObjectKey,
		"content_type":     canonicalType,
		"upload_url":       videoUpload.UploadURL,
		"media_url":        videoUpload.PublicURL,
		"thumb_upload_url": thumbUpload.UploadURL,
		"thumb_url":        thumbUpload.PublicURL,
		"expires_at":       videoUpload.ExpiresAt,
	})
}

func normalizeVideoContentType(raw string) (canonicalType string, ext string, ok bool) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexByte(clean, ';'); idx >= 0 {
		clean = strings.TrimSpace(clean[:idx])
	}
	switch clean {
	case "", "video/mp4":
		return "video/mp4", ".mp4", true
	case "video/quicktime", "video/mov":
		return "video/quicktime", ".mov", true
	case "video/webm":
		return "video/webm", ".webm", true
	default:
		return "", "", false
	}
}
