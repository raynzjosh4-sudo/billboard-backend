package phoneauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
)

const (
	OTPExpiresMin  = 10
	OTPCooldown    = 30 * time.Second
	MaxVerifyTries = 5
)

var e164PhoneRe = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

type PhoneOTPRecord struct {
	ID         string
	Phone      string
	CodeHash   string
	Attempts   int
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	CreatedAt  time.Time
}

type PhoneOTPStore interface {
	CreatePhoneOTP(ctx context.Context, phoneE164, codeHash string, expiresAt time.Time) (PhoneOTPRecord, error)
	GetLatestActivePhoneOTP(ctx context.Context, phoneE164 string) (PhoneOTPRecord, error)
	GetLatestCreatedAt(ctx context.Context, phoneE164 string) (time.Time, bool, error)
	IncrementPhoneOTPAttempts(ctx context.Context, otpID string) (int, error)
	ConsumePhoneOTP(ctx context.Context, otpID string) error
}

// NormalizeAndValidateE164Phone strips formatting spaces/hyphens and validates E.164 format (+256700123456).
func NormalizeAndValidateE164Phone(raw string) (string, bool) {
	var b strings.Builder
	trimmed := strings.TrimSpace(raw)
	for i, ch := range trimmed {
		if ch == '+' && i == 0 {
			b.WriteRune(ch)
		} else if ch >= '0' && ch <= '9' {
			b.WriteRune(ch)
		}
	}
	cleaned := b.String()
	return cleaned, e164PhoneRe.MatchString(cleaned)
}

func GenerateSixDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func HashPhoneOTPCode(phoneE164, code string) string {
	sum := sha256.Sum256([]byte("phone:" + phoneE164 + ":" + strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

func DerivePhoneDisplayName(phoneE164 string) string {
	if len(phoneE164) >= 4 {
		return "User " + phoneE164[len(phoneE164)-4:]
	}
	return "Billboard User"
}
