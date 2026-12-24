package tui

import (
	"fmt"
	"image/color"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ManageUserItem is one user row in the Manage tab's Users column.
type ManageUserItem struct {
	UserID    string
	Messages  int
	HasMemory bool
	UpdatedAt string
}

// ManageGroupItem is one group row in the Manage tab's Groups column.
type ManageGroupItem struct {
	JID      string
	Name     string
	Unlocked bool
}

// manageDataMsg carries the async result of a Manage tab refresh.
type manageDataMsg struct {
	users  []ManageUserItem
	groups []ManageGroupItem
	err    error
}

// manageToggleMsg carries the async result of unlocking/locking a group.
type manageToggleMsg struct {
	jid      string
	unlocked bool
	err      error
}

// manageActionResultMsg carries the async result of Compact or Delete.
type manageActionResultMsg struct {
	action string
	user   string
	out    string
	err    error
}

// SetManageDataHandler registers the callback that loads the Users and Groups
// columns for the Manage tab.
func (m *Model) SetManageDataHandler(fn func() ([]ManageUserItem, []ManageGroupItem, error)) {
	m.onManageData = fn
}

// SetToggleGroupHandler registers the callback that toggles a group's
// unlocked state and returns the new state.
func (m *Model) SetToggleGroupHandler(fn func(jid string) (bool, error)) {
	m.onToggleGroup = fn
}

// startManageRefresh launches an async refresh of the Manage tab data.
func (m *Model) startManageRefresh() tea.Cmd {
	if m.onManageData == nil {
		m.manageErr = "manage data handler not configured"
		m.setManageStatus("✗ manage data handler not configured", true)
		return nil
	}
	m.manageLoading = true
	m.manageErr = ""
	fn := m.onManageData
	return func() tea.Msg {
		users, groups, err := fn()
		return manageDataMsg{users: users, groups: groups, err: err}
	}
}

// setManageStatus updates the Manage tab's status pill.
func (m *Model) setManageStatus(msg string, isErr bool) {
	m.manageStatus = msg
	m.manageStatusErr = isErr
}

// handleManageData applies a completed Manage refresh.
func (m Model) handleManageData(msg manageDataMsg) (tea.Model, tea.Cmd) {
	m.manageLoading = false
	if msg.err != nil {
		m.manageErr = msg.err.Error()
		m.setManageStatus("✗ "+msg.err.Error(), true)
		return m, nil
	}
	m.manageUsers = msg.users
	m.manageGroups = msg.groups
	m.manageLoaded = true
	m.manageErr = ""
	m.clampManageState()
	m.setManageStatus(fmt.Sprintf("✓ %d users · %d groups", len(msg.users), len(msg.groups)), false)
	return m, nil
}

// handleManageToggle applies a completed group lock toggle.
func (m Model) handleManageToggle(msg manageToggleMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.setManageStatus("✗ toggle group: "+msg.err.Error(), true)
		return m, nil
	}
	for i := range m.manageGroups {
		if m.manageGroups[i].JID != msg.jid {
			continue
		}
		m.manageGroups[i].Unlocked = msg.unlocked
		name := sanitizeText(m.manageGroups[i].Name)
		if name == "" {
			name = sanitizeText(m.manageGroups[i].JID)
		}
		if msg.unlocked {
			m.setManageStatus("✓ Unlocked "+name, false)
		} else {
			m.setManageStatus("✓ Locked "+name, false)
		}
		break
	}
	return m, nil
}

// handleManageAction applies a completed Compact/Delete and refreshes the lists.
func (m Model) handleManageAction(msg manageActionResultMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.setManageStatus("✗ "+msg.action+" "+sanitizeText(msg.user)+": "+msg.err.Error(), true)
		return m, nil
	}
	m.setManageStatus("✓ "+msg.out, false)
	return m, m.startManageRefresh()
}

