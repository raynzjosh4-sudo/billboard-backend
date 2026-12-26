package displayname

import (
	"strings"
	"unicode/utf8"
)

func ValidateDisplayName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	length := utf8.RuneCountInString(name)
	return name, length >= 1 && length <= 50
}
