package db

import (
	"errors"
	"regexp"
	"strings"
)

var (
	ErrNotFound      = errors.New("record not found")
	ErrInvalidToken  = errors.New("invalid or expired refresh token")
	ErrUsernameTaken = errors.New("username is already taken")
	ErrIdentityInUse = errors.New("this sign-in method is already linked to another account")

	nonSlugChars = regexp.MustCompile(`[^a-z0-9.]+`)
)

func DeriveUsernameFromEmail(email string) string {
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
