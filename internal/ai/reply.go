package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"

	"zenith-tui/internal/history"
	"zenith-tui/internal/tools"
)

// prettyPrintJSON pretty-prints raw JSON with two-space indent. It returns the
// trimmed raw string unchanged when raw is not valid JSON (or is empty).
func prettyPrintJSON(raw string) string {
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
	messages := buildMessages(c.effectiveSystemPrompt(), memory, hist)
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
			obs("RES", c.model, fmt.Sprintf("%dms · %d in / %d out", time.Since(started).Milliseconds(), completion.Usage.PromptTokens, completion.Usage.CompletionTokens), prettyPrintJSON(completion.RawJSON()))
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
