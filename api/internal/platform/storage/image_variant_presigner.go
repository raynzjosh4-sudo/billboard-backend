package storage

import (
	"fmt"
	"strings"
	"time"
)

// ImageVariantSpec describes the max byte size allowed for one compressed tier.
type ImageVariantSpec struct {
	Name     string
	MaxBytes int64
}

// ImageVariantSizes carries the client-reported compressed byte sizes for all 3 tiers.
type ImageVariantSizes struct {
	ThumbBytes  int64 `json:"thumb_bytes"`
	MediumBytes int64 `json:"medium_bytes"`
	HighBytes   int64 `json:"high_bytes"`
}

// ImageDimensions stores the final rendered pixel width & height of an uploaded image
// so UI clients can fit containers cleanly before downloading a single byte.
type ImageDimensions struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ThreeTierUploadSet holds the 3 short-lived R2 PUT URLs for thumb, medium, and high WebP variants.
type ThreeTierUploadSet struct {
	ImageID     string          `json:"image_id"`
	BaseKey     string          `json:"base_key"`
	ContentType string          `json:"content_type"`
	Width       int             `json:"width,omitempty"`
	Height      int             `json:"height,omitempty"`
	Thumb       PresignedUpload `json:"thumb"`
	Medium      PresignedUpload `json:"medium"`
	High        PresignedUpload `json:"high"`
	ExpiresAt   time.Time       `json:"expires_at"`
}

// ImageCategoryPolicy defines safe per-tier byte limits for any upload domain (avatars, statuses, polls).
type ImageCategoryPolicy struct {
	FolderPrefix string
	ThumbMax     int64
	MediumMax    int64
	HighMax      int64
}

var (
	AvatarImagePolicy = ImageCategoryPolicy{
		FolderPrefix: "avatars",
		ThumbMax:     50 << 10,  // 50 KiB
		MediumMax:    220 << 10, // 220 KiB
		HighMax:      700 << 10, // 700 KiB
	}
	StatusImagePolicy = ImageCategoryPolicy{
		FolderPrefix: "statuses",
		ThumbMax:     60 << 10,   // 60 KiB
		MediumMax:    350 << 10,  // 350 KiB
		HighMax:      1800 << 10, // ~1.8 MiB
	}
	PollOptionImagePolicy = ImageCategoryPolicy{
		FolderPrefix: "polls",
		ThumbMax:     50 << 10,
		MediumMax:    220 << 10,
		HighMax:      600 << 10,
	}
)

var allowedVariantExtensions = map[string]string{
	"image/webp": ".webp",
	"image/jpeg": ".jpg",
	"image/png":  ".png",
}

func ValidateImageVariantSizes(sizes ImageVariantSizes, policy ImageCategoryPolicy) error {
	specs := []struct {
		spec  ImageVariantSpec
		value int64
	}{
		{ImageVariantSpec{Name: "thumb", MaxBytes: policy.ThumbMax}, sizes.ThumbBytes},
		{ImageVariantSpec{Name: "medium", MaxBytes: policy.MediumMax}, sizes.MediumBytes},
		{ImageVariantSpec{Name: "high", MaxBytes: policy.HighMax}, sizes.HighBytes},
	}
	for _, item := range specs {
		if item.value <= 0 || item.value > item.spec.MaxBytes {
			return fmt.Errorf("%s image size must be between 1 byte and %d bytes", item.spec.Name, item.spec.MaxBytes)
		}
	}
	return nil
}

func ValidateImageDimensions(dims ImageDimensions, minWidth, minHeight int) error {
	if dims.Width == 0 && dims.Height == 0 {
		return nil
	}
	if dims.Width < minWidth || dims.Height < minHeight {
		return fmt.Errorf("image dimensions must be at least %dx%d px", minWidth, minHeight)
	}
	if dims.Width > 10000 || dims.Height > 10000 {
		return fmt.Errorf("image dimensions must not exceed 10000x10000 px")
	}
	return nil
}

// PresignThreeTierImage generates 3 direct-to-R2 PUT URLs under one logical image folder:
// `<prefix>/<ownerID>/<imageID>/{thumb,medium,high}.<ext>`.
// When dims are provided, `?w=<W>&h=<H>` is appended to PublicURL so UIs know the exact
// aspect ratio before downloading the image bytes.
func (p *R2Presigner) PresignThreeTierImage(
	policy ImageCategoryPolicy,
	ownerID string,
	imageID string,
	contentType string,
	dims ImageDimensions,
	ttl time.Duration,
) (ThreeTierUploadSet, error) {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	ext, ok := allowedVariantExtensions[ct]
	if !ok {
		return ThreeTierUploadSet{}, fmt.Errorf("unsupported image content_type: %s", ct)
	}
	baseKey := fmt.Sprintf("%s/%s/%s", policy.FolderPrefix, ownerID, imageID)

	thumb, err := p.PresignPutObject(baseKey+"/thumb"+ext, ct, ttl)
	if err != nil {
		return ThreeTierUploadSet{}, err
	}
	medium, err := p.PresignPutObject(baseKey+"/medium"+ext, ct, ttl)
	if err != nil {
		return ThreeTierUploadSet{}, err
	}
	high, err := p.PresignPutObject(baseKey+"/high"+ext, ct, ttl)
	if err != nil {
		return ThreeTierUploadSet{}, err
	}

	if dims.Width > 0 && dims.Height > 0 {
		sizeQuery := fmt.Sprintf("?w=%d&h=%d", dims.Width, dims.Height)
		thumb.PublicURL += sizeQuery
		medium.PublicURL += sizeQuery
		high.PublicURL += sizeQuery
	}

	return ThreeTierUploadSet{
		ImageID:     imageID,
		BaseKey:     baseKey,
		ContentType: ct,
		Width:       dims.Width,
		Height:      dims.Height,
		Thumb:       thumb,
		Medium:      medium,
		High:        high,
		ExpiresAt:   high.ExpiresAt,
	}, nil
}
