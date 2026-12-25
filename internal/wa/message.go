package wa

import (
	"context"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nyaruka/phonenumbers/v2"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"zenith-tui/internal/tui"
)

// mentionPattern matches @<digits> mention tokens in message text.
var mentionPattern = regexp.MustCompile(`@(\d+)`)

var unsafeFilenamePart = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// sanitizeFilenamePart maps s to a safe single path component.
func sanitizeFilenamePart(s string) string {
	name := unsafeFilenamePart.ReplaceAllString(s, "_")
	if name == "" || name == "." || name == ".." {
		return "_"
	}
	return name
}

// mediaExt returns a filename extension for mimeType.
func mediaExt(mimeType string) string {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if i := strings.Index(mt, ";"); i >= 0 {
		mt = strings.TrimSpace(mt[:i])
	}
	switch mt {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	}
	if strings.HasPrefix(mt, "image/") {
		return ".jpg"
	}
	return ".bin"
}

// saveTempMedia writes downloaded media bytes under data/temp/<historyKey>/.
func saveTempMedia(historyKey, msgID string, at time.Time, mimeType string, data []byte) (string, error) {
	dir := filepath.Join("data", "temp", sanitizeFilenamePart(historyKey))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create temp media dir: %w", err)
	}
	ts := at.Unix()
	if at.IsZero() {
		ts = time.Now().Unix()
	}
	name := strconv.FormatInt(ts, 10) + "_" + sanitizeFilenamePart(msgID) + mediaExt(mimeType)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write temp media: %w", err)
	}
	return path, nil
}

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

// messageContextInfo returns the context info from text or image messages
// (including wrapped ephemeral/view-once messages).
func messageContextInfo(msg *waE2E.Message) *waE2E.ContextInfo {
	if msg == nil {
		return nil
	}
	if ci := msg.GetExtendedTextMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := extractImageMessage(msg).GetContextInfo(); ci != nil {
		return ci
	}
	if ci := extractStickerMessage(msg).GetContextInfo(); ci != nil {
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
	}
	return quotedText, ctxInfo.GetParticipant()
}

// formatIncomingXML builds the XML-wrapped incoming message context passed to
// the AI and stored in history. senderRole is empty for private chats or when
// the group sender's role could not be resolved. senderLabel is the sender's
// custom group member label, emitted only for group messages.
func formatIncomingXML(msgType string, at time.Time, number, name, trigger, groupID, senderRole, senderLabel, quotedText, quotedSender, quotedNumber, quotedName, imageAnalysis, imagePath, imageMime string, isSticker bool, text string) string {
	var b strings.Builder
	b.WriteString(`<incoming_message type="`)
	b.WriteString(html.EscapeString(msgType))
	b.WriteString(`" time="`)
	b.WriteString(html.EscapeString(at.Format("2006-01-02 15:04:05")))
	b.WriteString(`" number="`)
	b.WriteString(html.EscapeString(number))
	b.WriteString(`" name="`)
	b.WriteString(html.EscapeString(name))
	b.WriteString(`" trigger="`)
	b.WriteString(html.EscapeString(trigger))
	b.WriteString(`"`)
	if msgType == "group" {
		b.WriteString(` group_id="`)
		b.WriteString(html.EscapeString(groupID))
		b.WriteString(`"`)
		if senderLabel != "" {
			b.WriteString(` label="`)
			b.WriteString(html.EscapeString(senderLabel))
			b.WriteString(`"`)
		}
	}
	if senderRole != "" {
		b.WriteString(` role="`)
		b.WriteString(html.EscapeString(senderRole))
		b.WriteString(`"`)
	}
	b.WriteString(">\n")
	if quotedText != "" {
		b.WriteString(`  <reply_on_message number="`)
		b.WriteString(html.EscapeString(quotedNumber))
		b.WriteString(`"`)
		if quotedName != "" {
			b.WriteString(` name="`)
			b.WriteString(html.EscapeString(quotedName))
			b.WriteString(`"`)
		}
		b.WriteString(`>`)
		b.WriteString(html.EscapeString(quotedText))
		b.WriteString("</reply_on_message>\n")
	}
	if imagePath != "" {
		b.WriteString(`  <image path="`)
		b.WriteString(html.EscapeString(imagePath))
		b.WriteString(`" mime="`)
		b.WriteString(html.EscapeString(imageMime))
		if isSticker {
			b.WriteString(`" sticker="true`)
		}
		if imageAnalysis != "" {
			b.WriteString(`">`)
			b.WriteString(html.EscapeString(imageAnalysis))
			b.WriteString("</image>\n")
		} else {
			b.WriteString("\" />\n")
		}
	}
	b.WriteString("  <text>")
	b.WriteString(html.EscapeString(text))
	b.WriteString("</text>\n")
	b.WriteString("</incoming_message>")
	return b.String()
}

