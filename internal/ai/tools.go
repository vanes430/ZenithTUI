package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
)

// ProgressSender delivers a short intermediate progress message to the user
// while the current AI turn continues running.
type ProgressSender func(ctx context.Context, text string) error

type progressSenderKey struct{}

// WithProgressSender returns a context carrying fn as the progress sender.
func WithProgressSender(ctx context.Context, fn ProgressSender) context.Context {
	return context.WithValue(ctx, progressSenderKey{}, fn)
}

func progressSenderFromContext(ctx context.Context) ProgressSender {
	fn, _ := ctx.Value(progressSenderKey{}).(ProgressSender)
	return fn
}

// ToolObserver receives each tool call's name, raw arguments, and result.
type ToolObserver func(name, args, result string)

type toolObserverKey struct{}

// WithToolObserver returns a context carrying fn as the tool observer.
func WithToolObserver(ctx context.Context, fn ToolObserver) context.Context {
	return context.WithValue(ctx, toolObserverKey{}, fn)
}

func toolObserverFromContext(ctx context.Context) ToolObserver {
	fn, _ := ctx.Value(toolObserverKey{}).(ToolObserver)
	return fn
}

// Tool is a callable function exposed to the model.
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
	Run         func(ctx context.Context, args json.RawMessage) (string, error)
}

// Registry holds a set of tools keyed by name.
type Registry struct {
	tools map[string]Tool
}

// NewRegistry creates a registry containing the given tools.
func NewRegistry(tools ...Tool) *Registry {
	r := &Registry{tools: make(map[string]Tool, len(tools))}
	for _, t := range tools {
		r.Register(t)
	}
	return r
}

// Register adds or replaces a tool in the registry.
func (r *Registry) Register(t Tool) {
	r.tools[t.Name] = t
}

// Specs returns the OpenAI tool definitions sorted by name, keeping the
// request byte-stable so prompt cache hits are preserved.
func (r *Registry) Specs() []openai.ChatCompletionToolUnionParam {
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)

	specs := make([]openai.ChatCompletionToolUnionParam, 0, len(names))
	for _, name := range names {
		t := r.tools[name]
		specs = append(specs, openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  shared.FunctionParameters(t.Parameters),
		}))
	}
	return specs
}

// Execute runs the named tool with raw JSON arguments. Failures are returned
// as "error: ..." strings so the model can recover rather than aborting.
func (r *Registry) Execute(ctx context.Context, name string, rawArgs json.RawMessage) string {
	t, ok := r.tools[name]
	if !ok {
		return fmt.Sprintf("error: unknown tool %q", name)
	}
	out, err := t.Run(ctx, rawArgs)
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	return out
}

