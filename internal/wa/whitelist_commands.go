package wa

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nyaruka/phonenumbers/v2"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"zenith-tui/internal/tui"
)

// handleWhitelistCommand executes /whitelist on|off|add|del for whitelisted
// senders. On/off are private-DM only; add/del work in DMs and groups.
func (c *Client) handleWhitelistCommand(ctx context.Context, info types.MessageInfo, evt *events.Message, text string) {
	fields := strings.Fields(text)
	sub := ""
	if len(fields) >= 2 {
		sub = strings.ToLower(fields[1])
	}
	arg := ""
	if len(fields) >= 3 {
		arg = strings.Join(fields[2:], " ")
	}
	switch sub {
	case "off", "on":
		if info.IsGroup {
			return
		}
		enabled := sub == "on"
		if err := c.setWhitelistEnabled(enabled); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("whitelist persist: %v", err), At: time.Now()})
		}
		c.reactToMessage(ctx, info, "✅")
		state := "disabled"
		if enabled {
			state = "enabled"
		}
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist %s", state), At: time.Now()})
	case "add", "del":
		allowed := sub == "add"
		phone := c.resolveWhitelistTarget(ctx, arg, evt)
		if phone == "" {
			c.reactToMessage(ctx, info, "❌")
			c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("whitelist %s: unresolved target %q", sub, arg), At: time.Now()})
			return
		}
		if err := c.setNumberAllowed(phone, allowed); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("whitelist persist: %v", err), At: time.Now()})
		}
		c.reactToMessage(ctx, info, "✅")
		if allowed {
			c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist add: %s", phone), At: time.Now()})
		} else {
			c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist del: %s", phone), At: time.Now()})
		}
	default:
		c.reactToMessage(ctx, info, "❌")
	}
}

// handleGroupWhitelistCommand handles /unlock and /lock from whitelisted senders
// in groups. It reports whether the message was consumed as an admin command.
func (c *Client) handleGroupWhitelistCommand(ctx context.Context, info types.MessageInfo, evt *events.Message) bool {
	if !info.IsGroup || !c.isWhitelisted(ctx, info) || evt.Message == nil {
		return false
	}
	chat := info.Chat
	cmd := strings.TrimSpace(strings.ToLower(extractText(evt.Message)))
	if cmd != "/unlock" && cmd != "/lock" {
		return false
	}
	unlock := cmd == "/unlock"
	if err := c.setGroupAllowed(chat.String(), unlock); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("group whitelist persist %s: %v", chat.String(), err), At: time.Now()})
	}
	if c.cli != nil {
		if _, err := c.cli.SendMessage(ctx, info.Chat, c.cli.BuildReaction(info.Chat, info.Sender, info.ID, "✅")); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("group whitelist react %s: %v", chat.String(), err), At: time.Now()})
		}
	}
	if unlock {
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("group unlocked: %s", chat.String()), At: time.Now()})
	} else {
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("group locked: %s", chat.String()), At: time.Now()})
	}
	return true
}

// reactToMessage reacts to an incoming message with emoji.
func (c *Client) reactToMessage(ctx context.Context, info types.MessageInfo, emoji string) {
	if c.cli == nil {
		return
	}
	if _, err := c.cli.SendMessage(ctx, info.Chat, c.cli.BuildReaction(info.Chat, info.Sender, info.ID, emoji)); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("whitelist react: %v", err), At: time.Now()})
	}
}

// resolveWhitelistTarget resolves /whitelist add|del's argument to a
// digits-only phone number, falling back to ContextInfo mentioned JIDs.
func (c *Client) resolveWhitelistTarget(ctx context.Context, arg string, evt *events.Message) string {
	if p := c.resolveWhitelistPhoneArgument(ctx, arg); p != "" {
		return p
	}
	if evt == nil || evt.Message == nil {
		return ""
	}
	ctxInfo := evt.Message.GetExtendedTextMessage().GetContextInfo()
	if ctxInfo == nil {
		return ""
	}
	for _, raw := range ctxInfo.GetMentionedJID() {
		j, err := types.ParseJID(raw)
		if err != nil || j.IsEmpty() {
			continue
		}
		if j.Server == types.HiddenUserServer {
			if p := c.resolveLIDToPhoneNumber(ctx, j.User); p != "" {
				return p
			}
		}
		if p := digitsOnly(j.User); p != "" {
			return p
		}
	}
	return ""
}

// resolveWhitelistPhoneArgument parses a whitelist command argument (phone number,
// @mention or JID) into a digits-only phone number.
func (c *Client) resolveWhitelistPhoneArgument(ctx context.Context, arg string) string {
	s := strings.TrimSpace(arg)
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "@")
	if s == "" {
		return ""
	}
	if strings.Contains(s, "@") {
		if j, err := types.ParseJID(s); err == nil && !j.IsEmpty() {
			if j.Server == types.HiddenUserServer {
				if p := c.resolveLIDToPhoneNumber(ctx, j.User); p != "" {
					return p
				}
			}
			if p := digitsOnly(j.User); p != "" {
				return p
			}
		}
		return digitsOnly(s)
	}
	if p := c.resolveLIDToPhoneNumber(ctx, s); p != "" {
		return p
	}
	if num, err := phonenumbers.Parse("+"+s, ""); err == nil && phonenumbers.IsValidNumber(num) {
		if p := digitsOnly(s); p != "" {
			return p
		}
	}
	return digitsOnly(s)
}

// resolveLIDToPhoneNumber resolves a LID user part to its digits-only phone number via the
// whatsmeow LID store, returning "" when unresolvable.
func (c *Client) resolveLIDToPhoneNumber(ctx context.Context, user string) string {
	d := digitsOnly(user)
	if d == "" {
		return ""
	}
	if c.cli != nil && c.cli.Store != nil && c.cli.Store.LIDs != nil {
		if pn, err := c.cli.Store.LIDs.GetPNForLID(ctx, types.NewJID(d, types.HiddenUserServer)); err == nil && !pn.IsEmpty() {
			return digitsOnly(pn.User)
		}
	}
	return ""
}
