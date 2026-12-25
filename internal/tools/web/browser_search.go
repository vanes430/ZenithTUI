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

// NewBrowserSearchTool returns a tool that queries a web search endpoint.
func NewBrowserSearchTool(endpoint, apiKey, model string, cleaner func(requestContext context.Context, query, raw string) (string, error)) tools.Tool {
	return tools.Tool{
		Name:        "browser_search",
		Description: "Search the web for up-to-date information, news, and facts.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Search query text",
				},
				"max_results": map[string]any{
					"type":        "integer",
					"description": "Maximum number of results to return (1-10, default 5)",
				},
				"search_type": map[string]any{
					"type":        "string",
					"description": "Type of search to perform (default \"web\")",
				},
			},
			"required": []string{"query"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Query      string `json:"query"`
				MaxResults *int   `json:"max_results"`
				SearchType string `json:"search_type"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse browser_search args: %w", err)
			}
			query := strings.TrimSpace(in.Query)
			if query == "" {
				return "", fmt.Errorf("query is required")
			}
			maxResults := 5
			if in.MaxResults != nil {
				maxResults = *in.MaxResults
			}
			if maxResults < 1 {
				maxResults = 1
			}
			if maxResults > 10 {
				maxResults = 10
			}
			searchType := strings.TrimSpace(in.SearchType)
			if searchType == "" {
				searchType = "web"
			}

			payload, err := json.Marshal(map[string]any{
				"model":       model,
				"query":       query,
				"search_type": searchType,
				"max_results": maxResults,
			})
			if err != nil {
				return "", fmt.Errorf("encode browser_search request: %w", err)
			}
			request, err := http.NewRequestWithContext(requestContext, http.MethodPost, endpoint, bytes.NewReader(payload))
			if err != nil {
				return "", fmt.Errorf("create browser_search request: %w", err)
			}
			request.Header.Set("Authorization", "Bearer "+apiKey)
			request.Header.Set("Content-Type", "application/json")

			client := &http.Client{Timeout: 20 * time.Second}
			response, err := client.Do(request)
			if err != nil {
				return "", fmt.Errorf("browser_search request: %w", err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				return "", fmt.Errorf("read browser_search response: %w", err)
			}
			if response.StatusCode < 200 || response.StatusCode >= 300 {
				return "", fmt.Errorf("browser_search: status %s: %s", response.Status, strings.TrimSpace(string(body)))
			}

			var out struct {
				Results []struct {
					Title   string `json:"title"`
					URL     string `json:"url"`
					Snippet string `json:"snippet"`
				} `json:"results"`
			}
			if err := json.Unmarshal(body, &out); err != nil {
				return "", fmt.Errorf("parse browser_search response: %w", err)
			}
			if len(out.Results) == 0 {
				return "no search results found", nil
			}

			var b strings.Builder
			for i, r := range out.Results {
				if i > 0 {
					b.WriteString("\n")
				}
				fmt.Fprintf(&b, "%d. %s\n   %s\n   %s", i+1, r.Title, r.Snippet, r.URL)
			}
			raw := b.String()
			if cleaner != nil {
				clean, err := cleaner(requestContext, query, raw)
				if err == nil && strings.TrimSpace(clean) != "" {
					return clean, nil
				}
			}
			return raw, nil
		},
	}
}
