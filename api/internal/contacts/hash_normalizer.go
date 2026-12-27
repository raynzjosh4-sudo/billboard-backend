package contacts

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

var nonPhoneChars = regexp.MustCompile(`[^0-9+]`)
var hexHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// HashNormalizedPhone computes SHA-256 hex matching Android ContactHashExtractor.
func HashNormalizedPhone(raw string) string {
	clean := nonPhoneChars.ReplaceAllString(strings.TrimSpace(raw), "")
	if clean == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:])
}

// HashNormalizedEmail computes SHA-256 hex of a lowercased trimmed email.
func HashNormalizedEmail(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:])
}

func IsValidSHA256Hex(raw string) bool {
	return hexHashPattern.MatchString(strings.ToLower(strings.TrimSpace(raw)))
}
