package web

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"zenith-tui/internal/tools"
)

const (
	searchHTTPTimeout      = 25 * time.Second
	searchUserAgent        = "zenith-tui/1.0"
	maxSearchResponseBytes = 4 << 20
)

// webSearchResult is one normalized result from any search provider.
type webSearchResult struct {
	Title   string
	URL     string
	Snippet string
}

// searchProviderOutcome carries one provider's results or error.
type searchProviderOutcome struct {
	name    string
	results []webSearchResult
	err     error
}

// NewBrowserSearchTool returns a tool that searches the web by combining the
// keyless Parallel public MCP endpoint and TinyFish Search (when a TinyFish
// API key is configured). Both providers run concurrently and their results
// are handed together to the optional search cleaner mini-agent.
func NewBrowserSearchTool(tinyFishAPIKey string, cleaner func(requestContext context.Context, query, raw string) (string, error)) tools.Tool {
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
					"description": "Maximum number of results per provider to return (1-10, default 5)",
				},
			},
			"required": []string{"query"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Query      string `json:"query"`
				MaxResults *int   `json:"max_results"`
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

			cacheKey := searchCacheKey(query, maxResults)
			if cached, ok := searchCacheGet(cacheKey); ok {
				return cached, nil
			}
			raw, err := runCombinedSearch(requestContext, tinyFishAPIKey, query, maxResults)
			if err != nil {
				return "", err
			}
			result := raw
			if cleaner != nil {
				clean, err := cleaner(requestContext, query, raw)
				if err == nil && strings.TrimSpace(clean) != "" {
					result = clean
				}
			}
			if strings.TrimSpace(result) != "" && result != "no search results found" {
				searchCacheSet(cacheKey, result)
			}
			return result, nil
		},
	}
}

// runCombinedSearch queries Parallel MCP and (when configured) TinyFish Search
// concurrently, then merges the non-empty provider result sets into one raw
// text block for the search cleaner.
func runCombinedSearch(requestContext context.Context, tinyFishAPIKey, query string, maxResults int) (string, error) {
	hasTinyFish := strings.TrimSpace(tinyFishAPIKey) != ""
	outcomes := make(chan searchProviderOutcome, 2)
	go func() {
		const name = "Parallel MCP"
		if remaining, cooling := searchProviderCoolingDown(name); cooling {
			outcomes <- searchProviderOutcome{name: name, err: fmt.Errorf("rate-limited (429) cooldown active for %s", remaining.Round(time.Second))}
			return
		}
		results, err := searchParallelMCP(requestContext, query, maxResults)
		if isSearchRateLimited(err) {
			markSearchRateLimited(name)
		}
		outcomes <- searchProviderOutcome{name: name, results: results, err: err}
	}()
	if hasTinyFish {
		go func() {
			const name = "TinyFish"
			if remaining, cooling := searchProviderCoolingDown(name); cooling {
				outcomes <- searchProviderOutcome{name: name, err: fmt.Errorf("rate-limited (429) cooldown active for %s", remaining.Round(time.Second))}
				return
			}
			results, err := searchTinyFish(requestContext, tinyFishAPIKey, query, maxResults)
			if isSearchRateLimited(err) {
				markSearchRateLimited(name)
			}
			outcomes <- searchProviderOutcome{name: name, results: results, err: err}
		}()
	}

	names := []string{"Parallel MCP"}
	if hasTinyFish {
		names = append(names, "TinyFish")
	}
	byName := make(map[string]searchProviderOutcome, len(names))
	for range names {
		outcome := <-outcomes
		byName[outcome.name] = outcome
	}

	var sections []string
	var errors []string
	for _, name := range names {
		outcome := byName[name]
		if outcome.err != nil {
			errors = append(errors, name+": "+outcome.err.Error())
			continue
		}
		if len(outcome.results) == 0 {
			continue
		}
		var builder strings.Builder
		fmt.Fprintf(&builder, "## %s\n", name)
		for i, result := range outcome.results {
			if i > 0 {
				builder.WriteString("\n")
			}
			fmt.Fprintf(&builder, "%d. %s\n   %s\n   %s", i+1, result.Title, result.Snippet, result.URL)
		}
		sections = append(sections, builder.String())
	}
	if len(sections) > 0 {
		return strings.Join(sections, "\n\n"), nil
	}
	if len(errors) > 0 {
		return "", fmt.Errorf("browser_search: all providers failed: %s", strings.Join(errors, "; "))
	}
	return "no search results found", nil
}

// cleanSearchText collapses whitespace into single spaces.
func cleanSearchText(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// truncateSearchSnippet normalizes whitespace and caps the snippet length so
// large provider excerpts do not flood the cleaner prompt.
func truncateSearchSnippet(text string, maxRunes int) string {
	text = cleanSearchText(text)
	if maxRunes <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "…"
}
