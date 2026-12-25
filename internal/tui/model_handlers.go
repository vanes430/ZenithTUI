package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ExitAction reports how the program should exit after Run() returns.
func (m Model) ExitAction() ExitAction { return m.exitAction }

// Init subscribes to the event channel and starts the 1s stats tick.
func (m Model) Init() tea.Cmd {
	return tea.Batch(WaitForEvent(m.events), tickEvery(time.Second))
}

// Update applies events, key presses, window resizes, and ticks. It never
// blocks on I/O.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case Event:
		m.apply(msg)
		return m, WaitForEvent(m.events)
	case tickMsg:
		m.stats = sampleStats()
		m.stats.startTime = m.startedAt
		m.statsLoaded = true
		return m, tickEvery(time.Second)
	case compactResultMsg:
		if msg.err != nil {
			m.addLog("err", "compact: "+msg.err.Error())
		} else {
			m.addLog("info", msg.out)
		}
		if m.activeTab == TabManage {
			return m, m.startManageRefresh()
		}
		return m, nil
	case manageDataMsg:
		return m.handleManageData(msg)
	case manageToggleMsg:
		return m.handleManageToggle(msg)
	case manageActionResultMsg:
		return m.handleManageAction(msg)
	case configLoadedMsg:
		return m.handleConfigLoaded(msg)
	case configSavedMsg:
		return m.handleConfigSaved(msg)
	case promptsListMsg:
		return m.handlePromptsList(msg)
	case promptFileMsg:
		return m.handlePromptFile(msg)
	case promptSavedMsg:
		return m.handlePromptSaved(msg)
	case aiRawExportedMsg:
		return m.handleAIRawExported(msg)
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		return m, nil
	case tea.PasteMsg:
		return m.handlePaste(msg)
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.MouseClickMsg:
		return m.handleMouseClick(msg)
	case tea.MouseMotionMsg:
		return m.handleMouseMotion(msg)
	case tea.MouseReleaseMsg:
		return m.handleMouse(msg)
	case tea.MouseWheelMsg:
		return m.handleWheel(msg)
	}
	return m, nil
}

// exitWith records the exit action and quits the Bubble Tea program.
func (m Model) exitWith(action ExitAction) (tea.Model, tea.Cmd) {
	m.exitAction = action
	return m, tea.Quit
}

// doReconnect logs and invokes the registered reconnect handler, if any.
func (m *Model) doReconnect() {
	m.addLog("info", "reconnect requested via TUI")
	if m.onReconnect != nil {
		m.onReconnect()
	}
}

// doDisconnect logs and invokes the registered disconnect handler when
// connected.
func (m *Model) doDisconnect() {
	if m.status != StatusConnected {
		return
	}
	m.addLog("info", "disconnect requested via TUI")
	if m.onDisconnect != nil {
		m.onDisconnect()
	}
}

// apply updates the model state from one incoming event.
func (m *Model) apply(ev Event) {
	switch e := ev.(type) {
	case QRCodeEvent:
		m.status = StatusPairing
		m.qrLink = m.qrURL(e.Code)
		m.addLogLink("info", "WhatsApp pairing QR received — Scan QR: [ Click Here ]", m.qrLink)
	case StatusEvent:
		m.status = e.Status
		if e.Status == StatusConnected {
			m.qrLink = ""
		}
		if e.BotNumber != "" {
			m.botNumber = sanitizeText(e.BotNumber)
		}
		if e.Status == StatusDisconnected && strings.EqualFold(e.Detail, "logged out") {
			m.botNumber = ""
		}
		if e.Detail != "" {
			m.statusMsg = sanitizeText(e.Detail)
		}
		m.addLog("info", "WhatsApp "+e.Status.String()+": "+e.Detail)
	case ChatEvent:
		user := sanitizeUser(e.User)
		role := sanitizeText(e.Role)
		content := sanitizeText(e.Content)
		m.sessions = append(m.sessions, ChatEvent{
			User: user, Role: role,
			Content: content, Timestamp: e.Timestamp,
		})
		// Bound the sessions panel to the last 20 turns.
		if len(m.sessions) > 20 {
			m.sessions = m.sessions[len(m.sessions)-20:]
		}
		if strings.EqualFold(role, "user") {
			m.addLog("in", user+": "+content)
		} else if strings.EqualFold(role, "assistant") {
			m.addLog("out", user+": "+content)
		}
	case CacheMetricsEvent:
		m.requests = e.Requests
		m.cachedTokens = e.CachedTokens
		m.promptTokens = e.PromptTokens
		m.completionTokens = e.CompletionTokens
		m.avgTPS = e.AvgTPS
	case LogEvent:
		m.appendLog(e)
	case WorkerStatusEvent:
		m.workerBusy = e.Busy
		m.workerQueued = e.Queued
	case AIRawEvent:
		m.appendAIRawEvent(e)
	}
}

// CacheHitRate returns cumulative cached/prompt tokens as a percentage.
func (m Model) CacheHitRate() float64 {
	if m.promptTokens <= 0 {
		return 0
	}
	return 100 * float64(m.cachedTokens) / float64(m.promptTokens)
}
