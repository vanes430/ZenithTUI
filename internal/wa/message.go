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
	"zenith-tui/internal/wa/xml"
)

// handleMessage filters to incoming text messages, debounces per user,
// then runs the AI turn under the history store's per-user lock.
func (client *Client) handleMessage(event *events.Message) {
	info := event.Info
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
	client.reconnectMu.Lock()
	requestContext := client.runCtx
	client.reconnectMu.Unlock()
	if requestContext == nil {
		requestContext = context.Background()
	}
	phone, historyKey, displayUser := client.senderDisplayUser(requestContext, info)
	client.observeUserName(phone, info.PushName)
	if event.Message != nil && info.IsGroup {
		if pm := event.Message.GetProtocolMessage(); pm != nil && pm.GetType() == waE2E.ProtocolMessage_GROUP_MEMBER_LABEL_CHANGE {
			client.updateMemberLabel(info, phone, pm.GetMemberLabel().GetLabel())
			return
		}
		if label := messageContextInfo(event.Message).GetMemberLabel().GetLabel(); label != "" {
			client.updateMemberLabel(info, phone, label)
		}
	}
	if event.Message != nil {
		cmdText := strings.TrimSpace(extractText(event.Message))
		lower := strings.ToLower(cmdText)
		if lower == "/whitelist" || strings.HasPrefix(lower, "/whitelist ") {
			if !client.isWhitelisted(requestContext, info) {
				return
			}
			client.handleWhitelistCommand(requestContext, info, event, cmdText)
			return
		}
	}
	if client.handleGroupWhitelistCommand(requestContext, info, event) {
		return
	}
	if !client.isAllowed(requestContext, info) {
		if !info.IsGroup || client.detectGroupTrigger(event) != "" {
			blockedText := "[non-text]"
			if event.Message != nil {
				if t := extractText(event.Message); t != "" {
					blockedText = t
				}
			}
			client.sink.Emit(tui.LogEvent{Level: "in_blocked", Message: displayUser + ": " + blockedText, At: time.Now()})
		}
		return
	}
	go client.markReadAsync(info)
	if event.Message == nil {
		return
	}
	if client.handleGroupNotesCommand(requestContext, info, event) {
		return
	}
	text := extractText(event.Message)
	// Media is registered for on-demand download (never auto-downloaded):
	// direct image/sticker/document take precedence, otherwise a quoted
	// image/sticker is registered with quoted="true".
	var mediaKind, mediaMime, mediaName string
	var mediaSize uint64
	var mediaSizeSet, mediaQuoted bool
	var mediaDL whatsmeow.DownloadableMessage
	if img := extractImageMessage(event.Message); img != nil {
		mediaKind, mediaMime, mediaSize, mediaSizeSet, mediaDL = "image", strings.TrimSpace(img.GetMimetype()), img.GetFileLength(), img.GetFileLength() > 0, img
	} else if sticker := extractStickerMessage(event.Message); sticker != nil {
		mime := strings.TrimSpace(sticker.GetMimetype())
		if mime == "" {
			mime = "image/webp"
		}
		mediaKind, mediaMime, mediaSize, mediaSizeSet, mediaDL = "sticker", mime, sticker.GetFileLength(), sticker.GetFileLength() > 0, sticker
	} else if doc := extractDocumentMessage(event.Message); doc != nil {
		mediaKind, mediaMime, mediaName, mediaSize, mediaSizeSet, mediaDL = "document", strings.TrimSpace(doc.GetMimetype()), strings.TrimSpace(doc.GetFileName()), doc.GetFileLength(), doc.GetFileLength() > 0, doc
	} else if ctxInfo := messageContextInfo(event.Message); ctxInfo != nil {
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
		if img := extractImageMessage(event.Message); img != nil {
			text = img.GetCaption()
		} else if doc := extractDocumentMessage(event.Message); doc != nil {
			text = doc.GetCaption()
		}
	}
	// Media-only messages (no text) are accepted when a downloadable media
	// item is present; a live WhatsApp client is required to download it
	// later, and oversized items are rejected at download time.
	hasMedia := mediaDL != nil && client.cli != nil
	if strings.TrimSpace(text) == "" && !hasMedia {
		return
	}

	if strings.TrimSpace(strings.ToLower(text)) == "/reset" {
		if err := client.historyStore.Reset(historyKey); err != nil {
			client.reactToMessage(requestContext, info, "❌")
			client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: reset %s: %v", historyKey, err), At: time.Now()})
			return
		}
		client.reactToMessage(requestContext, info, "✅")
		client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("wa: reset session %s (%s)", historyKey, displayUser), At: time.Now()})
		return
	}

	trigger := "dm"
	var quotedText, quotedSender string
	if info.IsGroup {
		trigger = client.detectGroupTrigger(event)
		if trigger == "" {
			return
		}
		quotedText, quotedSender = extractQuoted(event.Message)
	} else {
		quotedText, quotedSender = extractQuoted(event.Message)
	}

	// Register the media for on-demand download; nothing is downloaded or
	// analyzed automatically. Registration is skipped when there is no
	// live WhatsApp client (download would be impossible later).
	var mediaID string
	if mediaDL != nil && client.cli != nil {
		if id := client.registerPendingMedia(historyKey, mediaDL, mediaKind, mediaMime, mediaName, mediaSize); id != "" {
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
	senderRole := client.senderGroupRole(requestContext, info, phone)
	senderLabel := ""
	if info.IsGroup {
		senderLabel = client.getMemberLabel(info.Chat.String(), info.Sender.User, info.SenderAlt.User, phone)
	}
	resolvedText := client.resolveMentions(requestContext, text)
	resolvedQuoted := client.resolveMentions(requestContext, quotedText)
	quotedNumber, quotedName := client.resolveJIDNumberAndName(requestContext, quotedSender, groupID)
	d := xml.IncomingData{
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
		QuotedIsSelf: client.isBotJID(quotedSender),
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
		wrapped = xml.FormatIncomingGroup(d)
	} else {
		wrapped = xml.FormatIncomingPrivate(d)
	}

	replyTo := chat
	quotedID := string(info.ID)
	replyQuotedSender := info.Sender.ToNonAD()
	quotedMsg := event.Message
	client.sink.Emit(tui.ChatEvent{User: displayUser, Role: "user", Content: resolvedText, Timestamp: time.Now()})

	if client.debounce > 0 {
		client.enqueueDebounced(historyKey, displayUser, name, number, senderRole, replyTo, wrapped, quotedID, replyQuotedSender, quotedMsg)
		return
	}
	client.enqueueUser(historyKey, displayUser, name, number, senderRole, replyTo, wrapped, quotedID, replyQuotedSender, quotedMsg)
}
