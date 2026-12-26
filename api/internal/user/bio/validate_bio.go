package bio

import (
	"strings"
	"unicode/utf8"
)

func ValidateBio(raw string) (string, bool) {
	cleaned := strings.TrimSpace(raw)
	return cleaned, utf8.RuneCountInString(cleaned) <= 160
}
