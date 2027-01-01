package emailauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/mail"
	"strings"
	"time"
)

const (
	PurposeLogin         = "login"
	PurposeRecovery      = "recovery"
	PurposeDeleteAccount = "delete_account"
	OTPExpiresMin        = 10
	OTPCooldown          = 30 * time.Second
	MaxVerifyTries       = 5
)

type EmailOTPRecord struct {
	ID         string
	Email      string
	Purpose    string
	CodeHash   string
	Attempts   int
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	CreatedAt  time.Time
}

type EmailOTPStore interface {
	CreateEmailOTP(ctx context.Context, email, purpose, codeHash string, expiresAt time.Time) (EmailOTPRecord, error)
	GetLatestActiveEmailOTP(ctx context.Context, email, purpose string) (EmailOTPRecord, error)
	GetLatestCreatedAt(ctx context.Context, email, purpose string) (time.Time, bool, error)
	IncrementEmailOTPAttempts(ctx context.Context, otpID string) (int, error)
	ConsumeEmailOTP(ctx context.Context, otpID string) error
}

func NormalizeAndValidateEmail(raw string) (string, bool) {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if cleaned == "" || len(cleaned) > 254 {
		return "", false
	}
	addr, err := mail.ParseAddress(cleaned)
	if err != nil || addr.Address != cleaned || !strings.Contains(cleaned, ".") {
		return "", false
	}
	return cleaned, true
}

func NormalizePurpose(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), PurposeRecovery) {
		return PurposeRecovery
	}
	return PurposeLogin
}

func GenerateSixDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func HashOTPCode(email, purpose, code string) string {
	sum := sha256.Sum256([]byte(email + ":" + purpose + ":" + strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

func DeriveDisplayNameFromEmail(emailAddress string) string {
	local := strings.Split(emailAddress, "@")[0]
	replacer := strings.NewReplacer(".", " ", "_", " ", "-", " ")
	parts := strings.Fields(replacer.Replace(local))
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
		}
	}
	if len(parts) == 0 {
		return "Billboard User"
	}
	name := strings.Join(parts, " ")
	if len(name) > 40 {
		return name[:40]
	}
	return name
}