// senderDisplayUser resolves the sender's phone number plus PushName into the
// display label used for chat events and blocked/skipped log lines.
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
	imgMsg := extractImageMessage(evt.Message)
	stickerMsg := extractStickerMessage(evt.Message)
	if text == "" && imgMsg != nil && c.media != nil {
		text = imgMsg.GetCaption()
	}
	hasMedia := (imgMsg != nil || stickerMsg != nil) && c.media != nil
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

	var imageAnalysis, imagePath, imageMime string
	var isSticker bool
	mediaTime := info.Timestamp
	if mediaTime.IsZero() {
		mediaTime = time.Now()
	}
	if imgMsg != nil {
		data, err := c.cli.Download(ctx, imgMsg)
		if err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("media image download: %v", err), At: time.Now()})
		} else if path, err := saveTempMedia(historyKey, string(info.ID), mediaTime, imgMsg.GetMimetype(), data); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("media image save: %v", err), At: time.Now()})
		} else {
			imagePath = path
			imageMime = imgMsg.GetMimetype()
			if c.media != nil {
				actx, cancel := context.WithTimeout(ctx, 30*time.Second)
				imageAnalysis, err = c.media.AnalyzeImage(actx, data, imageMime, text)
				cancel()
				if err != nil {
					imageAnalysis = ""
					c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("media image analysis: %v", err), At: time.Now()})
				}
			}
		}
	} else if stickerMsg != nil {
		isSticker = true
		data, err := c.cli.Download(ctx, stickerMsg)
		if err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("media sticker download: %v", err), At: time.Now()})
		} else if path, err := saveTempMedia(historyKey, string(info.ID), mediaTime, "image/webp", data); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("media sticker save: %v", err), At: time.Now()})
		} else {
			imagePath = path
			imageMime = "image/webp"
			if c.media != nil {
				caption := text
				if strings.TrimSpace(caption) == "" {
					caption = "Describe this WhatsApp sticker concisely."
				}
				actx, cancel := context.WithTimeout(ctx, 30*time.Second)
				imageAnalysis, err = c.media.AnalyzeImage(actx, data, imageMime, caption)
				cancel()
				if err != nil {
					imageAnalysis = ""
					c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("media sticker analysis: %v", err), At: time.Now()})
				}
			}
		}
	}
	if strings.TrimSpace(text) == "" && imagePath == "" {
		return
	}

	msgType := "private"
	groupID := ""
	if info.IsGroup {
		msgType = "group"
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
	wrapped := formatIncomingXML(msgType, msgTime, number, name, trigger, groupID, senderRole, senderLabel, resolvedQuoted, quotedSender, quotedNumber, quotedName, imageAnalysis, imagePath, imageMime, isSticker, resolvedText)

	replyTo := chat
	quotedID := string(info.ID)
	replyQuotedSender := info.Sender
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

// extractStickerMessage recursively unwraps WhatsApp message wrappers and
// returns the sticker message, if any.
func extractStickerMessage(msg *waE2E.Message) *waE2E.StickerMessage {
	if msg == nil {
		return nil
	}
	if sticker := msg.GetStickerMessage(); sticker != nil {
		return sticker
	}
	if inner := msg.GetEphemeralMessage().GetMessage(); inner != nil {
		return extractStickerMessage(inner)
	}
	if inner := msg.GetViewOnceMessage().GetMessage(); inner != nil {
		return extractStickerMessage(inner)
	}
	if inner := msg.GetViewOnceMessageV2().GetMessage(); inner != nil {
		return extractStickerMessage(inner)
	}
	if inner := msg.GetDeviceSentMessage().GetMessage(); inner != nil {
		return extractStickerMessage(inner)
	}
	return nil
}

// extractImageMessage recursively unwraps WhatsApp message wrappers and
// returns the image message, if any.
func extractImageMessage(msg *waE2E.Message) *waE2E.ImageMessage {
	if msg == nil {
		return nil
	}
	if img := msg.GetImageMessage(); img != nil {
		return img
	}
	if inner := msg.GetEphemeralMessage().GetMessage(); inner != nil {
		return extractImageMessage(inner)
	}
	if inner := msg.GetViewOnceMessage().GetMessage(); inner != nil {
		return extractImageMessage(inner)
	}
	if inner := msg.GetViewOnceMessageV2().GetMessage(); inner != nil {
		return extractImageMessage(inner)
	}
	if inner := msg.GetDeviceSentMessage().GetMessage(); inner != nil {
		return extractImageMessage(inner)
	}
	return nil
}

// extractText recursively unwraps WhatsApp message wrappers and returns the
// message body, if any.
func extractText(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}
	if inner := msg.GetEphemeralMessage().GetMessage(); inner != nil {
		return extractText(inner)
	}
	if inner := msg.GetViewOnceMessage().GetMessage(); inner != nil {
		return extractText(inner)
	}
	if inner := msg.GetViewOnceMessageV2().GetMessage(); inner != nil {
		return extractText(inner)
	}
	if inner := msg.GetDeviceSentMessage().GetMessage(); inner != nil {
		return extractText(inner)
	}
	if text := msg.GetConversation(); text != "" {
		return text
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil {
		return ext.GetText()
	}
	return ""
}
