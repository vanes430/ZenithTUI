// Package tui implements the Bubble Tea v2 fullscreen dashboard for zenith-tui.
//
// All external subsystems (WhatsApp, AI) push events through a shared
// channel; the model subscribes via WaitForEvent so Update() never blocks.
package tui

import (
	"fmt"
	"image/color"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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
	promptsSelActive     bool
	promptsSelDragging   bool
	promptsSelAnchorRow  int
	promptsSelAnchorCol  int
	promptsSelEndRow     int
	promptsSelEndCol     int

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

// switchTab activates tab, triggering the same lazy load as clicking its
// tab pill. Switching to the already-active tab is a no-op (as with clicks).
func (m Model) switchTab(tab Tab) (tea.Model, tea.Cmd) {
	if m.activeTab == tab {
		return m, nil
	}
	if !m.guardDiscardUnsaved("switch-tab") {
		return m, nil
	}
	m.activeTab = tab
	m.configRevealSecret = false
	switch tab {
	case TabConfig:
		return m, m.startConfigLoad()
	case TabManage:
		m.manageLoaded = false
		return m, m.startManageRefresh()
	case TabPrompts:
		return m, m.ensurePromptsLoaded()
	}
	return m, nil
}

// tabSwitchKey reports whether msg is a global tab-switch key:
// alt+1/f1..alt+5/f5 select Dashboard/Config/Manage/Prompts/AIRaw. Alt+digit
// is checked via Mod/Code/Text as well as Keystroke()/String(), because
// String() hides the Alt modifier on some Alt+key presses (see isCopyKey).
func tabSwitchKey(msg tea.KeyPressMsg) (Tab, bool) {
	switch msg.Code {
	case tea.KeyF1:
		return TabDashboard, true
	case tea.KeyF2:
		return TabConfig, true
	case tea.KeyF3:
		return TabManage, true
	case tea.KeyF4:
		return TabPrompts, true
	case tea.KeyF5:
		return TabAIRaw, true
	}
	if msg.Mod&tea.ModAlt != 0 && msg.Mod&tea.ModCtrl == 0 {
		code := msg.Code
		if code == 0 && len(msg.Text) == 1 {
			code = rune(msg.Text[0])
		}
		switch code {
		case '1':
			return TabDashboard, true
		case '2':
			return TabConfig, true
		case '3':
			return TabManage, true
		case '4':
			return TabPrompts, true
		case '5':
			return TabAIRaw, true
		}
	}
	for _, s := range []string{msg.Keystroke(), msg.String()} {
		switch s {
		case "alt+1", "f1":
			return TabDashboard, true
		case "alt+2", "f2":
			return TabConfig, true
		case "alt+3", "f3":
			return TabManage, true
		case "alt+4", "f4":
			return TabPrompts, true
		case "alt+5", "f5":
			return TabAIRaw, true
		}
	}
	return TabDashboard, false
}

// handleKey routes key presses to the active tab and the console input.
func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "ctrl+c" {
		if !m.guardBusyAction("quit") {
			return m, nil
		}
		return m.exitWith(ExitQuit)
	}
	if tab, ok := tabSwitchKey(msg); ok {
		return m.switchTab(tab)
	}
	if m.activeTab == TabConfig {
		return m.handleConfigKey(msg)
	}
	if m.activeTab == TabManage {
		return m.handleManageKey(msg)
	}
	if m.activeTab == TabPrompts {
		return m.handlePromptsKey(msg)
	}
	if m.activeTab == TabAIRaw {
		return m.handleAIRawKey(msg)
	}

	// Alt+F cycles the Logs filter (String() hides Alt on letter presses,
	// so check Keystroke()/Mod+Code like isCopyKey).
	if msg.Keystroke() == "alt+f" ||
		(msg.Mod&tea.ModAlt != 0 && msg.Mod&tea.ModCtrl == 0 &&
			(msg.Code == 'f' || msg.Code == 'F' || msg.Text == "f" || msg.Text == "F")) {
		switch m.logFilter {
		case "all":
			m.logFilter = "ai"
		case "ai":
			m.logFilter = "wa"
		case "wa":
			m.logFilter = "err"
		default:
			m.logFilter = "all"
		}
		m.logScroll = 0
		m.logPaused = false
		return m, nil
	}

	// Ctrl+F toggles live Logs search input mode (Keystroke() plus Mod+Code,
	// like the Alt+F filter above).
	isLogSearchKey := msg.Keystroke() == "ctrl+f" ||
		(msg.Mod&tea.ModCtrl != 0 && msg.Mod&tea.ModAlt == 0 &&
			(msg.Code == 'f' || msg.Code == 'F' || msg.Text == "f" || msg.Text == "F"))
	if isLogSearchKey {
		m.logSearching = true
		return m, nil
	}

	// While searching, printable characters edit the query; Enter keeps the
	// filter active, Esc clears it (see below when not searching).
	if m.logSearching {
		switch key {
		case "enter":
			m.logSearching = false
			return m, nil
		case "esc":
			m.logSearch = ""
			m.logSearching = false
			return m, nil
		case "backspace":
			if r := []rune(m.logSearch); len(r) > 0 {
				m.logSearch = string(r[:len(r)-1])
				m.logScroll = 0
				m.logPaused = false
			}
			return m, nil
		}
		if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			text := msg.Text
			if text == "" {
				// Fall back to String() for messages carrying only Code.
				if key == "space" {
					text = " "
				} else if rs := []rune(key); len(rs) == 1 {
					text = key
				}
			}
			var b strings.Builder
			for _, r := range text {
				if !unicode.IsControl(r) {
					b.WriteRune(r)
				}
			}
			if b.Len() > 0 {
				m.logSearch += b.String()
				m.logScroll = 0
				m.logPaused = false
			}
		}
		return m, nil
	}

	switch key {
	case "enter":
		return m.runCommand()
	case "backspace":
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
		return m, nil
	case "esc":
		if m.logSearch != "" {
			m.logSearch = ""
			m.logScroll = 0
			m.logPaused = false
			return m, nil
		}
		m.input = nil
		return m, nil
	case "up":
		if len(m.cmdHistory) > 0 {
			if m.cmdHistIdx == -1 {
				m.cmdDraft = string(m.input)
				m.cmdHistIdx = len(m.cmdHistory) - 1
			} else if m.cmdHistIdx > len(m.cmdHistory)-1 {
				m.cmdHistIdx = len(m.cmdHistory) - 1
			} else if m.cmdHistIdx > 0 {
				m.cmdHistIdx--
			}
			m.input = []rune(m.cmdHistory[m.cmdHistIdx])
		}
		return m, nil
	case "down":
		if m.cmdHistIdx != -1 {
			m.cmdHistIdx++
			if m.cmdHistIdx >= len(m.cmdHistory) || m.cmdHistIdx < 0 {
				m.cmdHistIdx = -1
				m.input = []rune(m.cmdDraft)
			} else {
				m.input = []rune(m.cmdHistory[m.cmdHistIdx])
			}
		}
		return m, nil
	case "pgup":
		m.logScroll = clampInt(m.logScroll+m.logPageStep(), 0, m.logScrollLimit())
		if m.logScroll > 0 {
			m.logPaused = true
		}
		return m, nil
	case "pgdown":
		m.logScroll = clampInt(m.logScroll-m.logPageStep(), 0, m.logScrollLimit())
		if m.logScroll == 0 {
			m.logPaused = false
		}
		return m, nil
	}

	// Printable text goes to the console input.
	switch key {
	case "space":
		m.input = append(m.input, ' ')
	case "":
	default:
		if !strings.Contains(key, "+") {
			m.input = append(m.input, []rune(key)...)
		}
	}
	return m, nil
}

