package avatar

import (
	"net/http"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/platform/storage"
	"github.com/google/uuid"
)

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
		ThumbBytes  int64  `json:"thumb_bytes"`
		MediumBytes int64  `json:"medium_bytes"`
		HighBytes   int64  `json:"high_bytes"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}

	dims := storage.ImageDimensions{Width: req.Width, Height: req.Height}
	if err := storage.ValidateImageDimensions(dims, 160, 160); err != nil {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_dimensions", err.Error())
		return
	}

	contentType := strings.ToLower(strings.TrimSpace(req.ContentType))
	if contentType == "" {
		contentType = "image/webp"
	}
	if err := storage.ValidateImageVariantSizes(storage.ImageVariantSizes{
		ThumbBytes:  req.ThumbBytes,
		MediumBytes: req.MediumBytes,
		HighBytes:   req.HighBytes,
	}, storage.AvatarImagePolicy); err != nil {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_file_size", err.Error())
		return
	}

	imageID := uuid.NewString()
	uploads, err := h.presigner.PresignThreeTierImage(
		storage.AvatarImagePolicy,
		userID,
		imageID,
		contentType,
		dims,
		5*time.Minute,
	)
	if err != nil {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_content_type", "Avatar must be image/webp, image/jpeg, or image/png")
		return
	}

	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"image_id":     uploads.ImageID,
		"base_key":     uploads.BaseKey,
		"content_type": uploads.ContentType,
		"width":        uploads.Width,
		"height":       uploads.Height,
		"avatar_url":   uploads.High.PublicURL,
		"thumb":        uploads.Thumb,
		"medium":       uploads.Medium,
		"high":         uploads.High,
		"expires_at":   uploads.ExpiresAt,
	})
}
