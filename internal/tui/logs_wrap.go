package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// formatLogLine renders one log entry with a muted timestamp, colored level
// badge, and a message whose links/highlights get extra styling.
func (model Model) formatLogLine(entry LogEvent, width int) string {
	return model.formatLogLineWidths(entry, width, width)
}

// formatLogLineWidths renders one log entry wrapped with firstWidth for the
// first visual line and restWidth for continuation lines. Expanded entries
// pass a narrower firstWidth so the [collapse] badge can sit on the first
// line without truncating any message text.
func (model Model) formatLogLineWidths(entry LogEvent, firstWidth, restWidth int) string {
	timestamp, badgeStr, msgStyle := logEntryStyle(entry)
	isIn := strings.EqualFold(entry.Level, "in")
	isBlocked := strings.EqualFold(entry.Level, "in_blocked")
	isOut := strings.EqualFold(entry.Level, "out")
	separator := " "

	// Wrap the visible message to fit: width - timestamp - badge - spaces.
	prefixWidth := lipgloss.Width(timestamp) + lipgloss.Width(badgeStr) + len(separator)
	firstRoom := firstWidth - prefixWidth - 1
	if firstRoom < 4 {
		firstRoom = 4
	}
	restRoom := restWidth - prefixWidth - 1
	if restRoom < 4 {
		restRoom = 4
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
		firstBodyRoom := firstRoom - iconW - senderW
		if firstBodyRoom < 4 {
			firstBodyRoom = 4
		}
		restBodyRoom := restRoom - iconW - senderW
		if restBodyRoom < 4 {
			restBodyRoom = 4
		}
		wrapped := wrapLogText(body, firstBodyRoom, restBodyRoom)
		lastBodyRoom := restBodyRoom
		if len(wrapped) == 1 {
			lastBodyRoom = firstBodyRoom
		}
		wrapped = appendRepeatSuffix(wrapped, suffixPlain, lastBodyRoom)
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
		wrapped = wrapLogText(prefix, firstRoom, restRoom)
		last := wrapped[len(wrapped)-1]
		lastRoom := restRoom
		if len(wrapped) == 1 {
			lastRoom = firstRoom
		}
		separator := ""
		if last != "" {
			separator = " "
		}
		if lipgloss.Width(last)+lipgloss.Width(separator)+lipgloss.Width(clickLabel) <= lastRoom {
			wrapped[len(wrapped)-1] = last + separator + clickLabel
		} else {
			wrapped = append(wrapped, clickLabel)
		}
	} else {
		wrapped = wrapLogText(visMsg, firstRoom, restRoom)
	}
	lastRoom := restRoom
	if len(wrapped) == 1 {
		lastRoom = firstRoom
	}
	wrapped = appendRepeatSuffix(wrapped, suffixPlain, lastRoom)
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

// wrapLogText wraps plain, whitespace-separated text into greedy word-wrapped
// lines whose first line is limited to firstLimit columns and whose
// continuation lines are limited to restLimit columns. Long words are hard
// split on display-cell boundaries, so no runes are dropped.
func wrapLogText(text string, firstLimit, restLimit int) []string {
	if firstLimit < 1 {
		firstLimit = 1
	}
	if restLimit < 1 {
		restLimit = 1
	}
	lines := make([]string, 0, 1)
	current := ""
	currentWidth := 0
	lineLimit := func() int {
		if len(lines) == 0 {
			return firstLimit
		}
		return restLimit
	}
	flush := func() {
		lines = append(lines, current)
		current = ""
		currentWidth = 0
	}
	for _, word := range strings.Fields(text) {
		for word != "" {
			limit := lineLimit()
			gap := 0
			if currentWidth > 0 {
				gap = 1
			}
			wordWidth := lipgloss.Width(word)
			if currentWidth+gap+wordWidth <= limit {
				if gap > 0 {
					current += " "
					currentWidth++
				}
				current += word
				currentWidth += wordWidth
				break
			}
			if currentWidth > 0 {
				flush()
				continue
			}
			prefix, rest := splitPlainByWidth(word, limit)
			lines = append(lines, prefix)
			word = rest
		}
	}
	if current != "" || len(lines) == 0 {
		lines = append(lines, current)
	}
	return lines
}

// splitPlainByWidth splits plain text into the longest prefix fitting within
// limit display columns and the remainder. It always consumes at least one
// rune so callers make progress even when a wide rune exceeds the limit.
func splitPlainByWidth(text string, limit int) (string, string) {
	if limit < 1 {
		limit = 1
	}
	width := 0
	for i, char := range text {
		charWidth := runeWidth(char)
		if width+charWidth > limit {
			if i == 0 {
				_, size := utf8.DecodeRuneInString(text)
				return text[:size], text[size:]
			}
			return text[:i], text[i:]
		}
		width += charWidth
	}
	return text, ""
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
