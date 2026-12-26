package avatar

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// ValidateAvatarURL allows clearing the avatar ("") or supplying a valid https:// URL only.
func ValidateAvatarURL(raw string) (string, bool) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", true
	}
	if utf8.RuneCountInString(cleaned) > 500 {
		return "", false
	}
	parsed, err := url.ParseRequestURI(cleaned)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" {
		return "", false
	}
	return cleaned, true
}
