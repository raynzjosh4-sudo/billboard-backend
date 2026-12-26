package country

import (
	"regexp"
	"strings"
)

var isoCountryCodeRe = regexp.MustCompile(`^[A-Z]{2}$`)

func ValidateCountryCode(raw string) (string, bool) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	return code, isoCountryCodeRe.MatchString(code)
}
