package tui

import (
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// formatLogLine renders one log entry with a muted timestamp, colored level
// badge, and a message whose links/highlights get extra styling.
func (model Model) formatLogLine(entry LogEvent, width int) string {
	timestamp, badgeStr, msgStyle := logEntryStyle(entry)
	isIn := strings.EqualFold(entry.Level, "in")
	isBlocked := strings.EqualFold(entry.Level, "in_blocked")
	isOut := strings.EqualFold(entry.Level, "out")
	separator := " "

	// Wrap the visible message to fit: width - timestamp - badge - spaces.
	prefixWidth := lipgloss.Width(timestamp) + lipgloss.Width(badgeStr) + len(separator)
	room := width - prefixWidth - 1
	if room < 4 {
		room = 4
	}
	const clickLabel = clickHereLabel
	visMsg := sanitizeText(entry.Message)
	suffixPlain := repeatSuffixPlain(entry)
	if (isIn || isBlocked || isOut) && entry.Link == "" {
		iconPrefix := ""
		senderStyle := inSenderStyle
		if isIn {
			iconPrefix = inAcceptedPrefix
		} else if isBlocked {
			iconPrefix = inBlockedPrefix
			senderStyle = inBlockedSenderStyle
		}
		sender, body, ok := strings.Cut(visMsg, ": ")
		if !ok || sender == "" {
			sender, body = "", visMsg
		}
		senderRendered := ""
		senderW := 0
		if sender != "" {
			senderRendered = senderStyle.Render(sender) + " "
			senderW = lipgloss.Width(senderRendered)
		}
		iconW := lipgloss.Width(iconPrefix)
		bodyRoom := room - iconW - senderW
		if bodyRoom < 4 {
			bodyRoom = 4
		}
		wrapped := strings.Split(ansi.Wrap(body, bodyRoom, ""), "\n")
		wrapped = appendRepeatSuffix(wrapped, suffixPlain, bodyRoom)
		indent := strings.Repeat(" ", prefixWidth)
		lines := make([]string, 0, len(wrapped))
		for i, part := range wrapped {
			rendered := msgStyle.Render(part)
			if i == len(wrapped)-1 && suffixPlain != "" && strings.HasSuffix(part, suffixPlain) {
				rendered = msgStyle.Render(strings.TrimSuffix(part, suffixPlain)) + repeatStyle.Render(suffixPlain)
			}
			if i == 0 {
				lines = append(lines, timestamp+badgeStr+separator+iconPrefix+senderRendered+rendered)
			} else {
				lines = append(lines, indent+rendered)
			}
		}
		return strings.Join(lines, "\n")
	}
	var wrapped []string
	if entry.Link != "" {
		prefix, _, _ := strings.Cut(visMsg, clickLabel)
		prefix = strings.TrimRight(prefix, " ")
		wrapped = strings.Split(ansi.Wrap(prefix, room, ""), "\n")
		last := wrapped[len(wrapped)-1]
		separator := ""
		if last != "" {
			separator = " "
		}
		if lipgloss.Width(last)+lipgloss.Width(separator)+lipgloss.Width(clickLabel) <= room {
			wrapped[len(wrapped)-1] = last + separator + clickLabel
		} else {
			wrapped = append(wrapped, clickLabel)
		}
	} else {
		wrapped = strings.Split(ansi.Wrap(visMsg, room, ""), "\n")
	}
	wrapped = appendRepeatSuffix(wrapped, suffixPlain, room)
	indent := strings.Repeat(" ", prefixWidth)
	lines := make([]string, 0, len(wrapped))
	for i, part := range wrapped {
		core := part
		suf := ""
		if i == len(wrapped)-1 && suffixPlain != "" && strings.HasSuffix(part, suffixPlain) {
			core = strings.TrimSuffix(part, suffixPlain)
			suf = repeatStyle.Render(suffixPlain)
		}
		var rendered string
		if entry.Link != "" {
			before, after, ok := strings.Cut(core, clickLabel)
			if ok {
				rendered = msgStyle.Render(before) +
					hyperlink(entry.Link, clickHereStyle.Render(clickLabel)) +
					msgStyle.Render(after) + suf
			} else {
				rendered = msgStyle.Render(core) + suf
			}
		} else {
			rendered = msgStyle.Render(core) + suf
		}
		if i == 0 {
			lines = append(lines, timestamp+badgeStr+" "+rendered)
		} else {
			lines = append(lines, indent+rendered)
		}
	}
	return strings.Join(lines, "\n")
}

// renderInLogMessage renders an incoming user message as an optional wide
// emoji prefix, a sender, and a styled body. The message is expected as
// "sender: body" and visMsg must already be sanitized; prefix is added here so
// sanitizeText never strips the emoji.
func renderInLogMessage(visMsg, prefix string, senderStyle, msgStyle lipgloss.Style) string {
	sender, body, ok := strings.Cut(visMsg, ": ")
	if !ok || sender == "" {
		return prefix + msgStyle.Render(visMsg)
	}
	return prefix + senderStyle.Render(sender) + " " + msgStyle.Render(body)
}

// sanitizeText strips terminal-unsafe content from untrusted text so it can
// be rendered without breaking the TUI layout: ANSI escapes, control chars,
// bidi/format/zero-width runes, combining marks, and wide/symbol runes.
func sanitizeText(text string) string {
	text = ansi.Strip(text)
	var builder strings.Builder
	builder.Grow(len(text))
	for _, char := range text {
		switch char {
		case '\r', '\n', '\t':
			builder.WriteByte(' ')
			continue
		}
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) ||
			unicode.Is(unicode.Mn, char) || unicode.Is(unicode.Mc, char) ||
			unicode.Is(unicode.Me, char) || unicode.Is(unicode.Co, char) ||
			unicode.Is(unicode.Cs, char) {
			continue
		}
		if char == '\u2713' {
			builder.WriteRune(char)
			continue
		}
		if char > 0xFFFF || unicode.Is(unicode.So, char) {
			continue
		}
		builder.WriteRune(char)
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

// sanitizeUser sanitizes a user/sender name and falls back to "user" when
// nothing visible remains.
func sanitizeUser(text string) string {
	text = sanitizeText(text)
	if text == "" {
		return "user"
	}
	return text
}
