package tui

import (
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// formatLogLine renders one log entry with a muted timestamp, colored level
// badge, and a message whose links/highlights get extra styling.
func (m Model) formatLogLine(l LogEvent, width int) string {
	ts, badgeStr, msgStyle := logEntryStyle(l)
	isIn := strings.EqualFold(l.Level, "in")
	isBlocked := strings.EqualFold(l.Level, "in_blocked")
	isOut := strings.EqualFold(l.Level, "out")
	sep := " "

	// Wrap the visible message to fit: width - timestamp - badge - spaces.
	prefixW := lipgloss.Width(ts) + lipgloss.Width(badgeStr) + len(sep)
	room := width - prefixW - 1
	if room < 4 {
		room = 4
	}
	const clickLabel = clickHereLabel
	visMsg := sanitizeText(l.Message)
	suffixPlain := repeatSuffixPlain(l)
	if (isIn || isBlocked || isOut) && l.Link == "" {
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
		indent := strings.Repeat(" ", prefixW)
		lines := make([]string, 0, len(wrapped))
		for i, part := range wrapped {
			rendered := msgStyle.Render(part)
			if i == len(wrapped)-1 && suffixPlain != "" && strings.HasSuffix(part, suffixPlain) {
				rendered = msgStyle.Render(strings.TrimSuffix(part, suffixPlain)) + repeatStyle.Render(suffixPlain)
			}
			if i == 0 {
				lines = append(lines, ts+badgeStr+sep+iconPrefix+senderRendered+rendered)
			} else {
				lines = append(lines, indent+rendered)
			}
		}
		return strings.Join(lines, "\n")
	}
	var wrapped []string
	if l.Link != "" {
		prefix, _, _ := strings.Cut(visMsg, clickLabel)
		prefix = strings.TrimRight(prefix, " ")
		wrapped = strings.Split(ansi.Wrap(prefix, room, ""), "\n")
		last := wrapped[len(wrapped)-1]
		sep := ""
		if last != "" {
			sep = " "
		}
		if lipgloss.Width(last)+lipgloss.Width(sep)+lipgloss.Width(clickLabel) <= room {
			wrapped[len(wrapped)-1] = last + sep + clickLabel
		} else {
			wrapped = append(wrapped, clickLabel)
		}
	} else {
		wrapped = strings.Split(ansi.Wrap(visMsg, room, ""), "\n")
	}
	wrapped = appendRepeatSuffix(wrapped, suffixPlain, room)
	indent := strings.Repeat(" ", prefixW)
	lines := make([]string, 0, len(wrapped))
	for i, part := range wrapped {
		core := part
		suf := ""
		if i == len(wrapped)-1 && suffixPlain != "" && strings.HasSuffix(part, suffixPlain) {
			core = strings.TrimSuffix(part, suffixPlain)
			suf = repeatStyle.Render(suffixPlain)
		}
		var rendered string
		if l.Link != "" {
			before, after, ok := strings.Cut(core, clickLabel)
			if ok {
				rendered = msgStyle.Render(before) +
					hyperlink(l.Link, clickHereStyle.Render(clickLabel)) +
					msgStyle.Render(after) + suf
			} else {
				rendered = msgStyle.Render(core) + suf
			}
		} else {
			rendered = msgStyle.Render(core) + suf
		}
		if i == 0 {
			lines = append(lines, ts+badgeStr+" "+rendered)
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
func sanitizeText(s string) string {
	s = ansi.Strip(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\r', '\n', '\t':
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) ||
			unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) ||
			unicode.Is(unicode.Me, r) || unicode.Is(unicode.Co, r) ||
			unicode.Is(unicode.Cs, r) {
			continue
		}
		if r == '\u2713' {
			b.WriteRune(r)
			continue
		}
		if r > 0xFFFF || unicode.Is(unicode.So, r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// sanitizeUser sanitizes a user/sender name and falls back to "user" when
// nothing visible remains.
func sanitizeUser(s string) string {
	s = sanitizeText(s)
	if s == "" {
		return "user"
	}
	return s
}
