package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// logEntryStyle computes the timestamp, level badge, and message style for a
// log entry.
func logEntryStyle(entry LogEvent) (timestamp, badgeStr string, msgStyle lipgloss.Style) {
	timestamp = dimHint.Render(entry.At.Format("15:04:05")) + " "

	level := strings.ToLower(entry.Level)
	message := entry.Message
	badge := ""
	badgeStyle := levelInfo
	msgStyle = lipgloss.NewStyle().Foreground(cText)

	switch {
	case level == "in":
		return timestamp, lipgloss.NewStyle().Foreground(cEmerald).Render("→ IN"), inMsgStyle
	case level == "in_blocked":
		return timestamp, lipgloss.NewStyle().Foreground(cRose).Render("→ IN"), inBlockedMsgStyle
	case level == "out":
		return timestamp, lipgloss.NewStyle().Foreground(cViolet).Render("← OUT"), inMsgStyle
	case entry.Link != "" || strings.Contains(message, "http://") || strings.Contains(message, "https://"):
		// QR / link lines: cyan underlined link.
		badge, badgeStyle = "LINK", levelConsole
		if entry.Link == "" {
			msgStyle = msgConsole
		}
	case strings.HasPrefix(level, "console") || strings.HasPrefix(strings.ToLower(message), "[console]"):
		badge, badgeStyle = "CNLS", levelConsole
		msgStyle = msgConsole
	case strings.HasPrefix(level, "ai") || strings.HasPrefix(strings.ToLower(message), "[ai]"):
		badge, badgeStyle = "AI  ", levelAI
	case strings.HasPrefix(level, "wa") || strings.HasPrefix(strings.ToLower(message), "[wa]"):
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
	return timestamp, badgeStr, msgStyle
}
func repeatSuffix(entry LogEvent) string {
	if suffix := repeatSuffixPlain(entry); suffix != "" {
		return repeatStyle.Render(suffix)
	}
	return ""
}

// collapsedLogLine renders one log entry on a single line. If it does not fit
// within width it is truncated to leave room for an [expand] badge; badgeCol
// is the badge's zero-based column in the line (-1 when absent) and badgeW is
// its visible width.
func collapsedLogLine(entry LogEvent, width int) (line string, badgeColumn, badgeWidth int) {
	timestamp, badgeStr, msgStyle := logEntryStyle(entry)
	visMsg := sanitizeText(entry.Message)
	isIn := strings.EqualFold(entry.Level, "in")
	isBlocked := strings.EqualFold(entry.Level, "in_blocked")
	isOut := strings.EqualFold(entry.Level, "out")

	var message string
	switch {
	case isIn && entry.Link == "":
		message = renderInLogMessage(visMsg, inAcceptedPrefix, inSenderStyle, msgStyle)
	case isBlocked && entry.Link == "":
		message = renderInLogMessage(visMsg, inBlockedPrefix, inBlockedSenderStyle, msgStyle)
	case isOut && entry.Link == "":
		message = renderInLogMessage(visMsg, "", inSenderStyle, msgStyle)
	case entry.Link != "":
		before, after, ok := strings.Cut(visMsg, clickHereLabel)
		if ok {
			message = msgStyle.Render(before) +
				hyperlink(entry.Link, clickHereStyle.Render(clickHereLabel)) +
				msgStyle.Render(after)
		} else {
			separator := ""
			if visMsg != "" {
				separator = " "
			}
			message = msgStyle.Render(visMsg) + msgStyle.Render(separator) +
				hyperlink(entry.Link, clickHereStyle.Render(clickHereLabel))
		}
	default:
		message = msgStyle.Render(visMsg)
	}
	separator := " "
	suffix := repeatSuffix(entry)
	full := timestamp + badgeStr + separator + message + suffix
	if lipgloss.Width(full) <= width {
		return full, -1, 0
	}
	const label = "[expand]"
	badge := renderPill(cPillBg, cMuted, false, label)
	badgeTextWidth := lipgloss.Width(badge)
	suffixWidth := lipgloss.Width(suffix)
	ellipsis := dimHint.Render("…")
	ellipsisWidth := lipgloss.Width(ellipsis)
	if width <= badgeTextWidth+1+ellipsisWidth+suffixWidth {
		return truncateStyled(full, width), -1, 0
	}
	// Reserve room for the repeat suffix and the subtle ellipsis so
	// truncating the message for the [expand] badge cannot cut the counter
	// off; the badge hit box starts right after trunc+suffix+ellipsis+space.
	trunc := truncateStyled(full, width-1-ellipsisWidth-badgeTextWidth-suffixWidth)
	truncWidth := lipgloss.Width(trunc)
	return trunc + suffix + ellipsis + " " + badge, truncWidth + suffixWidth + ellipsisWidth + 1, badgeTextWidth
}

// expandedLogLayout renders an expanded log entry wrapped across multiple
// lines with a right-aligned [collapse] badge on the first line, returning its
// hit box.
func (model Model) expandedLogLayout(entry LogEvent, width int) (lines []string, badgeColumn, badgeWidth int) {
	collapseBadge := renderPill(cPillBg, cMuted, false, "[collapse]")
	cbw := lipgloss.Width(collapseBadge)
	if width < cbw+2 {
		return strings.Split(model.formatLogLine(entry, width), "\n"), -1, 0
	}
	// Reserve the badge column and the separating space on the first line by
	// wrapping that line narrower, so no text is truncated when the badge is
	// appended. Continuation lines keep the full panel width.
	contentWidth := width - cbw - 1
	lines = strings.Split(model.formatLogLineWidths(entry, contentWidth, width), "\n")
	if lipgloss.Width(lines[0]) > contentWidth {
		// Very narrow panel: the line prefix alone does not fit beside the
		// badge. Keep the full-width wrap instead of dropping text.
		return strings.Split(model.formatLogLine(entry, width), "\n"), -1, 0
	}
	lines[0] = fitStyled(lines[0], contentWidth) + " " + collapseBadge
	return lines, contentWidth + 1, cbw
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
