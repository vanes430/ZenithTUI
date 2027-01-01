package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// buttonHit is the screen rectangle of one rendered action button.
type buttonHit struct {
	x, y, width int
}

// minRightWidth is the narrowest right column that still fits the compact
// action buttons (25 inner cells) and the stats rows without overflow.
const minRightWidth = 27

// footerHeight is the height reserved for the bottom keybinding bar:
// 1 row when the terminal is at least 10 rows tall, otherwise 0.
func (model Model) footerHeight() int {
	height := model.height
	if height <= 0 {
		height = 40
	}
	if height >= 10 {
		return 1
	}
	return 0
}

// contentHeight returns the height available below the tab bar, excluding
// the reserved footer row. Non-Dashboard panels use it so the footer never
// overlaps them and their mouse hit boxes stay aligned with rendering.
func (model Model) contentHeight(height int) int {
	height -= tabHeight + model.footerHeight()
	if height < 0 {
		height = 0
	}
	return height
}

// layoutDims returns the shared dashboard dimensions used by rendering and
// mouse hit-testing: terminal size, split widths, bottom strip height, and
// main panel height below the tab bar. The footer row (when reserved) is
// subtracted here so mainH/bottomH panels never overlap it.
func (model Model) layoutDims() (width, height, leftWidth, rightWidth, bottomHeight, mainHeight int) {
	width = model.width
	if width <= 0 {
		width = 120
	}
	height = model.height
	if height <= 0 {
		height = 40
	}
	leftWidth, rightWidth = splitWidths(width)
	bottomHeight = 5
	mainHeight = height - tabHeight - bottomHeight - model.footerHeight()
	if mainHeight < 4 {
		mainHeight = height - tabHeight - model.footerHeight()
		if mainHeight < 0 {
			mainHeight = 0
		}
		bottomHeight = 0
	}
	return width, height, leftWidth, rightWidth, bottomHeight, mainHeight
}

// splitWidths splits the terminal width into the left Logs panel and the
// right Stats/Actions column (~78%/22%), clamping the right column to
// minRightWidth so stats and all four action buttons fit cleanly.
func splitWidths(width int) (leftWidth, rightWidth int) {
	leftWidth = width * 78 / 100
	rightWidth = width - leftWidth
	if rightWidth >= minRightWidth {
		return leftWidth, rightWidth
	}
	if width <= minRightWidth {
		return width, 0
	}
	return width - minRightWidth, minRightWidth
}

// --- View -------------------------------------------------------------------

// View renders the fullscreen dashboard.
func (model Model) View() tea.View {
	if !model.statsLoaded {
		model.stats = sampleStats()
		model.statsLoaded = true
	}

	width, height, leftWidth, rightWidth, bottomHeight, mainHeight := model.layoutDims()
	canvas := newGrid(width, height)
	canvas.border = cBorder
	model.renderTabBar(canvas)

	if model.activeTab == TabConfig {
		model.renderConfig(canvas, 0, tabHeight, width, model.contentHeight(height))
	} else if model.activeTab == TabManage {
		if model.manageNotes.open {
			model.renderManageNotes(canvas, 0, tabHeight, width, model.contentHeight(height))
		} else {
			model.renderManage(canvas, 0, tabHeight, width, model.contentHeight(height))
		}
	} else if model.activeTab == TabPrompts {
		model.renderPrompts(canvas, 0, tabHeight, width, model.contentHeight(height))
	} else if model.activeTab == TabAIRaw {
		model.renderAIRaw(canvas, 0, tabHeight, width, model.contentHeight(height))
	} else {
		// Top-left: live logs.
		model.renderLogs(canvas, 0, tabHeight, leftWidth, mainHeight)

		if rightWidth > 0 {
			// Top-right: system & bot performance.
			model.renderStats(canvas, leftWidth, tabHeight, rightWidth, mainHeight)
			// Bottom-right: action buttons.
			model.renderButtons(canvas, leftWidth, tabHeight+mainHeight, rightWidth, bottomHeight)
		}
		if bottomHeight > 0 {
			// Bottom-left: console input.
			model.renderInput(canvas, 0, tabHeight+mainHeight, leftWidth, bottomHeight)
		}
	}
	model.renderFooter(canvas)

	view := tea.NewView(canvas.String())
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	if model.activeTab == TabDashboard && bottomHeight > 0 {
		// "❯ " prompt (2 cols) + 1 col border padding + input width.
		cursorX := 3 + lipgloss.Width(string(model.input))
		view.Cursor = tea.NewCursor(cursorX, tabHeight+mainHeight+1)
	}
	return view
}

