package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"zenith-tui/internal/tools"
)

// NewBrowserFetchTool returns a tool that fetches readable content from web
// URLs via the TinyFish Fetch API.
func NewBrowserFetchTool(apiKey string, cleaner func(requestContext context.Context, query, raw string) (string, error)) tools.Tool {
	return tools.Tool{
		Name:        "browser_fetch",
		Description: "Fetch and extract readable content from one or more web URLs.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"urls": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "URLs to fetch (1-5)",
					"minItems":    1,
					"maxItems":    5,
				},
				"goal": map[string]any{
					"type":        "string",
					"description": "Optional description of what to extract or focus on",
				},
			},
			"required": []string{"urls"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				URLs []string `json:"urls"`
				Goal string   `json:"goal"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse browser_fetch args: %w", err)
			}
			urls := make([]string, 0, len(in.URLs))
			for _, u := range in.URLs {
				u = strings.TrimSpace(u)
				if u != "" {
					urls = append(urls, u)
				}
			}
			if len(urls) == 0 {
				return "", fmt.Errorf("at least one non-empty url is required")
			}
			if len(urls) > 5 {
				return "", fmt.Errorf("too many urls: %d (max 5)", len(urls))
			}
			goal := strings.TrimSpace(in.Goal)

			payload, err := json.Marshal(map[string]any{
				"urls":               urls,
				"format":             "markdown",
				"links":              false,
				"image_links":        false,
				"ttl":                3600,
				"per_url_timeout_ms": 45000,
			})
			if err != nil {
				return "", fmt.Errorf("encode browser_fetch request: %w", err)
			}
			request, err := http.NewRequestWithContext(requestContext, http.MethodPost, "https://api.fetch.tinyfish.ai", bytes.NewReader(payload))
			if err != nil {
				return "", fmt.Errorf("create browser_fetch request: %w", err)
			}
			request.Header.Set("X-API-Key", apiKey)
			request.Header.Set("Content-Type", "application/json")

			client := &http.Client{Timeout: 50 * time.Second}
			response, err := client.Do(request)
			if err != nil {
				return "", fmt.Errorf("browser_fetch request: %w", err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				return "", fmt.Errorf("read browser_fetch response: %w", err)
			}
			if response.StatusCode < 200 || response.StatusCode >= 300 {
				return "", fmt.Errorf("browser_fetch: status %s: %s", response.Status, strings.TrimSpace(string(body)))
			}

			var out struct {
				Results []struct {
					URL      string `json:"url"`
					FinalURL string `json:"final_url"`
					Title    string `json:"title"`
					Text     string `json:"text"`
				} `json:"results"`
				Errors []json.RawMessage `json:"errors"`
			}
			if err := json.Unmarshal(body, &out); err != nil {
				return "", fmt.Errorf("parse browser_fetch response: %w", err)
			}

			var b strings.Builder
			firstURL := ""
			for i, r := range out.Results {
				if i > 0 {
					b.WriteString("\n\n")
				}
				title := strings.TrimSpace(r.Title)
				if title == "" {
					title = "(untitled)"
				}
				url := strings.TrimSpace(r.FinalURL)
				if url == "" {
					url = strings.TrimSpace(r.URL)
				}
				if firstURL == "" {
					firstURL = url
				}
				fmt.Fprintf(&b, "Title: %s\nURL: %s\nContent:\n%s", title, url, strings.TrimSpace(r.Text))
			}
			for _, e := range out.Errors {
				message := strings.TrimSpace(string(e))
				if message == "" || message == "null" {
					continue
				}
				if b.Len() > 0 {
					b.WriteString("\n\n")
				}
				fmt.Fprintf(&b, "Error: %s", message)
			}

			raw := b.String()
			if strings.TrimSpace(raw) == "" {
				return "no content fetched", nil
			}
			if cleaner != nil && strings.TrimSpace(raw) != "" {
				totalText := 0
				for _, r := range out.Results {
					totalText += len(r.Text)
				}
				if totalText > 2000 || goal != "" {
					query := goal
					if query == "" {
						query = firstURL
					}
					if query == "" {
						query = urls[0]
					}
					clean, err := cleaner(requestContext, query, raw)
					if err == nil && strings.TrimSpace(clean) != "" {
						return truncateToMaxCharacters(clean, 12000), nil
					}
				}
			}
			return truncateToMaxCharacters(raw, 12000), nil
		},
	}
}

func truncateToMaxCharacters(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n...[truncated]"
}
