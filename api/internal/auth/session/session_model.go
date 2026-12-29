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
	DeviceName       string
	IPAddress        string
	RefreshTokenHash string
	LastSeenAt       time.Time
	ExpiresAt        time.Time
	RevokedAt        *time.Time
	CreatedAt        time.Time
}

type SessionInfo struct {
	ID         string    `json:"id"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	IPAddress  string    `json:"ip_address"`
	IsCurrent  bool      `json:"is_current"`
	LastSeenAt time.Time `json:"last_seen_at"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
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
