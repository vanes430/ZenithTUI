package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// logEntryStyle computes the timestamp, level badge, and message style for a
// log entry.
func logEntryStyle(l LogEvent) (ts, badgeStr string, msgStyle lipgloss.Style) {
	ts = dimHint.Render(l.At.Format("15:04:05")) + " "

	level := strings.ToLower(l.Level)
	msg := l.Message
	badge := ""
	badgeStyle := levelInfo
	msgStyle = lipgloss.NewStyle().Foreground(cText)

	switch {
	case level == "in":
		return ts, lipgloss.NewStyle().Foreground(cEmerald).Render("→ IN"), inMsgStyle
	case level == "in_blocked":
		return ts, lipgloss.NewStyle().Foreground(cRose).Render("→ IN"), inBlockedMsgStyle
	case level == "out":
		return ts, lipgloss.NewStyle().Foreground(cViolet).Render("← OUT"), inMsgStyle
	case l.Link != "" || strings.Contains(msg, "http://") || strings.Contains(msg, "https://"):
		// QR / link lines: cyan underlined link.
		badge, badgeStyle = "LINK", levelConsole
		if l.Link == "" {
			msgStyle = msgConsole
		}
	case strings.HasPrefix(level, "console") || strings.HasPrefix(strings.ToLower(msg), "[console]"):
		badge, badgeStyle = "CNLS", levelConsole
		msgStyle = msgConsole
	case strings.HasPrefix(level, "ai") || strings.HasPrefix(strings.ToLower(msg), "[ai]"):
		badge, badgeStyle = "AI  ", levelAI
	case strings.HasPrefix(level, "wa") || strings.HasPrefix(strings.ToLower(msg), "[wa]"):
		badge, badgeStyle = "WA  ", levelWA
	case level == "warn" || level == "warning":
		badge, badgeStyle = "WARN", levelWarn
	case level == "error" || level == "err":
		badge, badgeStyle = "ERR ", levelError
	case level == "debug":
		badge, badgeStyle = "DBG ", dimHint
		msgStyle = msgDim
	default:
		badge, badgeStyle = "INFO", levelInfo
	}

	badgeStr = badgeStyle.Render("[" + badge + "]")
	return ts, badgeStr, msgStyle
}
func repeatSuffix(l LogEvent) string {
	if s := repeatSuffixPlain(l); s != "" {
		return repeatStyle.Render(s)
	}
	return ""
}

// collapsedLogLine renders one log entry on a single line. If it does not fit
// within width it is truncated to leave room for an [expand] badge; badgeCol
// is the badge's zero-based column in the line (-1 when absent) and badgeW is
// its visible width.
func collapsedLogLine(l LogEvent, width int) (line string, badgeCol, badgeW int) {
	ts, badgeStr, msgStyle := logEntryStyle(l)
	visMsg := sanitizeText(l.Message)
	isIn := strings.EqualFold(l.Level, "in")
	isBlocked := strings.EqualFold(l.Level, "in_blocked")
	isOut := strings.EqualFold(l.Level, "out")

	var msg string
	switch {
	case isIn && l.Link == "":
		msg = renderInLogMessage(visMsg, inAcceptedPrefix, inSenderStyle, msgStyle)
	case isBlocked && l.Link == "":
		msg = renderInLogMessage(visMsg, inBlockedPrefix, inBlockedSenderStyle, msgStyle)
	case isOut && l.Link == "":
		msg = renderInLogMessage(visMsg, "", inSenderStyle, msgStyle)
	case l.Link != "":
		before, after, ok := strings.Cut(visMsg, clickHereLabel)
		if ok {
			msg = msgStyle.Render(before) +
				hyperlink(l.Link, clickHereStyle.Render(clickHereLabel)) +
				msgStyle.Render(after)
		} else {
			sep := ""
			if visMsg != "" {
				sep = " "
			}
			msg = msgStyle.Render(visMsg) + msgStyle.Render(sep) +
				hyperlink(l.Link, clickHereStyle.Render(clickHereLabel))
		}
	default:
		msg = msgStyle.Render(visMsg)
	}
	sep := " "
	suffix := repeatSuffix(l)
	full := ts + badgeStr + sep + msg + suffix
	if lipgloss.Width(full) <= width {
		return full, -1, 0
	}
	const label = "[expand]"
	badge := renderPill(cPillBg, cMuted, false, label)
	bw := lipgloss.Width(badge)
	sw := lipgloss.Width(suffix)
	ellipsis := dimHint.Render("…")
	ew := lipgloss.Width(ellipsis)
	if width <= bw+1+ew+sw {
		return truncateStyled(full, width), -1, 0
	}
	// Reserve room for the repeat suffix and the subtle ellipsis so
	// truncating the message for the [expand] badge cannot cut the counter
	// off; the badge hit box starts right after trunc+suffix+ellipsis+space.
	trunc := truncateStyled(full, width-1-ew-bw-sw)
	tw := lipgloss.Width(trunc)
	return trunc + suffix + ellipsis + " " + badge, tw + sw + ew + 1, bw
}

// expandedLogLayout renders an expanded log entry wrapped across multiple
// lines with a right-aligned [collapse] badge on the first line, returning its
// hit box.
func (m Model) expandedLogLayout(l LogEvent, width int) (lines []string, badgeCol, badgeW int) {
	lines = strings.Split(m.formatLogLine(l, width), "\n")
	collapseBadge := renderPill(cPillBg, cMuted, false, "[collapse]")
	cbw := lipgloss.Width(collapseBadge)
	if width < cbw {
		return lines, -1, 0
	}
	padW := width - cbw
	switch {
	case padW > 1:
		lines[0] = fitStyled(lines[0], padW-1) + " " + collapseBadge
	case padW == 1:
		lines[0] = fitStyled(lines[0], 1) + collapseBadge
	default:
		lines[0] = collapseBadge
	}
	return lines, padW, cbw
}

// appendRepeatSuffix appends suffixPlain intact to the last wrapped line
// when it fits within room, otherwise as its own trailing line. This keeps
// the counter (" x2") from being split across a wrap boundary.
func appendRepeatSuffix(wrapped []string, suffixPlain string, room int) []string {
	if suffixPlain == "" || len(wrapped) == 0 {
		return wrapped
	}
	last := wrapped[len(wrapped)-1]
	if lipgloss.Width(last)+lipgloss.Width(suffixPlain) <= room {
		wrapped[len(wrapped)-1] = last + suffixPlain
	} else {
		wrapped = append(wrapped, suffixPlain)
	}
	return wrapped
}
