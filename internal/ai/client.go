// Package ai wraps the OpenAI chat completions API, keeping the static system
// prompt prefix immutable and surface prompt-cache usage metrics.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"

	"zenith-tui/internal/history"
	"zenith-tui/internal/tools"
)

// Client wraps an OpenAI chat completions client with project defaults.
type Client struct {
	inner           *openai.Client
	model           string
	maxTokens       int64
	systemPrompt    string
	cacheKeyPrefix  string
	reasoningEffort string
	tools           *tools.Registry

	compactModel       string
	searchCleanerModel string
	fetchCleanerModel  string

	compactPrompt       string
	searchCleanerPrompt string
	fetchCleanerPrompt  string

	systemPromptGetter        func() string
	compactPromptGetter       func() string
	searchCleanerPromptGetter func() string
	fetchCleanerPromptGetter  func() string
}

// NewClient creates an AI client. baseURL may be empty for the default
// OpenAI endpoint.
func NewClient(apiKey, baseURL, model, systemPrompt, cacheKeyPrefix string, maxTokens int, reasoningEffort string) *Client {
	opts := []option.RequestOption{option.WithAPIKey(apiKey)}
	if baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	inner := openai.NewClient(opts...)
	return &Client{
		inner:           &inner,
		model:           model,
		maxTokens:       int64(maxTokens),
		systemPrompt:    systemPrompt,
		cacheKeyPrefix:  cacheKeyPrefix,
		reasoningEffort: reasoningEffort,
		tools:           tools.NewRegistry(tools.DefaultTools()...),
	}
}

// RegisterTool adds or replaces a tool exposed to the model.
func (c *Client) RegisterTool(t tools.Tool) {
	c.tools.Register(t)
}

// ToolNames returns the registered tool names sorted alphabetically.
func (c *Client) ToolNames() []string {
	return c.tools.Names()
}

// SetMiniModels configures the models used by the tools-free mini-agents. An
// empty value falls back to the client's main model.
func (c *Client) SetMiniModels(compactModel, searchCleanerModel, fetchCleanerModel string) {
	if compactModel == "" {
		compactModel = c.model
	}
	if searchCleanerModel == "" {
		searchCleanerModel = c.model
	}
	if fetchCleanerModel == "" {
		fetchCleanerModel = c.model
	}
	c.compactModel = compactModel
	c.searchCleanerModel = searchCleanerModel
	c.fetchCleanerModel = fetchCleanerModel
}

// SetMiniPrompts configures the system prompts used by the tools-free
// mini-agents. An empty value falls back to the built-in default prompt.
func (c *Client) SetMiniPrompts(compactPrompt, searchCleanerPrompt, fetchCleanerPrompt string) {
	c.compactPrompt = compactPrompt
	c.searchCleanerPrompt = searchCleanerPrompt
	c.fetchCleanerPrompt = fetchCleanerPrompt
}

// SetSystemPromptGetter installs a live system-prompt getter. When set, it is
// consulted on every request so edits to the prompt file apply immediately.
func (c *Client) SetSystemPromptGetter(fn func() string) {
	c.systemPromptGetter = fn
}

// SetMiniPromptGetters installs live prompt getters for the tools-free
// mini-agents (compact.md, search_cleaner.md, fetch_cleaner.md).
func (c *Client) SetMiniPromptGetters(compact, searchCleaner, fetchCleaner func() string) {
	c.compactPromptGetter = compact
	c.searchCleanerPromptGetter = searchCleaner
	c.fetchCleanerPromptGetter = fetchCleaner
}

func (c *Client) systemPromptValue() string {
	if c.systemPromptGetter != nil {
		if s := c.systemPromptGetter(); s != "" {
			return s
		}
	}
	return c.systemPrompt
}

func (c *Client) compactSystemPrompt() string {
	if c.compactPromptGetter != nil {
		if s := c.compactPromptGetter(); s != "" {
			return s
		}
	}
	if c.compactPrompt != "" {
		return c.compactPrompt
	}
	return compactionSystemPrompt
}

