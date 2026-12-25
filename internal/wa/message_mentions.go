package wa

import (
	"context"
	"regexp"
	"strings"

	"github.com/nyaruka/phonenumbers/v2"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// mentionPattern matches @<digits> mention tokens in message text.
var mentionPattern = regexp.MustCompile(`@(\d+)`)

// resolveMentions rewrites @<digits> tokens in text: the bot's own LID/PN
// becomes the bot number, known LIDs are resolved to their phone number, valid
// international phone numbers are kept as-is, and anything else is annotated
// as plain text.
func (client *Client) resolveMentions(requestContext context.Context, text string) string {
	if text == "" || !strings.Contains(text, "@") {
		return text
	}
	return mentionPattern.ReplaceAllStringFunc(text, func(match string) string {
		digits := match[1:]
		// Step 1: the bot's own LID/PN.
		if client.cli != nil && client.cli.Store != nil {
			store := client.cli.Store
			if (store.LID.User != "" && digits == store.LID.User) ||
				(store.ID != nil && digits == store.ID.User) {
				return "@" + client.botNumber() + " (Zenith)"
			}
			// Step 2: resolve a LID to its real phone number.
			if store.LIDs != nil {
				pn, err := store.LIDs.GetPNForLID(requestContext, types.NewJID(digits, types.HiddenUserServer))
				if err == nil && !pn.IsEmpty() && pn.User != "" {
					return "@" + pn.User
				}
			}
		}
		// Step 3: keep genuine phone number mentions.
		if num, err := phonenumbers.Parse("+"+digits, ""); err == nil && phonenumbers.IsValidNumber(num) {
			return match
		}
		// Step 4: not a LID or valid phone number.
		return "@" + digits + " (bukan mention orang, hanya teks @ dan angka)"
	})
}

// detectGroupTrigger reports how a group message addresses the bot: "tag"
// when mentioned, "reply" when it replies to the bot, "reply+tag" for both,
// or "" when the bot is not addressed.
func (client *Client) detectGroupTrigger(event *events.Message) string {
	if event == nil || event.Message == nil {
		return ""
	}
	if client.cli == nil || client.cli.Store == nil || client.cli.Store.ID == nil {
		return ""
	}
	botJID := client.cli.Store.ID.ToNonAD()
	lidJID := client.cli.Store.LID.ToNonAD()
	matches := func(j types.JID) bool {
		n := j.ToNonAD()
		if botJID.User != "" && n.User == botJID.User {
			return true
		}
		if lidJID.User != "" && n.User == lidJID.User {
			return true
		}
		return false
	}
	ctxInfo := messageContextInfo(event.Message)
	if ctxInfo == nil {
		return ""
	}
	tagged := false
	for _, raw := range ctxInfo.GetMentionedJID() {
		if j, err := types.ParseJID(raw); err == nil && matches(j) {
			tagged = true
			break
		}
	}
	replied := false
	if ctxInfo.GetParticipant() != "" {
		if j, err := types.ParseJID(ctxInfo.GetParticipant()); err == nil && matches(j) {
			replied = true
		}
	}
	switch {
	case tagged && replied:
		return "reply+tag"
	case tagged:
		return "tag"
	case replied:
		return "reply"
	default:
		return ""
	}
}

// isBotJID reports whether rawJID, parsed and normalized with ToNonAD, has a
// User part matching the bot's own ID or LID.
func (client *Client) isBotJID(rawJID string) bool {
	if rawJID == "" || client.cli == nil || client.cli.Store == nil || client.cli.Store.ID == nil {
		return false
	}
	j, err := types.ParseJID(rawJID)
	if err != nil {
		return false
	}
	u := j.ToNonAD().User
	if u == "" {
		return false
	}
	if id := client.cli.Store.ID.ToNonAD(); id.User != "" && u == id.User {
		return true
	}
	if lid := client.cli.Store.LID.ToNonAD(); lid.User != "" && u == lid.User {
		return true
	}
	return false
}
