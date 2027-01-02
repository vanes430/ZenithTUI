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
	"zenith-tui/internal/tools/archive"
	"zenith-tui/internal/tools/chat"
	"zenith-tui/internal/tools/files"
	"zenith-tui/internal/tools/media"
)

// Client wraps an OpenAI chat completions client with project defaults.
type Client struct {
	inner           *openai.Client
	baseURL         string
	model           string
	maxTokens       int64
	systemPrompt    string
	cacheKeyPrefix  string
	reasoningEffort string
	tools           *tools.Registry

	// maxReplyTokens caps outgoing chat replies via the long-reply guard;
	// <= 0 falls back to DefaultMaxReplyTokens.
	maxReplyTokens int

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
		baseURL:         baseURL,
		model:           model,
		maxTokens:       int64(maxTokens),
		systemPrompt:    systemPrompt,
		cacheKeyPrefix:  cacheKeyPrefix,
		reasoningEffort: reasoningEffort,
		tools: tools.NewRegistry(
			chat.NewSendProgressTool(),
			chat.NewListGroupMembersTool(),
			chat.NewGroupNotesTool(),
			files.NewCreateFileTool(),
			files.NewEditFileTool(),
			files.NewDeleteFileTool(),
			media.NewSendFileTool(),
			files.NewReadFileTool(),
			files.NewListFilesTool(),
			archive.NewZipFilesTool(),
			chat.NewReminderTool(),
			media.NewDownloadMediaTool(),
		),
	}
}

// RegisterTool adds or replaces a tool exposed to the model.
func (client *Client) RegisterTool(t tools.Tool) {
	client.tools.Register(t)
}

// ToolNames returns the registered tool names sorted alphabetically.
func (client *Client) ToolNames() []string {
	return client.tools.Names()
}

// SetMiniModels configures the models used by the tools-free mini-agents. An
// empty value falls back to the client's main model.
func (client *Client) SetMiniModels(compactModel, searchCleanerModel, fetchCleanerModel string) {
	if compactModel == "" {
		compactModel = client.model
	}
	if searchCleanerModel == "" {
		searchCleanerModel = client.model
	}
	if fetchCleanerModel == "" {
		fetchCleanerModel = client.model
	}
	client.compactModel = compactModel
	client.searchCleanerModel = searchCleanerModel
	client.fetchCleanerModel = fetchCleanerModel
}

// SetMaxReplyTokens configures the long-reply guard: final chat replies
// estimated over limit tokens are withheld from WhatsApp and regenerated
// concisely (see reply_guard.go). A limit <= 0 falls back to
// DefaultMaxReplyTokens.
func (client *Client) SetMaxReplyTokens(limit int) {
	client.maxReplyTokens = limit
}

// SetMiniPrompts configures the system prompts used by the tools-free
// mini-agents. An empty value falls back to the built-in default prompt.
func (client *Client) SetMiniPrompts(compactPrompt, searchCleanerPrompt, fetchCleanerPrompt string) {
	client.compactPrompt = compactPrompt
	client.searchCleanerPrompt = searchCleanerPrompt
	client.fetchCleanerPrompt = fetchCleanerPrompt
}

// SetSystemPromptGetter installs a live system-prompt getter. When set, it is
// consulted on every request so edits to the prompt file apply immediately.
func (client *Client) SetSystemPromptGetter(fn func() string) {
	client.systemPromptGetter = fn
}

// SetMiniPromptGetters installs live prompt getters for the tools-free
// mini-agents (compact.md, search_cleaner.md, fetch_cleaner.md).
func (client *Client) SetMiniPromptGetters(compact, searchCleaner, fetchCleaner func() string) {
	client.compactPromptGetter = compact
	client.searchCleanerPromptGetter = searchCleaner
	client.fetchCleanerPromptGetter = fetchCleaner
}

func (client *Client) effectiveSystemPrompt() string {
	if client.systemPromptGetter != nil {
		if s := client.systemPromptGetter(); s != "" {
			return s
		}
	}
	return client.systemPrompt
}

func (client *Client) effectiveCompactSystemPrompt() string {
	if client.compactPromptGetter != nil {
		if s := client.compactPromptGetter(); s != "" {
			return s
		}
	}
	if client.compactPrompt != "" {
		return client.compactPrompt
	}
	return compactionSystemPrompt
}

func (client *Client) effectiveSearchCleanerSystemPrompt() string {
	if client.searchCleanerPromptGetter != nil {
		if s := client.searchCleanerPromptGetter(); s != "" {
			return s
		}
	}
	if client.searchCleanerPrompt != "" {
		return client.searchCleanerPrompt
	}
	return searchSummarySystemPrompt
}