func (c *Client) searchCleanerSystemPrompt() string {
	if c.searchCleanerPromptGetter != nil {
		if s := c.searchCleanerPromptGetter(); s != "" {
			return s
		}
	}
	if c.searchCleanerPrompt != "" {
		return c.searchCleanerPrompt
	}
	return searchSummarySystemPrompt
}

func (c *Client) fetchCleanerSystemPrompt() string {
	if c.fetchCleanerPromptGetter != nil {
		if s := c.fetchCleanerPromptGetter(); s != "" {
			return s
		}
	}
	if c.fetchCleanerPrompt != "" {
		return c.fetchCleanerPrompt
	}
	return fetchSummarySystemPrompt
}

// Result is one completed chat turn plus its usage statistics.
type Result struct {
	Reply            string
	PromptTokens     int64
	CachedTokens     int64
	CompletionTokens int64
}

// CacheHitRate returns CachedTokens / PromptTokens, or 0 when no prompt
// tokens were reported.
func (r *Result) CacheHitRate() float64 {
	if r.PromptTokens <= 0 {
		return 0
	}
	return float64(r.CachedTokens) / float64(r.PromptTokens)
}

var unsafeID = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// sanitizeID maps a WhatsApp JID (or any user ID) to a safe prompt-cache-key
// component.
func sanitizeID(id string) string {
	return unsafeID.ReplaceAllString(id, "_")
}

// CacheKey builds the stable per-user prompt cache key:
// "<prefix>:<sanitizedUserID>". Stable across restarts for the same user.
func (c *Client) CacheKey(userID string) string {
	return c.cacheKeyPrefix + ":" + sanitizeID(userID)
}

// buildMessages assembles the request messages: immutable static system
// prompt first, then the optional user memory block (when non-empty), then
// the append-only history turns. Never mutates hist.
func buildMessages(systemPrompt, memory string, hist []history.Message) []openai.ChatCompletionMessageParamUnion {
	msgs := make([]openai.ChatCompletionMessageParamUnion, 0, len(hist)+2)
	msgs = append(msgs, openai.SystemMessage(systemPrompt))
	if strings.TrimSpace(memory) != "" {
		msgs = append(msgs, openai.SystemMessage("<user_memory>\n"+strings.TrimSpace(memory)+"\n</user_memory>"))
	}
	for _, m := range hist {
		switch m.Role {
		case "assistant":
			msgs = append(msgs, openai.ChatCompletionMessageParamOfAssistant(m.Content))
		default:
			msgs = append(msgs, openai.UserMessage(m.Content))
		}
	}
	return msgs
}

// EstimateContextTokens approximates the prompt token count for a request
// built from the static system prompt, the user's memory, the registered tool
// specs, and the provided history turns.
func (c *Client) EstimateContextTokens(memory string, hist []history.Message) int {
	tokens := len(c.systemPromptValue()) / 4
	tokens += len(memory) / 4
	if c.tools != nil {
		if b, err := json.Marshal(c.tools.Specs()); err == nil {
			tokens += len(b) / 4
		}
	}
	for _, m := range hist {
		t := len(m.Content) / 4
		if t < 1 {
			t = 1
		}
		tokens += t + 6
	}
	return tokens
}

// RawObserver receives raw AI requests ("REQ") and responses ("RES") so the
// caller can surface them (e.g. in the TUI AI Raw watcher). model is the
// request model, summary a short 1-line description, and payload the
// pretty-printed JSON (or raw text when pretty-printing is impossible).
type RawObserver func(direction, model, summary, payload string)

type rawObserverKey struct{}

// WithRawObserver returns a context carrying fn as the raw AI observer.
func WithRawObserver(ctx context.Context, fn RawObserver) context.Context {
	return context.WithValue(ctx, rawObserverKey{}, fn)
}

// rawObserverFromContext returns the raw AI observer carried by ctx, if any.
func rawObserverFromContext(ctx context.Context) RawObserver {
	fn, _ := ctx.Value(rawObserverKey{}).(RawObserver)
	return fn
}

// SteerDrainer returns any pending mid-turn user messages (private-chat
// steering) buffered since the last round, in arrival order.
type SteerDrainer func() []string

