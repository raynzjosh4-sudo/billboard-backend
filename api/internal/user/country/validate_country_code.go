package country

import (
	"regexp"
	"strings"
)

var numericCountryCodeRe = regexp.MustCompile(`^[0-9]{1,4}$`)

// ValidateCountryCode normalizes and validates an international numeric country
// calling code (for example "+256" or "256" -> "256", "254" -> "254", "1" -> "1").
func ValidateCountryCode(raw string) (string, bool) {
	cleaned := strings.TrimPrefix(strings.TrimSpace(raw), "+")
	return cleaned, numericCountryCodeRe.MatchString(cleaned)
}