func (client *Client) effectiveFetchCleanerSystemPrompt() string {
	if client.fetchCleanerPromptGetter != nil {
		if s := client.fetchCleanerPromptGetter(); s != "" {
			return s
		}
	}
	if client.fetchCleanerPrompt != "" {
		return client.fetchCleanerPrompt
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
func (result *Result) CacheHitRate() float64 {
	if result.PromptTokens <= 0 {
		return 0
	}
	return float64(result.CachedTokens) / float64(result.PromptTokens)
}

var unsafeIdentifierPattern = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// sanitizeIdentifier maps a WhatsApp JID (or any user ID) to a safe
// prompt-cache-key component.
func sanitizeIdentifier(id string) string {
	return unsafeIdentifierPattern.ReplaceAllString(id, "_")
}

// CacheKey builds the stable per-user prompt cache key:
// "<prefix>:<sanitizedUserID>". Stable across restarts for the same user.
func (client *Client) CacheKey(userID string) string {
	return client.cacheKeyPrefix + ":" + sanitizeIdentifier(userID)
}

// buildMessages assembles the request messages: immutable static system
// prompt first, then the optional user memory block (when non-empty), then
// the append-only history turns. Never mutates historyMessages.
func buildMessages(systemPrompt, memory string, historyMessages []history.Message) []openai.ChatCompletionMessageParamUnion {
	msgs := make([]openai.ChatCompletionMessageParamUnion, 0, len(historyMessages)+2)
	msgs = append(msgs, openai.SystemMessage(systemPrompt))
	if strings.TrimSpace(memory) != "" {
		msgs = append(msgs, openai.SystemMessage("<user_memory>\n"+strings.TrimSpace(memory)+"\n</user_memory>"))
	}
	for _, m := range historyMessages {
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
func (client *Client) EstimateContextTokens(memory string, historyMessages []history.Message) int {
	tokens := len(client.effectiveSystemPrompt()) / 4
	tokens += len(memory) / 4
	if client.tools != nil {
		if b, err := json.Marshal(client.tools.Specs()); err == nil {
			tokens += len(b) / 4
		}
	}
	for _, m := range historyMessages {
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
func WithRawObserver(requestContext context.Context, fn RawObserver) context.Context {
	return context.WithValue(requestContext, rawObserverKey{}, fn)
}

// rawObserverFromContext returns the raw AI observer carried by requestContext, if any.
func rawObserverFromContext(requestContext context.Context) RawObserver {
	fn, _ := requestContext.Value(rawObserverKey{}).(RawObserver)
	return fn
}

// SteerDrainer returns any pending mid-turn user messages (private-chat
// steering) buffered since the last round, in arrival order.
type SteerDrainer func() []string

type steerDrainerKey struct{}

// WithSteerDrainer returns a context carrying fn as the mid-turn steer
// drainer consulted by Reply between tool rounds.
func WithSteerDrainer(requestContext context.Context, fn SteerDrainer) context.Context {
	return context.WithValue(requestContext, steerDrainerKey{}, fn)
}

// steerDrainerFromContext returns the steer drainer carried by requestContext, if any.
func steerDrainerFromContext(requestContext context.Context) SteerDrainer {
	fn, _ := requestContext.Value(steerDrainerKey{}).(SteerDrainer)
	return fn
}

type sessionIDKey struct{}

// WithSessionID returns a context carrying a stable per-conversation
// provider session ID. Providers such as CommandCode require it (sent as
// the CommandCode-Session-Id header) on every request of a conversation.
func WithSessionID(requestContext context.Context, sessionID string) context.Context {
	return context.WithValue(requestContext, sessionIDKey{}, sessionID)
}

// sessionIDFromContext returns the session ID carried by requestContext, if any.
func sessionIDFromContext(requestContext context.Context) string {
	sessionID, _ := requestContext.Value(sessionIDKey{}).(string)
	return sessionID
}

// isCommandCodeBaseURL reports whether baseURL points at the CommandCode
// provider API, which requires the CommandCode-Session-Id header.
func isCommandCodeBaseURL(baseURL string) bool {
	return strings.Contains(strings.ToLower(baseURL), "commandcode.ai")
}

// sessionHeaderValue bounds a session ID to the provider's 256-character
// printable-ASCII limit.
func sessionHeaderValue(sessionID string) string {
	if len(sessionID) > 256 {
		return sessionID[:256]
	}
	return sessionID
}

// sessionHeaderOptions returns the per-request CommandCode-Session-Id
// header option for sessionID when this client talks to CommandCode.
func (client *Client) sessionHeaderOptions(sessionID string) []option.RequestOption {
	if sessionID == "" || !isCommandCodeBaseURL(client.baseURL) {
		return nil
	}
	return []option.RequestOption{option.WithHeader("CommandCode-Session-Id", sessionHeaderValue(sessionID))}
}
