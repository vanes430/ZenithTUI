// Package tui implements the Bubble Tea v2 fullscreen dashboard for zenith-tui.
//
// All external subsystems (WhatsApp, AI) push events through a shared
// channel; the model subscribes via WaitForEvent so Update() never blocks.
package tui

import (
	"net/url"
	"time"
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

// tabHeight is the height of the browser-style tab bar at row 0.
const tabHeight = 1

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

	// onStartServer/onStopServer control the background server process from
	// the Start Server and Stop Server action buttons.
	onStartServer func() error
	onStopServer  func() error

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

	// serverRunning reports whether the background server is attached;
	// serverBusy is true while a Start/Stop Server action is in flight.
	serverRunning bool
	serverBusy    bool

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
	onManageData        func() ([]ManageUserItem, []ManageGroupItem, error)
	onToggleGroup       func(jid string) (bool, error)
	manageUsers         []ManageUserItem
	manageGroups        []ManageGroupItem
	manageUserFocus     int
	manageGroupFocus    int
	manageUserScroll    int
	manageGroupScroll   int
	manageCol           int // 0 = Users, 1 = Groups
	manageLoaded        bool
	manageLoading       bool
	manageErr           string
	manageStatus        string
	manageStatusErr     bool
	manageSearch        string // active Manage live filter query
	manageSearching     bool   // true while typing in the Manage search bar
	manageUserSort      string // Users sort mode (smart/messages/tokens/name/recent)
	manageUserSortDesc  bool   // true when the Users primary sort is descending
	manageGroupSort     string // Groups sort mode (name/status/users)
	manageGroupSortDesc bool   // true when the Groups primary sort is descending
	onManageNotesLoad   func(jid string) (string, error)
	onManageNotesSave   func(jid, content string) error
	onManageNotesClear  func(jid string) error
	manageNotes         manageNotesState

	startedAt time.Time

	stats       hostStats
	statsLoaded bool
}

// NewModel creates the dashboard model. events is the shared channel that
// background goroutines write to; it must be drained by WaitForEvent.
func NewModel(events EventChannel, maxLogs int) Model {
	return Model{
		maxLogs:       maxLogs,
		events:        events,
		status:        StatusDisconnected,
		serverRunning: true,
		width:         120,
		height:        40,
		qrSize:        defaultQRSize,
		startedAt:     time.Now(),
		expandedLogs:  make(map[int]bool),
		logFilter:     "all",
		aiRawFilter:   "all",
		cmdHistIdx:    -1,

		manageUserSort:      manageUserSortSmart,
		manageUserSortDesc:  true,
		manageGroupSort:     manageGroupSortName,
		manageGroupSortDesc: false,
	}
}

// SetReconnectHandler registers the callback invoked by the reconnect
// console command and the reconnect action button.
func (model *Model) SetReconnectHandler(handler func()) {
	model.onReconnect = handler
}

// SetDisconnectHandler registers the callback invoked by the disconnect
// console command and the disconnect action button.
func (model *Model) SetDisconnectHandler(handler func()) {
	model.onDisconnect = handler
}

// SetSessionsHandler registers the callback invoked by the sessions console
// command.
func (model *Model) SetSessionsHandler(handler func() (string, error)) {
	model.onSessions = handler
}

// SetResetHandler registers the callback invoked by the reset console command.
func (model *Model) SetResetHandler(handler func(target string) (string, error)) {
	model.onReset = handler
}

// SetCompactHandler registers the callback invoked by the compact console command.
func (model *Model) SetCompactHandler(handler func(target string) (string, error)) {
	model.onCompact = handler
}

// SetResetMetricsHandler registers the callback invoked by the reset metrics
// console command.
func (model *Model) SetResetMetricsHandler(handler func() error) {
	model.onResetMetrics = handler
}

// SetConfigPath sets the HOCON file displayed in the Config tab.
func (model *Model) SetConfigPath(path string) {
	model.configPath = path
}

// SetQRSize sets the image size (WxH) requested from the QR link service.
// Empty falls back to the default.
func (model *Model) SetQRSize(size string) {
	if size == "" {
		model.qrSize = defaultQRSize
		return
	}
	model.qrSize = size
}

// qrURL builds the clickable QR image link for a WhatsApp pairing payload.
func (model Model) qrURL(code string) string {
	size := model.qrSize
	if size == "" {
		size = defaultQRSize
	}
	return "https://api.qrserver.com/v1/create-qr-code/?size=" +
		size + "&data=" + url.QueryEscape(code)
}
