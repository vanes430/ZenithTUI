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
func (mediaClient *MediaClient) SetSystemPromptGetter(fn func() string) {
	mediaClient.systemPromptGetter = fn
}

func (mediaClient *MediaClient) systemPromptValue() string {
	if mediaClient.systemPromptGetter != nil {
		if s := mediaClient.systemPromptGetter(); s != "" {
			return s
		}
	}
	return mediaClient.systemPrompt
}

// AnalyzeImage sends an image plus its optional caption to the media model
// and returns the analysis text.
func (mediaClient *MediaClient) AnalyzeImage(requestContext context.Context, data []byte, mimeType, caption string) (string, error) {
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
	requestBody := struct {
		Model     string            `json:"model"`
		MaxTokens int               `json:"max_tokens"`
		Thinking  map[string]string `json:"thinking,omitempty"`
		System    string            `json:"system,omitempty"`
		Messages  []message         `json:"messages"`
	}{
		Model:     mediaClient.model,
		MaxTokens: 1024,
		Thinking:  map[string]string{"type": "disabled"},
		System:    mediaClient.systemPromptValue(),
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

	body, err := json.Marshal(requestBody)
	if err != nil {
		return "", fmt.Errorf("ai: marshal media request: %w", err)
	}

	httpRequest, err := http.NewRequestWithContext(requestContext, http.MethodPost, mediaClient.baseURL+"/messages", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("ai: build media request: %w", err)
	}
	httpRequest.Header.Set("x-api-key", mediaClient.apiKey)
	httpRequest.Header.Set("Authorization", "Bearer "+mediaClient.apiKey)
	httpRequest.Header.Set("anthropic-version", "2023-06-01")
	httpRequest.Header.Set("Content-Type", "application/json")
	if sessionID := sessionIDFromContext(requestContext); sessionID != "" && isCommandCodeBaseURL(mediaClient.baseURL) {
		httpRequest.Header.Set("CommandCode-Session-Id", sessionHeaderValue(sessionID))
	}

	response, err := mediaClient.http.Do(httpRequest)
	if err != nil {
		return "", fmt.Errorf("ai: media request: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return "", fmt.Errorf("ai: read media response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("ai: media status %s: %s", response.Status, strings.TrimSpace(string(responseBody)))
	}

	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(responseBody, &out); err != nil {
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