// handlePaste routes bracketed-paste text to the active tab: the focused
// Config field, the Prompts editor cursor, or the Dashboard console input.
func (m Model) handlePaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	switch m.activeTab {
	case TabConfig:
		return m.handleConfigPaste(msg.Content)
	case TabPrompts:
		return m.handlePromptsPaste(msg.Content)
	case TabManage, TabAIRaw:
		return m, nil
	default:
		flat := flattenPaste(msg.Content)
		if flat == "" {
			return m, nil
		}
		m.input = append(m.input, []rune(flat)...)
		return m, nil
	}
}

// flattenPaste turns pasted text into a single line: ANSI/control runes are
// stripped and every newline (CRLF, CR, or LF) and tab becomes one space.
func flattenPaste(s string) string {
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// isCopyKey reports whether msg is the copy shortcut (alt+c or ctrl+y).
// Keystroke() is used because String() returns the plain text ("c") for
// Alt+letter presses, hiding the modifier. ctrl+c is never matched here:
// it stays the global quit key handled in handleKey.
func isCopyKey(msg tea.KeyPressMsg) bool {
	switch msg.Keystroke() {
	case "alt+c", "ctrl+y":
		return true
	}
	if msg.Mod&tea.ModAlt != 0 && msg.Mod&tea.ModCtrl == 0 {
		if msg.Code == 'c' || msg.Code == 'C' || msg.Text == "c" || msg.Text == "C" {
			return true
		}
	}
	if msg.Mod&tea.ModCtrl != 0 && msg.Mod&tea.ModAlt == 0 {
		if msg.Code == 'y' || msg.Code == 'Y' || msg.Text == "y" || msg.Text == "Y" {
			return true
		}
	}
	return false
}

// handleMouse dispatches mouse releases on the bottom-right 2x2 action
// buttons, the [ ↓ Bottom ] pill, and the expand/collapse badges in the Logs
// panel.
func (m Model) handleMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button == tea.MouseLeft && m.activeTab == TabPrompts && m.promptsSelActive {
		if m.promptsSelDragging {
			selected := m.promptsSelectedText()
			m.promptsSelActive = false
			m.promptsSelDragging = false
			if selected != "" {
				m.promptsStatus = "✓ copied selection"
				m.promptsStatusErr = false
				return m, tea.SetClipboard(selected)
			}
			return m, nil
		}
		m.promptsSelActive = false
	}
	if msg.Button == tea.MouseLeft && m.selActive {
		if m.selDragging {
			selected := m.selectedLogText()
			m.selActive = false
			m.selDragging = false
			if strings.TrimSpace(selected) != "" {
				m.copyNoticeUntil = time.Now().Add(2 * time.Second)
				return m, tea.SetClipboard(selected)
			}
			return m, nil
		}
		m.selActive = false
	}
	if msg.Button == tea.MouseRight {
		switch m.activeTab {
		case TabConfig:
			return m.handleConfigRightClick(msg)
		case TabPrompts:
			return m.handlePromptsRightClick(msg)
		case TabManage:
			return m, nil
		case TabAIRaw:
			return m.handleAIRawRightClick(msg)
		default:
			return m.handleLogRightClick(msg)
		}
	}
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	for _, tab := range m.layoutTabs() {
		if msg.Y == tab.hit.y && msg.X >= tab.hit.x && msg.X < tab.hit.x+tab.hit.w {
			return m.switchTab(tab.tab)
		}
	}
	if m.activeTab == TabConfig {
		return m.handleConfigMouse(msg)
	}
	if m.activeTab == TabManage {
		return m.handleManageMouse(msg)
	}
	if m.activeTab == TabPrompts {
		return m.handlePromptsMouse(msg)
	}
	if m.activeTab == TabAIRaw {
		return m.handleAIRawMouse(msg)
	}
	for i, hit := range m.buttonHits() {
		if msg.X >= hit.x && msg.X < hit.x+hit.w && msg.Y == hit.y {
			return m.activateButton(i + 1)
		}
	}
	for _, pill := range m.logFilterPills() {
		if msg.Y == pill.hit.y && msg.X >= pill.hit.x && msg.X < pill.hit.x+pill.hit.w {
			m.logFilter = pill.key
			m.logScroll = 0
			m.logPaused = false
			return m, nil
		}
	}
	if _, hit, ok := m.logBottomPill(); ok {
		if msg.Y == hit.y && msg.X >= hit.x && msg.X < hit.x+hit.w {
			m.logScroll = 0
			m.logPaused = false
			return m, nil
		}
	}
	lx, ly, lw, lh := m.logPanelBounds()
	if lw >= 3 && lh >= 3 {
		scrollX := lx + lw - 2
		if msg.X == scrollX && msg.Y >= ly+1 && msg.Y <= ly+lh-2 {
			_, ih := m.logInnerSize()
			limit := m.logScrollLimit()
			if ih > 1 {
				rel := clampInt(msg.Y-(ly+1), 0, ih-1)
				m.logScroll = clampInt(limit*(ih-1-rel)/(ih-1), 0, limit)
			} else {
				m.logScroll = 0
			}
			m.logPaused = m.logScroll > 0
			return m, nil
		}
	}
	if lw >= 2 && lh >= 2 {
		layout := m.layoutLogs(lx+1, ly+1, lw-3, lh-2)
		for _, hit := range layout.hits {
			if msg.Y == hit.y && msg.X >= hit.x && msg.X < hit.x+hit.w {
				if m.expandedLogs == nil {
					m.expandedLogs = make(map[int]bool)
				}
				expanding := !m.expandedLogs[hit.id]
				m.expandedLogs[hit.id] = expanding
				if expanding {
					m.logPaused = true
				}
				return m, nil
			}
		}
	}
	return m, nil
}

