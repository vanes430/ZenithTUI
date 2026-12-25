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
func (client *Client) handleWhitelistCommand(requestContext context.Context, info types.MessageInfo, event *events.Message, text string) {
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
		if err := client.setWhitelistEnabled(enabled); err != nil {
			client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("whitelist persist: %v", err), At: time.Now()})
		}
		client.reactToMessage(requestContext, info, "✅")
		state := "disabled"
		if enabled {
			state = "enabled"
		}
		client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist %s", state), At: time.Now()})
	case "add", "del":
		allowed := sub == "add"
		phone := client.resolveWhitelistTarget(requestContext, arg, event)
		if phone == "" {
			client.reactToMessage(requestContext, info, "❌")
			client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("whitelist %s: unresolved target %q", sub, arg), At: time.Now()})
			return
		}
		if err := client.setNumberAllowed(phone, allowed); err != nil {
			client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("whitelist persist: %v", err), At: time.Now()})
		}
		client.reactToMessage(requestContext, info, "✅")
		if allowed {
			client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist add: %s", phone), At: time.Now()})
		} else {
			client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist del: %s", phone), At: time.Now()})
		}
	default:
		client.reactToMessage(requestContext, info, "❌")
	}
}

// handleGroupWhitelistCommand handles /unlock and /lock from whitelisted senders
// in groups. It reports whether the message was consumed as an admin command.
func (client *Client) handleGroupWhitelistCommand(requestContext context.Context, info types.MessageInfo, event *events.Message) bool {
	if !info.IsGroup || !client.isWhitelisted(requestContext, info) || event.Message == nil {
		return false
	}
	chat := info.Chat
	cmd := strings.TrimSpace(strings.ToLower(extractText(event.Message)))
	if cmd != "/unlock" && cmd != "/lock" {
		return false
	}
	unlock := cmd == "/unlock"
	if err := client.setGroupAllowed(chat.String(), unlock); err != nil {
		client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("group whitelist persist %s: %v", chat.String(), err), At: time.Now()})
	}
	if client.cli != nil {
		if _, err := client.cli.SendMessage(requestContext, info.Chat, client.cli.BuildReaction(info.Chat, info.Sender, info.ID, "✅")); err != nil {
			client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("group whitelist react %s: %v", chat.String(), err), At: time.Now()})
		}
	}
	if unlock {
		client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("group unlocked: %s", chat.String()), At: time.Now()})
	} else {
		client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("group locked: %s", chat.String()), At: time.Now()})
	}
	return true
}

// reactToMessage reacts to an incoming message with emoji.
func (client *Client) reactToMessage(requestContext context.Context, info types.MessageInfo, emoji string) {
	if client.cli == nil {
		return
	}
	if _, err := client.cli.SendMessage(requestContext, info.Chat, client.cli.BuildReaction(info.Chat, info.Sender, info.ID, emoji)); err != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("whitelist react: %v", err), At: time.Now()})
	}
}

// resolveWhitelistTarget resolves /whitelist add|del's argument to a
// digits-only phone number, falling back to ContextInfo mentioned JIDs.
func (client *Client) resolveWhitelistTarget(requestContext context.Context, arg string, event *events.Message) string {
	if phone := client.resolveWhitelistPhoneArgument(requestContext, arg); phone != "" {
		return phone
	}
	if event == nil || event.Message == nil {
		return ""
	}
	ctxInfo := event.Message.GetExtendedTextMessage().GetContextInfo()
	if ctxInfo == nil {
		return ""
	}
	for _, raw := range ctxInfo.GetMentionedJID() {
		j, err := types.ParseJID(raw)
		if err != nil || j.IsEmpty() {
			continue
		}
		if j.Server == types.HiddenUserServer {
			if phone := client.resolveLIDToPhoneNumber(requestContext, j.User); phone != "" {
				return phone
			}
		}
		if phone := digitsOnly(j.User); phone != "" {
			return phone
		}
	}
	return ""
}

// resolveWhitelistPhoneArgument parses a whitelist command argument (phone number,
// @mention or JID) into a digits-only phone number.
func (client *Client) resolveWhitelistPhoneArgument(requestContext context.Context, arg string) string {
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
				if phone := client.resolveLIDToPhoneNumber(requestContext, j.User); phone != "" {
					return phone
				}
			}
			if phone := digitsOnly(j.User); phone != "" {
				return phone
			}
		}
		return digitsOnly(s)
	}
	if phone := client.resolveLIDToPhoneNumber(requestContext, s); phone != "" {
		return phone
	}
	if num, err := phonenumbers.Parse("+"+s, ""); err == nil && phonenumbers.IsValidNumber(num) {
		if phone := digitsOnly(s); phone != "" {
			return phone
		}
	}
	return digitsOnly(s)
}

// resolveLIDToPhoneNumber resolves a LID user part to its digits-only phone number via the
// whatsmeow LID store, returning "" when unresolvable.
func (client *Client) resolveLIDToPhoneNumber(requestContext context.Context, user string) string {
	d := digitsOnly(user)
	if d == "" {
		return ""
	}
	if client.cli != nil && client.cli.Store != nil && client.cli.Store.LIDs != nil {
		if pn, err := client.cli.Store.LIDs.GetPNForLID(requestContext, types.NewJID(d, types.HiddenUserServer)); err == nil && !pn.IsEmpty() {
			return digitsOnly(pn.User)
		}
	}
	return ""
}
