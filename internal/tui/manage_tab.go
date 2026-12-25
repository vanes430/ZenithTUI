package tui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ManageUserItem is one user row in the Manage tab's Users column.
type ManageUserItem struct {
	UserID      string
	Name        string // stored PushName for the user, "" when unknown
	Messages    int
	EstTokens   int // estimated context tokens (system prompt + memory + tools + history)
	HasMemory   bool
	UpdatedAt   string
	UserMsgs    int // history turns with role "user"
	BotMsgs     int // history turns with role "assistant"
	ToolCalls   int // tool executions observed for this user (runtime counters)
	ToolOutputs int // tool executions that produced output (runtime counters)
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
	users := msg.users
	sortManageUsers(users, msg.groups)
	m.manageUsers = users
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

// sortManageUsers orders the Manage Users list in place: DMs first
// (Messages descending, UserID ascending on ties), then group-scoped users
// clustered by group ID. Groups are ordered by entry count descending,
// then total Messages descending, then group name (via groups) / group ID
// ascending; within a group, users sort by Messages descending, then
// UserID ascending. Group membership is resolved from the sanitized
// UserID's prefix before the last "__", exactly as filtering/rendering do.
func sortManageUsers(users []ManageUserItem, groups []ManageGroupItem) {
	groupStats := make(map[string]struct {
		count, msgs int
	})
	type annotated struct {
		user  ManageUserItem
		group string
	}
	ann := make([]annotated, len(users))
	for i, u := range users {
		raw := sanitizeText(u.UserID)
		gid := ""
		if idx := strings.LastIndex(raw, "__"); idx >= 0 {
			gid = raw[:idx]
		}
		ann[i] = annotated{user: u, group: gid}
		if gid != "" {
			st := groupStats[gid]
			st.count++
			st.msgs += u.Messages
			groupStats[gid] = st
		}
	}
	groupName := func(gid string) string {
		keyID := gid
		if i := strings.Index(keyID, "@"); i >= 0 {
			keyID = keyID[:i]
		}
		for _, g := range groups {
			jidID := g.JID
			if i := strings.Index(jidID, "@"); i >= 0 {
				jidID = jidID[:i]
			}
			if g.JID == gid || jidID == keyID {
				return strings.ToLower(sanitizeText(g.Name))
			}
		}
		return ""
	}
	sort.SliceStable(ann, func(i, j int) bool {
		a, b := ann[i], ann[j]
		if (a.group == "") != (b.group == "") {
			return a.group == ""
		}
		if a.group != "" && b.group != "" && a.group != b.group {
			sa, sb := groupStats[a.group], groupStats[b.group]
			if sa.count != sb.count {
				return sa.count > sb.count
			}
			if sa.msgs != sb.msgs {
				return sa.msgs > sb.msgs
			}
			na, nb := groupName(a.group), groupName(b.group)
			if na != nb {
				return na < nb
			}
			return a.group < b.group
		}
		if a.user.Messages != b.user.Messages {
			return a.user.Messages > b.user.Messages
		}
		return a.user.UserID < b.user.UserID
	})
	for i := range ann {
		users[i] = ann[i].user
	}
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

// manageSearchQuery returns the normalized active Manage filter query.
func (m Model) manageSearchQuery() string {
	return strings.ToLower(strings.TrimSpace(m.manageSearch))
}

// filteredManageUsers returns the Users rows matching the active search,
// checking UserID, the stored PushName, and the resolved group label
// ("@<group name>" or "#<last4>").
func (m Model) filteredManageUsers() []ManageUserItem {
	q := m.manageSearchQuery()
	if q == "" {
		return m.manageUsers
	}
	var out []ManageUserItem
	for _, u := range m.manageUsers {
		if strings.Contains(strings.ToLower(u.UserID), q) || strings.Contains(strings.ToLower(u.Name), q) {
			out = append(out, u)
			continue
		}
		raw := sanitizeText(u.UserID)
		if idx := strings.LastIndex(raw, "__"); idx >= 0 {
			label := m.manageGroupLabelForKey(raw[:idx])
			if strings.Contains(strings.ToLower(label), q) {
				out = append(out, u)
			}
		}
	}
	return out
}

// filteredManageGroups returns the Groups rows matching the active search,
// checking Name and JID case-insensitively.
func (m Model) filteredManageGroups() []ManageGroupItem {
	q := m.manageSearchQuery()
	if q == "" {
		return m.manageGroups
	}
	var out []ManageGroupItem
	for _, g := range m.manageGroups {
		if strings.Contains(strings.ToLower(g.Name), q) ||
			strings.Contains(strings.ToLower(g.JID), q) {
			out = append(out, g)
		}
	}
	return out
}

// resetManageSelection clears focus and scroll offsets when the filter changes.
func (m *Model) resetManageSelection() {
	m.manageUserFocus = 0
	m.manageGroupFocus = 0
	m.manageUserScroll = 0
	m.manageGroupScroll = 0
}

// clampManageState keeps selections and scroll offsets within bounds.
func (m *Model) clampManageState() {
	l := m.manageLayout()
	listH := 0
	if l.ok {
		listH = l.listH
	}
	nu, ng := len(m.filteredManageUsers()), len(m.filteredManageGroups())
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

// selectedManageUser returns the highlighted filtered user row, if any.
func (m Model) selectedManageUser() (ManageUserItem, bool) {
	users := m.filteredManageUsers()
	if m.manageUserFocus < 0 || m.manageUserFocus >= len(users) {
		return ManageUserItem{}, false
	}
	return users[m.manageUserFocus], true
}

// selectedManageGroup returns the highlighted filtered group row, if any.
func (m Model) selectedManageGroup() (ManageGroupItem, bool) {
	groups := m.filteredManageGroups()
	if m.manageGroupFocus < 0 || m.manageGroupFocus >= len(groups) {
		return ManageGroupItem{}, false
	}
	return groups[m.manageGroupFocus], true
}

// handleManageKey handles key presses while the Manage tab is active:
// navigation between columns, row selection, and the footer shortcuts
// (c compact, d delete, r refresh, Enter/Space lock/unlock).
func (m Model) handleManageKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.manageSearching {
		switch msg.String() {
		case "enter":
			m.manageSearching = false
			return m, nil
		case "esc":
			m.manageSearching = false
			m.manageSearch = ""
			m.resetManageSelection()
			return m, nil
		case "backspace":
			if r := []rune(m.manageSearch); len(r) > 0 {
				m.manageSearch = string(r[:len(r)-1])
				m.resetManageSelection()
			}
			return m, nil
		}
		if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && msg.Text != "" {
			var b strings.Builder
			for _, r := range msg.Text {
				if !unicode.IsControl(r) {
					b.WriteRune(r)
				}
			}
			if b.Len() > 0 {
				m.manageSearch += b.String()
				m.resetManageSelection()
			}
		}
		return m, nil
	}
	l := m.manageLayout()
	switch msg.String() {
	case "/":
		m.manageSearching = true
		return m, nil
	case "esc":
		if m.manageSearch != "" {
			m.manageSearch = ""
			m.resetManageSelection()
		}
		return m, nil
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
				m.manageUserScroll = clampInt(m.manageUserScroll-step, 0, max(0, len(m.filteredManageUsers())-l.listH))
			} else {
				m.manageGroupScroll = clampInt(m.manageGroupScroll-step, 0, max(0, len(m.filteredManageGroups())-l.listH))
			}
		}
	case "pgdown":
		if l.ok {
			step := max(1, l.listH/2)
			if m.manageCol == 0 {
				m.manageUserScroll = clampInt(m.manageUserScroll+step, 0, max(0, len(m.filteredManageUsers())-l.listH))
			} else {
				m.manageGroupScroll = clampInt(m.manageGroupScroll+step, 0, max(0, len(m.filteredManageGroups())-l.listH))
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
		n := len(m.filteredManageUsers())
		if n == 0 {
			return
		}
		m.manageUserFocus = clampInt(m.manageUserFocus+delta, 0, n-1)
		m.manageUserScroll = ensureManageVisible(m.manageUserFocus, m.manageUserScroll, listH, n)
		return
	}
	n := len(m.filteredManageGroups())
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

// handleManageMouse handles left clicks on rows and capsule buttons inside
// the two cards. leftX/leftW and rightX/rightW are the inner content columns
// (inside each card's borders, with the 1-column gap between the cards), so
// clicks on a border or in the gap are ignored.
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
		if idx >= 0 && idx < len(m.filteredManageUsers()) {
			m.manageUserFocus = idx
			m.manageCol = 0
		} else {
			m.manageCol = 0
		}
	} else if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		idx := m.manageGroupScroll + row
		if idx >= 0 && idx < len(m.filteredManageGroups()) {
			m.manageGroupFocus = idx
			m.manageCol = 1
		} else {
			m.manageCol = 1
		}
	}
	return m, nil
}