// handleWheel scrolls the Logs panel with the mouse wheel, clamping to the
// available scrollback.
func (m Model) handleWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.activeTab == TabConfig {
		return m.handleConfigWheel(msg)
	}
	if m.activeTab == TabManage {
		return m.handleManageWheel(msg)
	}
	if m.activeTab == TabPrompts {
		return m.handlePromptsWheel(msg)
	}
	if m.activeTab == TabAIRaw {
		return m.handleAIRawWheel(msg)
	}
	_, ly, _, lh := m.logPanelBounds()
	if msg.Y < ly || msg.Y >= ly+lh {
		return m, nil
	}
	switch msg.Button {
	case tea.MouseWheelUp:
		m.logScroll = clampInt(m.logScroll+3, 0, m.logScrollLimit())
		if m.logScroll > 0 {
			m.logPaused = true
		}
	case tea.MouseWheelDown:
		m.logScroll = clampInt(m.logScroll-3, 0, m.logScrollLimit())
		if m.logScroll == 0 {
			m.logPaused = false
		}
	}
	return m, nil
}

// clampInt clamps v to the inclusive range [lo, hi].
func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// btnHit is the screen rectangle of one rendered action button.
type btnHit struct {
	x, y, w int
}

// minRightW is the narrowest right column that still fits the compact
// action buttons (25 inner cells) and the stats rows without overflow.
const minRightW = 27

// footerHeight is the height reserved for the bottom keybinding bar:
// 1 row when the terminal is at least 10 rows tall, otherwise 0.
func (m Model) footerHeight() int {
	h := m.height
	if h <= 0 {
		h = 40
	}
	if h >= 10 {
		return 1
	}
	return 0
}

// contentHeight returns the height available below the tab bar, excluding
// the reserved footer row. Non-Dashboard panels use it so the footer never
// overlaps them and their mouse hit boxes stay aligned with rendering.
func (m Model) contentHeight(h int) int {
	h -= tabH + m.footerHeight()
	if h < 0 {
		h = 0
	}
	return h
}

