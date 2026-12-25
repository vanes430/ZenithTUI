package wa

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"

	"zenith-tui/internal/tui"
)

// groupDisplayName resolves and caches the display name of a group chat.
// Returns "" when the client is unavailable, the lookup fails, or the name is
// empty.
func (client *Client) groupDisplayName(requestContext context.Context, chat types.JID) string {
	if client.cli == nil || chat.IsEmpty() {
		return ""
	}
	key := chat.String()
	client.groupNameMu.Lock()
	name := client.groupNames[key]
	client.groupNameMu.Unlock()
	if name != "" {
		return name
	}
	group, err := client.cli.GetGroupInfo(requestContext, chat)
	if err != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: get group info for name %s: %v", chat, err), At: time.Now()})
		return ""
	}
	name = strings.TrimSpace(group.Name)
	if name == "" {
		return ""
	}
	client.groupNameMu.Lock()
	if client.groupNames == nil {
		client.groupNames = make(map[string]string)
	}
	client.groupNames[key] = name
	client.groupNameMu.Unlock()
	return name
}

// senderDisplayUser resolves the sender's phone number plus PushName into the
// display label used for chat events and blocked/skipped log lines. For group
// messages the group name is appended as @GroupName; historyKey is unchanged.
func (client *Client) senderDisplayUser(requestContext context.Context, info types.MessageInfo) (phone, historyKey, displayUser string) {
	phone = client.resolveSenderPhone(requestContext, info)
	if info.IsGroup {
		if groupID := digitsOnly(info.Chat.User); groupID != "" {
			if phone != "" {
				historyKey = groupID + "__" + phone
			} else {
				historyKey = groupID
			}
		}
	} else {
		historyKey = phone
	}
	if historyKey == "" {
		historyKey = info.Sender.ToNonAD().String()
		if historyKey == "" {
			historyKey = info.Chat.ToNonAD().String()
		}
	}
	displayUser = phone
	if displayUser == "" {
		displayUser = historyKey
	}
	if info.PushName != "" {
		displayUser = fmt.Sprintf("%s (%s)", displayUser, info.PushName)
	}
	if info.IsGroup && client.cli != nil {
		if groupName := client.groupDisplayName(requestContext, info.Chat); groupName != "" {
			displayUser = displayUser + " @" + groupName
		}
	}
	return phone, historyKey, displayUser
}

// updateMemberLabel records a member label for the group sender under all known
// identifiers (Sender, SenderAlt, resolved phone) and persists it atomically.
func (client *Client) updateMemberLabel(info types.MessageInfo, phone, label string) {
	if !info.IsGroup {
		return
	}
	users := make(map[string]string)
	for _, key := range []string{info.Sender.User, info.SenderAlt.User, phone} {
		if u := normalizeMemberKey(key); u != "" {
			users[u] = label
		}
	}
	if len(users) == 0 {
		return
	}
	client.setMemberLabelsBatch(map[string]map[string]string{info.Chat.String(): users})
}

// senderGroupRole resolves the sender's role in a group chat from GetGroupInfo.
// Returns "superadmin", "admin", "member", or "" when unavailable or on error.
func (client *Client) senderGroupRole(requestContext context.Context, info types.MessageInfo, phone string) string {
	if !info.IsGroup || client.cli == nil {
		return ""
	}
	group, err := client.cli.GetGroupInfo(requestContext, info.Chat)
	if err != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: get group info for role %s: %v", info.Chat, err), At: time.Now()})
		return ""
	}
	want := make(map[string]struct{})
	for _, j := range []types.JID{info.Sender, info.SenderAlt} {
		if u := digitsOnly(j.ToNonAD().User); u != "" {
			want[u] = struct{}{}
		}
	}
	if phone != "" {
		want[phone] = struct{}{}
	}
	if len(want) == 0 {
		return ""
	}
	for _, participant := range group.Participants {
		matches := false
		for _, j := range []types.JID{participant.JID, participant.PhoneNumber, participant.LID} {
			if u := digitsOnly(j.ToNonAD().User); u != "" {
				if _, ok := want[u]; ok {
					matches = true
					break
				}
			}
		}
		if !matches {
			continue
		}
		switch {
		case participant.IsSuperAdmin:
			return "superadmin"
		case participant.IsAdmin:
			return "admin"
		default:
			return "member"
		}
	}
	return ""
}

// resolveSenderPhone resolves the sender's digits-only phone number, preferring
// SenderAlt, then Sender, then the LID→PN mapping, then the raw chat/sender
// user part.
func (client *Client) resolveSenderPhone(requestContext context.Context, info types.MessageInfo) string {
	if info.SenderAlt.Server == types.DefaultUserServer {
		if phone := digitsOnly(info.SenderAlt.User); phone != "" {
			return phone
		}
	}
	if info.Sender.Server == types.DefaultUserServer {
		if phone := digitsOnly(info.Sender.User); phone != "" {
			return phone
		}
	}
	if info.Sender.Server == types.HiddenUserServer && client.cli != nil && client.cli.Store != nil && client.cli.Store.LIDs != nil {
		if pn, err := client.cli.Store.LIDs.GetPNForLID(requestContext, info.Sender); err == nil {
			if phone := digitsOnly(pn.User); phone != "" {
				return phone
			}
		}
	}
	if phone := digitsOnly(info.Chat.User); phone != "" {
		return phone
	}
	if phone := digitsOnly(info.Sender.User); phone != "" {
		return phone
	}
	return ""
}

// resolveJIDNumberAndName resolves a raw JID into a digits-only phone number
// and display name. LIDs are mapped to their real phone number; the bot's own
// IDs resolve to its number and "Zenith". Never returns a raw LID as the name.
func (client *Client) resolveJIDNumberAndName(requestContext context.Context, rawJID string, groupJID string) (number, name string) {
	jid, err := types.ParseJID(rawJID)
	if err != nil || jid.IsEmpty() {
		return "", ""
	}
	jid = jid.ToNonAD()
	if client.cli != nil && client.cli.Store != nil {
		store := client.cli.Store
		if (store.ID != nil && jid.User == store.ID.User) ||
			(store.LID.User != "" && jid.User == store.LID.User) {
			return client.botNumber(), "Zenith"
		}
	}
	var pn types.JID
	if jid.Server == types.HiddenUserServer {
		if client.cli != nil && client.cli.Store != nil && client.cli.Store.LIDs != nil {
			if resolved, err := client.cli.Store.LIDs.GetPNForLID(requestContext, jid); err == nil && !resolved.IsEmpty() {
				pn = resolved
				number = digitsOnly(resolved.User)
			}
		}
	} else {
		number = digitsOnly(jid.User)
	}
	contactJID := jid
	if !pn.IsEmpty() {
		contactJID = pn
	}
	if client.cli != nil && client.cli.Store != nil && client.cli.Store.Contacts != nil {
		if contact, err := client.cli.Store.Contacts.GetContact(requestContext, contactJID); err == nil {
			switch {
			case contact.PushName != "":
				name = contact.PushName
			case contact.FullName != "":
				name = contact.FullName
			case contact.FirstName != "":
				name = contact.FirstName
			}
		}
	}
	return number, name
}
