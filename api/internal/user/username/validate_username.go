package username

import (
	"regexp"
	"strings"
)

var validUsernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._]{1,22}[a-z0-9]$`)

func ValidateUsername(raw string) (string, bool) {
	cleaned := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "@")
	return cleaned, validUsernameRe.MatchString(cleaned)
}
