package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

// serverActionResultMsg carries the outcome of a Start/Stop Server action.
type serverActionResultMsg struct {
	action string
	err    error
}

// SetServerRunning sets whether the background server is currently attached.
func (model *Model) SetServerRunning(running bool) {
	model.serverRunning = running
}

// SetServerHandlers registers the callbacks used by the Start Server and Stop
// Server action buttons. Both run asynchronously in a tea.Cmd.
func (model *Model) SetServerHandlers(start, stop func() error) {
	model.onStartServer = start
	model.onStopServer = stop
}

// startServerAction handles the Start Server button.
func (model Model) startServerAction() (tea.Model, tea.Cmd) {
	if model.serverBusy {
		return model, nil
	}
	if model.serverRunning {
		model.addLog("info", "background server already running")
		return model, nil
	}
	if model.onStartServer == nil {
		model.addLog("err", "start server: handler not configured")
		return model, nil
	}
	handler := model.onStartServer
	model.serverBusy = true
	model.addLog("info", "starting background server…")
	return model, func() tea.Msg {
		return serverActionResultMsg{action: "start", err: handler()}
	}
}

// stopServerAction handles the Stop Server button.
func (model Model) stopServerAction() (tea.Model, tea.Cmd) {
	if model.serverBusy {
		return model, nil
	}
	if !model.serverRunning {
		model.addLog("info", "background server is not running")
		return model, nil
	}
	if model.onStopServer == nil {
		model.addLog("err", "stop server: handler not configured")
		return model, nil
	}
	if !model.guardBusyAction("stop-server") {
		return model, nil
	}
	handler := model.onStopServer
	model.serverBusy = true
	model.addLog("info", "stopping background server…")
	return model, func() tea.Msg {
		return serverActionResultMsg{action: "stop", err: handler()}
	}
}

// handleServerActionResult applies a completed Start/Stop Server action.
func (model Model) handleServerActionResult(message serverActionResultMsg) (tea.Model, tea.Cmd) {
	model.serverBusy = false
	if message.err != nil {
		model.addLog("err", fmt.Sprintf("%s background server: %v", message.action, message.err))
		return model, nil
	}
	if message.action == "start" {
		model.serverRunning = true
		model.addLog("info", "background server started")
		return model, nil
	}
	model.serverRunning = false
	model.status = StatusDisconnected
	model.statusMsg = "server stopped"
	model.botNumber = ""
	model.qrLink = ""
	model.addLog("info", "background server stopped")
	return model, nil
}