// clampManageState keeps selections and scroll offsets within bounds.
func (m *Model) clampManageState() {
	l := m.manageLayout()
	listH := 0
	if l.ok {
		listH = l.listH
	}
	nu, ng := len(m.manageUsers), len(m.manageGroups)
	if nu == 0 {
		m.manageUserFocus = 0
	} else {
		m.manageUserFocus = clampInt(m.manageUserFocus, 0, nu-1)
	}
	if ng == 0 {
		m.manageGroupFocus = 0
	} else {
		m.manageGroupFocus = clampInt(m.manageGroupFocus, 0, ng-1)
	}
	m.manageUserScroll = clampInt(m.manageUserScroll, 0, max(0, nu-listH))
	m.manageGroupScroll = clampInt(m.manageGroupScroll, 0, max(0, ng-listH))
}

// selectedManageUser returns the highlighted user row, if any.
func (m Model) selectedManageUser() (ManageUserItem, bool) {
	if m.manageUserFocus < 0 || m.manageUserFocus >= len(m.manageUsers) {
		return ManageUserItem{}, false
	}
	return m.manageUsers[m.manageUserFocus], true
}

// selectedManageGroup returns the highlighted group row, if any.
func (m Model) selectedManageGroup() (ManageGroupItem, bool) {
	if m.manageGroupFocus < 0 || m.manageGroupFocus >= len(m.manageGroups) {
		return ManageGroupItem{}, false
	}
	return m.manageGroups[m.manageGroupFocus], true
}

// handleManageKey handles navigation keys while the Manage tab is active.
func (m Model) handleManageKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	l := m.manageLayout()
	switch msg.String() {
	case "left":
		m.manageCol = 0
	case "right":
		m.manageCol = 1
	case "tab":
		m.manageCol = 1 - m.manageCol
	case "up":
		m.moveManageFocus(-1)
	case "down":
		m.moveManageFocus(1)
	case "pgup":
		if l.ok {
			step := max(1, l.listH/2)
			if m.manageCol == 0 {
				m.manageUserScroll = clampInt(m.manageUserScroll-step, 0, max(0, len(m.manageUsers)-l.listH))
			} else {
				m.manageGroupScroll = clampInt(m.manageGroupScroll-step, 0, max(0, len(m.manageGroups)-l.listH))
			}
		}
	case "pgdown":
		if l.ok {
			step := max(1, l.listH/2)
			if m.manageCol == 0 {
				m.manageUserScroll = clampInt(m.manageUserScroll+step, 0, max(0, len(m.manageUsers)-l.listH))
			} else {
				m.manageGroupScroll = clampInt(m.manageGroupScroll+step, 0, max(0, len(m.manageGroups)-l.listH))
			}
		}
	}
	return m, nil
}

// moveManageFocus moves the active column's selection and keeps it visible.
func (m *Model) moveManageFocus(delta int) {
	l := m.manageLayout()
	listH := 0
	if l.ok {
		listH = l.listH
	}
	if m.manageCol == 0 {
		n := len(m.manageUsers)
		if n == 0 {
			return
		}
		m.manageUserFocus = clampInt(m.manageUserFocus+delta, 0, n-1)
		m.manageUserScroll = ensureManageVisible(m.manageUserFocus, m.manageUserScroll, listH, n)
		return
	}
	n := len(m.manageGroups)
	if n == 0 {
		return
	}
	m.manageGroupFocus = clampInt(m.manageGroupFocus+delta, 0, n-1)
	m.manageGroupScroll = ensureManageVisible(m.manageGroupFocus, m.manageGroupScroll, listH, n)
}

// ensureManageVisible adjusts scroll so focus stays inside a listH-row window.
func ensureManageVisible(focus, scroll, listH, n int) int {
	if listH <= 0 {
		return scroll
	}
	if focus < scroll {
		scroll = focus
	}
	if focus >= scroll+listH {
		scroll = focus - listH + 1
	}
	return clampInt(scroll, 0, max(0, n-listH))
}

// handleManageMouse handles left clicks on rows and capsule buttons.
func (m Model) handleManageMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	l := m.manageLayout()
	if !l.ok {
		return m, nil
	}
	for _, b := range m.manageButtons(l) {
		if msg.Y == b.hit.y && msg.X >= b.hit.x && msg.X < b.hit.x+b.hit.w {
			return m.activateManageButton(b.action)
		}
	}
	if msg.Y < l.listY || msg.Y >= l.listY+l.listH {
		return m, nil
	}
	row := msg.Y - l.listY
	if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		idx := m.manageUserScroll + row
		if idx >= 0 && idx < len(m.manageUsers) {
			m.manageUserFocus = idx
			m.manageCol = 0
		}
	} else if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		idx := m.manageGroupScroll + row
		if idx >= 0 && idx < len(m.manageGroups) {
			m.manageGroupFocus = idx
			m.manageCol = 1
		}
	}
	return m, nil
}

