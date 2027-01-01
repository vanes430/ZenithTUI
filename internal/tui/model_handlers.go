package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ExitAction reports how the program should exit after Run() returns.
func (model Model) ExitAction() ExitAction { return model.exitAction }

// Init subscribes to the event channel and starts the 1s stats tick.
func (model Model) Init() tea.Cmd {
	return tea.Batch(WaitForEvent(model.events), tickEvery(time.Second))
}

// Update applies events, key presses, window resizes, and ticks. It never
// blocks on I/O.
func (model Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case Event:
		model.apply(message)
		return model, WaitForEvent(model.events)
	case tickMsg:
		model.stats = sampleStats()
		model.stats.startTime = model.startedAt
		model.statsLoaded = true
		return model, tickEvery(time.Second)
	case serverActionResultMsg:
		return model.handleServerActionResult(message)
	case compactResultMsg:
		if message.err != nil {
			model.addLog("err", "compact: "+message.err.Error())
		} else {
			model.addLog("info", message.out)
		}
		if model.activeTab == TabManage {
			return model, model.startManageRefresh()
		}
		return model, nil
	case manageDataMsg:
		return model.handleManageData(message)
	case manageToggleMsg:
		return model.handleManageToggle(message)
	case manageActionResultMsg:
		return model.handleManageAction(message)
	case manageNotesLoadedMsg:
		return model.handleManageNotesLoaded(message)
	case manageNotesSavedMsg:
		return model.handleManageNotesSaved(message)
	case manageNotesClearedMsg:
		return model.handleManageNotesCleared(message)
	case configLoadedMsg:
		return model.handleConfigLoaded(message)
	case configSavedMsg:
		return model.handleConfigSaved(message)
	case promptsListMsg:
		return model.handlePromptsList(message)
	case promptFileMsg:
		return model.handlePromptFile(message)
	case promptSavedMsg:
		return model.handlePromptSaved(message)
	case aiRawExportedMsg:
		return model.handleAIRawExported(message)
	case tea.WindowSizeMsg:
		if message.Width > 0 {
			model.width = message.Width
		}
		if message.Height > 0 {
			model.height = message.Height
		}
		return model, nil
	case tea.PasteMsg:
		return model.handlePaste(message)
	case tea.KeyPressMsg:
		return model.handleKey(message)
	case tea.MouseClickMsg:
		return model.handleMouseClick(message)
	case tea.MouseMotionMsg:
		return model.handleMouseMotion(message)
	case tea.MouseReleaseMsg:
		return model.handleMouse(message)
	case tea.MouseWheelMsg:
		return model.handleWheel(message)
	}
	return model, nil
}

// exitWith records the exit action and quits the Bubble Tea program.
func (model Model) exitWith(action ExitAction) (tea.Model, tea.Cmd) {
	model.exitAction = action
	return model, tea.Quit
}

// doReconnect logs and invokes the registered reconnect handler, if any.
func (model *Model) doReconnect() {
	model.addLog("info", "reconnect requested via TUI")
	if model.onReconnect != nil {
		model.onReconnect()
	}
}

// doDisconnect logs and invokes the registered disconnect handler when
// connected.
func (model *Model) doDisconnect() {
	if model.status != StatusConnected {
		return
	}
	model.addLog("info", "disconnect requested via TUI")
	if model.onDisconnect != nil {
		model.onDisconnect()
	}
}

// apply updates the model state from one incoming event.
func (model *Model) apply(event Event) {
	switch typedEvent := event.(type) {
	case QRCodeEvent:
		model.status = StatusPairing
		model.qrLink = model.qrURL(typedEvent.Code)
		model.addLogLink("info", "WhatsApp pairing QR received — Scan QR: [ Click Here ]", model.qrLink)
	case StatusEvent:
		model.status = typedEvent.Status
		if typedEvent.Status == StatusDisconnected && strings.EqualFold(typedEvent.Detail, "backend disconnected") {
			model.serverRunning = false
			model.serverBusy = false
		}
		if typedEvent.Status == StatusConnected {
			model.qrLink = ""
		}
		if typedEvent.BotNumber != "" {
			model.botNumber = sanitizeText(typedEvent.BotNumber)
		}
		if typedEvent.Status == StatusDisconnected && strings.EqualFold(typedEvent.Detail, "logged out") {
			model.botNumber = ""
		}
		if typedEvent.Detail != "" {
			model.statusMsg = sanitizeText(typedEvent.Detail)
		}
		model.addLog("info", "WhatsApp "+typedEvent.Status.String()+": "+typedEvent.Detail)
	case ChatEvent:
		user := sanitizeUser(typedEvent.User)
		role := sanitizeText(typedEvent.Role)
		content := sanitizeText(typedEvent.Content)
		model.sessions = append(model.sessions, ChatEvent{
			User: user, Role: role,
			Content: content, Timestamp: typedEvent.Timestamp,
		})
		// Bound the sessions panel to the last 20 turns.
		if len(model.sessions) > 20 {
			model.sessions = model.sessions[len(model.sessions)-20:]
		}
		if strings.EqualFold(role, "user") {
			model.addLog("in", user+": "+content)
		} else if strings.EqualFold(role, "assistant") {
			model.addLog("out", user+": "+content)
		}
	case CacheMetricsEvent:
		model.requests = typedEvent.Requests
		model.cachedTokens = typedEvent.CachedTokens
		model.promptTokens = typedEvent.PromptTokens
		model.completionTokens = typedEvent.CompletionTokens
		model.avgTPS = typedEvent.AvgTPS
	case LogEvent:
		model.appendLog(typedEvent)
	case WorkerStatusEvent:
		model.workerBusy = typedEvent.Busy
		model.workerQueued = typedEvent.Queued
	case AIRawEvent:
		model.appendAIRawEvent(typedEvent)
	}
}

// CacheHitRate returns cumulative cached/prompt tokens as a percentage.
func (model Model) CacheHitRate() float64 {
	if model.promptTokens <= 0 {
		return 0
	}
	return 100 * float64(model.cachedTokens) / float64(model.promptTokens)
}
