package wa

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"zenith-tui/internal/tui"
)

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
