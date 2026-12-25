package tui

import (
	"fmt"
	"image/color"
	"strings"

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
	// Routine loads stay quiet: only real actions or errors set a status.
	if m.manageStatusErr {
		m.setManageStatus("", false)
	}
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

// handleManageKey handles key presses while the Manage tab is active:
// navigation between columns, row selection, and the footer shortcuts
// (c compact, d delete, r refresh, Enter/Space lock/unlock).
func (m Model) handleManageKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	l := m.manageLayout()
	switch msg.String() {
	case "left":
		m.manageCol = 0
	case "right":
		m.manageCol = 1
	case "tab":
		m.manageCol = 1 - m.manageCol
		return m, nil
	case "up":
		m.moveManageFocus(-1)
		return m, nil
	case "down":
		m.moveManageFocus(1)
		return m, nil
	case "enter", "space":
		if m.manageCol == 1 {
			return m.activateManageButton("toggle")
		}
	case "c":
		if m.manageCol == 0 {
			return m.activateManageButton("compact")
		}
	case "d":
		if m.manageCol == 0 {
			return m.activateManageButton("delete")
		}
	case "r":
		return m.activateManageButton("refresh")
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
	h -= tabH + m.footerHeight()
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
		fg      color.Color
		enabled bool
	}{
		{"compact", "[c] Compact", cIndigo, hasUser},
		{"delete", "[d] Delete", cRose, hasUser},
		{"refresh", "[r] Refresh", cEmerald, true},
	}
	var buttons []manageButton
	cursor := l.leftX
	for _, d := range leftDefs {
		bg, fg, bold := color.Color(cPillBg), d.fg, false
		if !d.enabled {
			fg = cDim
		}
		rendered := renderPill(bg, fg, bold, d.label)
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

	toggleLabel := "[Space] Unlock"
	toggleFg := color.Color(cEmerald)
	if hasGroup && m.manageGroups[m.manageGroupFocus].Unlocked {
		toggleLabel = "[Space] Lock"
		toggleFg = cAmber
	}
	if !hasGroup {
		toggleFg = cDim
	}
	rendered := renderPill(cPillBg, toggleFg, false, toggleLabel)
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
	g.panel(x, y, w, h, "")
	if m.manageStatus != "" {
		fg := color.Color(cEmerald)
		if m.manageStatusErr {
			fg = cRose
		}
		pill := renderPill(cPillBg, fg, false, " "+sanitizeText(m.manageStatus)+" ")
		if maxW := w - 4; maxW > 0 {
			pw := lipgloss.Width(pill)
			if pw > maxW {
				pill = truncateStyled(pill, maxW)
				pw = lipgloss.Width(pill)
			}
			// Top-right of the panel border, clear of the bottom buttons.
			if sx := x + w - 1 - pw; sx >= x+1 {
				g.put(sx, y, pill)
			}
		}
	}

	l := m.manageLayout()
	if !l.ok {
		return
	}
	sepStyle := lipgloss.NewStyle().Foreground(cBorder)
	for row := 0; row < l.ih; row++ {
		g.put(l.leftX+l.leftW, l.iy+row, sepStyle.Render("│"))
	}

	g.put(l.leftX, l.iy, sectionDivider(fmt.Sprintf("Users · %d", len(m.manageUsers)), l.leftW))
	g.put(l.rightX, l.iy, sectionDivider(fmt.Sprintf("Groups · %d", len(m.manageGroups)), l.rightW))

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
			line := m.renderManageUserRow(m.manageUsers[idx], selected, m.manageCol == 0, l.leftW)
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

// manageLast4 returns the last 4 characters of s before any '@'.
func manageLast4(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "@"); i >= 0 {
		s = s[:i]
	}
	if len(s) > 4 {
		return s[len(s)-4:]
	}
	return s
}

// manageGroupLabelForKey resolves a composite user key's group prefix to
// "@<group name>" from m.manageGroups, or "#<last4>" as a fallback.
func (m Model) manageGroupLabelForKey(groupKey string) string {
	groupKey = strings.TrimSpace(groupKey)
	if groupKey == "" {
		return ""
	}
	keyID := groupKey
	if i := strings.Index(keyID, "@"); i >= 0 {
		keyID = keyID[:i]
	}
	for _, g := range m.manageGroups {
		jidID := g.JID
		if i := strings.Index(jidID, "@"); i >= 0 {
			jidID = jidID[:i]
		}
		if g.JID == groupKey || jidID == keyID {
			if name := sanitizeText(g.Name); name != "" {
				return "@" + name
			}
			break
		}
	}
	if last := manageLast4(groupKey); last != "" {
		return "#" + last
	}
	return ""
}

// renderManageUserRow renders one selectable user row with message count
// and memory indicator right-aligned to width. Composite keys
// "<groupJID>__<phone>" show the phone part as primary text with a dim
// group sub-label next to it.
func (m Model) renderManageUserRow(u ManageUserItem, selected, activeCol bool, width int) string {
	raw := sanitizeText(u.UserID)
	primary := raw
	sublabel := ""
	if idx := strings.LastIndex(raw, "__"); idx >= 0 {
		groupKey := raw[:idx]
		if userPart := raw[idx+2:]; userPart != "" {
			primary = userPart
			if at := strings.Index(primary, "@"); at > 0 {
				primary = primary[:at]
			}
		}
		sublabel = m.manageGroupLabelForKey(groupKey)
	} else if primary != "" {
		// DM key (no '__' group prefix): keep the visual rhythm consistent.
		sublabel = "@DM"
	}
	if primary == "" {
		primary = "user"
	}
	var prefix string
	idStyle := lipgloss.NewStyle().Foreground(cText)
	if selected && activeCol {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		idStyle = lipgloss.NewStyle().Foreground(cBright)
	} else if selected {
		prefix = lipgloss.NewStyle().Foreground(cDim).Render("· ")
	} else {
		prefix = "  "
	}
	metaStyle := lipgloss.NewStyle().Foreground(cMuted)
	metaRendered := metaStyle.Render(fmt.Sprintf("%d msgs", u.Messages))
	if u.HasMemory {
		metaRendered += " " + lipgloss.NewStyle().Foreground(cEmerald).Render("[mem]")
	}
	metaW := lipgloss.Width(metaRendered)
	if width <= 0 {
		line := prefix + idStyle.Render(primary)
		if sublabel != "" {
			line += " " + lipgloss.NewStyle().Foreground(cDim).Render(sublabel)
		}
		return line + "  " + metaRendered
	}
	avail := width - 2 - 1 - metaW
	if avail <= 0 {
		return truncateStyled(prefix+metaRendered, width)
	}
	primaryShown := primary
	subShown := sublabel
	if lipgloss.Width(primaryShown) > avail {
		if avail == 1 {
			primaryShown = ansi.Truncate(primaryShown, avail, "")
		} else {
			primaryShown = ansi.Truncate(primaryShown, avail, "…")
		}
		subShown = ""
	} else if subShown != "" {
		rem := avail - lipgloss.Width(primaryShown) - 1
		if rem <= 0 {
			subShown = ""
		} else if lipgloss.Width(subShown) > rem {
			if rem == 1 {
				subShown = ansi.Truncate(subShown, rem, "")
			} else {
				subShown = ansi.Truncate(subShown, rem, "…")
			}
		}
	}
	left := idStyle.Render(primaryShown)
	leftW := lipgloss.Width(primaryShown)
	if subShown != "" {
		left += " " + lipgloss.NewStyle().Foreground(cDim).Render(subShown)
		leftW += 1 + lipgloss.Width(subShown)
	}
	gap := width - 2 - leftW - metaW
	if gap < 1 {
		gap = 1
	}
	return prefix + left + strings.Repeat(" ", gap) + metaRendered
}

// renderManageGroupRow renders one selectable group row with its sanitized
// name, a dim 4-digit JID suffix, and an unlocked/locked badge right-aligned
// to width, truncating only the name so the suffix and badge stay visible.
func (m Model) renderManageGroupRow(item ManageGroupItem, selected, activeCol bool, width int) string {
	name := sanitizeText(item.Name)
	if name == "" {
		name = sanitizeText(item.JID)
	}
	if name == "" {
		name = "group"
	}
	var badge string
	if item.Unlocked {
		badge = lipgloss.NewStyle().Foreground(cEmerald).Render("● open")
	} else {
		badge = lipgloss.NewStyle().Foreground(cMuted).Render("○ locked")
	}
	badgeW := lipgloss.Width(badge)
	nameStyle := lipgloss.NewStyle().Foreground(cText)
	var prefix string
	if selected && activeCol {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		nameStyle = lipgloss.NewStyle().Foreground(cBright)
	} else if selected {
		prefix = lipgloss.NewStyle().Foreground(cDim).Render("· ")
	} else {
		prefix = "  "
	}
	suffix := ""
	if last := manageLast4(item.JID); last != "" {
		suffix = " #" + last
	}
	if width <= 0 {
		line := prefix + nameStyle.Render(name)
		if suffix != "" {
			line += lipgloss.NewStyle().Foreground(cDim).Render(suffix)
		}
		return line + " " + badge
	}
	avail := width - 2 - 1 - badgeW
	if avail <= 0 {
		return truncateStyled(prefix+badge, width)
	}
	nameShown := name
	suffixShown := suffix
	if suffixW := lipgloss.Width(suffixShown); suffixShown != "" && avail > suffixW {
		nameAvail := avail - suffixW
		if lipgloss.Width(nameShown) > nameAvail {
			if nameAvail == 1 {
				nameShown = ansi.Truncate(nameShown, nameAvail, "")
			} else {
				nameShown = ansi.Truncate(nameShown, nameAvail, "…")
			}
		}
	} else {
		suffixShown = ""
		if lipgloss.Width(nameShown) > avail {
			nameShown = ansi.Truncate(nameShown, avail, "…")
		}
	}
	leftW := lipgloss.Width(nameShown) + lipgloss.Width(suffixShown)
	gap := width - 2 - leftW - badgeW
	if gap < 1 {
		gap = 1
	}
	line := prefix + nameStyle.Render(nameShown)
	if suffixShown != "" {
		line += lipgloss.NewStyle().Foreground(cDim).Render(suffixShown)
	}
	return line + strings.Repeat(" ", gap) + badge
}
