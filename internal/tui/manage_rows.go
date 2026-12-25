package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// renderManageUserRow renders one selectable user row with message count,
// estimated tokens, and memory indicator right-aligned to width. Composite keys
// "<groupJID>__<phone>" show the phone part as primary text with a group
// sub-label next to it; a known PushName is shown as
// "<userDigits> (<Name>) @DM" / "<userDigits> (<Name>) @<Group>".
func (m Model) renderManageUserRow(u ManageUserItem, selected, activeCol bool, width int) string {
	raw := sanitizeText(u.UserID)
	primary := raw
	sublabel := ""
	if idx := strings.LastIndex(raw, "__"); idx >= 0 {
		groupKey := raw[:idx]
		if userPart := raw[idx+2:]; userPart != "" {
			primary = userPart
			if at := strings.Index(primary, "@"); at > 0 {
				primary = primary[:at]
			}
		}
		sublabel = m.manageGroupLabelForKey(groupKey)
	} else if primary != "" {
		// DM key (no '__' group prefix): keep the visual rhythm consistent.
		sublabel = "@DM"
	}
	if primary == "" {
		primary = "user"
	}
	// The row's plain left-side label; "" parts are omitted. It is truncated
	// as one string when the card is narrow (the sub-label, coming last,
	// is cut first).
	nameLabel := ""
	if n := sanitizeText(u.Name); n != "" {
		nameLabel = " (" + n + ")"
	}
	fullLabel := manageUserLabel(primary, nameLabel, sublabel)
	var prefix string
	idStyle := lipgloss.NewStyle().Foreground(cText)
	if selected && activeCol {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		idStyle = lipgloss.NewStyle().Foreground(cBright)
	} else if selected {
		prefix = lipgloss.NewStyle().Foreground(cDim).Render("· ")
	} else {
		prefix = "  "
	}
	metaStyle := lipgloss.NewStyle().Foreground(cMuted)
	metaRendered := metaStyle.Render(fmt.Sprintf("u:%d b:%d · ~%s", u.UserMsgs, u.BotMsgs, formatEstimatedTokens(u.EstTokens)))
	if u.HasMemory {
		metaRendered += " " + lipgloss.NewStyle().Foreground(cEmerald).Render("[mem]")
	}
	metaW := lipgloss.Width(metaRendered)
	if width <= 0 {
		return prefix + idStyle.Render(fullLabel) + "  " + metaRendered
	}
	avail := width - 2 - 1 - metaW
	if avail <= 0 {
		return truncateStyled(prefix+metaRendered, width)
	}
	labelShown := fullLabel
	if lipgloss.Width(labelShown) > avail {
		if avail == 1 {
			labelShown = ansi.Truncate(labelShown, avail, "")
		} else {
			labelShown = ansi.Truncate(labelShown, avail, "…")
		}
	}
	left := idStyle.Render(labelShown)
	leftW := lipgloss.Width(labelShown)
	gap := width - 2 - leftW - metaW
	if gap < 1 {
		gap = 1
	}
	return prefix + left + strings.Repeat(" ", gap) + metaRendered
}

// formatEstimatedTokens renders an estimated token count compactly with one
// decimal place: "850" below 1000, "30.9k" at or above 1000 (e.g. 30900).
func formatEstimatedTokens(n int) string {
	if n < 1000 {
		if n < 0 {
			n = 0
		}
		return fmt.Sprintf("%d", n)
	}
	return fmt.Sprintf("%.1fk", float64(n)/1000)
}

// manageUserLabel joins the user digits, optional " (<Name>)", and the
// optional sub-label (e.g. "@DM" or "@<Group>") into one plain row label.
// Empty parts are omitted, so unnamed users render exactly as before.
func manageUserLabel(primary, nameLabel, sublabel string) string {
	label := primary + nameLabel
	if sublabel != "" {
		label += " " + sublabel
	}
	return label
}

// renderManageGroupRow renders one selectable group row with its sanitized
// name, a dim 4-digit JID suffix, and an unlocked/locked badge right-aligned
// to width, truncating only the name so the suffix and badge stay visible.
func (m Model) renderManageGroupRow(item ManageGroupItem, selected, activeCol bool, width int) string {
	name := sanitizeText(item.Name)
	if name == "" {
		name = sanitizeText(item.JID)
	}
	if name == "" {
		name = "group"
	}
	var badge string
	if item.Unlocked {
		badge = lipgloss.NewStyle().Foreground(cEmerald).Render("● open")
	} else {
		badge = lipgloss.NewStyle().Foreground(cMuted).Render("○ locked")
	}
	badgeW := lipgloss.Width(badge)
	nameStyle := lipgloss.NewStyle().Foreground(cText)
	var prefix string
	if selected && activeCol {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		nameStyle = lipgloss.NewStyle().Foreground(cBright)
	} else if selected {
		prefix = lipgloss.NewStyle().Foreground(cDim).Render("· ")
	} else {
		prefix = "  "
	}
	suffix := ""
	if last := manageLastFour(item.JID); last != "" {
		suffix = " #" + last
	}
	if width <= 0 {
		line := prefix + nameStyle.Render(name)
		if suffix != "" {
			line += lipgloss.NewStyle().Foreground(cDim).Render(suffix)
		}
		return line + " " + badge
	}
	avail := width - 2 - 1 - badgeW
	if avail <= 0 {
		return truncateStyled(prefix+badge, width)
	}
	nameShown := name
	suffixShown := suffix
	if suffixW := lipgloss.Width(suffixShown); suffixShown != "" && avail > suffixW {
		nameAvail := avail - suffixW
		if lipgloss.Width(nameShown) > nameAvail {
			if nameAvail == 1 {
				nameShown = ansi.Truncate(nameShown, nameAvail, "")
			} else {
				nameShown = ansi.Truncate(nameShown, nameAvail, "…")
			}
		}
	} else {
		suffixShown = ""
		if lipgloss.Width(nameShown) > avail {
			nameShown = ansi.Truncate(nameShown, avail, "…")
		}
	}
	leftW := lipgloss.Width(nameShown) + lipgloss.Width(suffixShown)
	gap := width - 2 - leftW - badgeW
	if gap < 1 {
		gap = 1
	}
	line := prefix + nameStyle.Render(nameShown)
	if suffixShown != "" {
		line += lipgloss.NewStyle().Foreground(cDim).Render(suffixShown)
	}
	return line + strings.Repeat(" ", gap) + badge
}