// layoutDims returns the shared dashboard dimensions used by rendering and
// mouse hit-testing: terminal size, split widths, bottom strip height, and
// main panel height below the tab bar. The footer row (when reserved) is
// subtracted here so mainH/bottomH panels never overlap it.
func (m Model) layoutDims() (w, h, leftW, rightW, bottomH, mainH int) {
	w = m.width
	if w <= 0 {
		w = 120
	}
	h = m.height
	if h <= 0 {
		h = 40
	}
	leftW, rightW = splitWidths(w)
	bottomH = 4
	mainH = h - tabH - bottomH - m.footerHeight()
	if mainH < 4 {
		mainH = h - tabH - m.footerHeight()
		if mainH < 0 {
			mainH = 0
		}
		bottomH = 0
	}
	return w, h, leftW, rightW, bottomH, mainH
}

// splitWidths splits the terminal width into the left Logs panel and the
// right Stats/Actions column (~78%/22%), clamping the right column to
// minRightW so stats and all four action buttons fit cleanly.
func splitWidths(w int) (leftW, rightW int) {
	leftW = w * 78 / 100
	rightW = w - leftW
	if rightW >= minRightW {
		return leftW, rightW
	}
	if w <= minRightW {
		return w, 0
	}
	return w - minRightW, minRightW
}

// exitWith records the exit action and quits the Bubble Tea program.
func (m Model) exitWith(action ExitAction) (tea.Model, tea.Cmd) {
	m.exitAction = action
	return m, tea.Quit
}

// guardBusyAction reports whether a disruptive action may proceed now.
// While workers are busy it defers the first attempt, logging a warning and
// allowing the same action to force through when triggered again within 5s.
func (m *Model) guardBusyAction(action string) bool {
	if m.workerBusy == 0 && m.workerQueued == 0 {
		m.pendingConfirmAction = ""
		return true
	}
	if m.pendingConfirmAction == action && time.Now().Before(m.pendingConfirmUntil) {
		m.pendingConfirmAction = ""
		return true
	}
	m.pendingConfirmAction = action
	m.pendingConfirmUntil = time.Now().Add(5 * time.Second)
	m.addLog("warn", fmt.Sprintf("⚠ %d worker(s) busy (%d queued) — trigger %s again within 5s to force", m.workerBusy, m.workerQueued, action))
	return false
}

