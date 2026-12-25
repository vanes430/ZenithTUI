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
func (c *Client) startTypingPresence(ctx context.Context, to types.JID) func() {
	if c.cli == nil {
		return func() {}
	}
	_ = c.cli.SendChatPresence(ctx, to, types.ChatPresenceComposing, types.ChatPresenceMediaText)
	return func() {
		_ = c.cli.SendChatPresence(ctx, to, types.ChatPresencePaused, types.ChatPresenceMediaText)
	}
}

// sendReply delivers an assistant message to a WhatsApp chat.
func (c *Client) sendReply(ctx context.Context, to types.JID, text, quotedID string, quotedSender types.JID, quotedMsg *waE2E.Message) error {
	mentioned := extractOutgoingMentions(text)
	var msg *waE2E.Message
	if quotedID == "" && len(mentioned) == 0 {
		msg = &waE2E.Message{Conversation: proto.String(text)}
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
		msg = &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text:        proto.String(text),
				ContextInfo: ctxInfo,
			},
		}
	}
	_, err := c.cli.SendMessage(ctx, to, msg)
	return err
}

// markReadAsync waits 300ms and marks an incoming message as read (blue
// ticks). Runs in its own goroutine so concurrent messages wait in parallel.
func (c *Client) markReadAsync(info types.MessageInfo) {
	if info.ID == "" || c.cli == nil {
		return
	}
	c.reconnectMu.Lock()
	ctx := c.runCtx
	c.reconnectMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}

	timer := time.NewTimer(300 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}

	if err := c.cli.MarkRead(ctx, []types.MessageID{info.ID}, time.Now(), info.Chat, info.Sender); err != nil && ctx.Err() == nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("mark read %s: %v", info.ID, err), At: time.Now()})
	}
}