// handleManageWheel scrolls the hovered column with the mouse wheel.
func (m Model) handleManageWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	l := m.manageLayout()
	if !l.ok {
		return m, nil
	}
	delta := 0
	switch msg.Button {
	case tea.MouseWheelUp:
		delta = -3
	case tea.MouseWheelDown:
		delta = 3
	default:
		return m, nil
	}
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		m.manageGroupScroll = clampInt(m.manageGroupScroll+delta, 0, max(0, len(m.manageGroups)-l.listH))
	} else if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		m.manageUserScroll = clampInt(m.manageUserScroll+delta, 0, max(0, len(m.manageUsers)-l.listH))
	}
	return m, nil
}

// activateManageButton runs one Manage tab capsule button.
func (m Model) activateManageButton(action string) (tea.Model, tea.Cmd) {
	switch action {
	case "refresh":
		return m, m.startManageRefresh()
	case "compact":
		user, ok := m.selectedManageUser()
		if !ok {
			m.setManageStatus("✗ no user selected", true)
			return m, nil
		}
		if m.onCompact == nil {
			m.setManageStatus("✗ compact handler not configured", true)
			return m, nil
		}
		fn := m.onCompact
		id := user.UserID
		m.setManageStatus("… compacting "+sanitizeText(id), false)
		return m, func() tea.Msg {
			out, err := fn(id)
			return manageActionResultMsg{action: "compact", user: id, out: out, err: err}
		}
	case "delete":
		user, ok := m.selectedManageUser()
		if !ok {
			m.setManageStatus("✗ no user selected", true)
			return m, nil
		}
		if m.onReset == nil {
			m.setManageStatus("✗ delete handler not configured", true)
			return m, nil
		}
		fn := m.onReset
		id := user.UserID
		m.setManageStatus("… deleting "+sanitizeText(id), false)
		return m, func() tea.Msg {
			out, err := fn(id)
			return manageActionResultMsg{action: "delete", user: id, out: out, err: err}
		}
	case "toggle":
		group, ok := m.selectedManageGroup()
		if !ok {
			m.setManageStatus("✗ no group selected", true)
			return m, nil
		}
		if m.onToggleGroup == nil {
			m.setManageStatus("✗ toggle handler not configured", true)
			return m, nil
		}
		fn := m.onToggleGroup
		jid := group.JID
		m.setManageStatus("… updating group", false)
		return m, func() tea.Msg {
			unlocked, err := fn(jid)
			return manageToggleMsg{jid: jid, unlocked: unlocked, err: err}
		}
	}
	return m, nil
}

// manageGeometry holds the shared layout geometry for rendering, keys, and
// mouse hit-testing.
type manageGeometry struct {
	ok                 bool
	x, y, w, h         int // outer panel
	ix, iy, iw, ih     int // inner panel
	leftX, leftW       int
	rightX, rightW     int
	listY, listH, btnY int
}

// managePanelBounds returns the outer rectangle of the Manage panel.
func (m Model) managePanelBounds() (x, y, w, h int) {
	w = m.width
	if w <= 0 {
		w = 120
	}
	h = m.height
	if h <= 0 {
		h = 40
	}
	h -= tabH
	if h < 0 {
		h = 0
	}
	return 0, tabH, w, h
}

// manageLayout computes the two-column inner layout and reserves the header
// row, list rows, and bottom button row.
func (m Model) manageLayout() manageGeometry {
	var g manageGeometry
	g.x, g.y, g.w, g.h = m.managePanelBounds()
	if g.w < 5 || g.h < 4 {
		return g
	}
	g.ix, g.iy, g.iw, g.ih = g.x+1, g.y+1, g.w-2, g.h-2
	if g.iw < 5 || g.ih < 2 {
		return g
	}
	g.leftW = (g.iw - 1) / 2
	g.rightW = g.iw - g.leftW - 1
	if g.leftW < 1 || g.rightW < 1 {
		return g
	}
	g.leftX = g.ix
	g.rightX = g.ix + g.leftW + 1
	g.listY = g.iy + 1
	g.btnY = g.iy + g.ih - 1
	g.listH = g.ih - 2
	if g.listH < 0 {
		g.listH = 0
	}
	g.ok = true
	return g
}