// tabPill is one rendered browser-style tab and its screen hit box.
type tabPill struct {
	tab      Tab
	rendered string
	hit      buttonHit
}

// layoutTabs computes the rendered Dashboard/Config tabs and their hit boxes.
// Both renderTabBar and mouse handling use this layout.
func (model Model) layoutTabs() []tabPill {
	definitions := []struct {
		tab   Tab
		label string
	}{
		{TabDashboard, "[1] Dashboard"},
		{TabConfig, "[2] Config"},
		{TabManage, "[3] Manage"},
		{TabPrompts, "[4] Prompts"},
		{TabAIRaw, "[5] AI Raw"},
	}
	pills := make([]tabPill, 0, len(definitions))
	x := 1
	for _, definition := range definitions {
		background, foreground, bold := cPillBg, cMuted, false
		if model.activeTab == definition.tab {
			background, foreground, bold = cCyan, cBg, true
		}
		rendered := renderPill(background, foreground, bold, definition.label)
		pillWidth := lipgloss.Width(rendered)
		pills = append(pills, tabPill{
			tab:      definition.tab,
			rendered: rendered,
			hit:      buttonHit{x: x, y: 0, width: pillWidth},
		})
		x += pillWidth + 1
	}
	return pills
}

// statusIndicator returns the clean colored WhatsApp status text for the
// top bar.
func (model Model) statusIndicator() string {
	switch model.status {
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
func (model Model) renderTabBar(canvas *grid) {
	pills := model.layoutTabs()
	tabsEnd := 0
	for _, pill := range pills {
		canvas.put(pill.hit.x, pill.hit.y, pill.rendered)
		if end := pill.hit.x + pill.hit.width; end > tabsEnd {
			tabsEnd = end
		}
	}
	brand := lipgloss.NewStyle().Foreground(cMuted).Bold(true).Render("ZENITH")
	rendered := brand + " " + model.statusIndicator()
	renderedWidth := lipgloss.Width(rendered)
	if renderedWidth <= 0 || canvas.width <= 0 {
		return
	}
	x := canvas.width - renderedWidth
	if x > tabsEnd {
		canvas.put(x, 0, rendered)
	}
}

// footerText returns the subtle keybinding hint for the active tab.
func (model Model) footerText() string {
	switch model.activeTab {
	case TabConfig:
		base := "Alt+1..5 tabs  ·  ↑/↓/Tab field  ·  Ctrl+S save  ·  Alt+C copy  ·  Ctrl+C quit"
		if hint := model.configFocusedFieldHint(); hint != "" {
			return hint + "  ·  " + base
		}
		return base
	case TabManage:
		if model.manageNotes.open {
			return "Group notes  ·  Ctrl+S save  ·  Ctrl+X clear  ·  Esc close  ·  arrows move  ·  PgUp/PgDn scroll"
		}
		if model.manageCol == 1 {
			return "Alt+1..5 tabs  ·  Tab users  ·  ↑/↓ select  ·  Enter/Space lock/unlock  ·  n notes  ·  / search  ·  s sort  ·  o order  ·  r refresh  ·  Ctrl+C quit"
		}
		return "Alt+1..5 tabs  ·  Tab groups  ·  ↑/↓ select  ·  c compact  ·  d delete  ·  / search  ·  s sort  ·  o order  ·  r refresh  ·  Ctrl+C quit"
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
func (model Model) renderFooter(canvas *grid) {
	if model.footerHeight() == 0 || canvas.width <= 0 || canvas.height <= 0 {
		return
	}
	y := canvas.height - 1
	text := lipgloss.NewStyle().Foreground(cText).Background(cPillBg).Render(model.footerText())
	canvas.put(0, y, lipgloss.NewStyle().Background(cPillBg).Width(canvas.width).Render(" "))
	canvas.put(0, y, truncateStyled(text, canvas.width))
}
