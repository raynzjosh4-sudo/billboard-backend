package profile

import (
	"context"
	"time"
)

type PrivacySettingsInput struct {
	IsPublic        bool
	DefaultAudience string
	AllowComments   bool
	AllowReactions  bool
	ShowLocation    bool
	SaveAudience    string
	AllowSharing    bool
}

// User represents a Billboard account stored in PostgreSQL (Supabase or standalone).
// Media files live in Cloudflare R2; AvatarURL stores only the public URL path.
type User struct {
	ID                 string    `json:"id"`
	GoogleSub          string    `json:"-"`
	HasGoogle          bool      `json:"has_google"`
	Email              string    `json:"email,omitempty"`
	Phone              string    `json:"phone,omitempty"`
	Username           string    `json:"username"`
	DisplayName        string    `json:"display_name"`
	Bio                string    `json:"bio"`
	CountryCode        string    `json:"country_code"`
	LocationLabel      string    `json:"location_label"`
	AvatarURL          string    `json:"avatar_url"`
	IsPublic           bool      `json:"is_public"`
	IsAgent            bool      `json:"is_agent,omitempty"`
	DefaultAudience    string    `json:"default_audience"`
	AllowComments      bool      `json:"allow_comments"`
	AllowReactions     bool      `json:"allow_reactions"`
	ShowLocation       bool      `json:"show_location"`
	SaveAudience       string    `json:"save_audience"`
	AllowSharing       bool      `json:"allow_sharing"`
	LoginAlertsEnabled bool      `json:"login_alerts_enabled"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func (u User) NeedsCountry() bool {
	return u.CountryCode == ""
}

func (u User) NeedsProfile() bool {
	return u.AvatarURL == "" && u.Bio == ""
}

type GoogleIdentity struct {
	Sub         string
	Email       string
	DisplayName string
	AvatarURL   string
}

type UserStore interface {
	UpsertGoogleUser(ctx context.Context, identity GoogleIdentity) (user User, isNew bool, err error)
	UpsertEmailUser(ctx context.Context, emailAddress, displayName string) (user User, isNew bool, err error)
	UpsertPhoneUser(ctx context.Context, phoneE164, countryCode, displayName string) (user User, isNew bool, err error)
	GetUserByID(ctx context.Context, userID string) (User, error)
	GetUserByEmail(ctx context.Context, emailAddress string) (User, error)
	GetUserByUsername(ctx context.Context, username string) (User, error)
	GetUserByPhone(ctx context.Context, phoneE164 string) (User, error)
	DeleteUserByID(ctx context.Context, userID string) (User, error)
	UpdateUserCountry(ctx context.Context, userID, countryCode string) (User, error)
	UpdateUserDisplayName(ctx context.Context, userID, displayName string) (User, error)
	UpdateUserUsername(ctx context.Context, userID, username string) (User, error)
	UpdateUserBio(ctx context.Context, userID, bio string) (User, error)
	UpdateUserLocation(ctx context.Context, userID, locationLabel string) (User, error)
	UpdateUserAvatar(ctx context.Context, userID, avatarURL string) (User, error)
	UpdateUserPrivacySettings(ctx context.Context, userID string, in PrivacySettingsInput) (User, error)
	UpdateLoginAlerts(ctx context.Context, userID string, enabled bool) (User, error)
	TouchUserActivity(ctx context.Context, userID string) error
	LinkGoogleToUser(ctx context.Context, userID, googleSub, emailAddress string) (User, error)
	LinkEmailToUser(ctx context.Context, userID, emailAddress string) (User, error)
	LinkPhoneToUser(ctx context.Context, userID, phoneE164 string) (User, error)
}
