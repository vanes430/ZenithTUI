package tui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ManageUserItem is one user row in the Manage tab's Users column.
type ManageUserItem struct {
	UserID    string
	Name      string // stored PushName for the user, "" when unknown
	Messages  int
	EstTokens int // estimated context tokens (system prompt + memory + tools + history)
	HasMemory bool
	UpdatedAt string
	UserMsgs  int // history turns with role "user"
	BotMsgs   int // history turns with role "assistant"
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
