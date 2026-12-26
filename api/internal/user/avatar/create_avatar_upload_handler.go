package avatar

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/platform/storage"
	"github.com/google/uuid"
)

const MaxAvatarBytes int64 = 5 << 20 // 5 MiB

var allowedAvatarExtensions = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

type CreateAvatarUploadHandler struct {
	presigner *storage.R2Presigner
}

func NewCreateAvatarUploadHandler(presigner *storage.R2Presigner) *CreateAvatarUploadHandler {
	return &CreateAvatarUploadHandler{presigner: presigner}
}

func (h *CreateAvatarUploadHandler) CreateAvatarUploadURL(w http.ResponseWriter, r *http.Request) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	if h.presigner == nil {
		httpkit.WriteError(w, http.StatusServiceUnavailable, "storage_not_configured", "Avatar storage is not configured on the server yet")
		return
	}

	var req struct {
		ContentType string `json:"content_type"`
		ByteSize    int64  `json:"byte_size"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	contentType := strings.ToLower(strings.TrimSpace(req.ContentType))
	ext, allowed := allowedAvatarExtensions[contentType]
	if !allowed {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_content_type", "Avatar must be image/jpeg, image/png, or image/webp")
		return
	}
	if req.ByteSize <= 0 || req.ByteSize > MaxAvatarBytes {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_file_size", "Avatar file size must be between 1 byte and 5 MB")
		return
	}

	objectKey := fmt.Sprintf("avatars/%s/%s%s", userID, uuid.NewString(), ext)
	upload, err := h.presigner.PresignPutObject(objectKey, contentType, 5*time.Minute)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "storage_error", "Could not prepare avatar upload")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, upload)
}
