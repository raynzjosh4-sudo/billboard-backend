package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"billboard-backent/api/internal/model"
	"google.golang.org/api/idtoken"
)

// GoogleVerifier validates Google ID tokens from Android Credential Manager / Google Sign-In.
type GoogleVerifier struct {
	clientID  string
	allowMock bool
}

func NewGoogleVerifier(clientID string, allowMock bool) *GoogleVerifier {
	return &GoogleVerifier{
		clientID:  strings.TrimSpace(clientID),
		allowMock: allowMock,
	}
}

func (v *GoogleVerifier) Verify(ctx context.Context, rawIDToken string) (*model.GoogleIdentity, error) {
	token := strings.TrimSpace(rawIDToken)
	if token == "" {
		return nil, errors.New("id_token is required")
	}

	// Optional local dev mode: "mock:<email>:<display_name>" when GOOGLE_CLIENT_ID is not set yet.
	if v.allowMock && strings.HasPrefix(token, "mock:") {
		return parseMockToken(token)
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

	return &model.GoogleIdentity{
		Sub:         payload.Subject,
		Email:       strings.ToLower(strings.TrimSpace(email)),
		DisplayName: strings.TrimSpace(name),
		AvatarURL:   strings.TrimSpace(picture),
	}, nil
}

func parseMockToken(token string) (*model.GoogleIdentity, error) {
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
	return &model.GoogleIdentity{
		Sub:         "mock-" + hex.EncodeToString(sum[:10]),
		Email:       email,
		DisplayName: name,
		AvatarURL:   "",
	}, nil
}
