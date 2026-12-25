package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// buttonHit is the screen rectangle of one rendered action button.
type buttonHit struct {
	x, y, w int
}

// minRightWidth is the narrowest right column that still fits the compact
// action buttons (25 inner cells) and the stats rows without overflow.
const minRightWidth = 27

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
	h -= tabHeight + m.footerHeight()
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
	mainH = h - tabHeight - bottomH - m.footerHeight()
	if mainH < 4 {
		mainH = h - tabHeight - m.footerHeight()
		if mainH < 0 {
			mainH = 0
		}
		bottomH = 0
	}
	return w, h, leftW, rightW, bottomH, mainH
}

// splitWidths splits the terminal width into the left Logs panel and the
// right Stats/Actions column (~78%/22%), clamping the right column to
// minRightWidth so stats and all four action buttons fit cleanly.
func splitWidths(w int) (leftW, rightW int) {
	leftW = w * 78 / 100
	rightW = w - leftW
	if rightW >= minRightWidth {
		return leftW, rightW
	}
	if w <= minRightWidth {
		return w, 0
	}
	return w - minRightWidth, minRightWidth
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
		m.renderConfig(g, 0, tabHeight, w, m.contentHeight(h))
	} else if m.activeTab == TabManage {
		m.renderManage(g, 0, tabHeight, w, m.contentHeight(h))
	} else if m.activeTab == TabPrompts {
		m.renderPrompts(g, 0, tabHeight, w, m.contentHeight(h))
	} else if m.activeTab == TabAIRaw {
		m.renderAIRaw(g, 0, tabHeight, w, m.contentHeight(h))
	} else {
		// Top-left: live logs.
		m.renderLogs(g, 0, tabHeight, leftW, mainH)

		if rightW > 0 {
			// Top-right: system & bot performance.
			m.renderStats(g, leftW, tabHeight, rightW, mainH)
			// Bottom-right: action buttons.
			m.renderButtons(g, leftW, tabHeight+mainH, rightW, bottomH)
		}
		if bottomH > 0 {
			// Bottom-left: console input.
			m.renderInput(g, 0, tabHeight+mainH, leftW, bottomH)
		}
	}
	m.renderFooter(g)

	v := tea.NewView(g.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if m.activeTab == TabDashboard && bottomH > 0 {
		// "❯ " prompt (2 cols) + 1 col border padding + input width.
		cursorX := 3 + lipgloss.Width(string(m.input))
		v.Cursor = tea.NewCursor(cursorX, tabHeight+mainH+1)
	}
	return v
}

// tabPill is one rendered browser-style tab and its screen hit box.
type tabPill struct {
	tab      Tab
	rendered string
	hit      buttonHit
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
			hit:      buttonHit{x: x, y: 0, w: pw},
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
