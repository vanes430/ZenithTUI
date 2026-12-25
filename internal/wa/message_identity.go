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
func (c *Client) groupDisplayName(ctx context.Context, chat types.JID) string {
	if c.cli == nil || chat.IsEmpty() {
		return ""
	}
	key := chat.String()
	c.groupNameMu.Lock()
	name := c.groupNames[key]
	c.groupNameMu.Unlock()
	if name != "" {
		return name
	}
	group, err := c.cli.GetGroupInfo(ctx, chat)
	if err != nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: get group info for name %s: %v", chat, err), At: time.Now()})
		return ""
	}
	name = strings.TrimSpace(group.Name)
	if name == "" {
		return ""
	}
	c.groupNameMu.Lock()
	if c.groupNames == nil {
		c.groupNames = make(map[string]string)
	}
	c.groupNames[key] = name
	c.groupNameMu.Unlock()
	return name
}

// senderDisplayUser resolves the sender's phone number plus PushName into the
// display label used for chat events and blocked/skipped log lines. For group
// messages the group name is appended as @GroupName; historyKey is unchanged.
func (c *Client) senderDisplayUser(ctx context.Context, info types.MessageInfo) (phone, historyKey, displayUser string) {
	phone = c.resolveSenderPhone(ctx, info)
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
	if info.IsGroup && c.cli != nil {
		if groupName := c.groupDisplayName(ctx, info.Chat); groupName != "" {
			displayUser = displayUser + " @" + groupName
		}
	}
	return phone, historyKey, displayUser
}

// updateMemberLabel records a member label for the group sender under all known
// identifiers (Sender, SenderAlt, resolved phone) and persists it atomically.
func (c *Client) updateMemberLabel(info types.MessageInfo, phone, label string) {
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
	c.setMemberLabelsBatch(map[string]map[string]string{info.Chat.String(): users})
}

// senderGroupRole resolves the sender's role in a group chat from GetGroupInfo.
// Returns "superadmin", "admin", "member", or "" when unavailable or on error.
func (c *Client) senderGroupRole(ctx context.Context, info types.MessageInfo, phone string) string {
	if !info.IsGroup || c.cli == nil {
		return ""
	}
	group, err := c.cli.GetGroupInfo(ctx, info.Chat)
	if err != nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: get group info for role %s: %v", info.Chat, err), At: time.Now()})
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
	for _, p := range group.Participants {
		matches := false
		for _, j := range []types.JID{p.JID, p.PhoneNumber, p.LID} {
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
		case p.IsSuperAdmin:
			return "superadmin"
		case p.IsAdmin:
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
func (c *Client) resolveSenderPhone(ctx context.Context, info types.MessageInfo) string {
	if info.SenderAlt.Server == types.DefaultUserServer {
		if p := digitsOnly(info.SenderAlt.User); p != "" {
			return p
		}
	}
	if info.Sender.Server == types.DefaultUserServer {
		if p := digitsOnly(info.Sender.User); p != "" {
			return p
		}
	}
	if info.Sender.Server == types.HiddenUserServer && c.cli != nil && c.cli.Store != nil && c.cli.Store.LIDs != nil {
		if pn, err := c.cli.Store.LIDs.GetPNForLID(ctx, info.Sender); err == nil {
			if p := digitsOnly(pn.User); p != "" {
				return p
			}
		}
	}
	if p := digitsOnly(info.Chat.User); p != "" {
		return p
	}
	if p := digitsOnly(info.Sender.User); p != "" {
		return p
	}
	return ""
}

// resolveJIDNumberAndName resolves a raw JID into a digits-only phone number
// and display name. LIDs are mapped to their real phone number; the bot's own
// IDs resolve to its number and "Zenith". Never returns a raw LID as the name.
func (c *Client) resolveJIDNumberAndName(ctx context.Context, rawJID string, groupJID string) (number, name string) {
	jid, err := types.ParseJID(rawJID)
	if err != nil || jid.IsEmpty() {
		return "", ""
	}
	jid = jid.ToNonAD()
	if c.cli != nil && c.cli.Store != nil {
		store := c.cli.Store
		if (store.ID != nil && jid.User == store.ID.User) ||
			(store.LID.User != "" && jid.User == store.LID.User) {
			return c.botNumber(), "Zenith"
		}
	}
	var pn types.JID
	if jid.Server == types.HiddenUserServer {
		if c.cli != nil && c.cli.Store != nil && c.cli.Store.LIDs != nil {
			if resolved, err := c.cli.Store.LIDs.GetPNForLID(ctx, jid); err == nil && !resolved.IsEmpty() {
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
	if c.cli != nil && c.cli.Store != nil && c.cli.Store.Contacts != nil {
		if contact, err := c.cli.Store.Contacts.GetContact(ctx, contactJID); err == nil {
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
