package tui

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// buttonTexts are the unstyled pill labels shown in the 2x2 Actions grid
// while connected, in row-major order: Restart | Quit, Reconnect | Disconnect.
var buttonTexts = []string{"↻ Restart", "⏻ Quit", "⚡ Reconnect", "⏻ Disconnect"}

// connectButtonTexts are used while disconnected so the third action reads
// Connect instead of Reconnect.
var connectButtonTexts = []string{"↻ Restart", "⏻ Quit", "⚡ Connect", "⏻ Disconnect"}

// compactButtonTexts are used when the Actions panel is too narrow for the
// full labels, keeping the 2x2 grid intact.
var compactButtonTexts = []string{"↻ Rst", "⏻ Quit", "⚡ Rec", "⏻ Disc"}

// connectCompactButtonTexts are the compact labels shown while disconnected.
var connectCompactButtonTexts = []string{"↻ Rst", "⏻ Quit", "⚡ Con", "⏻ Disc"}

// pillColor describes the colors and weight of a capsule pill.
type pillColor struct {
	bg, fg color.Color
	bold   bool
}

// buttonColors returns the capsule palette entries for each action.
// All buttons use the calm muted dark pill surface with semantic colored
// text: Restart amber, Quit rose, Reconnect indigo, and Disconnect rose
// when connected or dim when disconnected.
func buttonColors(connected bool) []pillColor {
	disconnect := pillColor{bg: cPillBg, fg: cDim, bold: false}
	if connected {
		disconnect = pillColor{bg: cPillBg, fg: cRose, bold: false}
	}
	return []pillColor{
		{bg: cPillBg, fg: cAmber, bold: false},
		{bg: cPillBg, fg: cRose, bold: false},
		{bg: cPillBg, fg: cIndigo, bold: false},
		disconnect,
	}
}

// buttonHits recomputes the rendered positions of the action buttons so
// mouse clicks can hit-test the exact same cells renderButtons draws.
// Widths are measured with lipgloss.Width so ANSI escape sequences never
// skew the hit boxes.
func (m Model) buttonHits() []btnHit {
	_, _, leftW, rightW, bottomH, mainH := m.layoutDims()
	if rightW == 0 || bottomH == 0 {
		return nil
	}
	// Panel border + two button rows.
	iw := rightW - 2
	if iw <= 2 {
		return nil
	}
	y := tabH + mainH + 1 // tab bar + mainH + first inner row of Actions panel
	return layoutButtons(leftW+1, y, iw, m.status == StatusConnected).hits
}

// buttonLayout is the rendered 2x2 action grid and the hit box of each label.
type buttonLayout struct {
	lines []string
	hits  []btnHit
}

// layoutButtons renders the 2x2 action button grid for an inner width iw at
// (x,y): Restart | Quit on the first row, Reconnect (or Connect) | Disconnect
// on the second. Both columns share the same width, colW = (contentW - gap) / 2,
// where contentW is iw minus a 1-cell margin on each side and gap is 2 for
// even contentW and 1 for odd contentW so the grid fills contentW exactly.
// The inner margin keeps the pills strictly inside the panel's vertical
// borders. It prefers the full labels, falls back to compact labels, and
// finally truncates labels when even those do not fit. All widths are
// measured with lipgloss.Width so hit boxes match the rendered cells exactly.
func layoutButtons(x, y, iw int, connected bool) buttonLayout {
	// Leave a 1-cell inner margin on both sides so the grid occupies
	// [x+1, x+iw-2] — strictly inside the panel's vertical borders.
	const margin = 1
	contentX := x + margin
	contentW := iw - 2*margin
	if contentW <= 2 {
		return buttonLayout{}
	}
	colors := buttonColors(connected)
	fullLabels := buttonTexts
	compactLabels := compactButtonTexts
	if !connected {
		fullLabels = connectButtonTexts
		compactLabels = connectCompactButtonTexts
	}
	gap := 2
	if contentW%2 != 0 {
		gap = 1
	}
	colW := (contentW - gap) / 2
	if colW <= 2 {
		return buttonLayout{}
	}
	labels := fullLabels
	if !labelsFit(labels, colW) {
		if labelsFit(compactLabels, colW) {
			labels = compactLabels
		} else {
			// Narrow fallback: truncate the full labels to the capsule body
			// width (colW minus the two cap cells).
			truncW := colW - 2
			labels = make([]string, len(fullLabels))
			for i, label := range fullLabels {
				labels[i] = ansi.Truncate(label, truncW, "")
			}
		}
	}
	var lines []string
	var hits []btnHit
	for row := range 2 {
		var sb strings.Builder
		colX := contentX
		for col := range 2 {
			if col > 0 {
				sb.WriteString(strings.Repeat(" ", gap))
				colX += gap
			}
			i := row*2 + col
			c := colors[i]
			rendered := renderPillWidth(c.bg, c.fg, c.bold, labels[i], colW)
			// Never allow a rendered pill to exceed its column width.
			if lipgloss.Width(rendered) > colW {
				rendered = truncateStyled(rendered, colW)
			}
			pw := lipgloss.Width(rendered)
			sb.WriteString(rendered)
			hits = append(hits, btnHit{x: colX, y: y + row, w: pw})
			colX += colW
		}
		lines = append(lines, sb.String())
	}
	return buttonLayout{lines: lines, hits: hits}
}

