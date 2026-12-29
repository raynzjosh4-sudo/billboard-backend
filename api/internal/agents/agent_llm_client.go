package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var ErrLLMNotConfigured = errors.New("agent llm api key is not configured")

// HTTPTextLLMClient calls Gemini or OpenAI low-cost flash/mini endpoints over plain net/http
// with zero tool calls and strict prompt sanitization.
type HTTPTextLLMClient struct {
	provider      string // "gemini" | "openai"
	apiKey        string
	model         string
	geminiBaseURL string
	httpClient    *http.Client
}

func NewHTTPTextLLMClient(provider, apiKey, model string) *HTTPTextLLMClient {
	cleanKey := strings.TrimSpace(apiKey)
	cleanProvider := strings.ToLower(strings.TrimSpace(provider))
	if cleanProvider == "" {
		if strings.HasPrefix(cleanKey, "sk-") {
			cleanProvider = "openai"
		} else {
			cleanProvider = "gemini"
		}
	}
	cleanModel := strings.TrimSpace(model)
	if cleanModel == "" {
		if cleanProvider == "openai" {
			cleanModel = "gpt-4o-mini"
		} else {
			cleanModel = "gemini-3.5-flash-lite"
		}
	}
	return &HTTPTextLLMClient{
		provider:      cleanProvider,
		apiKey:        cleanKey,
		model:         cleanModel,
		geminiBaseURL: "https://generativelanguage.googleapis.com",
		httpClient:    &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *HTTPTextLLMClient) IsConfigured() bool {
	return c != nil && c.apiKey != ""
}

func (c *HTTPTextLLMClient) GenerateText(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (string, error) {
	if c == nil || c.apiKey == "" {
		return "", ErrLLMNotConfigured
	}
	if maxTokens <= 0 || maxTokens > 220 {
		maxTokens = 110
	}
	safeSys := SanitizeForPrompt(systemPrompt, 420)
	safeUser := SanitizeForPrompt(userPrompt, 500)

	if c.provider == "openai" {
		return c.callOpenAI(ctx, safeSys, safeUser, maxTokens)
	}
	return c.callGemini(ctx, safeSys, safeUser, maxTokens)
}

func (c *HTTPTextLLMClient) callGemini(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (string, error) {
	payload := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": systemPrompt}},
		},
		"contents": []map[string]any{
			{"role": "user", "parts": []map[string]string{{"text": userPrompt}}},
		},
		"generationConfig": map[string]any{
			"temperature":     0.9,
			"maxOutputTokens": maxTokens,
		},
	}
	base := strings.TrimRight(c.geminiBaseURL, "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com"
	}
	endpoint := fmt.Sprintf(
		"%s/v1beta/models/%s:generateContent",
		base, c.model,
	)
	raw, err := c.postJSON(ctx, endpoint, map[string]string{"x-goog-api-key": c.apiKey}, payload)
	if err != nil {
		return "", err
	}
	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", err
	}
	if len(resp.Candidates) == 0 || len(resp.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini returned empty candidate")
	}
	return cleanGeneratedText(resp.Candidates[0].Content.Parts[0].Text), nil
}

func (c *HTTPTextLLMClient) callOpenAI(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (string, error) {
	payload := map[string]any{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"max_tokens":  maxTokens,
		"temperature": 0.9,
	}
	raw, err := c.postJSON(ctx, "https://api.openai.com/v1/chat/completions", map[string]string{"Authorization": "Bearer " + c.apiKey}, payload)
	if err != nil {
		return "", err
	}
	var resp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("openai returned no choices")
	}
	return cleanGeneratedText(resp.Choices[0].Message.Content), nil
}

func (c *HTTPTextLLMClient) postJSON(ctx context.Context, urlStr string, headers map[string]string, body any) ([]byte, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, urlStr, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 256*1024))
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("llm http %d", res.StatusCode)
	}
	return raw, nil
}

// SanitizeForPrompt removes control chars and truncates external text safely before sending to an LLM.
func SanitizeForPrompt(raw string, maxRunes int) string {
	clean := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r == '\r' {
			return ' '
		}
		if r < 32 {
			return -1
		}
		return r
	}, strings.TrimSpace(raw))
	return truncateRunes(clean, maxRunes)
}

func cleanGeneratedText(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`)
	return truncateRunes(strings.TrimSpace(s), 260)
}
