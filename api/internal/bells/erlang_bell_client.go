package bells

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var (
	ErrBellNotFound  = errors.New("bell not found")
	ErrBellExpired   = errors.New("bell expired")
	ErrBellForbidden = errors.New("bell forbidden")
	ErrRealtimeDown  = errors.New("realtime bell service unavailable")
)

// ErlangBellClient talks to the Erlang/OTP ETS bell service over HMAC-signed internal HTTP.
type ErlangBellClient struct {
	baseURL       string
	signingSecret string
	httpClient    *http.Client
}

func NewErlangBellClient(baseURL, signingSecret string) *ErlangBellClient {
	return &ErlangBellClient{
		baseURL:       strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		signingSecret: strings.TrimSpace(signingSecret),
		httpClient:    &http.Client{Timeout: 6 * time.Second},
	}
}

func (c *ErlangBellClient) CreateBell(ctx context.Context, payload map[string]any) (BellRecord, error) {
	var resp struct {
		Bell BellRecord `json:"bell"`
	}
	if err := c.doSignedJSON(ctx, http.MethodPost, "/internal/bells", payload, &resp); err != nil {
		return BellRecord{}, err
	}
	return resp.Bell, nil
}

func (c *ErlangBellClient) ListUserBells(ctx context.Context, userID string) ([]BellRecord, error) {
	var resp struct {
		Bells []BellRecord `json:"bells"`
	}
	if err := c.doSignedJSON(ctx, http.MethodGet, "/internal/users/"+userID+"/bells", nil, &resp); err != nil {
		return nil, err
	}
	if resp.Bells == nil {
		resp.Bells = []BellRecord{}
	}
	return resp.Bells, nil
}

func (c *ErlangBellClient) GetUnreadCount(ctx context.Context, userID string) (int, error) {
	var resp struct {
		UnreadCount int `json:"unread_count"`
	}
	if err := c.doSignedJSON(ctx, http.MethodGet, "/internal/users/"+userID+"/bells/unread-count", nil, &resp); err != nil {
		return 0, err
	}
	return resp.UnreadCount, nil
}

func (c *ErlangBellClient) AcceptBell(ctx context.Context, bellID, actorUserID string) (BellRecord, BellRecord, error) {
	var resp struct {
		Bell         BellRecord `json:"bell"`
		Confirmation BellRecord `json:"confirmation"`
	}
	body := map[string]any{"actor_user_id": actorUserID}
	if err := c.doSignedJSON(ctx, http.MethodPost, "/internal/bells/"+bellID+"/accept", body, &resp); err != nil {
		return BellRecord{}, BellRecord{}, err
	}
	return resp.Bell, resp.Confirmation, nil
}

func (c *ErlangBellClient) ReplyBell(ctx context.Context, bellID string, payload map[string]any) (BellRecord, BellRecord, error) {
	var resp struct {
		Parent BellRecord `json:"parent"`
		Bell   BellRecord `json:"bell"`
	}
	if err := c.doSignedJSON(ctx, http.MethodPost, "/internal/bells/"+bellID+"/reply", payload, &resp); err != nil {
		return BellRecord{}, BellRecord{}, err
	}
	return resp.Parent, resp.Bell, nil
}

func (c *ErlangBellClient) ExpireStatusBellsAsync(statusID string) {
	if c == nil || c.baseURL == "" || statusID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.doSignedJSON(ctx, http.MethodDelete, "/internal/statuses/"+statusID+"/bells", nil, nil)
	}()
}

func (c *ErlangBellClient) doSignedJSON(ctx context.Context, method, path string, body any, out any) error {
	if c == nil || c.baseURL == "" {
		return ErrRealtimeDown
	}
	var rawBody []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rawBody = encoded
	}
	mac := hmac.New(sha256.New, []byte(c.signingSecret))
	mac.Write(rawBody)
	sig := hex.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	req.Header.Set("X-Billboard-Signature", sig)
	if len(rawBody) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRealtimeDown, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		if out != nil && len(respBytes) > 0 {
			return json.Unmarshal(respBytes, out)
		}
		return nil
	case http.StatusNotFound:
		return ErrBellNotFound
	case http.StatusGone:
		return ErrBellExpired
	case http.StatusForbidden:
		return ErrBellForbidden
	default:
		return fmt.Errorf("%w (status %d)", ErrRealtimeDown, resp.StatusCode)
	}
}
