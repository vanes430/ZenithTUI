package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const parallelMCPURL = "https://mcp.parallel.ai/mcp"

// parallelMCPResponse is the subset of a JSON-RPC reply used by Parallel.
type parallelMCPResponse struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// searchParallelMCP calls Parallel's keyless public MCP web_search tool.
func searchParallelMCP(requestContext context.Context, query string, limit int) ([]webSearchResult, error) {
	const requestID = "zenith-search-1"
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      requestID,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "web_search",
			"arguments": map[string]any{
				"objective":      query,
				"search_queries": []string{query},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encode Parallel MCP request: %w", err)
	}
	request, err := http.NewRequestWithContext(requestContext, http.MethodPost, parallelMCPURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create Parallel MCP request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("User-Agent", searchUserAgent)

	client := &http.Client{Timeout: searchHTTPTimeout}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("Parallel MCP request: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxSearchResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read Parallel MCP response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, &searchStatusError{provider: "Parallel MCP", status: response.StatusCode, detail: truncateSearchSnippet(string(body), 300)}
	}
	message, err := decodeMCPResponse(body, response.Header.Get("Content-Type"), requestID)
	if err != nil {
		return nil, fmt.Errorf("Parallel MCP response: %w", err)
	}
	if message.Error != nil {
		return nil, fmt.Errorf("Parallel MCP error: %s", strings.TrimSpace(message.Error.Message))
	}
	return parseParallelMCPResult(message.Result, limit)
}

// decodeMCPResponse extracts the JSON-RPC response matching requestID from
// either a plain JSON body or an SSE stream of data events.
func decodeMCPResponse(body []byte, contentType, requestID string) (*parallelMCPResponse, error) {
	var candidates [][]byte
	trimmedBody := bytes.TrimSpace(body)
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") ||
		bytes.HasPrefix(trimmedBody, []byte("data:")) || bytes.HasPrefix(trimmedBody, []byte("event:")) {
		scanner := bufio.NewScanner(bytes.NewReader(body))
		scanner.Buffer(make([]byte, 0, 64*1024), maxSearchResponseBytes)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" || data == "[DONE]" {
				continue
			}
			candidates = append(candidates, []byte(data))
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("read SSE response: %w", err)
		}
	} else {
		trimmed := trimmedBody
		if len(trimmed) > 0 && trimmed[0] == '[' {
			var batch []json.RawMessage
			if err := json.Unmarshal(trimmed, &batch); err != nil {
				return nil, fmt.Errorf("parse JSON-RPC batch: %w", err)
			}
			for _, item := range batch {
				candidates = append(candidates, item)
			}
		} else {
			candidates = append(candidates, trimmed)
		}
	}

	expectedID, _ := json.Marshal(requestID)
	var fallback *parallelMCPResponse
	for _, candidate := range candidates {
		var message parallelMCPResponse
		if err := json.Unmarshal(candidate, &message); err != nil {
			continue
		}
		if len(message.Result) == 0 && message.Error == nil {
			continue
		}
		if bytes.Equal(bytes.TrimSpace(message.ID), expectedID) {
			return &message, nil
		}
		copied := message
		fallback = &copied
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, errors.New("response did not include a JSON-RPC result or error")
}

// parseParallelMCPResult unwraps the MCP tool result into normalized search
// results. Parallel may return structuredContent or a JSON text content block.
func parseParallelMCPResult(resultRaw json.RawMessage, limit int) ([]webSearchResult, error) {
	if len(resultRaw) == 0 || string(resultRaw) == "null" {
		return nil, errors.New("empty result")
	}
	var result struct {
		IsError           bool            `json:"isError"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		Content           []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(resultRaw, &result); err != nil {
		return nil, fmt.Errorf("parse result: %w", err)
	}
	if result.IsError {
		message := "Parallel MCP returned an error"
		for _, item := range result.Content {
			if item.Type == "text" && strings.TrimSpace(item.Text) != "" {
				message = strings.TrimSpace(item.Text)
				break
			}
		}
		return nil, errors.New(message)
	}

	var payloads []json.RawMessage
	if len(result.StructuredContent) > 0 && string(bytes.TrimSpace(result.StructuredContent)) != "null" {
		payloads = append(payloads, result.StructuredContent)
	}
	for _, item := range result.Content {
		if item.Type != "text" {
			continue
		}
		text := strings.TrimSpace(item.Text)
		if text != "" && json.Valid([]byte(text)) {
			payloads = append(payloads, json.RawMessage(text))
		}
	}
	if len(payloads) == 0 {
		return []webSearchResult{}, nil
	}

	var lastErr error
	for _, payload := range payloads {
		var parsed struct {
			Results []struct {
				Title    string   `json:"title"`
				URL      string   `json:"url"`
				Snippet  string   `json:"snippet"`
				Excerpts []string `json:"excerpts"`
			} `json:"results"`
		}
		if err := json.Unmarshal(payload, &parsed); err != nil {
			lastErr = err
			continue
		}
		results := make([]webSearchResult, 0, len(parsed.Results))
		for _, row := range parsed.Results {
			url := strings.TrimSpace(row.URL)
			if url == "" {
				continue
			}
			title := cleanSearchText(row.Title)
			if title == "" {
				title = url
			}
			snippet := row.Snippet
			if len(row.Excerpts) > 0 {
				parts := make([]string, 0, len(row.Excerpts))
				for _, excerpt := range row.Excerpts {
					if trimmed := strings.TrimSpace(excerpt); trimmed != "" {
						parts = append(parts, trimmed)
					}
				}
				if len(parts) > 0 {
					snippet = strings.Join(parts, " ")
				}
			}
			results = append(results, webSearchResult{
				Title:   title,
				URL:     url,
				Snippet: truncateSearchSnippet(snippet, 600),
			})
			if len(results) >= limit {
				break
			}
		}
		return results, nil
	}
	if lastErr != nil {
		return nil, fmt.Errorf("parse results: %w", lastErr)
	}
	return []webSearchResult{}, nil
}
