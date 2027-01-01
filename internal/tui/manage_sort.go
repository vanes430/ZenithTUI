package tui

// Manage tab sort modes, cycled per column with "s" (or by clicking the sort
// pill on a card's top border); "o" toggles ascending/descending.
const (
	manageUserSortSmart    = "smart"
	manageUserSortMessages = "messages"
	manageUserSortTokens   = "tokens"
	manageUserSortName     = "name"
	manageUserSortRecent   = "recent"

	manageGroupSortName   = "name"
	manageGroupSortStatus = "status"
	manageGroupSortUsers  = "users"
)

var (
	manageUserSortModes = []string{
		manageUserSortSmart,
		manageUserSortMessages,
		manageUserSortTokens,
		manageUserSortName,
		manageUserSortRecent,
	}
	manageGroupSortModes = []string{
		manageGroupSortName,
		manageGroupSortStatus,
		manageGroupSortUsers,
	}
)

// manageUserSortLabel returns the short label shown in the sort pill.
func manageUserSortLabel(mode string) string {
	switch mode {
	case manageUserSortMessages:
		return "msgs"
	case manageUserSortTokens:
		return "tokens"
	case manageUserSortName:
		return "name"
	case manageUserSortRecent:
		return "recent"
	default:
		return "smart"
	}
}

// manageGroupSortLabel returns the short label shown in the sort pill.
func manageGroupSortLabel(mode string) string {
	switch mode {
	case manageGroupSortStatus:
		return "status"
	case manageGroupSortUsers:
		return "users"
	default:
		return "name"
	}
}

// manageUserSortDefaultDesc reports whether a user sort mode starts
// descending when selected: counts and recency descending, names ascending.
func manageUserSortDefaultDesc(mode string) bool {
	return mode != manageUserSortName
}

// manageGroupSortDefaultDesc reports whether a group sort mode starts
// descending when selected: names ascending, status/users descending.
func manageGroupSortDefaultDesc(mode string) bool {
	return mode != manageGroupSortName
}

// manageSortArrow renders the direction indicator for a sort mode.
func manageSortArrow(desc bool) string {
	if desc {
		return "↓"
	}
	return "↑"
}

// nextManageSortMode returns the next mode in the cycle, wrapping around.
func nextManageSortMode(modes []string, current string) string {
	for i, mode := range modes {
		if mode == current {
			return modes[(i+1)%len(modes)]
		}
	}
	return modes[0]
}

// cycleManageSort advances one column to its next sort mode with that mode's
// default direction, then re-sorts both Manage lists.
func (model *Model) cycleManageSort(column int) {
	if column == 0 {
		model.manageUserSort = nextManageSortMode(manageUserSortModes, model.manageUserSort)
		model.manageUserSortDesc = manageUserSortDefaultDesc(model.manageUserSort)
	} else {
		model.manageGroupSort = nextManageSortMode(manageGroupSortModes, model.manageGroupSort)
		model.manageGroupSortDesc = manageGroupSortDefaultDesc(model.manageGroupSort)
	}
	model.applyManageSort()
}

// toggleManageSortOrder flips the active column's sort direction.
func (model *Model) toggleManageSortOrder(column int) {
	if column == 0 {
		model.manageUserSortDesc = !model.manageUserSortDesc
	} else {
		model.manageGroupSortDesc = !model.manageGroupSortDesc
	}
	model.applyManageSort()
}

// applyManageSort re-sorts both Manage lists in place using the current sort
// modes while keeping the selected row (matched by UserID/JID) focused.
func (model *Model) applyManageSort() {
	selectedUserID := ""
	if user, ok := model.selectedManageUser(); ok {
		selectedUserID = user.UserID
	}
	selectedGroupJID := ""
	if group, ok := model.selectedManageGroup(); ok {
		selectedGroupJID = group.JID
	}
	sortManageUsers(model.manageUsers, model.manageGroups, model.manageUserSort, model.manageUserSortDesc)
	sortManageGroups(model.manageGroups, model.manageUsers, model.manageGroupSort, model.manageGroupSortDesc)
	if selectedUserID != "" {
		for i, user := range model.filteredManageUsers() {
			if user.UserID == selectedUserID {
				model.manageUserFocus = i
				break
			}
		}
	}
	if selectedGroupJID != "" {
		for i, group := range model.filteredManageGroups() {
			if group.JID == selectedGroupJID {
				model.manageGroupFocus = i
				break
			}
		}
	}
	model.clampManageState()
	layout := model.manageLayout()
	listHeight := 0
	if layout.ok {
		listHeight = layout.listHeight
	}
	if listHeight <= 0 {
		return
	}
	userCount := len(model.filteredManageUsers())
	model.manageUserScroll = ensureManageVisible(model.manageUserFocus, model.manageUserScroll, listHeight, userCount)
	groupCount := len(model.filteredManageGroups())
	model.manageGroupScroll = ensureManageVisible(model.manageGroupFocus, model.manageGroupScroll, listHeight, groupCount)
}