type steerDrainerKey struct{}

// WithSteerDrainer returns a context carrying fn as the mid-turn steer
// drainer consulted by Reply between tool rounds.
func WithSteerDrainer(ctx context.Context, fn SteerDrainer) context.Context {
	return context.WithValue(ctx, steerDrainerKey{}, fn)
}

// steerDrainerFromContext returns the steer drainer carried by ctx, if any.
func steerDrainerFromContext(ctx context.Context) SteerDrainer {
	fn, _ := ctx.Value(steerDrainerKey{}).(SteerDrainer)
	return fn
}

// prettyJSON pretty-prints raw JSON with two-space indent. It returns the
// trimmed raw string unchanged when raw is not valid JSON (or is empty).
func prettyJSON(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(trimmed), "", "  "); err != nil {
		return raw
	}
	return buf.String()
}

// Reply generates an assistant response for userID given the stored history
// (excluding the newest user message, which must already be appended by the
// caller) and the user's persisted memory. The history slice must be stable
// for the duration of the call.
func (c *Client) Reply(ctx context.Context, userID, memory string, hist []history.Message) (*Result, error) {
	messages := buildMessages(c.systemPromptValue(), memory, hist)
	toolSpecs := c.tools.Specs()

	var promptTokens, cachedTokens, completionTokens int64

	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("ai: chat completion: %w", err)
		}
		params := openai.ChatCompletionNewParams{
			Model:          c.model,
			Messages:       messages,
			PromptCacheKey: openai.String(c.CacheKey(userID)),
		}
		if c.maxTokens > 0 {
			params.MaxCompletionTokens = openai.Int(c.maxTokens)
		}
		if c.reasoningEffort != "" {
			params.ReasoningEffort = shared.ReasoningEffort(c.reasoningEffort)
		}
		if len(toolSpecs) > 0 {
			params.Tools = toolSpecs
		}

		if obs := rawObserverFromContext(ctx); obs != nil {
			reqJSON := ""
			if b, merr := json.MarshalIndent(params, "", "  "); merr == nil {
				reqJSON = string(b)
			} else {
				reqJSON = fmt.Sprintf("marshal params: %v", merr)
			}
			obs("REQ", c.model, fmt.Sprintf("%d msgs", len(messages)), reqJSON)
		}
		started := time.Now()
		completion, err := c.inner.Chat.Completions.New(ctx, params)
		if err != nil {
			return nil, fmt.Errorf("ai: chat completion: %w", err)
		}
		if len(completion.Choices) == 0 {
			return nil, fmt.Errorf("ai: empty chat completion")
		}

		if obs := rawObserverFromContext(ctx); obs != nil {
			obs("RES", c.model, fmt.Sprintf("%dms · %d in / %d out", time.Since(started).Milliseconds(), completion.Usage.PromptTokens, completion.Usage.CompletionTokens), prettyJSON(completion.RawJSON()))
		}

		u := completion.Usage
		promptTokens += u.PromptTokens
		cachedTokens += u.PromptTokensDetails.CachedTokens
		completionTokens += u.CompletionTokens

		choice := completion.Choices[0]
		if len(choice.Message.ToolCalls) == 0 {
			var b strings.Builder
			for _, ch := range completion.Choices {
				b.WriteString(ch.Message.Content)
			}
			return &Result{
				Reply:            b.String(),
				PromptTokens:     promptTokens,
				CachedTokens:     cachedTokens,
				CompletionTokens: completionTokens,
			}, nil
		}

		messages = append(messages, choice.Message.ToParam())
		for _, tc := range choice.Message.ToolCalls {
			result := c.tools.Execute(ctx, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
			if obs := tools.ToolObserverFromContext(ctx); obs != nil {
				obs(tc.Function.Name, tc.Function.Arguments, result)
			}
			messages = append(messages, openai.ToolMessage(result, tc.ID))
		}
		// Private-chat mid-turn steering: surface any user messages that
		// arrived while this turn was running tools so the model adapts
		// immediately on the next round.
		if drain := steerDrainerFromContext(ctx); drain != nil {
			for _, msg := range drain() {
				if strings.TrimSpace(msg) == "" {
					continue
				}
				messages = append(messages, openai.UserMessage(msg))
			}
		}
	}
}

