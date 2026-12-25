package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// runCommand executes plain (no-slash) text typed in the console input box.
// Commands are case-insensitive; anything else is logged as a console line.
func (model Model) runCommand() (tea.Model, tea.Cmd) {
	line := strings.TrimSpace(string(model.input))
	model.input = nil
	if line == "" {
		return model, nil
	}
	if count := len(model.cmdHistory); count == 0 || model.cmdHistory[count-1] != line {
		model.cmdHistory = append(model.cmdHistory, line)
		if len(model.cmdHistory) > 50 {
			model.cmdHistory = model.cmdHistory[len(model.cmdHistory)-50:]
		}
	}
	model.cmdHistIdx = -1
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
		model.addLog("info", "commands: clear sessions reset <user> reset metrics compact <nomor> reconnect disconnect restart quit  |  click the action buttons to restart/reconnect/disconnect/quit")
	case lower == "sessions":
		if model.onSessions == nil {
			model.addLog("err", "sessions: handler not configured")
			break
		}
		out, err := model.onSessions()
		if err != nil {
			model.addLog("err", "sessions: "+err.Error())
			break
		}
		for _, lineText := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if lineText != "" {
				model.addLog("info", lineText)
			}
		}
	case lower == "reset metrics":
		if model.onResetMetrics == nil {
			model.addLog("err", "reset metrics: handler not configured")
			break
		}
		if err := model.onResetMetrics(); err != nil {
			model.addLog("err", "reset metrics: "+err.Error())
			break
		}
		model.addLog("info", "metrics reset to 0")
	case lower == "reset" || strings.HasPrefix(lower, "reset "):
		target := strings.TrimSpace(line[len("reset"):])
		if target == "" {
			model.addLog("err", "usage: reset <user|all>")
			break
		}
		if model.onReset == nil {
			model.addLog("err", "reset: handler not configured")
			break
		}
		out, err := model.onReset(target)
		if err != nil {
			model.addLog("err", "reset: "+err.Error())
			break
		}
		model.addLog("info", out)
	case lower == "compact" || strings.HasPrefix(lower, "compact "):
		target := strings.TrimSpace(line[len("compact"):])
		if target == "" {
			model.addLog("err", "usage: compact <nomor>")
			break
		}
		if model.onCompact == nil {
			model.addLog("err", "compact: handler not configured")
			break
		}
		handler := model.onCompact
		return model, func() tea.Msg {
			out, err := handler(target)
			return compactResultMsg{target: target, out: out, err: err}
		}
	case lower == "copy":
		for i := len(model.logs) - 1; i >= 0; i-- {
			if isMetaLog(model.logs[i]) {
				continue
			}
			text := model.logs[i].Message
			model.copyNoticeUntil = time.Now().Add(2 * time.Second)
			return model, tea.SetClipboard(text)
		}
	case lower == "clear":
		model.logs = nil
		model.logScroll = 0
		model.logPaused = false
		for id := range model.expandedLogs {
			delete(model.expandedLogs, id)
		}
	case action == "reconnect":
		if force || model.guardBusyAction("reconnect") {
			model.doReconnect()
		}
	case action == "disconnect":
		if force || model.guardBusyAction("disconnect") {
			model.doDisconnect()
		}
	case action == "restart":
		if force || model.guardBusyAction("restart") {
			return model.exitWith(ExitRestart)
		}
	case action == "quit":
		if force || model.guardBusyAction("quit") {
			return model.exitWith(ExitQuit)
		}
	default:
		model.addLog("console", "[console] "+line)
	}
	return model, nil
}

// renderInput draws the bottom-left Console panel with the current input
// or a command hint.
func (model Model) renderInput(canvas *grid, x, y, width, height int) {
	if height <= 0 {
		return
	}
	innerX, innerY, innerWidth, innerHeight := canvas.panelPill(x, y, width, height, "Console", cPillBg, cMuted, false)
	if innerWidth <= 0 || innerHeight <= 0 {
		return
	}
	prompt := promptStyle.Render("❯ ")
	var inputLine string
	if len(model.input) == 0 {
		inputLine = prompt + dimHint.Render("help · clear")
	} else {
		inputLine = prompt + inputText.Render(string(model.input)) +
			lipgloss.NewStyle().Foreground(cIndigo).Render("█")
	}
	canvas.put(innerX, innerY, fitStyled(inputLine, innerWidth))
	if innerHeight > 1 {
		canvas.put(innerX, innerY+1, fitStyled(dimHint.Render("sessions · compact <user> · reset <user|all>"), innerWidth))
	}
}
