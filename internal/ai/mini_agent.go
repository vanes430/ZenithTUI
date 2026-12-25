package ai

import (
	"context"
	"fmt"
	"strings"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
)

const searchSummarySystemPrompt = `<role>You are the search-results cleaning and summarization mini-agent for a WhatsApp AI assistant.</role>
<task>Clean, deduplicate, and distill raw web search results into a concise, factual summary that is directly relevant to the user's search query.</task>
<instructions>
1. Remove duplicate or near-duplicate results and merge overlapping facts.
2. Remove noisy redirect URLs such as vertexaisearch.cloud.google.com/grounding-api-redirect/... links; keep real source names/domains (for example, reuters.com, wikipedia.org) and key dates and numbers.
3. Preserve only facts supported by the provided results; do not invent or speculate.
4. Keep the summary concise and readable, organized by source where useful.
5. Output ONLY the cleaned summary digest, with no preamble, commentary, or code fences.
</instructions>`

const fetchSummarySystemPrompt = `<role>You are the fetched-page cleaning and summarization mini-agent for a WhatsApp AI assistant.</role>
<task>Clean and distill raw fetched web page content into a concise, factual summary that is directly relevant to the user's goal and the source URL.</task>
<instructions>
1. Remove navigation menus, headers, footers, cookie banners, ads, sidebars, related-link lists, and other boilerplate.
2. Keep the real source name/domain and URL context; drop tracking parameters and redirect noise.
3. Preserve facts, dates, numbers, names, and direct quotes that support the user's goal; do not invent or speculate beyond the provided content.
4. Organize the summary clearly and keep it concise and readable.
5. Output ONLY the cleaned summary digest, with no preamble, commentary, or code fences.
</instructions>`

// summarizeMiniAgent runs a tools-free mini-agent with the given model and
// system prompt, returning the trimmed completion. kind labels errors.
func (client *Client) summarizeMiniAgent(requestContext context.Context, model, systemPrompt, userPrompt, kind string) (string, error) {
	params := openai.ChatCompletionNewParams{
		Model: model,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(systemPrompt),
			openai.UserMessage(userPrompt),
		},
	}
	if client.reasoningEffort != "" {
		params.ReasoningEffort = shared.ReasoningEffort(client.reasoningEffort)
	}

	completion, err := client.inner.Chat.Completions.New(requestContext, params)
	if err != nil {
		return "", fmt.Errorf("ai: %s completion: %w", kind, err)
	}
	if len(completion.Choices) == 0 {
		return "", fmt.Errorf("ai: empty %s completion", kind)
	}
	var out strings.Builder
	for _, ch := range completion.Choices {
		out.WriteString(ch.Message.Content)
	}
	return strings.TrimSpace(out.String()), nil
}

func buildSearchDigestPrompt(query, rawResults string) string {
	var b strings.Builder
	b.WriteString("<query>\n")
	b.WriteString(strings.TrimSpace(query))
	b.WriteString("\n</query>\n\n<raw_search_results>\n")
	b.WriteString(strings.TrimSpace(rawResults))
	b.WriteString("\n</raw_search_results>\n\nProduce the cleaned summary digest now.")
	return b.String()
}

// SummarizeSearch runs a tools-free mini-agent that cleans, deduplicates, and
// distills raw web search results into a concise factual digest relevant to
// query using the configured search cleaner model and reasoning effort. It
// returns the trimmed digest.
func (client *Client) SummarizeSearch(requestContext context.Context, query, rawResults string) (string, error) {
	model := client.searchCleanerModel
	if model == "" {
		model = client.model
	}
	return client.summarizeMiniAgent(requestContext, model, client.effectiveSearchCleanerSystemPrompt(), buildSearchDigestPrompt(query, rawResults), "summarize search")
}

// SummarizeFetch runs a tools-free mini-agent that cleans and distills raw
// fetched web content into a concise factual digest relevant to query using
// the configured fetch cleaner model and reasoning effort. It returns the
// trimmed digest.
func (client *Client) SummarizeFetch(requestContext context.Context, query, rawResults string) (string, error) {
	model := client.fetchCleanerModel
	if model == "" {
		model = client.model
	}
	return client.summarizeMiniAgent(requestContext, model, client.effectiveFetchCleanerSystemPrompt(), buildSearchDigestPrompt(query, rawResults), "summarize fetch")
}
