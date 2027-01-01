package ai

import (
	"context"
	"fmt"
	"strings"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"

	"zenith-tui/internal/history"
)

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

// Compact runs the Compaction Subagent: it merges existingMemory with older
// conversation turns into a concise Markdown memory document using the
// configured compact mini-agent model, with no tools exposed. It returns the
// trimmed memory.
func (client *Client) Compact(requestContext context.Context, existingMemory string, older []history.Message) (string, error) {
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

	model := client.compactModel
	if model == "" {
		model = client.model
	}
	params := openai.ChatCompletionNewParams{
		Model: model,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(client.effectiveCompactSystemPrompt()),
			openai.UserMessage(b.String()),
		},
	}
	if client.reasoningEffort != "" {
		params.ReasoningEffort = shared.ReasoningEffort(client.reasoningEffort)
	}

	completion, err := client.inner.Chat.Completions.New(requestContext, params, client.sessionHeaderOptions(sessionIDFromContext(requestContext))...)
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
