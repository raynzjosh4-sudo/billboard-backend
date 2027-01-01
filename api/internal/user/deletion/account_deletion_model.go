package deletion

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type DeletionRequest struct {
	ID             string     `json:"id"`
	ReferenceCode  string     `json:"reference_code"`
	MatchedUserID  string     `json:"-"`
	IdentifierHash string     `json:"-"`
	IdentifierMask string     `json:"identifier_mask"`
	IdentifierType string     `json:"identifier_type"`
	ContactEmail   string     `json:"-"`
	Reason         string     `json:"reason,omitempty"`
	Method         string     `json:"method"`
	Status         string     `json:"status"`
	VerifiedAt     *time.Time `json:"verified_at,omitempty"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type AccountDeletionStore interface {
	EnsureSchema(ctx context.Context) error
	CreateDeletionRequest(ctx context.Context, req DeletionRequest) (DeletionRequest, error)
}

func GenerateReferenceCode() (string, error) {
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("DEL-%s", strings.ToUpper(hex.EncodeToString(raw[:]))), nil
}

func HashIdentifier(raw string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(raw))))
	return hex.EncodeToString(sum[:])
}

func MaskEmail(email string) string {
	parts := strings.Split(strings.TrimSpace(email), "@")
	if len(parts) != 2 || parts[0] == "" {
		return "***"
	}
	local := parts[0]
	if len(local) <= 2 {
		return local[:1] + "***@" + parts[1]
	}
	return local[:2] + "***@" + parts[1]
}

func MaskGenericIdentifier(raw string) string {
	cleaned := strings.TrimSpace(raw)
	if strings.Contains(cleaned, "@") && strings.Contains(cleaned, ".") {
		return MaskEmail(cleaned)
	}
	if len(cleaned) <= 3 {
		return "***"
	}
	return cleaned[:2] + "***" + cleaned[len(cleaned)-1:]
}
