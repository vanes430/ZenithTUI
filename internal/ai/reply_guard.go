package ai

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// DefaultMaxReplyTokens is the fallback cap for outgoing chat replies when
// no explicit limit is configured (openai.max_reply_tokens <= 0).
const DefaultMaxReplyTokens = 1000

// maxReplyGuardRetries bounds how many times a too-long final reply is
// fed back to the model for a concise regeneration before the reply is
// truncated to the limit instead.
const maxReplyGuardRetries = 2

// EstimateTokens approximates the token count of text with the same
// len(text)/4 heuristic used for context estimation elsewhere. It is a
// guardrail, not an exact tokenizer count.
func EstimateTokens(text string) int {
	tokens := len(text) / 4
	if tokens < 1 {
		tokens = 1
	}
	return tokens
}

// replyTokenLimit returns the configured outgoing-reply cap, falling back
// to DefaultMaxReplyTokens when unset.
func (client *Client) replyTokenLimit() int {
	if client.maxReplyTokens <= 0 {
		return DefaultMaxReplyTokens
	}
	return client.maxReplyTokens
}

// replyTooLongSystemXML builds the system message injected into the tool
// loop when a final reply exceeded the limit: the rejected reply is kept
// only in this transient conversation (never sent to WhatsApp, never
// persisted to history) and the model is asked to regenerate concisely.
func replyTooLongSystemXML(estimatedTokens, limit int) string {
	return fmt.Sprintf("<system_guard reason=\"reply_too_long\" estimated_tokens=\"%d\" max_tokens=\"%d\">\n"+
		"Your previous reply was REJECTED and NOT delivered to the user because it was too long (~%d estimated tokens; limit %d). Do not repeat it.\n"+
		"Now send ONLY a concise final reply: keep the important points, drop repetition and unrequested detail, and stay well under %d estimated tokens.\n"+
		"Do not call any tools in this reply. Do not mention this guard, the rejection, or message length to the user, and do not apologize for it. If the complete material is genuinely long, briefly say it can be made into a file on request instead of pasting it here.\n"+
		"</system_guard>", estimatedTokens, limit, estimatedTokens, limit, limit)
}

// TruncateToTokens shortens text to at most maxTokens estimated tokens,
// cutting at a word boundary when one is near the budget, and appends a
// short notice that the message was cut. Text already within the limit is
// returned unchanged.
func TruncateToTokens(text string, maxTokens int) string {
	if maxTokens <= 0 {
		maxTokens = DefaultMaxReplyTokens
	}
	if EstimateTokens(text) <= maxTokens {
		return text
	}
	notice := "\n\n[pesan dipotong otomatis karena terlalu panjang]"
	budget := maxTokens*4 - len(notice)
	if budget <= 0 {
		return cutRunesByBytes(text, maxTokens*4)
	}
	cut := cutRunesByBytes(text, budget)
	if idx := strings.LastIndexAny(cut, " \n\t"); idx > len(cut)*8/10 {
		cut = cut[:idx]
	}
	return strings.TrimRight(cut, " \t\r\n") + notice
}

// cutRunesByBytes returns the longest prefix of text fitting budget bytes
// without splitting a multi-byte rune.
func cutRunesByBytes(text string, budget int) string {
	if budget <= 0 {
		return ""
	}
	if len(text) <= budget {
		return text
	}
	used := 0
	for _, r := range text {
		size := utf8.RuneLen(r)
		if size < 0 || used+size > budget {
			break
		}
		used += size
	}
	return text[:used]
}
