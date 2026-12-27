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
	MaxStatusAudioBytes      = 10 * 1024 * 1024 // 10 MiB max per voice/audio status
	MaxStatusAudioDurationMs = 120_000          // 2 minutes max
)

type CreateStatusAudioUploadHandler struct {
	presigner *storage.R2Presigner
}

func NewCreateStatusAudioUploadHandler(presigner *storage.R2Presigner) *CreateStatusAudioUploadHandler {
	return &CreateStatusAudioUploadHandler{presigner: presigner}
}

func (h *CreateStatusAudioUploadHandler) CreateStatusAudioUploadURL(w http.ResponseWriter, r *http.Request) {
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
		DurationMs  int    `json:"duration_ms"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	canonicalType, ext, valid := normalizeAudioContentType(req.ContentType)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_content_type",
			"Audio must be audio/mp4, audio/m4a, audio/aac, audio/ogg, audio/mpeg, audio/webm, or audio/wav")
		return
	}
	if req.SizeBytes <= 0 || req.SizeBytes > MaxStatusAudioBytes {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_file_size",
			"Audio file size must be between 1 byte and 10 MB")
		return
	}
	if req.DurationMs < 0 || req.DurationMs > MaxStatusAudioDurationMs {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_duration",
			"Audio status duration must be 2 minutes or less")
		return
	}

	audioID := uuid.NewString()
	objectKey := "statuses/" + userID + "/" + audioID + "/voice" + ext
	upload, err := h.presigner.PresignPutObject(objectKey, canonicalType, 10*time.Minute)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "presign_failed", "Could not prepare audio upload URL")
		return
	}

	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"audio_id":     audioID,
		"object_key":   upload.ObjectKey,
		"content_type": canonicalType,
		"upload_url":   upload.UploadURL,
		"media_url":    upload.PublicURL,
		"expires_at":   upload.ExpiresAt,
	})
}

func normalizeAudioContentType(raw string) (canonicalType string, ext string, ok bool) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexByte(clean, ';'); idx >= 0 {
		clean = strings.TrimSpace(clean[:idx])
	}
	switch clean {
	case "", "audio/mp4", "audio/m4a", "audio/x-m4a":
		return "audio/mp4", ".m4a", true
	case "audio/aac":
		return "audio/aac", ".aac", true
	case "audio/ogg", "audio/opus":
		return "audio/ogg", ".ogg", true
	case "audio/mpeg", "audio/mp3":
		return "audio/mpeg", ".mp3", true
	case "audio/webm":
		return "audio/webm", ".webm", true
	case "audio/wav", "audio/x-wav":
		return "audio/wav", ".wav", true
	default:
		return "", "", false
	}
}
