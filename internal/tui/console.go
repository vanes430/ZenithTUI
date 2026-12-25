package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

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
