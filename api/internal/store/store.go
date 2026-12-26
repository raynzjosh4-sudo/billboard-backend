package store

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"billboard-backent/api/internal/model"
)

var (
	ErrNotFound      = errors.New("record not found")
	ErrInvalidToken  = errors.New("invalid or expired refresh token")
	ErrUsernameTaken = errors.New("username is already taken")
	nonSlugChars     = regexp.MustCompile(`[^a-z0-9.]+`)
)

// AuthStore abstracts persistence so Go can use Supabase Postgres (or standalone Postgres)
// in production and an in-memory store for instant local testing.
type AuthStore interface {
	UpsertGoogleUser(ctx context.Context, identity model.GoogleIdentity) (user model.User, isNew bool, err error)
	GetUserByID(ctx context.Context, userID string) (model.User, error)
	UpdateUserCountry(ctx context.Context, userID, countryCode string) (model.User, error)
	UpdateUserDisplayName(ctx context.Context, userID, displayName string) (model.User, error)
	UpdateUserUsername(ctx context.Context, userID, username string) (model.User, error)
	UpdateUserBio(ctx context.Context, userID, bio string) (model.User, error)
	UpdateUserLocation(ctx context.Context, userID, locationLabel string) (model.User, error)
	UpdateUserAvatar(ctx context.Context, userID, avatarURL string) (model.User, error)
	CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (model.Session, error)
	RotateSession(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (model.Session, model.User, error)
	RevokeSessionByHash(ctx context.Context, refreshHash string) error
	Close()
}

func baseUsernameFromEmail(email string) string {
	local := strings.ToLower(strings.Split(email, "@")[0])
	cleaned := nonSlugChars.ReplaceAllString(local, ".")
	cleaned = strings.Trim(cleaned, ".")
	if len(cleaned) < 3 {
		cleaned = "billboard.user"
	}
	if len(cleaned) > 20 {
		cleaned = cleaned[:20]
	}
	return cleaned
}
