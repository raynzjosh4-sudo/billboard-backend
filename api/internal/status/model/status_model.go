package statusmodel

import (
	"context"
	"encoding/json"
	"time"
)

const (
	KindPhoto   = "photo"
	KindVideo   = "video"
	KindText    = "text"
	KindVoice   = "voice"
	KindCollage = "collage"
	KindPoll    = "poll"

	AudiencePublic          = "public"
	AudienceFollowersExcept = "followers_except"
	AudienceCloseFriends    = "close_friends"

	StateActive  = "active"
	StateDeleted = "deleted"

	ProcessingUploading  = "uploading"
	ProcessingTranscode  = "processing"
	ProcessingReady      = "ready"
	ProcessingFailed     = "failed"

	StatusTTL = 24 * time.Hour
)

// ComputeCanSave evaluates whether viewerID is permitted to download or save a status owned by ownerID.
func ComputeCanSave(
	ownerID, viewerID, saveAudience string,
	isFollowing, isCloseFriend, isExcluded bool,
) bool {
	if ownerID != "" && ownerID == viewerID {
		return true
	}
	if isExcluded {
		return false
	}
	switch saveAudience {
	case "nobody", "only_me", "off", "none":
		return false
	case "close_friends":
		return isCloseFriend
	case "followers", "followers_except":
		return isFollowing
	default:
		return true
	}
}

type Status struct {
	ID              string          `json:"id"`
	UserID          string          `json:"user_id"`
	Kind            string          `json:"kind"`
	Caption         string          `json:"caption"`
	MediaURL        string          `json:"media_url"`
	ThumbURL        string          `json:"thumb_url"`
	HLSURL          string          `json:"hls_url"`
	ProcessingState string          `json:"processing_state"`
	DominantColor   string          `json:"dominant_color"`
	MediaWidth      int             `json:"media_width"`
	MediaHeight     int             `json:"media_height"`
	DurationMs      int             `json:"duration_ms"`
	Audience        string          `json:"audience"`
	PollScope       string          `json:"poll_scope"`
	LocationLabel   string          `json:"location_label"`
	MetaJSON        json.RawMessage `json:"meta_json"`
	MediaItemsJSON  json.RawMessage `json:"media_items_json"`
	IdempotencyKey  string          `json:"idempotency_key,omitempty"`
	StatusState     string          `json:"status_state"`
	ViewsCount      int             `json:"views_count"`
	ReactionsCount  int             `json:"reactions_count"`
	CommentsCount   int             `json:"comments_count"`
	SharesCount     int             `json:"shares_count"`
	RepliesCount    int             `json:"replies_count"`
	SaveAudience    string          `json:"save_audience,omitempty"`
	CanSave         bool            `json:"can_save"`
	AllowSharing    bool            `json:"allow_sharing"`
	CreatedAt       time.Time       `json:"created_at"`
	ExpiresAt       time.Time       `json:"expires_at"`
}

type CreateStatusInput struct {
	UserID          string
	Kind            string
	Caption         string
	MediaURL        string
	ThumbURL        string
	HLSURL          string
	ProcessingState string
	DominantColor   string
	MediaWidth      int
	MediaHeight     int
	DurationMs      int
	Audience        string
	PollScope       string
	LocationLabel   string
	MetaJSON        json.RawMessage
	MediaItemsJSON  json.RawMessage
	IdempotencyKey  string
	ExpiresAt       time.Time
}

type StatusStore interface {
	CreateStatus(ctx context.Context, input CreateStatusInput) (created Status, wasDuplicate bool, err error)
	ListActiveStatusesByUser(ctx context.Context, userID string, includeProcessing bool, limit int) ([]Status, error)
	GetStatusByID(ctx context.Context, statusID string) (Status, error)
	MarkStatusHLSReady(ctx context.Context, statusID, hlsURL, thumbURL, processingState string) (Status, error)
	DeleteStatusOwned(ctx context.Context, statusID, ownerID string) (Status, error)
}
