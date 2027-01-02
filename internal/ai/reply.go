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

// maxToolCallsPerTurn caps executed tool calls in one AI turn. Calls beyond
// the limit are cancelled with a system notice so the model can summarize and
// continue on the next user prompt instead of looping or crashing the turn.
const maxToolCallsPerTurn = 10

// Reply generates an assistant response for userID given the stored history
// (excluding the newest user message, which must already be appended by the
// caller) and the user's persisted memory. The history slice must be stable
// for the duration of the call.
func (client *Client) Reply(requestContext context.Context, userID, memory string, historyMessages []history.Message) (*Result, error) {
	messages := buildMessages(client.effectiveSystemPrompt(), memory, historyMessages)
	toolSpecs := client.tools.Specs()
	sessionOptions := client.sessionHeaderOptions(client.CacheKey(userID))

	var promptTokens, cachedTokens, completionTokens int64
	executedToolCalls := 0
	limitNoticeSent := false
	// Long-reply guard: a final answer estimated over the reply token
	// limit is withheld from WhatsApp, fed back to the model as a
	// <system_guard> system message, and regenerated concisely with
	// tools disabled (see reply_guard.go).
	guardRetries := 0
	forceFinalRound := false

	for {
		if err := requestContext.Err(); err != nil {
			return nil, fmt.Errorf("ai: chat completion: %w", err)
		}
		params := openai.ChatCompletionNewParams{
			Model:          client.model,
			Messages:       messages,
			PromptCacheKey: openai.String(client.CacheKey(userID)),
		}
		if client.maxTokens > 0 {
			params.MaxCompletionTokens = openai.Int(client.maxTokens)
		}
		if client.reasoningEffort != "" {
			params.ReasoningEffort = shared.ReasoningEffort(client.reasoningEffort)
		}
		if len(toolSpecs) > 0 && !forceFinalRound {
			params.Tools = toolSpecs
		}

		if obs := rawObserverFromContext(requestContext); obs != nil {
			requestJSON := ""
			if b, merr := json.MarshalIndent(params, "", "  "); merr == nil {
				requestJSON = string(b)
			} else {
				requestJSON = fmt.Sprintf("marshal params: %v", merr)
			}
			obs("REQ", client.model, fmt.Sprintf("%d msgs", len(messages)), requestJSON)
		}
		started := time.Now()
		completion, err := client.inner.Chat.Completions.New(requestContext, params, sessionOptions...)
		if err != nil {
			return nil, fmt.Errorf("ai: chat completion: %w", err)
		}
		if len(completion.Choices) == 0 {
			return nil, fmt.Errorf("ai: empty chat completion")
		}

		if obs := rawObserverFromContext(requestContext); obs != nil {
			obs("RES", client.model, fmt.Sprintf("%dms · %d in / %d out", time.Since(started).Milliseconds(), completion.Usage.PromptTokens, completion.Usage.CompletionTokens), prettyPrintJSON(completion.RawJSON()))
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
			content := b.String()
			limit := client.replyTokenLimit()
			if est := EstimateTokens(content); est > limit {
				if guardRetries < maxReplyGuardRetries {
					guardRetries++
					forceFinalRound = true
					messages = append(messages, choice.Message.ToParam())
					messages = append(messages, openai.SystemMessage(replyTooLongSystemXML(est, limit)))
					continue
				}
				content = TruncateToTokens(content, limit)
			}
			return &Result{
				Reply:            content,
				PromptTokens:     promptTokens,
				CachedTokens:     cachedTokens,
				CompletionTokens: completionTokens,
			}, nil
		}

		messages = append(messages, choice.Message.ToParam())
		cancelledAny := false
		for _, tc := range choice.Message.ToolCalls {
			if executedToolCalls >= maxToolCallsPerTurn {
				cancelledAny = true
				result := "error: tool call cancelled: reached the limit of 10 tool calls for this turn; continue in the next user prompt"
				if obs := tools.ToolObserverFromContext(requestContext); obs != nil {
					obs(tc.Function.Name, tc.Function.Arguments, result)
				}
				messages = append(messages, openai.ToolMessage(result, tc.ID))
				continue
			}
			executedToolCalls++
			result := client.tools.Execute(requestContext, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
			if obs := tools.ToolObserverFromContext(requestContext); obs != nil {
				obs(tc.Function.Name, tc.Function.Arguments, result)
			}
			messages = append(messages, openai.ToolMessage(result, tc.ID))
		}
		if cancelledAny && limitNoticeSent {
			// The model ignored the limit notice and still asked for tools;
			// finish gracefully instead of looping forever.
			fallback := strings.TrimSpace(choice.Message.Content)
			if fallback == "" {
				fallback = "Tool call limit reached (10 tool calls per turn). Some tool work is still pending; send a follow-up message to continue."
			}
			return &Result{
				Reply:            fallback,
				PromptTokens:     promptTokens,
				CachedTokens:     cachedTokens,
				CompletionTokens: completionTokens,
			}, nil
		}
		if cancelledAny {
			limitNoticeSent = true
			messages = append(messages, openai.SystemMessage(
				"Tool call limit reached: tool call #11 was cancelled (maximum 10 tool calls per turn). "+
					"Please reply now with a concise summary of the tool calls/work completed so far, mention anything still pending, "+
					"and continue the remaining tool work on the next user prompt."))
		}
		// Private-chat mid-turn steering: surface any user messages that
		// arrived while this turn was running tools so the model adapts
		// immediately on the next round.
		if drain := steerDrainerFromContext(requestContext); drain != nil {
			for _, message := range drain() {
				if strings.TrimSpace(message) == "" {
					continue
				}
				messages = append(messages, openai.UserMessage(message))
			}
		}
	}
}
