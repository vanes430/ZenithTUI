package wa

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/nyaruka/phonenumbers/v2"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"zenith-tui/internal/tui"
)

// mentionPattern matches @<digits> mention tokens in message text.
var mentionPattern = regexp.MustCompile(`@(\d+)`)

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

// resolveMentions rewrites @<digits> tokens in text: the bot's own LID/PN
// becomes the bot number, known LIDs are resolved to their phone number, valid
// international phone numbers are kept as-is, and anything else is annotated
// as plain text.
func (c *Client) resolveMentions(ctx context.Context, text string) string {
	if text == "" || !strings.Contains(text, "@") {
		return text
	}
	return mentionPattern.ReplaceAllStringFunc(text, func(match string) string {
		digits := match[1:]
		// Step 1: the bot's own LID/PN.
		if c.cli != nil && c.cli.Store != nil {
			store := c.cli.Store
			if (store.LID.User != "" && digits == store.LID.User) ||
				(store.ID != nil && digits == store.ID.User) {
				return "@" + c.botNumber() + " (Zenith)"
			}
			// Step 2: resolve a LID to its real phone number.
			if store.LIDs != nil {
				pn, err := store.LIDs.GetPNForLID(ctx, types.NewJID(digits, types.HiddenUserServer))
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
func (c *Client) detectGroupTrigger(evt *events.Message) string {
	if evt == nil || evt.Message == nil {
		return ""
	}
	if c.cli == nil || c.cli.Store == nil || c.cli.Store.ID == nil {
		return ""
	}
	botJID := c.cli.Store.ID.ToNonAD()
	lidJID := c.cli.Store.LID.ToNonAD()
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
	ctxInfo := messageContextInfo(evt.Message)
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
func (c *Client) isBotJID(rawJID string) bool {
	if rawJID == "" || c.cli == nil || c.cli.Store == nil || c.cli.Store.ID == nil {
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
	if id := c.cli.Store.ID.ToNonAD(); id.User != "" && u == id.User {
		return true
	}
	if lid := c.cli.Store.LID.ToNonAD(); lid.User != "" && u == lid.User {
		return true
	}
	return false
}

// unwrapMessage strips WhatsApp wrapper messages (ephemeral, view-once,
// edited, device-sent, ...) and returns the innermost payload message. The
// loop is capped to guard against pathological nesting.
func unwrapMessage(msg *waE2E.Message) *waE2E.Message {
	for i := 0; i < 8 && msg != nil; i++ {
		var inner *waE2E.Message
		switch {
		case msg.GetEphemeralMessage() != nil:
			inner = msg.GetEphemeralMessage().GetMessage()
		case msg.GetViewOnceMessage() != nil:
			inner = msg.GetViewOnceMessage().GetMessage()
		case msg.GetViewOnceMessageV2() != nil:
			inner = msg.GetViewOnceMessageV2().GetMessage()
		case msg.GetViewOnceMessageV2Extension() != nil:
			inner = msg.GetViewOnceMessageV2Extension().GetMessage()
		case msg.GetDocumentWithCaptionMessage() != nil:
			inner = msg.GetDocumentWithCaptionMessage().GetMessage()
		case msg.GetEditedMessage() != nil:
			inner = msg.GetEditedMessage().GetMessage()
		case msg.GetDeviceSentMessage() != nil:
			inner = msg.GetDeviceSentMessage().GetMessage()
		default:
			return msg
		}
		if inner == nil {
			return msg
		}
		msg = inner
	}
	return msg
}

// messageContextInfo returns the context info carried by the unwrapped
// payload message, if any.
func messageContextInfo(msg *waE2E.Message) *waE2E.ContextInfo {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	if ci := msg.GetExtendedTextMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := msg.GetImageMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := msg.GetVideoMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := msg.GetDocumentMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := msg.GetStickerMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := msg.GetAudioMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := msg.GetLocationMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := msg.GetLiveLocationMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := msg.GetContactMessage().GetContextInfo(); ci != nil {
		return ci
	}
	return nil
}

// extractQuoted returns the quoted message text and sender JID, if any.
func extractQuoted(msg *waE2E.Message) (string, string) {
	if msg == nil {
		return "", ""
	}
	ctxInfo := messageContextInfo(msg)
	if ctxInfo == nil {
		return "", ""
	}
	var quotedText string
	if qm := ctxInfo.GetQuotedMessage(); qm != nil {
		quotedText = extractText(qm)
		if quotedText == "" {
			// A captionless quoted document would otherwise vanish from
			// the reply context; surface its filename instead. This
			// fallback lives here, not in extractText, so an incoming
			// media-only document still yields "" and flows through
			// the media registration gate in handleMessage.
			if doc := extractDocumentMessage(qm); doc != nil {
				name := strings.TrimSpace(doc.GetFileName())
				if name == "" {
					name = strings.TrimSpace(doc.GetTitle())
				}
				if name != "" {
					quotedText = "[document: " + name + "]"
				} else {
					quotedText = "[document]"
				}
			}
		}
	}
	return quotedText, ctxInfo.GetParticipant()
}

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

// handleMessage filters to incoming text messages, debounces per user,
// then runs the AI turn under the history store's per-user lock.
func (c *Client) handleMessage(evt *events.Message) {
	info := evt.Info
	if !info.Timestamp.IsZero() && time.Since(info.Timestamp) > 2*time.Minute {
		return
	}
	if info.IsFromMe {
		return
	}
	chat := info.Chat
	if chat.Server == types.BroadcastServer || chat.User == "status" {
		return
	}
	c.reconnectMu.Lock()
	ctx := c.runCtx
	c.reconnectMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	phone, historyKey, displayUser := c.senderDisplayUser(ctx, info)
	c.observeUserName(phone, info.PushName)
	if evt.Message != nil && info.IsGroup {
		if pm := evt.Message.GetProtocolMessage(); pm != nil && pm.GetType() == waE2E.ProtocolMessage_GROUP_MEMBER_LABEL_CHANGE {
			c.updateMemberLabel(info, phone, pm.GetMemberLabel().GetLabel())
			return
		}
		if label := messageContextInfo(evt.Message).GetMemberLabel().GetLabel(); label != "" {
			c.updateMemberLabel(info, phone, label)
		}
	}
	if evt.Message != nil {
		cmdText := strings.TrimSpace(extractText(evt.Message))
		lower := strings.ToLower(cmdText)
		if lower == "/whitelist" || strings.HasPrefix(lower, "/whitelist ") {
			if !c.isWhitelisted(ctx, info) {
				return
			}
			c.handleWhitelistCommand(ctx, info, evt, cmdText)
			return
		}
	}
	if c.handleGroupWhitelistCommand(ctx, info, evt) {
		return
	}
	if !c.isAllowed(ctx, info) {
		if !info.IsGroup || c.detectGroupTrigger(evt) != "" {
			blockedText := "[non-text]"
			if evt.Message != nil {
				if t := extractText(evt.Message); t != "" {
					blockedText = t
				}
			}
			c.sink.Emit(tui.LogEvent{Level: "in_blocked", Message: displayUser + ": " + blockedText, At: time.Now()})
		}
		return
	}
	go c.markReadAsync(info)
	if evt.Message == nil {
		return
	}
	text := extractText(evt.Message)
	// Media is registered for on-demand download (never auto-downloaded):
	// direct image/sticker/document take precedence, otherwise a quoted
	// image/sticker is registered with quoted="true".
	var mediaKind, mediaMime, mediaName string
	var mediaSize uint64
	var mediaSizeSet, mediaQuoted bool
	var mediaDL whatsmeow.DownloadableMessage
	if img := extractImageMessage(evt.Message); img != nil {
		mediaKind, mediaMime, mediaSize, mediaSizeSet, mediaDL = "image", strings.TrimSpace(img.GetMimetype()), img.GetFileLength(), img.GetFileLength() > 0, img
	} else if sticker := extractStickerMessage(evt.Message); sticker != nil {
		mime := strings.TrimSpace(sticker.GetMimetype())
		if mime == "" {
			mime = "image/webp"
		}
		mediaKind, mediaMime, mediaSize, mediaSizeSet, mediaDL = "sticker", mime, sticker.GetFileLength(), sticker.GetFileLength() > 0, sticker
	} else if doc := extractDocumentMessage(evt.Message); doc != nil {
		mediaKind, mediaMime, mediaName, mediaSize, mediaSizeSet, mediaDL = "document", strings.TrimSpace(doc.GetMimetype()), strings.TrimSpace(doc.GetFileName()), doc.GetFileLength(), doc.GetFileLength() > 0, doc
	} else if ctxInfo := messageContextInfo(evt.Message); ctxInfo != nil {
		if qm := ctxInfo.GetQuotedMessage(); qm != nil {
			if img := extractImageMessage(qm); img != nil {
				mediaKind, mediaMime, mediaSize, mediaSizeSet, mediaQuoted, mediaDL = "image", strings.TrimSpace(img.GetMimetype()), img.GetFileLength(), img.GetFileLength() > 0, true, img
			} else if sticker := extractStickerMessage(qm); sticker != nil {
				mime := strings.TrimSpace(sticker.GetMimetype())
				if mime == "" {
					mime = "image/webp"
				}
				mediaKind, mediaMime, mediaSize, mediaSizeSet, mediaQuoted, mediaDL = "sticker", mime, sticker.GetFileLength(), sticker.GetFileLength() > 0, true, sticker
			}
		}
	}
	if text == "" {
		if img := extractImageMessage(evt.Message); img != nil {
			text = img.GetCaption()
		} else if doc := extractDocumentMessage(evt.Message); doc != nil {
			text = doc.GetCaption()
		}
	}
	// Media-only messages (no text) are accepted when a downloadable media
	// item is present; a live WhatsApp client is required to download it
	// later, and oversized items are rejected at download time.
	hasMedia := mediaDL != nil && c.cli != nil
	if strings.TrimSpace(text) == "" && !hasMedia {
		return
	}

	if strings.TrimSpace(strings.ToLower(text)) == "/reset" {
		if err := c.hist.Reset(historyKey); err != nil {
			c.reactToMessage(ctx, info, "❌")
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: reset %s: %v", historyKey, err), At: time.Now()})
			return
		}
		c.reactToMessage(ctx, info, "✅")
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("wa: reset session %s (%s)", historyKey, displayUser), At: time.Now()})
		return
	}

	trigger := "dm"
	var quotedText, quotedSender string
	if info.IsGroup {
		trigger = c.detectGroupTrigger(evt)
		if trigger == "" {
			return
		}
		quotedText, quotedSender = extractQuoted(evt.Message)
	} else {
		quotedText, quotedSender = extractQuoted(evt.Message)
	}

	// Register the media for on-demand download; nothing is downloaded or
	// analyzed automatically. Registration is skipped when there is no
	// live WhatsApp client (download would be impossible later).
	var mediaID string
	if mediaDL != nil && c.cli != nil {
		if id := c.registerPendingMedia(historyKey, mediaDL, mediaKind, mediaMime, mediaName, mediaSize); id != "" {
			mediaID = id
			mediaSizeSet = mediaSize > 0
		}
	}
	if strings.TrimSpace(text) == "" && mediaID == "" {
		return
	}

	groupID := ""
	if info.IsGroup {
		groupID = chat.String()
	}
	name := info.PushName
	if name == "" {
		name = phone
	}
	if name == "" {
		name = historyKey
	}
	number := phone
	if number == "" {
		number = info.Sender.User
	}
	msgTime := info.Timestamp
	if msgTime.IsZero() {
		msgTime = time.Now()
	}
	senderRole := c.senderGroupRole(ctx, info, phone)
	senderLabel := ""
	if info.IsGroup {
		senderLabel = c.getMemberLabel(info.Chat.String(), info.Sender.User, info.SenderAlt.User, phone)
	}
	resolvedText := c.resolveMentions(ctx, text)
	resolvedQuoted := c.resolveMentions(ctx, quotedText)
	quotedNumber, quotedName := c.resolveJIDNumberAndName(ctx, quotedSender, groupID)
	d := incomingXMLData{
		At:           msgTime,
		Number:       number,
		Name:         name,
		Trigger:      trigger,
		GroupID:      groupID,
		SenderRole:   senderRole,
		SenderLabel:  senderLabel,
		QuotedText:   resolvedQuoted,
		QuotedNumber: quotedNumber,
		QuotedName:   quotedName,
		QuotedIsSelf: c.isBotJID(quotedSender),
		MediaID:      mediaID,
		MediaKind:    mediaKind,
		MediaMime:    mediaMime,
		MediaName:    mediaName,
		MediaSize:    mediaSize,
		MediaSizeSet: mediaSizeSet,
		MediaQuoted:  mediaQuoted,
		Text:         resolvedText,
	}
	var wrapped string
	if info.IsGroup {
		wrapped = formatGroupXML(d)
	} else {
		wrapped = formatPrivateXML(d)
	}

	replyTo := chat
	quotedID := string(info.ID)
	replyQuotedSender := info.Sender.ToNonAD()
	quotedMsg := evt.Message
	c.sink.Emit(tui.ChatEvent{User: displayUser, Role: "user", Content: resolvedText, Timestamp: time.Now()})

	if c.debounce > 0 {
		c.enqueueDebounced(historyKey, displayUser, replyTo, wrapped, quotedID, replyQuotedSender, quotedMsg)
		return
	}
	c.enqueueUser(historyKey, displayUser, replyTo, wrapped, quotedID, replyQuotedSender, quotedMsg)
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

// extractStickerMessage unwraps wrapper messages and returns the sticker
// message, if any.
func extractStickerMessage(msg *waE2E.Message) *waE2E.StickerMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	return msg.GetStickerMessage()
}

// extractImageMessage unwraps wrapper messages and returns the image
// message, if any.
func extractImageMessage(msg *waE2E.Message) *waE2E.ImageMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	return msg.GetImageMessage()
}

// extractDocumentMessage unwraps wrapper messages and returns the document
// message, if any.
func extractDocumentMessage(msg *waE2E.Message) *waE2E.DocumentMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	return msg.GetDocumentMessage()
}

// extractText unwraps wrapper messages and returns the readable text of the
// payload: conversation/extended text, media captions, poll questions,
// location/contact labels, and button/list replies. A captionless document
// yields "" (see extractQuoted for the filename fallback).
func extractText(msg *waE2E.Message) string {
	msg = unwrapMessage(msg)
	if msg == nil {
		return ""
	}
	if text := msg.GetConversation(); text != "" {
		return text
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil {
		return ext.GetText()
	}
	if img := msg.GetImageMessage(); img != nil {
		return img.GetCaption()
	}
	if vid := msg.GetVideoMessage(); vid != nil {
		return vid.GetCaption()
	}
	if doc := msg.GetDocumentMessage(); doc != nil {
		return doc.GetCaption()
	}
	for _, poll := range []*waE2E.PollCreationMessage{
		msg.GetPollCreationMessage(),
		msg.GetPollCreationMessageV2(),
		msg.GetPollCreationMessageV3(),
		msg.GetPollCreationMessageV5(),
		msg.GetPollCreationMessageV6(),
	} {
		if poll != nil {
			return poll.GetName()
		}
	}
	if loc := msg.GetLocationMessage(); loc != nil {
		if name := loc.GetName(); name != "" {
			return name
		}
		return loc.GetAddress()
	}
	if live := msg.GetLiveLocationMessage(); live != nil {
		return live.GetCaption()
	}
	if contact := msg.GetContactMessage(); contact != nil {
		return contact.GetDisplayName()
	}
	if btn := msg.GetButtonsResponseMessage(); btn != nil {
		return btn.GetSelectedDisplayText()
	}
	if list := msg.GetListResponseMessage(); list != nil {
		return list.GetTitle()
	}
	if tmpl := msg.GetTemplateButtonReplyMessage(); tmpl != nil {
		return tmpl.GetSelectedDisplayText()
	}
	return ""
}
