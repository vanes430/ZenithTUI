package wa

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nyaruka/phonenumbers/v2"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"zenith-tui/internal/ai"
	"zenith-tui/internal/tui"
)

// extractOutgoingMentions returns the JIDs of valid phone numbers mentioned as
// @<digits> in text, deduplicated while preserving order.
func extractOutgoingMentions(text string) []string {
	if text == "" || !strings.Contains(text, "@") {
		return nil
	}
	var mentioned []string
	seen := make(map[string]struct{})
	for _, match := range mentionPattern.FindAllStringSubmatch(text, -1) {
		digits := match[1]
		if num, err := phonenumbers.Parse("+"+digits, ""); err == nil && phonenumbers.IsValidNumber(num) {
			jid := digits + "@" + types.DefaultUserServer
			if _, ok := seen[jid]; ok {
				continue
			}
			seen[jid] = struct{}{}
			mentioned = append(mentioned, jid)
		}
	}
	return mentioned
}

// startTypingPresence marks the chat as composing and returns a function that
// resets the presence to paused when called (typically deferred).
func (client *Client) startTypingPresence(requestContext context.Context, to types.JID) func() {
	if client.cli == nil {
		return func() {}
	}
	_ = client.cli.SendChatPresence(requestContext, to, types.ChatPresenceComposing, types.ChatPresenceMediaText)
	return func() {
		_ = client.cli.SendChatPresence(requestContext, to, types.ChatPresencePaused, types.ChatPresenceMediaText)
	}
}

// maxProgressTokens caps intermediate send_progress messages, which must
// stay much shorter than a final reply.
const maxProgressTokens = 300

// maxReplyTokenLimit returns the configured outgoing-text cap, falling
// back to ai.DefaultMaxReplyTokens when unset.
func (client *Client) maxReplyTokenLimit() int {
	if client.maxReplyTokens <= 0 {
		return ai.DefaultMaxReplyTokens
	}
	return client.maxReplyTokens
}

// maxProgressTokenLimit returns the send_progress cap: the reply cap
// itself when it is tighter, otherwise maxProgressTokens.
func (client *Client) maxProgressTokenLimit() int {
	if limit := client.maxReplyTokenLimit(); limit < maxProgressTokens {
		return limit
	}
	return maxProgressTokens
}

// sendReply delivers an assistant message to a WhatsApp chat. Outgoing
// text estimated over the reply token limit is truncated first so an
// oversized message never reaches WhatsApp (last-resort guard behind
// the AI-layer regeneration in internal/ai).
func (client *Client) sendReply(requestContext context.Context, to types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) error {
	limit := client.maxReplyTokenLimit()
	if est := ai.EstimateTokens(text); est > limit {
		text = ai.TruncateToTokens(text, limit)
		if client.sink != nil {
			client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: outgoing message to %s exceeded %d estimated tokens (~%d); truncated before sending", to.String(), limit, est), At: time.Now()})
		}
	}
	mentioned := extractOutgoingMentions(text)
	var message *waE2E.Message
	if quotedID == "" && len(mentioned) == 0 {
		message = &waE2E.Message{Conversation: proto.String(text)}
	} else {
		ctxInfo := &waE2E.ContextInfo{}
		if len(mentioned) > 0 {
			ctxInfo.MentionedJID = mentioned
		}
		if quotedID != "" {
			ctxInfo.StanzaID = proto.String(quotedID)
			if !quotedSender.IsEmpty() {
				ctxInfo.Participant = proto.String(quotedSender.ToNonAD().String())
			}
			ctxInfo.QuotedMessage = quotedMsg
		}
		message = &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text:        proto.String(text),
				ContextInfo: ctxInfo,
			},
		}
	}
	_, err := client.cli.SendMessage(requestContext, to, message)
	return err
}

// markReadAsync waits 300ms and marks an incoming message as read (blue
// ticks). Runs in its own goroutine so concurrent messages wait in parallel.
func (client *Client) markReadAsync(info types.MessageInfo) {
	if info.ID == "" || client.cli == nil {
		return
	}
	client.reconnectMu.Lock()
	requestContext := client.runCtx
	client.reconnectMu.Unlock()
	if requestContext == nil {
		requestContext = context.Background()
	}

	timer := time.NewTimer(300 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-requestContext.Done():
		return
	case <-timer.C:
	}

	if err := client.cli.MarkRead(requestContext, []types.MessageID{info.ID}, time.Now(), info.Chat, info.Sender); err != nil && requestContext.Err() == nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("mark read %s: %v", info.ID, err), At: time.Now()})
	}
}
