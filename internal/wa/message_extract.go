package wa

import (
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

// unwrapMessage strips WhatsApp wrapper messages (ephemeral, view-once,
// edited, device-sent, ...) and returns the innermost payload message. The
// loop is capped to guard against pathological nesting.
func unwrapMessage(message *waE2E.Message) *waE2E.Message {
	for i := 0; i < 8 && message != nil; i++ {
		var inner *waE2E.Message
		switch {
		case message.GetEphemeralMessage() != nil:
			inner = message.GetEphemeralMessage().GetMessage()
		case message.GetViewOnceMessage() != nil:
			inner = message.GetViewOnceMessage().GetMessage()
		case message.GetViewOnceMessageV2() != nil:
			inner = message.GetViewOnceMessageV2().GetMessage()
		case message.GetViewOnceMessageV2Extension() != nil:
			inner = message.GetViewOnceMessageV2Extension().GetMessage()
		case message.GetDocumentWithCaptionMessage() != nil:
			inner = message.GetDocumentWithCaptionMessage().GetMessage()
		case message.GetEditedMessage() != nil:
			inner = message.GetEditedMessage().GetMessage()
		case message.GetDeviceSentMessage() != nil:
			inner = message.GetDeviceSentMessage().GetMessage()
		default:
			return message
		}
		if inner == nil {
			return message
		}
		message = inner
	}
	return message
}

// messageContextInfo returns the context info carried by the unwrapped
// payload message, if any.
func messageContextInfo(message *waE2E.Message) *waE2E.ContextInfo {
	message = unwrapMessage(message)
	if message == nil {
		return nil
	}
	if ci := message.GetExtendedTextMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := message.GetImageMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := message.GetVideoMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := message.GetDocumentMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := message.GetStickerMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := message.GetAudioMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := message.GetLocationMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := message.GetLiveLocationMessage().GetContextInfo(); ci != nil {
		return ci
	}
	if ci := message.GetContactMessage().GetContextInfo(); ci != nil {
		return ci
	}
	return nil
}

// extractQuoted returns the quoted message text and sender JID, if any.
func extractQuoted(message *waE2E.Message) (string, string) {
	if message == nil {
		return "", ""
	}
	ctxInfo := messageContextInfo(message)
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

// extractStickerMessage unwraps wrapper messages and returns the sticker
// message, if any.
func extractStickerMessage(message *waE2E.Message) *waE2E.StickerMessage {
	message = unwrapMessage(message)
	if message == nil {
		return nil
	}
	return message.GetStickerMessage()
}

// extractImageMessage unwraps wrapper messages and returns the image
// message, if any.
func extractImageMessage(message *waE2E.Message) *waE2E.ImageMessage {
	message = unwrapMessage(message)
	if message == nil {
		return nil
	}
	return message.GetImageMessage()
}

// extractDocumentMessage unwraps wrapper messages and returns the document
// message, if any.
func extractDocumentMessage(message *waE2E.Message) *waE2E.DocumentMessage {
	message = unwrapMessage(message)
	if message == nil {
		return nil
	}
	return message.GetDocumentMessage()
}

// extractText unwraps wrapper messages and returns the readable text of the
// payload: conversation/extended text, media captions, poll questions,
// location/contact labels, and button/list replies. A captionless document
// yields "" (see extractQuoted for the filename fallback).
func extractText(message *waE2E.Message) string {
	message = unwrapMessage(message)
	if message == nil {
		return ""
	}
	if text := message.GetConversation(); text != "" {
		return text
	}
	if ext := message.GetExtendedTextMessage(); ext != nil {
		return ext.GetText()
	}
	if img := message.GetImageMessage(); img != nil {
		return img.GetCaption()
	}
	if vid := message.GetVideoMessage(); vid != nil {
		return vid.GetCaption()
	}
	if doc := message.GetDocumentMessage(); doc != nil {
		return doc.GetCaption()
	}
	for _, poll := range []*waE2E.PollCreationMessage{
		message.GetPollCreationMessage(),
		message.GetPollCreationMessageV2(),
		message.GetPollCreationMessageV3(),
		message.GetPollCreationMessageV5(),
		message.GetPollCreationMessageV6(),
	} {
		if poll != nil {
			return poll.GetName()
		}
	}
	if loc := message.GetLocationMessage(); loc != nil {
		if name := loc.GetName(); name != "" {
			return name
		}
		return loc.GetAddress()
	}
	if live := message.GetLiveLocationMessage(); live != nil {
		return live.GetCaption()
	}
	if contact := message.GetContactMessage(); contact != nil {
		return contact.GetDisplayName()
	}
	if btn := message.GetButtonsResponseMessage(); btn != nil {
		return btn.GetSelectedDisplayText()
	}
	if list := message.GetListResponseMessage(); list != nil {
		return list.GetTitle()
	}
	if tmpl := message.GetTemplateButtonReplyMessage(); tmpl != nil {
		return tmpl.GetSelectedDisplayText()
	}
	return ""
}
