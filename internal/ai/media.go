package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// MediaClient calls an Anthropic-compatible /messages endpoint for image
// analysis using a dedicated (typically small/fast) vision model.
type MediaClient struct {
	baseURL string
	apiKey  string
	model   string
	http    *http.Client

	systemPrompt string

	systemPromptGetter func() string
}

// NewMediaClient creates a media client. baseURL defaults to the official
// Anthropic API endpoint when empty.
func NewMediaClient(apiKey, baseURL, model, systemPrompt string) *MediaClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.anthropic.com"
	}
	return &MediaClient{
		baseURL:      strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:       apiKey,
		model:        model,
		http:         &http.Client{Timeout: 45 * time.Second},
		systemPrompt: systemPrompt,
	}
}

// SetSystemPromptGetter installs a live media system-prompt getter. When set,
// it is consulted on every request so prompt file edits apply immediately.
func (c *MediaClient) SetSystemPromptGetter(fn func() string) {
	c.systemPromptGetter = fn
}

func (c *MediaClient) systemPromptValue() string {
	if c.systemPromptGetter != nil {
		if s := c.systemPromptGetter(); s != "" {
			return s
		}
	}
	return c.systemPrompt
}

// AnalyzeImage sends an image plus its optional caption to the media model
// and returns the analysis text.
func (c *MediaClient) AnalyzeImage(ctx context.Context, data []byte, mimeType, caption string) (string, error) {
	if mimeType == "" {
		mimeType = "image/jpeg"
	}
	prompt := strings.TrimSpace(caption)
	if prompt == "" {
		prompt = "Describe this image accurately and concisely."
	}

	type imageSource struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	}
	type contentBlock struct {
		Type   string       `json:"type"`
		Source *imageSource `json:"source,omitempty"`
		Text   string       `json:"text,omitempty"`
	}
	type message struct {
		Role    string         `json:"role"`
		Content []contentBlock `json:"content"`
	}
	reqBody := struct {
		Model     string            `json:"model"`
		MaxTokens int               `json:"max_tokens"`
		Thinking  map[string]string `json:"thinking,omitempty"`
		System    string            `json:"system,omitempty"`
		Messages  []message         `json:"messages"`
	}{
		Model:     c.model,
		MaxTokens: 1024,
		Thinking:  map[string]string{"type": "disabled"},
		System:    c.systemPromptValue(),
		Messages: []message{{
			Role: "user",
			Content: []contentBlock{
				{Type: "image", Source: &imageSource{
					Type:      "base64",
					MediaType: mimeType,
					Data:      base64.StdEncoding.EncodeToString(data),
				}},
				{Type: "text", Text: prompt},
			},
		}},
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("ai: marshal media request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/messages", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("ai: build media request: %w", err)
	}
	httpReq.Header.Set("x-api-key", c.apiKey)
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("ai: media request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("ai: read media response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("ai: media status %s: %s", resp.Status, strings.TrimSpace(string(respBody)))
	}

	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return "", fmt.Errorf("ai: parse media response: %w", err)
	}
	var parts []string
	for _, block := range out.Content {
		if block.Type == "text" {
			if t := strings.TrimSpace(block.Text); t != "" {
				parts = append(parts, t)
			}
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		return "", fmt.Errorf("ai: empty media response")
	}
	return text, nil
}
