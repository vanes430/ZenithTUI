package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// GitHub Dark Default palette.
var (
	cBg         = lipgloss.Color("#0d1117")
	cSurface    = lipgloss.Color("#161b22")
	cPillBg     = lipgloss.Color("#21262d")
	cBorder     = lipgloss.Color("#30363d")
	cBorderDash = lipgloss.Color("#8957e5")
	cDim        = lipgloss.Color("#6e7681")
	cText       = lipgloss.Color("#c9d1d9")
	cBright     = lipgloss.Color("#e6edf3")
	cIndigo     = lipgloss.Color("#58a6ff")
	cViolet     = lipgloss.Color("#bc8cff")
	cGold       = lipgloss.Color("#d29922")
	cCyan       = lipgloss.Color("#58a6ff")
	cEmerald    = lipgloss.Color("#3fb950")
	cAmber      = lipgloss.Color("#d29922")
	cRose       = lipgloss.Color("#f85149")
	cMuted      = lipgloss.Color("#8b949e")

	// Manage tab green palette.
	cManage      = lipgloss.Color("#3fb950")
	cManageMuted = lipgloss.Color("#2d6a3e")

	// Prompts tab GitHub-blue palette.
	cPrompts      = lipgloss.Color("#58a6ff")
	cPromptsMuted = lipgloss.Color("#2d4f7c")

	levelConsole = lipgloss.NewStyle().Foreground(cCyan).Bold(true)
	levelAI      = lipgloss.NewStyle().Foreground(cEmerald).Bold(true)
	levelWA      = lipgloss.NewStyle().Foreground(cAmber).Bold(true)
	levelWarn    = lipgloss.NewStyle().Foreground(cAmber).Bold(true)
	levelError   = lipgloss.NewStyle().Foreground(cRose).Bold(true)
	levelInfo    = lipgloss.NewStyle().Foreground(cIndigo).Bold(true)

	// Chat message styling: blue sender and bright message text so chats pop
	// out of the [DBG] log stream. Blocked/skipped incoming messages use a
	// muted sender and dim body.
	inSenderStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("#58a6ff")).Bold(true)
	inMsgStyle           = lipgloss.NewStyle().Foreground(cBright).Bold(true)
	inBlockedSenderStyle = lipgloss.NewStyle().Foreground(cMuted)
	inBlockedMsgStyle    = lipgloss.NewStyle().Foreground(cDim)

	msgConsole = lipgloss.NewStyle().Foreground(cCyan).Underline(true)
	msgDim     = lipgloss.NewStyle().Foreground(cMuted)

	kvLabel = lipgloss.NewStyle().Foreground(cMuted)
	kvValue = lipgloss.NewStyle().Foreground(cBright)

	sectionHeader = lipgloss.NewStyle().
			Foreground(cViolet).
			Bold(true)

	dimHint = lipgloss.NewStyle().Foreground(cDim)

	clickHereStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(cBg).
			Background(cIndigo)

	promptStyle = lipgloss.NewStyle().Foreground(cCyan).Bold(true)
	inputText   = lipgloss.NewStyle().Foreground(cBright)
)

// renderPill renders a rounded capsule pill using Powerline/Nerd Font
// half-circle caps around a colored body with a crisp black outer edge.
func renderPill(bg, fg color.Color, bold bool, text string) string {
	edge := lipgloss.Color("#000000")
	left := lipgloss.NewStyle().Foreground(bg).Background(edge).Render("\ue0b6")
	body := lipgloss.NewStyle().Background(bg).Foreground(fg).Bold(bold).Render(text)
	right := lipgloss.NewStyle().Foreground(bg).Background(edge).Render("\ue0b4")
	return left + body + right
}

// renderPillWidth renders a capsule pill whose total visual width is exactly
// totalW: a left cap, a centered body of width max(1, totalW-2), and a right
// cap with a crisp black outer edge.
func renderPillWidth(bg, fg color.Color, bold bool, text string, totalW int) string {
	edge := lipgloss.Color("#000000")
	left := lipgloss.NewStyle().Foreground(bg).Background(edge).Render("\ue0b6")
	right := lipgloss.NewStyle().Foreground(bg).Background(edge).Render("\ue0b4")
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
