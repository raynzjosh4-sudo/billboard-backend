package bells

import (
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/platform/storage"
	"github.com/google/uuid"
)

const MaxBellMediaBytes int64 = 25 * 1024 * 1024 // 25 MiB max per Bell file/document

type CreateBellMediaUploadHandler struct {
	presigner *storage.R2Presigner
}

func NewCreateBellMediaUploadHandler(presigner *storage.R2Presigner) *CreateBellMediaUploadHandler {
	return &CreateBellMediaUploadHandler{presigner: presigner}
}

func (h *CreateBellMediaUploadHandler) CreateBellMediaUploadURL(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	if h.presigner == nil {
		httpkit.WriteError(w, http.StatusServiceUnavailable, "storage_not_configured", "Bell media storage is not configured yet")
		return
	}

	var req struct {
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
		FileName    string `json:"file_name"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	canonicalType, ext, valid := normalizeBellMediaContentType(req.ContentType, req.FileName)
	if !valid {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_content_type",
			"Supported Bell files: PDF, TXT, DOC/DOCX, audio, image, or video")
		return
	}
	if req.SizeBytes <= 0 || req.SizeBytes > MaxBellMediaBytes {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_file_size",
			"Bell file size must be between 1 byte and 25 MB")
		return
	}

	mediaID := uuid.NewString()
	objectKey := "bells/" + userID + "/" + mediaID + ext
	upload, err := h.presigner.PresignPutObject(objectKey, canonicalType, 10*time.Minute)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "presign_failed", "Could not prepare Bell file upload URL")
		return
	}

	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"media_id":     mediaID,
		"object_key":   upload.ObjectKey,
		"content_type": canonicalType,
		"upload_url":   upload.UploadURL,
		"media_url":    upload.PublicURL,
		"expires_at":   upload.ExpiresAt,
	})
}

func normalizeBellMediaContentType(rawType, fileName string) (string, string, bool) {
	clean := strings.ToLower(strings.TrimSpace(rawType))
	if idx := strings.IndexByte(clean, ';'); idx >= 0 {
		clean = strings.TrimSpace(clean[:idx])
	}
	switch clean {
	case "application/pdf":
		return "application/pdf", ".pdf", true
	case "text/plain", "text/csv":
		return clean, ".txt", true
	case "application/msword":
		return clean, ".doc", true
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return clean, ".docx", true
	case "image/webp":
		return clean, ".webp", true
	case "image/jpeg", "image/jpg":
		return "image/jpeg", ".jpg", true
	case "image/png":
		return clean, ".png", true
	case "video/mp4":
		return clean, ".mp4", true
	case "audio/mp4", "audio/m4a", "audio/x-m4a":
		return "audio/mp4", ".m4a", true
	case "audio/aac", "audio/ogg", "audio/mpeg":
		return clean, "." + strings.TrimPrefix(clean, "audio/"), true
	case "", "application/octet-stream":
		if strings.EqualFold(filepath.Ext(strings.TrimSpace(fileName)), ".pdf") {
			return "application/pdf", ".pdf", true
		}
		return "", "", false
	default:
		return "", "", false
	}
}
