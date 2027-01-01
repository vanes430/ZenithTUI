package tui

import (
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
	JID          string
	Name         string
	Unlocked     bool
	NotesChars   int
	NotesUpdated string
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
func (model *Model) SetManageDataHandler(handler func() ([]ManageUserItem, []ManageGroupItem, error)) {
	model.onManageData = handler
}

// SetToggleGroupHandler registers the callback that toggles a group's
// unlocked state and returns the new state.
func (model *Model) SetToggleGroupHandler(handler func(jid string) (bool, error)) {
	model.onToggleGroup = handler
}

// startManageRefresh launches an async refresh of the Manage tab data.
func (model *Model) startManageRefresh() tea.Cmd {
	if model.onManageData == nil {
		model.manageErr = "manage data handler not configured"
		model.setManageStatus("✗ manage data handler not configured", true)
		return nil
	}
	model.manageLoading = true
	model.manageErr = ""
	handler := model.onManageData
	return func() tea.Msg {
		users, groups, err := handler()
		return manageDataMsg{users: users, groups: groups, err: err}
	}
}

// setManageStatus updates the Manage tab's status pill.
func (model *Model) setManageStatus(message string, isError bool) {
	model.manageStatus = message
	model.manageStatusErr = isError
}

// handleManageData applies a completed Manage refresh.
func (model Model) handleManageData(message manageDataMsg) (tea.Model, tea.Cmd) {
	model.manageLoading = false
	if message.err != nil {
		model.manageErr = message.err.Error()
		model.setManageStatus("✗ "+message.err.Error(), true)
		return model, nil
	}
	users := message.users
	sortManageUsers(users, message.groups, model.manageUserSort, model.manageUserSortDesc)
	model.manageUsers = users
	model.manageGroups = message.groups
	sortManageGroups(model.manageGroups, model.manageUsers, model.manageGroupSort, model.manageGroupSortDesc)
	model.manageLoaded = true
	model.manageErr = ""
	model.clampManageState()
	// Routine loads stay quiet: only real actions or errors set a status.
	if model.manageStatusErr {
		model.setManageStatus("", false)
	}
	return model, nil
}

// handleManageToggle applies a completed group lock toggle.
func (model Model) handleManageToggle(message manageToggleMsg) (tea.Model, tea.Cmd) {
	if message.err != nil {
		model.setManageStatus("✗ toggle group: "+message.err.Error(), true)
		return model, nil
	}
	for i := range model.manageGroups {
		if model.manageGroups[i].JID != message.jid {
			continue
		}
		model.manageGroups[i].Unlocked = message.unlocked
		name := sanitizeText(model.manageGroups[i].Name)
		if name == "" {
			name = sanitizeText(model.manageGroups[i].JID)
		}
		if message.unlocked {
			model.setManageStatus("✓ Unlocked "+name, false)
		} else {
			model.setManageStatus("✓ Locked "+name, false)
		}
		break
	}
	return model, nil
}

// handleManageAction applies a completed Compact/Delete and refreshes the lists.
func (model Model) handleManageAction(message manageActionResultMsg) (tea.Model, tea.Cmd) {
	if message.err != nil {
		model.setManageStatus("✗ "+message.action+" "+sanitizeText(message.user)+": "+message.err.Error(), true)
		return model, nil
	}
	model.setManageStatus("✓ "+message.out, false)
	return model, model.startManageRefresh()
}

// manageSearchQuery returns the normalized active Manage filter query.
func (model Model) manageSearchQuery() string {
	return strings.ToLower(strings.TrimSpace(model.manageSearch))
}

// filteredManageUsers returns the Users rows matching the active search,
// checking UserID, the stored PushName, and the resolved group label
// ("@<group name>" or "#<last4>").
func (model Model) filteredManageUsers() []ManageUserItem {
	query := model.manageSearchQuery()
	if query == "" {
		return model.manageUsers
	}
	var out []ManageUserItem
	for _, user := range model.manageUsers {
		if strings.Contains(strings.ToLower(user.UserID), query) || strings.Contains(strings.ToLower(user.Name), query) {
			out = append(out, user)
			continue
		}
		raw := sanitizeText(user.UserID)
		if index := strings.LastIndex(raw, "__"); index >= 0 {
			label := model.manageGroupLabelForKey(raw[:index])
			if strings.Contains(strings.ToLower(label), query) {
				out = append(out, user)
			}
		}
	}
	return out
}

// filteredManageGroups returns the Groups rows matching the active search,
// checking Name and JID case-insensitively.
func (model Model) filteredManageGroups() []ManageGroupItem {
	query := model.manageSearchQuery()
	if query == "" {
		return model.manageGroups
	}
	var out []ManageGroupItem
	for _, group := range model.manageGroups {
		if strings.Contains(strings.ToLower(group.Name), query) ||
			strings.Contains(strings.ToLower(group.JID), query) {
			out = append(out, group)
		}
	}
	return out
}

// resetManageSelection clears focus and scroll offsets when the filter changes.
func (model *Model) resetManageSelection() {
	model.manageUserFocus = 0
	model.manageGroupFocus = 0
	model.manageUserScroll = 0
	model.manageGroupScroll = 0
}

// clampManageState keeps selections and scroll offsets within bounds.
func (model *Model) clampManageState() {
	layout := model.manageLayout()
	listHeight := 0
	if layout.ok {
		listHeight = layout.listHeight
	}
	userCount, groupCount := len(model.filteredManageUsers()), len(model.filteredManageGroups())
	if userCount == 0 {
		model.manageUserFocus = 0
	} else {
		model.manageUserFocus = clampInt(model.manageUserFocus, 0, userCount-1)
	}
	if groupCount == 0 {
		model.manageGroupFocus = 0
	} else {
		model.manageGroupFocus = clampInt(model.manageGroupFocus, 0, groupCount-1)
	}
	model.manageUserScroll = clampInt(model.manageUserScroll, 0, max(0, userCount-listHeight))
	model.manageGroupScroll = clampInt(model.manageGroupScroll, 0, max(0, groupCount-listHeight))
}

// selectedManageUser returns the highlighted filtered user row, if any.
func (model Model) selectedManageUser() (ManageUserItem, bool) {
	users := model.filteredManageUsers()
	if model.manageUserFocus < 0 || model.manageUserFocus >= len(users) {
		return ManageUserItem{}, false
	}
	return users[model.manageUserFocus], true
}

// selectedManageGroup returns the highlighted filtered group row, if any.
func (model Model) selectedManageGroup() (ManageGroupItem, bool) {
	groups := model.filteredManageGroups()
	if model.manageGroupFocus < 0 || model.manageGroupFocus >= len(groups) {
		return ManageGroupItem{}, false
	}
	return groups[model.manageGroupFocus], true
}

// manageLastFour returns the last 4 characters of s before any '@'.
func manageLastFour(value string) string {
	value = strings.TrimSpace(value)
	if i := strings.Index(value, "@"); i >= 0 {
		value = value[:i]
	}
	if len(value) > 4 {
		return value[len(value)-4:]
	}
	return value
}

// manageGroupLabelForKey resolves a composite user key's group prefix to
// "@<group name>" from m.manageGroups, or "#<last4>" as a fallback.
func (model Model) manageGroupLabelForKey(groupKey string) string {
	groupKey = strings.TrimSpace(groupKey)
	if groupKey == "" {
		return ""
	}
	keyID := groupKey
	if i := strings.Index(keyID, "@"); i >= 0 {
		keyID = keyID[:i]
	}
	for _, group := range model.manageGroups {
		jidID := group.JID
		if i := strings.Index(jidID, "@"); i >= 0 {
			jidID = jidID[:i]
		}
		if group.JID == groupKey || jidID == keyID {
			if name := sanitizeText(group.Name); name != "" {
				return "@" + name
			}
			break
		}
	}
	if last := manageLastFour(groupKey); last != "" {
		return "#" + last
	}
	return ""
}