// labelsFit reports whether every label fits inside the capsule body width
// (colW minus the two cap cells).
func labelsFit(labels []string, colW int) bool {
	bodyW := colW - 2
	if bodyW < 1 {
		return false
	}
	for _, label := range labels {
		if lipgloss.Width(label) > bodyW {
			return false
		}
	}
	return true
}

// activateButton runs an action button (1=restart, 2=quit, 3=reconnect,
// 4=disconnect). Disconnect is a no-op unless WhatsApp is connected.
func (m Model) activateButton(i int) (tea.Model, tea.Cmd) {
	switch i {
	case 1:
		if !m.guardBusyAction("restart") {
			return m, nil
		}
		return m.exitWith(ExitRestart)
	case 2:
		if !m.guardBusyAction("quit") {
			return m, nil
		}
		return m.exitWith(ExitQuit)
	case 3:
		if !m.guardBusyAction("reconnect") {
			return m, nil
		}
		m.doReconnect()
		return m, nil
	case 4:
		if m.status == StatusConnected {
			if !m.guardBusyAction("disconnect") {
				return m, nil
			}
			m.doDisconnect()
		}
		return m, nil
	}
	return m, nil
}

// runCommand executes plain (no-slash) text typed in the console input box.
// Commands are case-insensitive; anything else is logged as a console line.
func (m Model) runCommand() (tea.Model, tea.Cmd) {
	line := strings.TrimSpace(string(m.input))
	m.input = nil
	if line == "" {
		return m, nil
	}
	if n := len(m.cmdHistory); n == 0 || m.cmdHistory[n-1] != line {
		m.cmdHistory = append(m.cmdHistory, line)
		if len(m.cmdHistory) > 50 {
			m.cmdHistory = m.cmdHistory[len(m.cmdHistory)-50:]
		}
	}
	m.cmdHistIdx = -1
	lower := strings.ToLower(line)
	// Disruptive actions may bypass the busy-worker guard with --force/-f.
	action := ""
	force := false
	if parts := strings.Fields(lower); len(parts) == 1 || (len(parts) == 2 && (parts[1] == "--force" || parts[1] == "-f")) {
		switch parts[0] {
		case "restart", "quit", "reconnect", "disconnect":
			action = parts[0]
			force = len(parts) == 2
		}
	}
	switch {
	case lower == "help":
		m.addLog("info", "commands: clear sessions reset <user> reset metrics compact <nomor> reconnect disconnect restart quit  |  click the action buttons to restart/reconnect/disconnect/quit")
	case lower == "sessions":
		if m.onSessions == nil {
			m.addLog("err", "sessions: handler not configured")
			break
		}
		out, err := m.onSessions()
		if err != nil {
			m.addLog("err", "sessions: "+err.Error())
			break
		}
		for _, ln := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if ln != "" {
				m.addLog("info", ln)
			}
		}
	case lower == "reset metrics":
		if m.onResetMetrics == nil {
			m.addLog("err", "reset metrics: handler not configured")
			break
		}
		if err := m.onResetMetrics(); err != nil {
			m.addLog("err", "reset metrics: "+err.Error())
			break
		}
		m.addLog("info", "metrics reset to 0")
	case lower == "reset" || strings.HasPrefix(lower, "reset "):
		target := strings.TrimSpace(line[len("reset"):])
		if target == "" {
			m.addLog("err", "usage: reset <user|all>")
			break
		}
		if m.onReset == nil {
			m.addLog("err", "reset: handler not configured")
			break
		}
		out, err := m.onReset(target)
		if err != nil {
			m.addLog("err", "reset: "+err.Error())
			break
		}
		m.addLog("info", out)
	case lower == "compact" || strings.HasPrefix(lower, "compact "):
		target := strings.TrimSpace(line[len("compact"):])
		if target == "" {
			m.addLog("err", "usage: compact <nomor>")
			break
		}
		if m.onCompact == nil {
			m.addLog("err", "compact: handler not configured")
			break
		}
		fn := m.onCompact
		return m, func() tea.Msg {
			out, err := fn(target)
			return compactResultMsg{target: target, out: out, err: err}
		}
	case lower == "copy":
		for i := len(m.logs) - 1; i >= 0; i-- {
			if isMetaLog(m.logs[i]) {
				continue
			}
			text := m.logs[i].Message
			m.copyNoticeUntil = time.Now().Add(2 * time.Second)
			return m, tea.SetClipboard(text)
		}
	case lower == "clear":
		m.logs = nil
		m.logScroll = 0
		m.logPaused = false
		for id := range m.expandedLogs {
			delete(m.expandedLogs, id)
		}
	case action == "reconnect":
		if force || m.guardBusyAction("reconnect") {
			m.doReconnect()
		}
	case action == "disconnect":
		if force || m.guardBusyAction("disconnect") {
			m.doDisconnect()
		}
	case action == "restart":
		if force || m.guardBusyAction("restart") {
			return m.exitWith(ExitRestart)
		}
	case action == "quit":
		if force || m.guardBusyAction("quit") {
			return m.exitWith(ExitQuit)
		}
	default:
		m.addLog("console", "[console] "+line)
	}
	return m, nil
}

