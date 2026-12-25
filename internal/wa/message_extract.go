package wa

import (
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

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
