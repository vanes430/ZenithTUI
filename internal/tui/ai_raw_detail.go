package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// renderAIRawRow renders one captured entry: selection prefix, timestamp,
// colored direction (REQ cyan, RES emerald), user, and summary.
func (model Model) renderAIRawRow(event AIRawEvent, selected bool, width int) string {
	dir := sanitizeText(event.Direction)
	if dir == "" {
		dir = "REQ"
	}
	dirStyle := lipgloss.NewStyle().Foreground(cMuted)
	switch strings.ToUpper(dir) {
	case "REQ":
		dirStyle = lipgloss.NewStyle().Foreground(cCyan)
	case "RES":
		dirStyle = lipgloss.NewStyle().Foreground(cEmerald)
	}
	timestamp := event.At.Format("15:04:05")
	user := sanitizeText(event.User)
	summary := sanitizeText(event.Summary)

	var prefix string
	userStyle := lipgloss.NewStyle().Foreground(cText)
	if selected {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		userStyle = lipgloss.NewStyle().Foreground(cBright)
	} else {
		prefix = "  "
	}
	head := prefix + lipgloss.NewStyle().Foreground(cDim).Render(timestamp) + " " + dirStyle.Render(dir)
	headW := lipgloss.Width(head)
	if width <= 0 || headW >= width {
		return truncateStyled(head, max(width, 0))
	}
	// Remaining room for " user summary" (one separator space before user,
	// one before summary).
	room := width - headW - 1
	if room <= 0 {
		return truncateStyled(head, width)
	}
	userShown := user
	if lipgloss.Width(userShown) > room {
		if room == 1 {
			userShown = ansi.Truncate(userShown, room, "")
		} else {
			userShown = ansi.Truncate(userShown, room, "…")
		}
		summary = ""
	} else if summary != "" {
		sumRoom := room - lipgloss.Width(userShown) - 1
		if sumRoom <= 0 {
			summary = ""
		} else if lipgloss.Width(summary) > sumRoom {
			if sumRoom == 1 {
				summary = ansi.Truncate(summary, sumRoom, "")
			} else {
				summary = ansi.Truncate(summary, sumRoom, "…")
			}
		}
	}
	line := head
	if userShown != "" {
		line += " " + userStyle.Render(userShown)
	}
	if summary != "" {
		line += " " + lipgloss.NewStyle().Foreground(cMuted).Render(summary)
	}
	return truncateStyled(line, width)
}
