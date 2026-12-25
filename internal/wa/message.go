package wa

import (
	"context"
	"fmt"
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

// maxIncomingDocumentBytes caps auto-saved WhatsApp documents (20 MB).
const maxIncomingDocumentBytes = 20 << 20

// documentFileExt returns a filename extension for a document mime type.
func documentFileExt(mimeType string) string {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if i := strings.Index(mt, ";"); i >= 0 {
		mt = strings.TrimSpace(mt[:i])
	}
	switch mt {
	case "application/pdf":
		return ".pdf"
	case "application/zip", "application/x-zip-compressed":
		return ".zip"
	case "text/plain":
		return ".txt"
	case "text/csv":
		return ".csv"
	case "application/json":
		return ".json"
	case "application/msword":
		return ".doc"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return ".docx"
	case "application/vnd.ms-excel":
		return ".xls"
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return ".xlsx"
	case "application/vnd.ms-powerpoint":
		return ".ppt"
	case "application/vnd.openxmlformats-officedocument.presentationml.presentation":
		return ".pptx"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	return ".bin"
}

// safeDocumentFileName maps a sender-supplied document file name to a safe
// single path component (no directories, traversal, or control characters).
func safeDocumentFileName(raw, mimeType string) string {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = sanitizeFilenamePart(name)
	name = strings.TrimLeft(name, ".")
	if name == "" || name == "_" {
		return "document" + documentFileExt(mimeType)
	}
	if filepath.Ext(name) == "" {
		name += documentFileExt(mimeType)
	}
	return name
}

// uniqueIncomingDocumentPath returns path inside dir that does not exist yet,
// appending -1, -2, ... before the extension on collisions.
func uniqueIncomingDocumentPath(dir, name string) string {
	candidate := filepath.Join(dir, name)
	if _, err := os.Lstat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		candidate = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

// atomicWriteDocumentFile writes data to path via a temp file in the same
// directory, syncs it, and renames it into place.
func atomicWriteDocumentFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".doc-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}

// saveIncomingDocument downloads a WhatsApp document and saves it atomically
// into the sender's sandbox under incoming/. Documents over 20 MB are
// skipped with a warn log. Returns the sandbox-relative path
// ("incoming/<safeFileName>"), display file name, mime type, and size;
// empty values mean the document could not be saved.
func (c *Client) saveIncomingDocument(ctx context.Context, historyKey string, doc *waE2E.DocumentMessage) (filePath, fileName, fileMime string, fileSize uint64, sizeKnown bool) {
	if doc == nil || c.cli == nil {
		return "", "", "", 0, false
	}
	fileMime = strings.TrimSpace(doc.GetMimetype())
	if declared := doc.GetFileLength(); declared > maxIncomingDocumentBytes {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: incoming document too large (%d bytes, limit %d), skipping: %s", declared, maxIncomingDocumentBytes, doc.GetFileName()), At: time.Now()})
		return "", "", "", 0, false
	}
	data, err := c.cli.Download(ctx, doc)
	if err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("document download: %v", err), At: time.Now()})
		return "", "", "", 0, false
	}
	if uint64(len(data)) > maxIncomingDocumentBytes {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: incoming document too large (%d bytes, limit %d), skipping: %s", len(data), maxIncomingDocumentBytes, doc.GetFileName()), At: time.Now()})
		return "", "", "", 0, false
	}
	safeName := safeDocumentFileName(doc.GetFileName(), fileMime)
	dir := filepath.Join("data", "workspaces", sanitizeWorkspaceUser(historyKey), "incoming")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("document save mkdir: %v", err), At: time.Now()})
		return "", "", "", 0, false
	}
	dest := uniqueIncomingDocumentPath(dir, safeName)
	if err := atomicWriteDocumentFile(dest, data); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("document save: %v", err), At: time.Now()})
		return "", "", "", 0, false
	}
	fileName = filepath.Base(dest)
	filePath = "incoming/" + fileName
	fileSize = uint64(len(data))
	sizeKnown = true
	return filePath, fileName, fileMime, fileSize, true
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

// messageContextInfo returns the context info from text, image, sticker, or
// document messages (including wrapped ephemeral/view-once messages).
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
	if ci := extractDocumentMessage(msg).GetContextInfo(); ci != nil {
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
	if imgMsg == nil && stickerMsg == nil {
		if ctxInfo := messageContextInfo(evt.Message); ctxInfo != nil {
			if qm := ctxInfo.GetQuotedMessage(); qm != nil {
				imgMsg = extractImageMessage(qm)
				if imgMsg == nil {
					stickerMsg = extractStickerMessage(qm)
				}
			}
		}
	}
	docMsg := extractDocumentMessage(evt.Message)
	if text == "" && imgMsg != nil && c.media != nil {
		text = imgMsg.GetCaption()
	}
	if text == "" && docMsg != nil {
		text = docMsg.GetCaption()
	}
	hasMedia := (imgMsg != nil || stickerMsg != nil) && c.media != nil
	// Document-only messages are accepted just like images: the document is
	// saved into the user sandbox below. Requires a live WhatsApp client to
	// download; oversized documents (>20 MB) are skipped there.
	hasDocument := docMsg != nil && c.cli != nil
	if strings.TrimSpace(text) == "" && !hasMedia && !hasDocument {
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
	var filePath, fileName, fileMime string
	var fileSize uint64
	var fileSizeKnown bool
	if docMsg != nil && c.cli != nil {
		filePath, fileName, fileMime, fileSize, fileSizeKnown = c.saveIncomingDocument(ctx, historyKey, docMsg)
	}
	if strings.TrimSpace(text) == "" && imagePath == "" && filePath == "" {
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
		At:            msgTime,
		Number:        number,
		Name:          name,
		Trigger:       trigger,
		GroupID:       groupID,
		SenderRole:    senderRole,
		SenderLabel:   senderLabel,
		QuotedText:    resolvedQuoted,
		QuotedNumber:  quotedNumber,
		QuotedName:    quotedName,
		QuotedIsSelf:  c.isBotJID(quotedSender),
		ImageAnalysis: imageAnalysis,
		ImagePath:     imagePath,
		ImageMime:     imageMime,
		IsSticker:     isSticker,
		FilePath:      filePath,
		FileName:      fileName,
		FileMime:      fileMime,
		FileSize:      fileSize,
		FileSizeSet:   fileSizeKnown,
		Text:          resolvedText,
	}
	var wrapped string
	if info.IsGroup {
		wrapped = formatGroupXML(d)
	} else {
		wrapped = formatPrivateXML(d)
	}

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

// extractDocumentMessage recursively unwraps WhatsApp message wrappers and
// returns the document message, if any.
func extractDocumentMessage(msg *waE2E.Message) *waE2E.DocumentMessage {
	if msg == nil {
		return nil
	}
	if doc := msg.GetDocumentMessage(); doc != nil {
		return doc
	}
	if inner := msg.GetEphemeralMessage().GetMessage(); inner != nil {
		return extractDocumentMessage(inner)
	}
	if inner := msg.GetViewOnceMessage().GetMessage(); inner != nil {
		return extractDocumentMessage(inner)
	}
	if inner := msg.GetViewOnceMessageV2().GetMessage(); inner != nil {
		return extractDocumentMessage(inner)
	}
	if inner := msg.GetDeviceSentMessage().GetMessage(); inner != nil {
		return extractDocumentMessage(inner)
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
