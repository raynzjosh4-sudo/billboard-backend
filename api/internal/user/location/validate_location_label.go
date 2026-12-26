package location

import (
	"strings"
	"unicode/utf8"
)

func ValidateLocationLabel(raw string) (string, bool) {
	cleaned := strings.TrimSpace(raw)
	return cleaned, utf8.RuneCountInString(cleaned) <= 80
}
