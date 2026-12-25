// Package tui implements the Bubble Tea v2 fullscreen dashboard for zenith-tui.
//
// All external subsystems (WhatsApp, AI) push events through a shared
// channel; the model subscribes via WaitForEvent so Update() never blocks.
package tui

import (
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Tab selects the active top-level TUI view.
type Tab int

const (
	TabDashboard Tab = iota
	TabConfig
	TabManage
	TabPrompts
	TabAIRaw
)

// tabH is the height of the browser-style tab bar at row 0.
const tabH = 1

// defaultQRSize is used when config does not set whatsapp.qr_size.
const defaultQRSize = "300x300"

// Model is the Bubble Tea v2 model.
type Model struct {
	maxLogs int

	events EventChannel

	// onReconnect is invoked by the reconnect console command and button.
	onReconnect func()

	// onDisconnect is invoked by the disconnect console command and button.
	onDisconnect func()

	// onSessions returns a formatted session listing for the sessions command.
	onSessions func() (string, error)

	// onReset resets history for a user (or "all") for the reset command.
	onReset func(target string) (string, error)

	// onCompact manually compacts a user's history into memory for the compact command.
	onCompact func(target string) (string, error)

	// onResetMetrics resets the cumulative prompt-cache metrics counters.
	onResetMetrics func() error

	// width/height track the terminal size from WindowSizeMsg.
	width  int
	height int

	// exitAction records how the program should exit; read via ExitAction().
	exitAction ExitAction

	status    Status
	statusMsg string
	botNumber string
	qrLink    string // api.qrserver.com link for the pairing QR
	qrSize    string

	// Console input state.
	input []rune

	// Console command history state. cmdHistIdx is -1 when not browsing.
	cmdHistory []string
	cmdHistIdx int
	cmdDraft   string

	requests         int64
	cachedTokens     int64
	promptTokens     int64
	completionTokens int64
	avgTPS           float64
	workerBusy       int
	workerQueued     int

	// pendingConfirmAction/Until hold a busy-worker confirmation request:
	// a disruptive action (quit/restart/reconnect/disconnect) triggered
	// while workers are busy is deferred until the same action is
	// triggered again before pendingConfirmUntil.
	pendingConfirmAction string
	pendingConfirmUntil  time.Time

	sessions []ChatEvent // most recent last
	logs     []LogEvent  // most recent last, bounded by maxLogs

	nextLogID    int
	expandedLogs map[int]bool

	// logScroll is the number of visual lines scrolled up from the bottom of
	// the Logs panel; 0 pins the view to the latest logs.
	logScroll int

	// logPaused freezes the Logs viewport while new logs arrive. New log
	// lines are compensated by incrementing logScroll so the view does not
	// jump; false means auto-follow the latest logs.
	logPaused bool

	// logFilter selects which log entries the Logs panel shows:
	// "all", "ai", "wa", or "err".
	logFilter string

	// logSearch is the live Logs search query (Ctrl+F); logSearching is true
	// while the query is being typed. The filter stays applied after Enter
	// until Esc clears it.
	logSearch    string
	logSearching bool

	// Mouse drag selection inside the Logs inner text area. Anchor/end are
	// zero-based cells relative to the Logs inner origin (lx+1, ly+1).
	selActive   bool
	selDragging bool
	selAnchorX  int
	selAnchorY  int
	selEndX     int
	selEndY     int

	// copyNoticeUntil is when the temporary "✓ Copied!" pill in the Logs
	// panel header disappears.
	copyNoticeUntil time.Time

	// activeTab selects the Dashboard, Config, Manage, Prompts, or AI Raw view.
	activeTab Tab

	// AI Raw tab state: bounded ring of captured raw AI requests/responses.
	// aiRawFocus indexes filteredAIRawEvents() (oldest first within the
	// filtered view); aiRawScroll scrolls the left list; aiRawDetailScroll
	// scrolls the selected payload. aiRawFilter is the direction filter
	// ("all", "req", or "res"); aiRawSearch is the live search query and
	// aiRawSearching is true while it is being typed.
	aiRawEvents          []AIRawEvent
	aiRawFocus           int
	aiRawScroll          int
	aiRawDetailScroll    int
	aiRawStatus          string
	aiRawStatusErr       bool
	aiRawCopyNoticeUntil time.Time
	aiRawFilter          string
	aiRawSearch          string
	aiRawSearching       bool

	// Prompts tab state. The file list is loaded lazily when the tab is
	// opened; edits are made to promptsLines and written atomically on Save.
	promptsDir        string
	promptsFiles      []string
	promptsLoaded     bool
	promptsFocus      int
	promptsListScroll int
	promptsCurrent    string
	promptsLines      []string
	promptsCursorRow  int
	promptsCursorCol  int
	promptsScroll     int
	promptsHScroll    int
	promptsDirty      bool
	promptsStatus     string
	promptsStatusErr  bool
	promptsErr        string

	// Prompts editor mouse drag selection. Anchor/end are logical
	// (row, rune column) positions in promptsLines; active is set on a left
	// press inside the editor text area and dragging once the pointer
	// moves away from the anchor.
	promptsSelActive    bool
	promptsSelDragging  bool
	promptsSelAnchorRow int
	promptsSelAnchorCol int
	promptsSelEndRow    int
	promptsSelEndCol    int

	// Config tab state. configFields is loaded lazily from configPath when
	// the tab is opened and reloaded via the [ ↻ Reload ] pill.
	configPath         string
	configFields       []configField
	configFocus        int
	configDirty        bool
	configRevealSecret bool
	configStatus       string
	configStatusErr    bool
	configErr          string
	configLoaded       bool
	configScroll       int

	// Manage tab state. manageUsers/manageGroups are loaded lazily when the
	// tab is opened and refreshed by the Refresh button.
	onManageData      func() ([]ManageUserItem, []ManageGroupItem, error)
	onToggleGroup     func(jid string) (bool, error)
	manageUsers       []ManageUserItem
	manageGroups      []ManageGroupItem
	manageUserFocus   int
	manageGroupFocus  int
	manageUserScroll  int
	manageGroupScroll int
	manageCol         int // 0 = Users, 1 = Groups
	manageLoaded      bool
	manageLoading     bool
	manageErr         string
	manageStatus      string
	manageStatusErr   bool
	manageSearch      string // active Manage live filter query
	manageSearching   bool   // true while typing in the Manage search bar

	startedAt time.Time

	stats       hostStats
	statsLoaded bool
}

// NewModel creates the dashboard model. events is the shared channel that
// background goroutines write to; it must be drained by WaitForEvent.
func NewModel(events EventChannel, maxLogs int) Model {
	return Model{
		maxLogs:      maxLogs,
		events:       events,
		status:       StatusDisconnected,
		width:        120,
		height:       40,
		qrSize:       defaultQRSize,
		startedAt:    time.Now(),
		expandedLogs: make(map[int]bool),
		logFilter:    "all",
		aiRawFilter:  "all",
		cmdHistIdx:   -1,
	}
}

// SetReconnectHandler registers the callback invoked by the reconnect
// console command and the reconnect action button.
func (m *Model) SetReconnectHandler(fn func()) {
	m.onReconnect = fn
}

// SetDisconnectHandler registers the callback invoked by the disconnect
// console command and the disconnect action button.
func (m *Model) SetDisconnectHandler(fn func()) {
	m.onDisconnect = fn
}

// SetSessionsHandler registers the callback invoked by the sessions console
// command.
func (m *Model) SetSessionsHandler(fn func() (string, error)) {
	m.onSessions = fn
}

// SetResetHandler registers the callback invoked by the reset console command.
func (m *Model) SetResetHandler(fn func(target string) (string, error)) {
	m.onReset = fn
}

// SetCompactHandler registers the callback invoked by the compact console command.
func (m *Model) SetCompactHandler(fn func(target string) (string, error)) {
	m.onCompact = fn
}

// SetResetMetricsHandler registers the callback invoked by the reset metrics
// console command.
func (m *Model) SetResetMetricsHandler(fn func() error) {
	m.onResetMetrics = fn
}

// SetConfigPath sets the HOCON file displayed in the Config tab.
func (m *Model) SetConfigPath(path string) {
	m.configPath = path
}

// SetQRSize sets the image size (WxH) requested from the QR link service.
// Empty falls back to the default.
func (m *Model) SetQRSize(size string) {
	if size == "" {
		m.qrSize = defaultQRSize
		return
	}
	m.qrSize = size
}

// qrURL builds the clickable QR image link for a WhatsApp pairing payload.
func (m Model) qrURL(code string) string {
	size := m.qrSize
	if size == "" {
		size = defaultQRSize
	}
	return "https://api.qrserver.com/v1/create-qr-code/?size=" +
		size + "&data=" + url.QueryEscape(code)
}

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