const compactionSystemPrompt = `<role>You are the memory compaction agent for a WhatsApp AI assistant.</role>
<task>Merge the assistant's existing long-term memory with the older conversation turns into an updated, concise, well-structured Markdown memory document.</task>
<instructions>
1. Preserve durable facts, stable user details, preferences, important decisions, commitments, and ongoing context.
2. Drop filler, small talk, greetings, and transient chatter that has no lasting value.
3. Merge duplicate or superseded information instead of repeating it; prefer newer facts when conflicts arise.
4. Keep the result concise and well-organized.
5. Output ONLY the Markdown memory document, with no preamble, commentary, or code fences.
</instructions>
<required_structure>
# User Memory
## User Profile / Preferences
## Key Facts &amp; Decisions
## Ongoing Topics / Context
</required_structure>`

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

// summarize runs a tools-free mini-agent with the given model and system
// prompt, returning the trimmed completion. kind labels errors.
func (c *Client) summarize(ctx context.Context, model, systemPrompt, userPrompt, kind string) (string, error) {
	params := openai.ChatCompletionNewParams{
		Model: model,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(systemPrompt),
			openai.UserMessage(userPrompt),
		},
	}
	if c.reasoningEffort != "" {
		params.ReasoningEffort = shared.ReasoningEffort(c.reasoningEffort)
	}

	completion, err := c.inner.Chat.Completions.New(ctx, params)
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

func searchDigestPrompt(query, rawResults string) string {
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
func (c *Client) SummarizeSearch(ctx context.Context, query, rawResults string) (string, error) {
	model := c.searchCleanerModel
	if model == "" {
		model = c.model
	}
	return c.summarize(ctx, model, c.searchCleanerSystemPrompt(), searchDigestPrompt(query, rawResults), "summarize search")
}

// SummarizeFetch runs a tools-free mini-agent that cleans and distills raw
// fetched web content into a concise factual digest relevant to query using
// the configured fetch cleaner model and reasoning effort. It returns the
// trimmed digest.
func (c *Client) SummarizeFetch(ctx context.Context, query, rawResults string) (string, error) {
	model := c.fetchCleanerModel
	if model == "" {
		model = c.model
	}
	return c.summarize(ctx, model, c.fetchCleanerSystemPrompt(), searchDigestPrompt(query, rawResults), "summarize fetch")
}

// Compact runs the Compaction Subagent: it merges existingMemory with older
// conversation turns into a concise Markdown memory document using the
// configured compact mini-agent model, with no tools exposed. It returns the
// trimmed memory.
func (c *Client) Compact(ctx context.Context, existingMemory string, older []history.Message) (string, error) {
	var b strings.Builder
	b.WriteString("<existing_memory>\n")
	if trimmed := strings.TrimSpace(existingMemory); trimmed != "" {
		b.WriteString(trimmed)
	} else {
		b.WriteString("(none)")
	}
	b.WriteString("\n</existing_memory>\n\n<older_conversation>\n")
	for _, m := range older {
		b.WriteString(m.Role)
		b.WriteString(": ")
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	b.WriteString("</older_conversation>\n\nProduce the updated Markdown memory document now.")

	model := c.compactModel
	if model == "" {
		model = c.model
	}
	params := openai.ChatCompletionNewParams{
		Model: model,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(c.compactSystemPrompt()),
			openai.UserMessage(b.String()),
		},
	}
	if c.reasoningEffort != "" {
		params.ReasoningEffort = shared.ReasoningEffort(c.reasoningEffort)
	}

	completion, err := c.inner.Chat.Completions.New(ctx, params)
	if err != nil {
		return "", fmt.Errorf("ai: compact completion: %w", err)
	}
	if len(completion.Choices) == 0 {
		return "", fmt.Errorf("ai: empty compact completion")
	}
	var out strings.Builder
	for _, ch := range completion.Choices {
		out.WriteString(ch.Message.Content)
	}
	return strings.TrimSpace(out.String()), nil
}
