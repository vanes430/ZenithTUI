package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const tinyFishSearchURL = "https://api.search.tinyfish.ai"

// searchTinyFish calls TinyFish's search API using the configured API key.
func searchTinyFish(requestContext context.Context, apiKey, query string, limit int) ([]webSearchResult, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("num_results", strconv.Itoa(limit))
	endpoint := tinyFishSearchURL + "?" + params.Encode()
	request, err := http.NewRequestWithContext(requestContext, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create TinyFish request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-API-Key", strings.TrimSpace(apiKey))
	request.Header.Set("User-Agent", searchUserAgent)

	client := &http.Client{Timeout: searchHTTPTimeout}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("TinyFish request: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxSearchResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read TinyFish response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, &searchStatusError{provider: "TinyFish", status: response.StatusCode, detail: truncateSearchSnippet(string(body), 300)}
	}

	var parsed struct {
		Results []struct {
			Title    string `json:"title"`
			URL      string `json:"url"`
			Snippet  string `json:"snippet"`
			SiteName string `json:"site_name"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("parse TinyFish response: %w", err)
	}
	results := make([]webSearchResult, 0, len(parsed.Results))
	for _, row := range parsed.Results {
		url := strings.TrimSpace(row.URL)
		if url == "" {
			continue
		}
		title := cleanSearchText(row.Title)
		if title == "" {
			title = cleanSearchText(row.SiteName)
		}
		if title == "" {
			title = url
		}
		results = append(results, webSearchResult{
			Title:   title,
			URL:     url,
			Snippet: truncateSearchSnippet(row.Snippet, 600),
		})
		if len(results) >= limit {
			break
		}
	}
	return results, nil
}