// manageButton is one rendered Manage capsule button and its screen hit box.
type manageButton struct {
	action   string
	rendered string
	hit      btnHit
}

// manageButtons returns the capsule buttons at the bottom of both columns,
// using the same geometry as rendering and click hit-testing.
func (m Model) manageButtons(l manageGeometry) []manageButton {
	if !l.ok {
		return nil
	}
	_, hasUser := m.selectedManageUser()
	_, hasGroup := m.selectedManageGroup()

	leftDefs := []struct {
		action  string
		label   string
		bg, fg  color.Color
		enabled bool
	}{
		{"compact", "Compact", cCyan, cBg, hasUser},
		{"delete", "Delete", cRose, cBg, hasUser},
		{"refresh", "Refresh", cManage, cBg, true},
	}
	var buttons []manageButton
	cursor := l.leftX
	for _, d := range leftDefs {
		bg, fg := d.bg, d.fg
		if !d.enabled {
			bg, fg = cPillBg, cDim
		}
		rendered := renderPill(bg, fg, true, d.label)
		pw := lipgloss.Width(rendered)
		if pw > l.leftW || cursor+pw > l.leftX+l.leftW {
			break
		}
		buttons = append(buttons, manageButton{
			action:   d.action,
			rendered: rendered,
			hit:      btnHit{x: cursor, y: l.btnY, w: pw},
		})
		cursor += pw + 1
	}

	toggleLabel := "Unlock"
	toggleBg, toggleFg := color.Color(cManage), color.Color(cBg)
	if hasGroup && m.manageGroups[m.manageGroupFocus].Unlocked {
		toggleLabel = "Lock"
		toggleBg = cAmber
	}
	if !hasGroup {
		toggleBg, toggleFg = cPillBg, cDim
	}
	rendered := renderPill(toggleBg, toggleFg, true, toggleLabel)
	pw := lipgloss.Width(rendered)
	if pw <= l.rightW {
		x := l.rightX + l.rightW - pw
		buttons = append(buttons, manageButton{
			action:   "toggle",
			rendered: rendered,
			hit:      btnHit{x: x, y: l.btnY, w: pw},
		})
	}
	return buttons
}

