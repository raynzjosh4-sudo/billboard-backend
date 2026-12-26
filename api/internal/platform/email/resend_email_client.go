package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Public Supabase Storage URLs for Billboard's email hero illustrations.
const (
	WelcomeBannerURL = "https://fcwszznywgnljlreejrr.supabase.co/storage/v1/object/public/email-templates/Gemini_Generated_Image_233674a35009faa8.jpeg"
	RecoverBannerURL = "https://fcwszznywgnljlreejrr.supabase.co/storage/v1/object/public/email-templates/Gemini_Generated_Image_6a71f81496bb59d4.jpeg"
	CodeBannerURL    = "https://fcwszznywgnljlreejrr.supabase.co/storage/v1/object/public/email-templates/Gemini_Generated_Image_ec5e2ae4b11e58f3.jpeg"
)

// EmailMessage represents a complete transactional email (HTML + plain-text fallback).
type EmailMessage struct {
	To      string
	Subject string
	HTML    string
	Text    string
	Tag     string
}

type EmailSender interface {
	SendEmail(ctx context.Context, msg EmailMessage) error
}

// ResendEmailClient delivers transactional emails through Resend's REST API using pure stdlib.
type ResendEmailClient struct {
	apiKey     string
	fromAddr   string
	httpClient *http.Client
	endpoint   string
}

func NewResendEmailClient(apiKey, fromAddress string) *ResendEmailClient {
	return &ResendEmailClient{
		apiKey:     strings.TrimSpace(apiKey),
		fromAddr:   strings.TrimSpace(fromAddress),
		httpClient: &http.Client{Timeout: 12 * time.Second},
		endpoint:   "https://api.resend.com/emails",
	}
}

func (c *ResendEmailClient) SendEmail(ctx context.Context, msg EmailMessage) error {
	if c.apiKey == "" || c.fromAddr == "" {
		return fmt.Errorf("Resend email is not configured (set RESEND_API_KEY and RESEND_FROM_EMAIL)")
	}

	payload := map[string]any{
		"from":    c.fromAddr,
		"to":      []string{msg.To},
		"subject": msg.Subject,
		"html":    msg.HTML,
		"text":    msg.Text,
	}
	if msg.Tag != "" {
		payload["tags"] = []map[string]string{{"name": "category", "value": msg.Tag}}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send resend email: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		rawErr, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("resend rejected email (%d): %s", resp.StatusCode, strings.TrimSpace(string(rawErr)))
	}
	return nil
}
