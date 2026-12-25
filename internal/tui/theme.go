package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// GitHub Dark Default palette, lifted to a balanced readable middle ground.
var (
	cBg           = lipgloss.Color("#0d1117")
	cBlack        = lipgloss.Color("#000000")
	cSurface      = lipgloss.Color("#1b212a")
	cPillBg       = lipgloss.Color("#262c36")
	cActivePillBg = lipgloss.Color("#364152")
	cBorder       = lipgloss.Color("#3d4654")
	cBorderDash   = lipgloss.Color("#3d4654")
	cDim          = lipgloss.Color("#828c99")
	cText         = lipgloss.Color("#dce3ec")
	cBright       = lipgloss.Color("#f2f6fb")
	cIndigo       = lipgloss.Color("#8bb8e8")
	cViolet       = lipgloss.Color("#b59ed1")
	cGold         = lipgloss.Color("#d9b66c")
	cCyan         = lipgloss.Color("#8bb8e8")
	cEmerald      = lipgloss.Color("#7cc98f")
	cAmber        = lipgloss.Color("#d9b66c")
	cRose         = lipgloss.Color("#d9827b")
	cMuted        = lipgloss.Color("#a3aebc")

	// Manage tab green palette.
	cManage      = lipgloss.Color("#7cc98f")
	cManageMuted = lipgloss.Color("#3a5a44")

	// Prompts tab soft-blue palette.
	cPrompts      = lipgloss.Color("#8bb8e8")
	cPromptsMuted = lipgloss.Color("#3d5268")

	levelConsole = lipgloss.NewStyle().Foreground(cCyan)
	levelAI      = lipgloss.NewStyle().Foreground(cEmerald)
	levelWA      = lipgloss.NewStyle().Foreground(cAmber)
	levelWarn    = lipgloss.NewStyle().Foreground(cAmber)
	levelError   = lipgloss.NewStyle().Foreground(cRose)
	levelInfo    = lipgloss.NewStyle().Foreground(cIndigo)

	// Chat message styling: soft-blue sender and calm message text.
	// Blocked/skipped incoming messages use a muted sender and dim body.
	inSenderStyle        = lipgloss.NewStyle().Foreground(cIndigo)
	inMsgStyle           = lipgloss.NewStyle().Foreground(cText)
	inBlockedSenderStyle = lipgloss.NewStyle().Foreground(cMuted)
	inBlockedMsgStyle    = lipgloss.NewStyle().Foreground(cDim)

	msgConsole = lipgloss.NewStyle().Foreground(cCyan).Underline(true)
	msgDim     = lipgloss.NewStyle().Foreground(cMuted)

	kvLabel = lipgloss.NewStyle().Foreground(cMuted)
	kvValue = lipgloss.NewStyle().Foreground(cBright)

	sectionHeader = lipgloss.NewStyle().Foreground(cViolet)

	dimHint = lipgloss.NewStyle().Foreground(cDim)

	clickHereStyle = lipgloss.NewStyle().
			Foreground(cIndigo).
			Underline(true)

	promptStyle = lipgloss.NewStyle().Foreground(cCyan)
	inputText   = lipgloss.NewStyle().Foreground(cText)
)

// renderPill renders a rectangular box badge with crisp black outer separator
// edges on the left and right, without relying on Nerd Font glyphs.
func renderPill(bg, fg color.Color, bold bool, text string) string {
	left := lipgloss.NewStyle().Background(cBlack).Render(" ")
	body := lipgloss.NewStyle().Background(bg).Foreground(fg).Bold(bold).Render(text)
	right := lipgloss.NewStyle().Background(cBlack).Render(" ")
	return left + body + right
}

// renderPillWidth renders a rectangular box badge whose total visual width is
// exactly totalW: a one-cell black left edge, a centered body of width
// max(1, totalW-2), and a one-cell black right edge.
func renderPillWidth(bg, fg color.Color, bold bool, text string, totalW int) string {
	left := lipgloss.NewStyle().Background(cBlack).Render(" ")
	right := lipgloss.NewStyle().Background(cBlack).Render(" ")
	bodyW := totalW - 2
	if bodyW < 1 {
		bodyW = 1
	}
	if lipgloss.Width(text) > bodyW {
		text = ansi.Truncate(text, bodyW, "")
	}
	body := lipgloss.NewStyle().
		Background(bg).
		Foreground(fg).
		Bold(bold).
		Width(bodyW).
		Align(lipgloss.Center).
		Render(text)
	return left + body + right
}

// sectionDivider renders a muted uppercase section title followed by a thin
// horizontal rule that spans the remaining width, e.g. "HOST ─────────".
func sectionDivider(title string, width int) string {
	if width <= 0 {
		return ""
	}
	titleStyle := lipgloss.NewStyle().Foreground(cMuted)
	ruleStyle := lipgloss.NewStyle().Foreground(cBorder)
	t := strings.ToUpper(strings.TrimSpace(title))
	if t == "" {
		return ruleStyle.Render(strings.Repeat("─", width))
	}
	if width == 1 {
		return titleStyle.Render(ansi.Truncate(t, 1, ""))
	}
	if lipgloss.Width(t) > width-1 {
		t = ansi.Truncate(t, width-1, "")
	}
	tw := lipgloss.Width(t)
	ruleW := width - tw - 1
	if ruleW <= 0 {
		return titleStyle.Render(t)
	}
	return titleStyle.Render(t) + " " + ruleStyle.Render(strings.Repeat("─", ruleW))
}

// osc8Link wraps label in an OSC 8 terminal hyperlink to url.
func osc8Link(url, label string) string {
	return "\x1b]8;;" + url + "\x1b\\" + label + "\x1b]8;;\x1b\\"
}

// osc8Target returns the URI of an OSC 8 hyperlink sequence and whether seq
// is an OSC 8 sequence. An empty URI denotes a close sequence.
func osc8Target(seq string) (string, bool) {
	if !strings.HasPrefix(seq, "\x1b]8;") {
		return "", false
	}
	body := strings.TrimPrefix(seq, "\x1b]8;")
	body = strings.TrimSuffix(body, "\x1b\\")
	body = strings.TrimSuffix(body, "\x07")
	_, uri, _ := strings.Cut(body, ";")
	return uri, true
}