// renderManage draws the full-screen Manage tab with Users and Groups columns.
func (m Model) renderManage(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}
	g.panelPill(x, y, w, h, "Manage", cManage, cBg, true)
	if m.manageStatus != "" {
		bg := cManage
		if m.manageStatusErr {
			bg = cRose
		}
		pill := renderPill(bg, cBg, true, " "+sanitizeText(m.manageStatus)+" ")
		if maxW := w - 4; maxW > 0 {
			if lipgloss.Width(pill) > maxW {
				pill = truncateStyled(pill, maxW)
			}
			g.put(x+2, y+h-1, pill)
		}
	}

	l := m.manageLayout()
	if !l.ok {
		return
	}
	sepStyle := lipgloss.NewStyle().Foreground(cManage).Faint(true)
	for row := 0; row < l.ih; row++ {
		g.put(l.leftX+l.leftW, l.iy+row, sepStyle.Render("│"))
	}

	userHeader := renderPill(cManage, cBg, true, fmt.Sprintf(" Users · %d ", len(m.manageUsers)))
	g.put(l.leftX, l.iy, truncateStyled(userHeader, l.leftW))
	groupHeader := renderPill(cManage, cBg, true, fmt.Sprintf(" Groups · %d ", len(m.manageGroups)))
	g.put(l.rightX, l.iy, truncateStyled(groupHeader, l.rightW))

	// Left column: Users list.
	if len(m.manageUsers) == 0 {
		msg := dimHint.Render("no users yet")
		if m.manageLoading {
			msg = dimHint.Render("loading…")
		} else if m.manageErr != "" {
			msg = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(m.manageErr))
		} else if !m.manageLoaded {
			msg = dimHint.Render("open Refresh to load")
		}
		if l.listH > 0 {
			g.put(l.leftX, l.listY, fitStyled(msg, l.leftW))
		}
	} else {
		scroll := clampInt(m.manageUserScroll, 0, max(0, len(m.manageUsers)-l.listH))
		for row := 0; row < l.listH; row++ {
			idx := scroll + row
			if idx >= len(m.manageUsers) {
				break
			}
			selected := idx == m.manageUserFocus
			line := m.renderManageUserRow(m.manageUsers[idx], selected, m.manageCol == 0)
			g.put(l.leftX, l.listY+row, fitStyled(line, l.leftW))
		}
	}

	// Right column: Groups list.
	if len(m.manageGroups) == 0 {
		msg := dimHint.Render("no groups")
		if m.manageLoading {
			msg = dimHint.Render("loading…")
		} else if m.manageErr != "" {
			msg = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(m.manageErr))
		} else if !m.manageLoaded {
			msg = dimHint.Render("open Refresh to load")
		}
		if l.listH > 0 {
			g.put(l.rightX, l.listY, fitStyled(msg, l.rightW))
		}
	} else {
		scroll := clampInt(m.manageGroupScroll, 0, max(0, len(m.manageGroups)-l.listH))
		for row := 0; row < l.listH; row++ {
			idx := scroll + row
			if idx >= len(m.manageGroups) {
				break
			}
			selected := idx == m.manageGroupFocus
			line := m.renderManageGroupRow(m.manageGroups[idx], selected, m.manageCol == 1, l.rightW)
			g.put(l.rightX, l.listY+row, fitStyled(line, l.rightW))
		}
	}

	for _, b := range m.manageButtons(l) {
		g.put(b.hit.x, b.hit.y, b.rendered)
	}
}

// renderManageUserRow renders one selectable user row with message count,
// memory indicator, and last-update time.
func (m Model) renderManageUserRow(u ManageUserItem, selected, activeCol bool) string {
	id := sanitizeText(u.UserID)
	if id == "" {
		id = "user"
	}
	prefix := "  "
	idStyle := lipgloss.NewStyle().Foreground(cText)
	metaStyle := lipgloss.NewStyle().Foreground(cMuted)
	if selected {
		prefix = "▸ "
		idStyle = lipgloss.NewStyle().Foreground(cManage).Bold(activeCol)
		if activeCol {
			idStyle = lipgloss.NewStyle().Foreground(cBright).Bold(true)
		}
	}
	meta := fmt.Sprintf("%d msgs", u.Messages)
	line := prefix + idStyle.Render(id) + "  " + metaStyle.Render(meta)
	if u.HasMemory {
		line += "  " + lipgloss.NewStyle().Foreground(cManage).Bold(true).Render("[mem]")
	}
	return line
}

// renderManageGroupRow renders one selectable group row with its sanitized
// name and an unlocked/locked badge, truncating only the name so the badge
// always stays visible.
func (m Model) renderManageGroupRow(item ManageGroupItem, selected, activeCol bool, width int) string {
	name := sanitizeText(item.Name)
	if name == "" {
		name = sanitizeText(item.JID)
	}
	if name == "" {
		name = "group"
	}
	badgeText := sanitizeText("locked")
	badgeBg := cPillBg
	var badgeFg color.Color = cDim
	if item.Unlocked {
		badgeText = sanitizeText("unlocked")
		badgeBg = cManage
		badgeFg = cBg
	}
	badge := renderPill(badgeBg, badgeFg, true, " "+badgeText+" ")
	badgeW := lipgloss.Width(badge)
	nameStyle := lipgloss.NewStyle().Foreground(cText)
	prefix := "  "
	if selected {
		prefix = "▸ "
		if activeCol {
			nameStyle = lipgloss.NewStyle().Foreground(cBright).Bold(true)
		} else {
			nameStyle = lipgloss.NewStyle().Foreground(cManage)
		}
	}
	if avail := width - 2 - 1 - badgeW; avail > 0 {
		name = ansi.Truncate(name, avail, "…")
	} else if width > 0 {
		return truncateStyled(prefix+badge, width)
	}
	return prefix + nameStyle.Render(name) + " " + badge
}