// renderInput draws the bottom-left Console panel with the current input
// or a command hint.
func (m Model) renderInput(g *grid, x, y, w, h int) {
	if h <= 0 {
		return
	}
	ix, iy, iw, ih := g.panelPill(x, y, w, h, "Console", cPillBg, cMuted, false)
	if iw <= 0 || ih <= 0 {
		return
	}
	prompt := promptStyle.Render("❯ ")
	var inputLine string
	if len(m.input) == 0 {
		inputLine = prompt + dimHint.Render("help · clear")
	} else {
		inputLine = prompt + inputText.Render(string(m.input)) +
			lipgloss.NewStyle().Foreground(cIndigo).Render("█")
	}
	g.put(ix, iy, fitStyled(inputLine, iw))
	if ih > 1 {
		g.put(ix, iy+1, fitStyled(dimHint.Render("sessions · compact <user> · reset <user|all>"), iw))
	}
}

// renderButtons draws the bottom-right 2x2 Actions button grid.
func (m Model) renderButtons(g *grid, x, y, w, h int) {
	if h <= 0 {
		return
	}
	ix, iy, iw, ih := g.panelPill(x, y, w, h, "Actions", cPillBg, cMuted, false)
	if iw <= 2 || ih <= 0 {
		return
	}

	// Render the 2x2 pill grid with the same layout buttonHits() uses for
	// hit-testing. Buttons occupy [x+2, x+w-3] (1-cell inner padding), so
	// the Actions box borders at x and x+w-1 are never overwritten.
	layout := layoutButtons(ix, iy, iw, m.status == StatusConnected)
	startX := ix + 1
	maxW := iw - 2
	for i, line := range layout.lines {
		if i >= ih {
			break
		}
		if line != "" {
			g.put(startX, iy+i, truncateStyled(line, maxW))
		}
	}
}
