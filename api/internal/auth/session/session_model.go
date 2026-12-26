package session

import (
	"time"

	"billboard-backent/api/internal/user/profile"
)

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

type AuthTokens struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	TokenType        string `json:"token_type"`
	ExpiresInSeconds int64  `json:"expires_in"`
}

type AuthResponse struct {
	User         profile.User `json:"user"`
	Tokens       AuthTokens   `json:"tokens"`
	IsNewUser    bool         `json:"is_new_user"`
	NeedsCountry bool         `json:"needs_country"`
	NeedsProfile bool         `json:"needs_profile"`
}