// handleManageWheel scrolls the hovered card with the mouse wheel. The
// inner columns are inside each card's borders and separated by the
// 1-column gap, so wheel events over a border or the gap do nothing.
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
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW && msg.Y >= l.y && msg.Y < l.y+l.h {
		m.manageGroupScroll = clampInt(m.manageGroupScroll+delta, 0, max(0, len(m.filteredManageGroups())-l.listH))
	} else if msg.X >= l.leftX && msg.X < l.leftX+l.leftW && msg.Y >= l.y && msg.Y < l.y+l.h {
		m.manageUserScroll = clampInt(m.manageUserScroll+delta, 0, max(0, len(m.filteredManageUsers())-l.listH))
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
// mouse hit-testing. Users and Groups are two separate bordered cards side
// by side with a 1-column gap: leftCardW + 1 + rightCardW == w, and both
// cards share the same y/h so they are exactly the same height.
// leftX/leftW and rightX/rightW are the inner content columns (inside the
// card borders) used for rows, buttons, and hit-testing.
type manageGeometry struct {
	ok                     bool
	x, y, w, h             int // area spanning both cards
	leftCardX, leftCardW   int // Users card outer border rect
	rightCardX, rightCardW int // Groups card outer border rect
	leftX, leftW           int // Users inner content column
	rightX, rightW         int // Groups inner content column
	headerY                int
	listY, listH, btnY     int
	detailY                int // breakdown row above the buttons (Users card only); -1 when not reserved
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

// manageLayout computes the two-card layout: the Users card on the left and
// the Groups card on the right, separated by a 1-column gap. Both cards
// share y/h (exactly the same height) and their outer widths plus the gap
// sum to the full panel width, so nothing wraps or overflows. Inside each
// card the inner content reserves a header row, the list rows, and a bottom
// button row.
func (m Model) manageLayout() manageGeometry {
	var g manageGeometry
	g.x, g.y, g.w, g.h = m.managePanelBounds()
	if g.w < 7 || g.h < 4 {
		return g
	}
	// Two complete card borders plus the 1-column gap:
	// leftCardW + 1 + rightCardW == w. Groups (right) gets ~25% of avail
	// (half its previous half-width, floored at 22 cols when avail >= 48,
	// otherwise avail/4 clamped to >= 3); Users (left) gets the rest (~75%).
	avail := g.w - 1
	if avail < 6 {
		return g
	}
	g.rightCardW = avail / 4
	if avail >= 48 && g.rightCardW < 22 {
		g.rightCardW = 22
	}
	if g.rightCardW < 3 {
		g.rightCardW = 3
	}
	g.leftCardW = avail - g.rightCardW
	if g.leftCardW < 3 || g.rightCardW < 3 {
		return g
	}
	g.leftCardX = g.x
	g.rightCardX = g.x + g.leftCardW + 1
	ih := g.h - 2
	if ih < 2 {
		return g
	}
	g.leftX = g.leftCardX + 1
	g.leftW = g.leftCardW - 2
	g.rightX = g.rightCardX + 1
	g.rightW = g.rightCardW - 2
	if g.leftW < 1 || g.rightW < 1 {
		return g
	}
	g.headerY = g.y + 1
	g.listY = g.y + 2
	g.btnY = g.y + g.h - 2
	g.listH = ih - 2
	if g.listH < 0 {
		g.listH = 0
	}
	// Reserve one row directly above the buttons for the selected-user
	// breakdown (Users card only) when the list still keeps at least one
	// row; detailY stays -1 on short panels so the list keeps its height.
	g.detailY = -1
	if g.listH >= 2 {
		g.listH--
		g.detailY = g.btnY - 1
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
	group, hasGroup := m.selectedManageGroup()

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
	if hasGroup && group.Unlocked {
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

// manageCardBorder returns the border color for one Manage card: the
// focused card gets the Dracula Violet accent border, the unfocused card
// the muted border.
func manageCardBorder(focused bool) color.Color {
	if focused {
		return cViolet
	}
	return cBorder
}

// drawManageCard draws one complete rounded-border card at (x,y,w,h) in
// borderColor, without any title (headers are drawn inside the card).
func drawManageCard(g *grid, x, y, w, h int, borderColor color.Color) {
	if w < 2 || h < 2 {
		return
	}
	g.put(x, y, borderLine("╭", "─", "╮", w, borderColor))
	if y+h-1 < g.h {
		g.put(x, y+h-1, borderLine("╰", "─", "╯", w, borderColor))
	}
	side := lipgloss.NewStyle().Foreground(borderColor).Render("│")
	for dy := 1; dy < h-1; dy++ {
		if y+dy >= g.h {
			break
		}
		g.put(x, y+dy, side)
		g.put(x+w-1, y+dy, side)
	}
}

// renderManage draws the full-screen Manage tab as two separate bordered
// cards side by side with a 1-column gap: Users (left) and Groups (right).
// The focused card carries the violet accent border; the unfocused card
// stays muted.
func (m Model) renderManage(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}

	l := m.manageLayout()
	if l.ok {
		drawManageCard(g, l.leftCardX, y, l.leftCardW, l.h, manageCardBorder(m.manageCol == 0))
		drawManageCard(g, l.rightCardX, y, l.rightCardW, l.h, manageCardBorder(m.manageCol == 1))
	} else {
		g.panel(x, y, w, h, "")
	}

	if m.manageSearching || m.manageSearch != "" {
		label := "/ " + sanitizeText(m.manageSearch)
		if m.manageSearching {
			label += "█"
		}
		searchPill := renderPill(cIndigo, cBg, m.manageSearching, label)
		// On the Users card's top border, clamped so it never crosses the
		// 1-column gap into the Groups card.
		cardLeft, cardRight := x, x+w-1
		if l.ok {
			cardLeft, cardRight = l.leftCardX, l.leftCardX+l.leftCardW-1
		}
		if maxW := cardRight - (cardLeft + 2) - 1; maxW > 0 {
			if lipgloss.Width(searchPill) > maxW {
				searchPill = truncateStyled(searchPill, maxW)
			}
			g.put(cardLeft+2, y, searchPill)
		}
	}
	if m.manageStatus != "" {
		fg := color.Color(cEmerald)
		if m.manageStatusErr {
			fg = cRose
		}
		pill := renderPill(cPillBg, fg, false, " "+sanitizeText(m.manageStatus)+" ")
		// On the Groups card's top border (the shared area's top-right when
		// the layout is too small for two cards), clear of the bottom buttons.
		cardLeft, cardRight := x, x+w-1
		if l.ok {
			cardLeft, cardRight = l.rightCardX, l.rightCardX+l.rightCardW-1
		}
		if maxW := cardRight - cardLeft - 2; maxW > 0 {
			pw := lipgloss.Width(pill)
			if pw > maxW {
				pill = truncateStyled(pill, maxW)
				pw = lipgloss.Width(pill)
			}
			if sx := cardRight - pw + 1; sx >= cardLeft+1 {
				g.put(sx, y, pill)
			}
		}
	}

	if !l.ok {
		return
	}
	users := m.filteredManageUsers()
	groups := m.filteredManageGroups()
	filtering := m.manageSearchQuery() != ""
	userTitle := fmt.Sprintf("Users · %d", len(m.manageUsers))
	groupTitle := fmt.Sprintf("Groups · %d", len(m.manageGroups))
	if filtering {
		userTitle = fmt.Sprintf("Users · %d/%d", len(users), len(m.manageUsers))
		groupTitle = fmt.Sprintf("Groups · %d/%d", len(groups), len(m.manageGroups))
	}
	g.put(l.leftX, l.headerY, sectionDivider(userTitle, l.leftW))
	g.put(l.rightX, l.headerY, sectionDivider(groupTitle, l.rightW))

	// Left column: Users list.
	if len(users) == 0 {
		msg := dimHint.Render("no users yet")
		if filtering {
			msg = dimHint.Render("no matching users")
		}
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
		scroll := clampInt(m.manageUserScroll, 0, max(0, len(users)-l.listH))
		for row := 0; row < l.listH; row++ {
			idx := scroll + row
			if idx >= len(users) {
				break
			}
			selected := idx == m.manageUserFocus
			line := m.renderManageUserRow(users[idx], selected, m.manageCol == 0, l.leftW)
			g.put(l.leftX, l.listY+row, fitStyled(line, l.leftW))
		}
	}

	// Right column: Groups list.
	if len(groups) == 0 {
		msg := dimHint.Render("no groups")
		if filtering {
			msg = dimHint.Render("no matching groups")
		}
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
		scroll := clampInt(m.manageGroupScroll, 0, max(0, len(groups)-l.listH))
		for row := 0; row < l.listH; row++ {
			idx := scroll + row
			if idx >= len(groups) {
				break
			}
			selected := idx == m.manageGroupFocus
			line := m.renderManageGroupRow(groups[idx], selected, m.manageCol == 1, l.rightW)
			g.put(l.rightX, l.listY+row, fitStyled(line, l.rightW))
		}
	}

	for _, b := range m.manageButtons(l) {
		g.put(b.hit.x, b.hit.y, b.rendered)
	}

	// Selected-user breakdown, reserved directly above the buttons in the
	// Users card; blank when no user is selected or no row was reserved.
	if l.detailY >= 0 {
		if u, ok := m.selectedManageUser(); ok {
			g.put(l.leftX, l.detailY, fitStyled(renderManageUserDetail(u), l.leftW))
		}
	}
}

// renderManageUserDetail renders the compact per-user breakdown shown above
// the Users card buttons, e.g. "user 49 · bot 49 · tools 12 · out 12 · ~30.9k".
// Labels use cMuted and numbers cText, with the tool segments in cEmerald;
// fitStyled at the call site truncates safely when the card is narrow.
func renderManageUserDetail(u ManageUserItem) string {
	labelStyle := lipgloss.NewStyle().Foreground(cMuted)
	numStyle := lipgloss.NewStyle().Foreground(cText)
	toolStyle := lipgloss.NewStyle().Foreground(cEmerald)
	sep := lipgloss.NewStyle().Foreground(cDim).Render(" · ")
	seg := func(label string, n int, style lipgloss.Style) string {
		return labelStyle.Render(label+" ") + style.Render(fmt.Sprintf("%d", n))
	}
	line := seg("user", u.UserMsgs, numStyle) + sep +
		seg("bot", u.BotMsgs, numStyle) + sep +
		seg("tools", u.ToolCalls, toolStyle) + sep +
		seg("out", u.ToolOutputs, toolStyle) + sep +
		labelStyle.Render("~") + numStyle.Render(formatEstTokens(u.EstTokens))
	return line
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

// renderManageUserRow renders one selectable user row with message count,
// estimated tokens, and memory indicator right-aligned to width. Composite keys
// "<groupJID>__<phone>" show the phone part as primary text with a group
// sub-label next to it; a known PushName is shown as
// "<userDigits> (<Name>) @DM" / "<userDigits> (<Name>) @<Group>".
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
	// The row's plain left-side label; "" parts are omitted. It is truncated
	// as one string when the card is narrow (the sub-label, coming last,
	// is cut first).
	nameLabel := ""
	if n := sanitizeText(u.Name); n != "" {
		nameLabel = " (" + n + ")"
	}
	fullLabel := manageUserLabel(primary, nameLabel, sublabel)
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
	metaRendered := metaStyle.Render(fmt.Sprintf("u:%d b:%d · ~%s", u.UserMsgs, u.BotMsgs, formatEstTokens(u.EstTokens)))
	if u.HasMemory {
		metaRendered += " " + lipgloss.NewStyle().Foreground(cEmerald).Render("[mem]")
	}
	metaW := lipgloss.Width(metaRendered)
	if width <= 0 {
		return prefix + idStyle.Render(fullLabel) + "  " + metaRendered
	}
	avail := width - 2 - 1 - metaW
	if avail <= 0 {
		return truncateStyled(prefix+metaRendered, width)
	}
	labelShown := fullLabel
	if lipgloss.Width(labelShown) > avail {
		if avail == 1 {
			labelShown = ansi.Truncate(labelShown, avail, "")
		} else {
			labelShown = ansi.Truncate(labelShown, avail, "…")
		}
	}
	left := idStyle.Render(labelShown)
	leftW := lipgloss.Width(labelShown)
	gap := width - 2 - leftW - metaW
	if gap < 1 {
		gap = 1
	}
	return prefix + left + strings.Repeat(" ", gap) + metaRendered
}

// formatEstTokens renders an estimated token count compactly with one
// decimal place: "850" below 1000, "30.9k" at or above 1000 (e.g. 30900).
func formatEstTokens(n int) string {
	if n < 1000 {
		if n < 0 {
			n = 0
		}
		return fmt.Sprintf("%d", n)
	}
	return fmt.Sprintf("%.1fk", float64(n)/1000)
}

// manageUserLabel joins the user digits, optional " (<Name>)", and the
// optional sub-label (e.g. "@DM" or "@<Group>") into one plain row label.
// Empty parts are omitted, so unnamed users render exactly as before.
func manageUserLabel(primary, nameLabel, sublabel string) string {
	label := primary + nameLabel
	if sublabel != "" {
		label += " " + sublabel
	}
	return label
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
