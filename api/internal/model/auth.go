package model

import "time"

// User represents a Billboard account stored in PostgreSQL (Supabase or standalone).
// Media files live in Cloudflare R2; AvatarURL stores only the public URL path.
type User struct {
	ID            string    `json:"id"`
	GoogleSub     string    `json:"-"`
	Email         string    `json:"email,omitempty"`
	Phone         string    `json:"phone,omitempty"`
	Username      string    `json:"username"`
	DisplayName   string    `json:"display_name"`
	Bio           string    `json:"bio"`
	CountryCode   string    `json:"country_code"`
	LocationLabel string    `json:"location_label"`
	AvatarURL     string    `json:"avatar_url"`
	IsPublic      bool      `json:"is_public"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (u User) NeedsCountry() bool {
	return u.CountryCode == ""
}

func (u User) NeedsProfile() bool {
	return u.AvatarURL == "" && u.Bio == ""
}

// Session tracks a single signed-in device/account pair (supports multi-account switching).
type Session struct {
	ID               string
	UserID           string
	DeviceID         string
	RefreshTokenHash string
	ExpiresAt        time.Time
	RevokedAt        *time.Time
	CreatedAt        time.Time
}

type GoogleIdentity struct {
	Sub         string
	Email       string
	DisplayName string
	AvatarURL   string
}

type AuthTokens struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	TokenType        string `json:"token_type"`
	ExpiresInSeconds int64  `json:"expires_in"`
}

type AuthResponse struct {
	User         User       `json:"user"`
	Tokens       AuthTokens `json:"tokens"`
	IsNewUser    bool       `json:"is_new_user"`
	NeedsCountry bool       `json:"needs_country"`
	NeedsProfile bool       `json:"needs_profile"`
}
