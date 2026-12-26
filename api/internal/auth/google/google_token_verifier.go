package google

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"billboard-backent/api/internal/user/profile"
	"google.golang.org/api/idtoken"
)

type GoogleTokenVerifier struct {
	clientID  string
	allowMock bool
}

func NewGoogleTokenVerifier(clientID string, allowMock bool) *GoogleTokenVerifier {
	return &GoogleTokenVerifier{
		clientID:  strings.TrimSpace(clientID),
		allowMock: allowMock,
	}
}

func (v *GoogleTokenVerifier) VerifyGoogleIDToken(ctx context.Context, rawIDToken string) (*profile.GoogleIdentity, error) {
	token := strings.TrimSpace(rawIDToken)
	if token == "" {
		return nil, errors.New("id_token is required")
	}
	if v.allowMock && strings.HasPrefix(token, "mock:") {
		return parseMockGoogleToken(token)
	}
	if v.clientID == "" {
		return nil, errors.New("GOOGLE_CLIENT_ID is not configured on the server")
	}

	payload, err := idtoken.Validate(ctx, token, v.clientID)
	if err != nil {
		return nil, fmt.Errorf("invalid Google ID token: %w", err)
	}
	emailVerified, _ := payload.Claims["email_verified"].(bool)
	email, _ := payload.Claims["email"].(string)
	if email == "" || !emailVerified {
		return nil, errors.New("Google account email must be verified")
	}

	name, _ := payload.Claims["name"].(string)
	picture, _ := payload.Claims["picture"].(string)
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	return &profile.GoogleIdentity{
		Sub:         payload.Subject,
		Email:       strings.ToLower(strings.TrimSpace(email)),
		DisplayName: strings.TrimSpace(name),
		AvatarURL:   strings.TrimSpace(picture),
	}, nil
}

func parseMockGoogleToken(token string) (*profile.GoogleIdentity, error) {
	parts := strings.SplitN(token, ":", 3)
	if len(parts) < 2 || !strings.Contains(parts[1], "@") {
		return nil, errors.New("mock token format must be mock:<email>:<display_name>")
	}
	email := strings.ToLower(strings.TrimSpace(parts[1]))
	name := strings.Split(email, "@")[0]
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		name = strings.TrimSpace(parts[2])
	}
	sum := sha256.Sum256([]byte("mock-google:" + email))
	return &profile.GoogleIdentity{
		Sub:         "mock-" + hex.EncodeToString(sum[:10]),
		Email:       email,
		DisplayName: name,
	}, nil
}
