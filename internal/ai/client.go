// Package ai wraps the OpenAI chat completions API, keeping the static system
// prompt prefix immutable and surface prompt-cache usage metrics.
package ai

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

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

func (c *Client) effectiveSystemPrompt() string {
	if c.systemPromptGetter != nil {
		if s := c.systemPromptGetter(); s != "" {
			return s
		}
	}
	return c.systemPrompt
}

func (c *Client) effectiveCompactSystemPrompt() string {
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

func (c *Client) effectiveSearchCleanerSystemPrompt() string {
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

func (c *Client) effectiveFetchCleanerSystemPrompt() string {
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

var unsafeIdentifierPattern = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// sanitizeIdentifier maps a WhatsApp JID (or any user ID) to a safe
// prompt-cache-key component.
func sanitizeIdentifier(id string) string {
	return unsafeIdentifierPattern.ReplaceAllString(id, "_")
}

// CacheKey builds the stable per-user prompt cache key:
// "<prefix>:<sanitizedUserID>". Stable across restarts for the same user.
func (c *Client) CacheKey(userID string) string {
	return c.cacheKeyPrefix + ":" + sanitizeIdentifier(userID)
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
	tokens := len(c.effectiveSystemPrompt()) / 4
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
