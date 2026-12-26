package sms

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type SMSSender interface {
	SendSMS(ctx context.Context, toE164, message string) error
}

// AfricasTalkingSMSClient sends transactional SMS OTPs through Africa's Talking REST API
// using pure stdlib (supports both sandbox and production environments).
type AfricasTalkingSMSClient struct {
	apiKey     string
	username   string
	senderID   string
	endpoint   string
	httpClient *http.Client
}

func NewAfricasTalkingSMSClient(apiKey, username, senderID, env string) *AfricasTalkingSMSClient {
	endpoint := "https://api.sandbox.africastalking.com/version1/messaging"
	if strings.EqualFold(strings.TrimSpace(env), "production") || strings.EqualFold(strings.TrimSpace(env), "live") {
		endpoint = "https://api.africastalking.com/version1/messaging"
	}
	return &AfricasTalkingSMSClient{
		apiKey:     strings.TrimSpace(apiKey),
		username:   strings.TrimSpace(username),
		senderID:   strings.TrimSpace(senderID),
		endpoint:   endpoint,
		httpClient: &http.Client{Timeout: 12 * time.Second},
	}
}

func (c *AfricasTalkingSMSClient) SendSMS(ctx context.Context, toE164, message string) error {
	if c.apiKey == "" || c.username == "" {
		return fmt.Errorf("Africa's Talking SMS is not configured (set AFRICASTALKING_API_KEY and AFRICASTALKING_USERNAME)")
	}

	form := url.Values{}
	form.Set("username", c.username)
	form.Set("to", toE164)
	form.Set("message", message)
	if c.senderID != "" {
		form.Set("from", c.senderID)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("apiKey", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send africastalking sms: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("africastalking rejected sms (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		SMSMessageData struct {
			Message    string `json:"Message"`
			Recipients []struct {
				StatusCode int    `json:"statusCode"`
				Status     string `json:"status"`
			} `json:"Recipients"`
		} `json:"SMSMessageData"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("invalid africastalking response: %w", err)
	}
	if len(parsed.SMSMessageData.Recipients) == 0 {
		return fmt.Errorf("africastalking accepted no recipients: %s", parsed.SMSMessageData.Message)
	}
	rcpt := parsed.SMSMessageData.Recipients[0]
	// AT success status codes: 100 (Processed), 101 (Sent), 102 (Queued).
	if rcpt.StatusCode != 100 && rcpt.StatusCode != 101 && rcpt.StatusCode != 102 {
		return fmt.Errorf("africastalking recipient status %d: %s", rcpt.StatusCode, rcpt.Status)
	}
	return nil
}