// guardDiscardUnsaved reports whether an action that would discard unsaved
// Config or Prompts edits may proceed now. When the active tab is dirty it
// defers the first attempt with a warning status on that tab, allowing the
// same action to force through when triggered again within 5s (mirroring
// guardBusyAction).
func (m *Model) guardDiscardUnsaved(action string) bool {
	dirty := (m.activeTab == TabConfig && m.configDirty) ||
		(m.activeTab == TabPrompts && m.promptsDirty)
	if !dirty {
		return true
	}
	if m.pendingConfirmAction == action && time.Now().Before(m.pendingConfirmUntil) {
		m.pendingConfirmAction = ""
		return true
	}
	m.pendingConfirmAction = action
	m.pendingConfirmUntil = time.Now().Add(5 * time.Second)
	if m.activeTab == TabConfig {
		m.configStatus = "⚠ Unsaved changes — repeat within 5s to discard"
		m.configStatusErr = true
	} else {
		m.promptsStatus = "⚠ Unsaved changes — repeat within 5s to discard"
		m.promptsStatusErr = true
	}
	return false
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

// addLog appends a log entry without an OSC 8 link.
func (m *Model) addLog(level, message string) {
	m.addLogLink(level, message, "")
}

// addLogLink appends a log entry with an optional OSC 8 link and keeps the
// bounded log window and paused scroll offset consistent.
func (m *Model) addLogLink(level, message, link string) {
	m.appendLog(LogEvent{
		Level:   level,
		Message: message,
		At:      time.Now(),
		Link:    link,
	})
}

// logCoalescible reports whether consecutive duplicates at level collapse
// into one entry. Chat levels (in/out/in_blocked) are exempt so repeated
// user messages like "ok" still show separately.
func logCoalescible(level string) bool {
	switch strings.ToLower(level) {
	case "in", "out", "in_blocked":
		return false
	default:
		return true
	}
}

// appendLog sanitizes e and appends it to the bounded log feed, coalescing
// consecutive entries with the same Level and Message: instead of a new
// row, the last entry's Repeat is incremented (x2, x3, …), its At (and
// Link, when present) is refreshed, and no new ID is consumed. A different
// Level or Message starts a fresh entry, resetting the count.
func (m *Model) appendLog(entry LogEvent) {
	entry.Level = sanitizeText(entry.Level)
	entry.Message = sanitizeText(entry.Message)
	if entry.At.IsZero() {
		entry.At = time.Now()
	}
	if logCoalescible(entry.Level) && len(m.logs) > 0 {
		last := &m.logs[len(m.logs)-1]
		if last.Level == entry.Level && last.Message == entry.Message {
			before := 0
			var iw int
			if m.logPaused && m.expandedLogs[last.ID] {
				if w, _ := m.logInnerSize(); w > 0 {
					iw = w
					lines, _, _ := m.expandedLogLayout(*last, iw)
					before = len(lines)
				}
			}
			if last.Repeat < 2 {
				last.Repeat = 2
			} else {
				last.Repeat++
			}
			last.At = entry.At
			if entry.Link != "" {
				last.Link = entry.Link
			}
			// Collapsed entries stay one visual line; only an expanded
			// entry whose suffix wraps onto a new line moves the scroll.
			if before > 0 && m.logVisible(*last) {
				lines, _, _ := m.expandedLogLayout(*last, iw)
				if len(lines) > before {
					m.logScroll += len(lines) - before
				}
			}
			return
		}
	}
	entry.ID = m.nextLogID
	m.nextLogID++
	entry.Repeat = 0
	m.logs = append(m.logs, entry)
	if m.logPaused && m.logVisible(entry) {
		if iw, _ := m.logInnerSize(); iw > 0 {
			added := 1
			if m.expandedLogs[entry.ID] {
				lines, _, _ := m.expandedLogLayout(entry, iw)
				added = len(lines)
			}
			m.logScroll += added
		}
	}
	if len(m.logs) > m.maxLogs {
		drop := len(m.logs) - m.maxLogs
		for _, l := range m.logs[:drop] {
			delete(m.expandedLogs, l.ID)
		}
		m.logs = m.logs[drop:]
	}
}

// CacheHitRate returns cumulative cached/prompt tokens as a percentage.
func (m Model) CacheHitRate() float64 {
	if m.promptTokens <= 0 {
		return 0
	}
	return 100 * float64(m.cachedTokens) / float64(m.promptTokens)
}

// --- View -------------------------------------------------------------------

// View renders the fullscreen dashboard.
func (m Model) View() tea.View {
	if !m.statsLoaded {
		m.stats = sampleStats()
		m.statsLoaded = true
	}

	w, h, leftW, rightW, bottomH, mainH := m.layoutDims()
	g := newGrid(w, h)
	g.border = cBorder
	m.renderTabBar(g)

	if m.activeTab == TabConfig {
		m.renderConfig(g, 0, tabH, w, m.contentHeight(h))
	} else if m.activeTab == TabManage {
		m.renderManage(g, 0, tabH, w, m.contentHeight(h))
	} else if m.activeTab == TabPrompts {
		m.renderPrompts(g, 0, tabH, w, m.contentHeight(h))
	} else if m.activeTab == TabAIRaw {
		m.renderAIRaw(g, 0, tabH, w, m.contentHeight(h))
	} else {
		// Top-left: live logs.
		m.renderLogs(g, 0, tabH, leftW, mainH)

		if rightW > 0 {
			// Top-right: system & bot performance.
			m.renderStats(g, leftW, tabH, rightW, mainH)
			// Bottom-right: action buttons.
			m.renderButtons(g, leftW, tabH+mainH, rightW, bottomH)
		}
		if bottomH > 0 {
			// Bottom-left: console input.
			m.renderInput(g, 0, tabH+mainH, leftW, bottomH)
		}
	}
	m.renderFooter(g)

	v := tea.NewView(g.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if m.activeTab == TabDashboard && bottomH > 0 {
		// "❯ " prompt (2 cols) + 1 col border padding + input width.
		cursorX := 3 + lipgloss.Width(string(m.input))
		v.Cursor = tea.NewCursor(cursorX, tabH+mainH+1)
	}
	return v
}

// tabPill is one rendered browser-style tab and its screen hit box.
type tabPill struct {
	tab      Tab
	rendered string
	hit      btnHit
}

// layoutTabs computes the rendered Dashboard/Config tabs and their hit boxes.
// Both renderTabBar and mouse handling use this layout.
func (m Model) layoutTabs() []tabPill {
	defs := []struct {
		tab   Tab
		label string
	}{
		{TabDashboard, "[1] Dashboard"},
		{TabConfig, "[2] Config"},
		{TabManage, "[3] Manage"},
		{TabPrompts, "[4] Prompts"},
		{TabAIRaw, "[5] AI Raw"},
	}
	pills := make([]tabPill, 0, len(defs))
	x := 1
	for _, d := range defs {
		bg, fg, bold := cPillBg, cMuted, false
		if m.activeTab == d.tab {
			bg, fg, bold = cCyan, cBg, true
		}
		rendered := renderPill(bg, fg, bold, d.label)
		pw := lipgloss.Width(rendered)
		pills = append(pills, tabPill{
			tab:      d.tab,
			rendered: rendered,
			hit:      btnHit{x: x, y: 0, w: pw},
		})
		x += pw + 1
	}
	return pills
}

// statusIndicator returns the clean colored WhatsApp status text for the
// top bar.
func (m Model) statusIndicator() string {
	switch m.status {
	case StatusConnected:
		return lipgloss.NewStyle().Foreground(cEmerald).Render("● CONNECTED")
	case StatusPairing:
		return lipgloss.NewStyle().Foreground(cAmber).Render("◌ PAIRING")
	default:
		return lipgloss.NewStyle().Foreground(cRose).Render("○ DISCONNECTED")
	}
}

// renderTabBar draws the 1-line tab bar at row 0, with the ZENITH brand and
// WhatsApp status indicator right-aligned when there is room after the tabs.
func (m Model) renderTabBar(g *grid) {
	pills := m.layoutTabs()
	tabsEnd := 0
	for _, p := range pills {
		g.put(p.hit.x, p.hit.y, p.rendered)
		if end := p.hit.x + p.hit.w; end > tabsEnd {
			tabsEnd = end
		}
	}
	brand := lipgloss.NewStyle().Foreground(cMuted).Bold(true).Render("ZENITH")
	rendered := brand + " " + m.statusIndicator()
	rw := lipgloss.Width(rendered)
	if rw <= 0 || g.w <= 0 {
		return
	}
	x := g.w - rw
	if x > tabsEnd {
		g.put(x, 0, rendered)
	}
}

// footerText returns the subtle keybinding hint for the active tab.
func (m Model) footerText() string {
	switch m.activeTab {
	case TabConfig:
		base := "Alt+1..5 tabs  ·  ↑/↓/Tab field  ·  Ctrl+S save  ·  Alt+C copy  ·  Ctrl+C quit"
		if hint := m.configFocusedFieldHint(); hint != "" {
			return hint + "  ·  " + base
		}
		return base
	case TabManage:
		if m.manageCol == 1 {
			return "Alt+1..5 tabs  ·  Tab users  ·  ↑/↓ select  ·  Enter/Space lock/unlock  ·  / search  ·  r refresh  ·  Ctrl+C quit"
		}
		return "Alt+1..5 tabs  ·  Tab groups  ·  ↑/↓ select  ·  c compact  ·  d delete  ·  / search  ·  r refresh  ·  Ctrl+C quit"
	case TabPrompts:
		return "Alt+1..5 tabs  ·  Tab file  ·  Ctrl+S save  ·  Alt+C copy  ·  Ctrl+C quit"
	case TabAIRaw:
		return "Alt+1..5 tabs  ·  ↑/↓ select  ·  PgUp/PgDn scroll  ·  f filter  ·  / search  ·  Alt+C copy  ·  e export  ·  c clear  ·  Ctrl+C quit"
	default:
		return "Alt+1..5 tabs  ·  Alt+F filter  ·  Ctrl+F search  ·  PgUp/PgDn scroll  ·  ↑/↓ history  ·  Ctrl+C quit"
	}
}

// renderFooter draws the 1-line keybinding bar on the reserved bottom row.
// Panels are sized to exclude this row (see layoutDims/contentHeight), so
// it never overlaps them.
func (m Model) renderFooter(g *grid) {
	if m.footerHeight() == 0 || g.w <= 0 || g.h <= 0 {
		return
	}
	y := g.h - 1
	text := lipgloss.NewStyle().Foreground(cText).Background(cPillBg).Render(m.footerText())
	g.put(0, y, lipgloss.NewStyle().Background(cPillBg).Width(g.w).Render(" "))
	g.put(0, y, truncateStyled(text, g.w))
}

// --- grid -------------------------------------------------------------------

// gridCell is one terminal cell of styled content: the visible rune plus
// the lipgloss style that produced it. Wide runes occupy a base cell with
// width > 1 followed by continuation cells that are skipped when emitted.
type gridCell struct {
	style lipgloss.Style
	r     rune
	link  string // active OSC 8 open sequence, if any
	width int    // display width of the base rune (0 means normal width 1)
	cont  bool   // continuation cell of a preceding wide rune
}

// grid is a styled-cell canvas used to compose the dashboard panels.
// Cells store runes plus a lipgloss style so ANSI styling survives
// composition; put() parses SGR sequences emitted by lipgloss.
type grid struct {
	w, h   int
	border color.Color
	cells  [][]gridCell
}

// newGrid allocates an empty w-by-h grid filled with blank cells.
func newGrid(w, h int) *grid {
	cells := make([][]gridCell, h)
	for i := range cells {
		cells[i] = make([]gridCell, w)
		for j := range w {
			cells[i][j] = gridCell{r: ' '}
		}
	}
	return &grid{w: w, h: h, border: cBorder, cells: cells}
}

// put writes s starting at (x,y), clipped to the grid. ANSI SGR sequences
// in s update the style applied to subsequent cells; they never advance
// the column.
func (g *grid) put(x, y int, s string) {
	if y < 0 || y >= g.h {
		return
	}
	col := x
	style := lipgloss.NewStyle()
	link := ""
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			// CSI sequence: consume until a final byte in @-~.
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			if j < len(s) {
				if s[j] == 'm' {
					style = styleFromSGR(s[i+2 : j])
				}
				i = j + 1
				continue
			}
			i = j
			continue
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
			// OSC sequence: consume through BEL or ST (ESC \).
			j := i + 2
			for j < len(s) {
				if s[j] == 0x07 {
					j++
					break
				}
				if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			seq := s[i:j]
			if target, ok := osc8Target(seq); ok {
				if target == "" {
					link = ""
				} else {
					link = seq
				}
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		rw := runeWidth(r)
		if col >= g.w {
			return
		}
		if col >= 0 {
			if col+rw > g.w {
				// A wide rune would spill past the grid's right edge.
				return
			}
			// Clear any wide rune cells that overlap the target span.
			for c := col; c < col+rw; c++ {
				cell := g.cells[y][c]
				if cell.cont {
					b := c - 1
					for b >= 0 && g.cells[y][b].cont {
						b--
					}
					if b >= 0 {
						g.cells[y][b] = gridCell{r: ' '}
					}
				} else if cell.width > 1 {
					for k := 1; k < cell.width && c+k < g.w; k++ {
						g.cells[y][c+k] = gridCell{r: ' '}
					}
				}
			}
			g.cells[y][col] = gridCell{style: style, r: r, link: link, width: rw}
			for k := 1; k < rw; k++ {
				g.cells[y][col+k] = gridCell{style: style, cont: true, link: link}
			}
		}
		col += rw
	}
}

// runeWidth returns the terminal cell width of r (at least 1).
func runeWidth(r rune) int {
	w := ansi.StringWidth(string(r))
	if w < 1 {
		return 1
	}
	return w
}

// styleFromSGR converts an SGR parameter list (the text between "ESC[" and
// "m") into a lipgloss style. Only the attributes lipgloss emits are
// handled; unknown parameters are ignored.
func styleFromSGR(params string) lipgloss.Style {
	st := lipgloss.NewStyle()
	if params == "" {
		return st
	}
	fields := strings.Split(params, ";")
	for i := 0; i < len(fields); {
		p := fields[i]
		if p == "" {
			p = "0"
		}
		n := 0
		for _, c := range p {
			if c < '0' || c > '9' {
				n = -1
				break
			}
			n = n*10 + int(c-'0')
		}
		i++
		if n < 0 {
			continue
		}
		switch {
		case n == 0:
			st = lipgloss.NewStyle()
		case n == 1:
			st = st.Bold(true)
		case n == 2:
			st = st.Faint(true)
		case n == 3:
			st = st.Italic(true)
		case n == 4:
			st = st.Underline(true)
		case n == 7:
			st = st.Reverse(true)
		case n == 22:
			st = st.Bold(false).Faint(false)
		case n == 23:
			st = st.Italic(false)
		case n == 24:
			st = st.Underline(false)
		case n == 27:
			st = st.Reverse(false)
		case n == 39:
			st = st.Foreground(lipgloss.NoColor{})
		case n == 49:
			st = st.Background(lipgloss.NoColor{})
		case n >= 30 && n <= 37:
			st = st.Foreground(ansiColor(n - 30))
		case n == 38 || n == 48:
			// Extended color: 38;5;N or 38;2;R;G;B.
			if i < len(fields) && fields[i] == "5" && i+1 < len(fields) {
				idx := atoi(fields[i+1])
				i += 2
				c := ansi.IndexedColor(idx)
				if n == 38 {
					st = st.Foreground(c)
				} else {
					st = st.Background(c)
				}
			} else if i < len(fields) && fields[i] == "2" && i+3 < len(fields) {
				r, g, b := atoi(fields[i+1]), atoi(fields[i+2]), atoi(fields[i+3])
				i += 4
				c := lipgloss.Color(rgbHex(r, g, b))
				if n == 38 {
					st = st.Foreground(c)
				} else {
					st = st.Background(c)
				}
			}
		case n >= 90 && n <= 97:
			st = st.Foreground(ansiBrightColor(n - 90))
		case n >= 100 && n <= 107:
			st = st.Background(ansiBrightColor(n - 100))
		}
	}
	return st
}

// atoi parses a non-negative decimal integer, returning 0 on invalid input.
func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// ansiColor maps the 8 basic ANSI colors to GitHub Dark Default values.
func ansiColor(n int) color.Color {
	switch n {
	case 0:
		return cBg
	case 1:
		return cRose
	case 2:
		return cEmerald
	case 3:
		return cGold
	case 4:
		return cCyan
	case 5:
		return cViolet
	case 6:
		return cCyan
	default:
		return cText
	}
}

// ansiBrightColor maps bright ANSI colors (90-97 / 100-107).
func ansiBrightColor(n int) color.Color {
	switch n {
	case 0:
		return cDim
	case 1:
		return cRose
	case 2:
		return cEmerald
	case 3:
		return cGold
	case 4:
		return cCyan
	case 5:
		return cViolet
	case 6:
		return cCyan
	default:
		return cBright
	}
}

// rgbHex clamps the channels and formats them as a lowercase #rrggbb color.
func rgbHex(r, g, b int) string {
	if r < 0 {
		r = 0
	}
	if r > 255 {
		r = 255
	}
	if g < 0 {
		g = 0
	}
	if g > 255 {
		g = 255
	}
	if b < 0 {
		b = 0
	}
	if b > 255 {
		b = 255
	}
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

// fitStyled pads/truncates an ANSI-styled string to exactly n visible
// columns. Truncation walks runes while skipping escape sequences so ANSI
// codes are never cut mid-sequence; the style is closed before the cut.
func fitStyled(s string, n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	col := 0
	linkOpen := false
	i := 0
	for i < len(s) && col < n {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			// Copy the whole CSI sequence verbatim.
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			if j < len(s) {
				b.WriteString(s[i : j+1])
				i = j + 1
				continue
			}
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
			// Copy the whole OSC sequence verbatim and track OSC 8 links.
			j := i + 2
			for j < len(s) {
				if s[j] == 0x07 {
					j++
					break
				}
				if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			seq := s[i:j]
			b.WriteString(seq)
			if target, ok := osc8Target(seq); ok {
				linkOpen = target != ""
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		// Wide runes occupy multiple columns; stop if they would overflow.
		w := runeWidth(r)
		if col+w > n {
			break
		}
		b.WriteRune(r)
		col += w
	}
	if linkOpen {
		b.WriteString("\x1b]8;;\x1b\\")
	}
	// Close any open style before padding.
	b.WriteString(ansi.ResetStyle)
	// Pad with spaces to reach n columns.
	if col < n {
		b.WriteString(strings.Repeat(" ", n-col))
	}
	return b.String()
}

// truncateStyled truncates an ANSI-styled string to at most n visible
// columns, skipping escape sequences and closing any open style/link.
func truncateStyled(s string, n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	col := 0
	linkOpen := false
	i := 0
	for i < len(s) && col < n {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			if j < len(s) {
				b.WriteString(s[i : j+1])
				i = j + 1
				continue
			}
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
			j := i + 2
			for j < len(s) {
				if s[j] == 0x07 {
					j++
					break
				}
				if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			seq := s[i:j]
			b.WriteString(seq)
			if target, ok := osc8Target(seq); ok {
				linkOpen = target != ""
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		w := runeWidth(r)
		if col+w > n {
			break
		}
		b.WriteRune(r)
		col += w
	}
	if linkOpen {
		b.WriteString("\x1b]8;;\x1b\\")
	}
	b.WriteString(ansi.ResetStyle)
	return b.String()
}

// borderLine renders one horizontal border row (corners + edges) in the
// muted slate color.
func borderLine(left, fill, right string, w int, c color.Color) string {
	if w < 2 {
		return ""
	}
	return lipgloss.NewStyle().Foreground(c).Render(
		left + strings.Repeat(fill, w-2) + right)
}

// panel draws a rounded, subtly-colored bordered box at (x,y,w,h) with a
// centered muted title, then returns the inner content area
// (x+1, y+1, w-2, h-2).
func (g *grid) panel(x, y, w, h int, title string) (ix, iy, iw, ih int) {
	style := lipgloss.NewStyle().Foreground(cMuted)
	return g.panelBox(x, y, w, h, title, false, func(t string) string {
		return style.Render(t)
	})
}

// panelPill draws a bordered box with a solid-colored capsule title offset
// from the left edge, then returns the inner content area (x+1, y+1, w-2, h-2).
func (g *grid) panelPill(x, y, w, h int, title string, bg, fg color.Color, bold bool) (ix, iy, iw, ih int) {
	return g.panelBox(x, y, w, h, title, true, func(t string) string {
		return renderPill(bg, fg, bold, t)
	})
}

// panelBox draws a bordered panel and places its title either centered or
// as a left-offset pill, returning the inner content rectangle.
func (g *grid) panelBox(x, y, w, h int, title string, leftPill bool, renderTitle func(string) string) (ix, iy, iw, ih int) {
	if w < 2 || h < 2 {
		return 0, 0, 0, 0
	}
	// Top border with title.
	g.put(x, y, borderLine("╭", "─", "╮", w, g.border))
	if leftPill {
		offset := 2
		if maxW := w - 1 - offset; maxW > 0 {
			pill := renderTitle(title)
			if lipgloss.Width(pill) > maxW {
				pill = truncateStyled(pill, maxW)
			}
			g.put(x+offset, y, pill)
		}
	} else {
		t := " " + title + " "
		if utf8.RuneCountInString(t) > w-2 {
			r := []rune(t)
			t = string(r[:w-2])
		}
		tx := x + (w-utf8.RuneCountInString(t))/2
		if tx < x+1 {
			tx = x + 1
		}
		if tx+utf8.RuneCountInString(t) <= x+w-1 {
			g.put(tx, y, renderTitle(t))
		}
	}
	// Bottom border.
	if y+h-1 < g.h {
		g.put(x, y+h-1, borderLine("╰", "─", "╯", w, g.border))
	}
	// Vertical borders.
	for dy := 1; dy < h-1; dy++ {
		if y+dy >= g.h {
			break
		}
		g.put(x, y+dy, lipgloss.NewStyle().Foreground(g.border).Render("│"))
		g.put(x+w-1, y+dy, lipgloss.NewStyle().Foreground(g.border).Render("│"))
	}
	return x + 1, y + 1, w - 2, h - 2
}

// String serializes the grid to ANSI text, grouping adjacent cells with
// identical styles and OSC 8 links. Cells with no explicit background
// (lipgloss.NoColor{}) render with no background (transparent / terminal
// default) so the TUI uses the terminal's native background.
func (g *grid) String() string {
	var b strings.Builder
	for y := 0; y < g.h; y++ {
		// Group contiguous cells with equal style/link and render each run.
		var run strings.Builder
		var cur lipgloss.Style
		curSet := false
		curLink := ""
		flush := func() {
			if run.Len() == 0 {
				return
			}
			if curSet {
				b.WriteString(cur.Render(run.String()))
			} else {
				b.WriteString(run.String())
			}
			run.Reset()
		}
		closeLink := func() {
			if curLink != "" {
				b.WriteString("\x1b]8;;\x1b\\")
				curLink = ""
			}
		}
		for x := 0; x < g.w; x++ {
			c := g.cells[y][x]
			if c.cont {
				continue
			}
			style := c.style
			styleChanged := !curSet || style.Render("x") != cur.Render("x")
			linkChanged := c.link != curLink
			if styleChanged || linkChanged {
				flush()
				if linkChanged {
					closeLink()
					if c.link != "" {
						b.WriteString(c.link)
						curLink = c.link
					}
				}
				if styleChanged {
					cur = style
					curSet = true
				}
			}
			run.WriteRune(c.r)
		}
		flush()
		closeLink()
		if y < g.h-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