// NewBrowserSearchTool returns a tool that queries a web search endpoint.
func NewBrowserSearchTool(endpoint, apiKey, model string, cleaner func(ctx context.Context, query, raw string) (string, error)) Tool {
	return Tool{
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
		Run: func(ctx context.Context, args json.RawMessage) (string, error) {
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
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
			if err != nil {
				return "", fmt.Errorf("create browser_search request: %w", err)
			}
			req.Header.Set("Authorization", "Bearer "+apiKey)
			req.Header.Set("Content-Type", "application/json")

			client := &http.Client{Timeout: 20 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				return "", fmt.Errorf("browser_search request: %w", err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return "", fmt.Errorf("read browser_search response: %w", err)
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return "", fmt.Errorf("browser_search: status %s: %s", resp.Status, strings.TrimSpace(string(body)))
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
				clean, err := cleaner(ctx, query, raw)
				if err == nil && strings.TrimSpace(clean) != "" {
					return clean, nil
				}
			}
			return raw, nil
		},
	}
}

// NewBrowserFetchTool returns a tool that fetches readable content from web
// URLs via the TinyFish Fetch API.
func NewBrowserFetchTool(apiKey string, cleaner func(ctx context.Context, query, raw string) (string, error)) Tool {
	return Tool{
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
		Run: func(ctx context.Context, args json.RawMessage) (string, error) {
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
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.fetch.tinyfish.ai", bytes.NewReader(payload))
			if err != nil {
				return "", fmt.Errorf("create browser_fetch request: %w", err)
			}
			req.Header.Set("X-API-Key", apiKey)
			req.Header.Set("Content-Type", "application/json")

			client := &http.Client{Timeout: 50 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				return "", fmt.Errorf("browser_fetch request: %w", err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return "", fmt.Errorf("read browser_fetch response: %w", err)
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return "", fmt.Errorf("browser_fetch: status %s: %s", resp.Status, strings.TrimSpace(string(body)))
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
				msg := strings.TrimSpace(string(e))
				if msg == "" || msg == "null" {
					continue
				}
				if b.Len() > 0 {
					b.WriteString("\n\n")
				}
				fmt.Fprintf(&b, "Error: %s", msg)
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
					clean, err := cleaner(ctx, query, raw)
					if err == nil && strings.TrimSpace(clean) != "" {
						return capChars(clean, 12000), nil
					}
				}
			}
			return capChars(raw, 12000), nil
		},
	}
}

// NewImageVisionTool creates an image-only vision tool backed by MediaClient.
// It reads a local image strictly inside data/temp/, detects its MIME type,
// and delegates to AnalyzeImage.
func NewImageVisionTool(media *MediaClient) Tool {
	return Tool{
		Name:        "image_vision",
		Description: "Inspect and analyze an image saved in data/temp/.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Local image path inside data/temp/ (from <image path=...>)",
				},
				"prompt": map[string]any{
					"type":        "string",
					"description": "Optional question or focus for image analysis",
				},
			},
			"required": []string{"path"},
		},
		Run: func(ctx context.Context, args json.RawMessage) (string, error) {
			if media == nil {
				return "", fmt.Errorf("media vision client not configured")
			}
			var in struct {
				Path   string `json:"path"`
				Prompt string `json:"prompt"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse image_vision args: %w", err)
			}
			clean := filepath.Clean(strings.TrimSpace(in.Path))
			if clean == "." || clean == "" {
				return "", fmt.Errorf("path is required")
			}
			tempRoot, err := filepath.Abs(filepath.Join("data", "temp"))
			if err != nil {
				return "", fmt.Errorf("resolve temp root: %w", err)
			}
			absPath, err := filepath.Abs(clean)
			if err != nil {
				return "", fmt.Errorf("resolve path: %w", err)
			}
			rel, err := filepath.Rel(tempRoot, absPath)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return "", fmt.Errorf("path must be inside data/temp/")
			}
			data, err := os.ReadFile(absPath)
			if err != nil {
				return "", fmt.Errorf("read image file: %w", err)
			}
			mime, ok := detectImageMIME(absPath, data)
			if !ok {
				return "", fmt.Errorf("unsupported media type: %s is not an image", absPath)
			}
			return media.AnalyzeImage(ctx, data, mime, in.Prompt)
		},
	}
}

func detectImageMIME(path string, data []byte) (string, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".png":
		return "image/png", true
	case ".webp":
		return "image/webp", true
	case ".gif":
		return "image/gif", true
	}
	detected := http.DetectContentType(data)
	if strings.HasPrefix(detected, "image/") {
		return detected, true
	}
	return "", false
}

func capChars(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n...[truncated]"
}

// DefaultTools returns the built-in tools.
func DefaultTools() []Tool {
	return []Tool{
		{
			Name:        "send_progress",
			Description: "Send a short intermediate progress message to the user on WhatsApp while continuing to run other tools.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"message": map[string]any{
						"type":        "string",
						"description": "Short status update text for the user",
					},
				},
				"required": []string{"message"},
			},
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					Message string `json:"message"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("parse send_progress args: %w", err)
				}
				msg := strings.TrimSpace(in.Message)
				if msg == "" {
					return "", fmt.Errorf("message is required")
				}
				send := progressSenderFromContext(ctx)
				if send == nil {
					return "", fmt.Errorf("progress sender unavailable")
				}
				if err := send(ctx, msg); err != nil {
					return "", err
				}
				return "progress message sent", nil
			},
		},
	}
}
