package tui

import (
	"sort"
	"strings"
)

// compareManageInt returns -1 when a sorts before b, 1 when after, and 0 on
// ties, honoring the requested direction.
func compareManageInt(a, b int, desc bool) int {
	if a == b {
		return 0
	}
	if desc {
		if a > b {
			return -1
		}
		return 1
	}
	if a < b {
		return -1
	}
	return 1
}

// compareManageString compares two strings, honoring the requested direction.
func compareManageString(a, b string, desc bool) int {
	if a == b {
		return 0
	}
	if desc {
		if a > b {
			return -1
		}
		return 1
	}
	if a < b {
		return -1
	}
	return 1
}

// compareManageBool compares two booleans (false < true), honoring desc.
func compareManageBool(a, b bool, desc bool) int {
	if a == b {
		return 0
	}
	if desc {
		if a {
			return -1
		}
		return 1
	}
	if !a {
		return -1
	}
	return 1
}

// manageNormalizeGroupKey trims a group key/JID to its bare digits portion.
func manageNormalizeGroupKey(value string) string {
	value = strings.TrimSpace(sanitizeText(value))
	if value == "" {
		return ""
	}
	if i := strings.Index(value, "@"); i >= 0 {
		value = value[:i]
	}
	return value
}

// manageUserSortNameKey returns the lowercased display name of a user,
// falling back to the UserID when the name is unknown.
func manageUserSortNameKey(user ManageUserItem) string {
	if name := strings.ToLower(strings.TrimSpace(sanitizeText(user.Name))); name != "" {
		return name
	}
	return strings.ToLower(sanitizeText(user.UserID))
}

// sortManageUsers orders the Manage Users list in place according to mode and
// direction. "smart" (the default) keeps the original behavior: DMs first,
// then group-scoped users clustered by group (largest group first, then
// messages, group name, group ID); within each DM/cluster users sort by
// Messages (direction-aware) then UserID. Other modes sort the flattened list
// by Messages, estimated tokens, display name, or UpdatedAt, with UserID as
// the ascending tie-breaker. Group membership is resolved from the sanitized
// UserID's prefix before the last "__", exactly as filtering/rendering do.
func sortManageUsers(users []ManageUserItem, groups []ManageGroupItem, mode string, desc bool) {
	groupStats := make(map[string]struct {
		count, msgs int
	})
	type annotated struct {
		user  ManageUserItem
		group string
	}
	ann := make([]annotated, len(users))
	for i, user := range users {
		raw := sanitizeText(user.UserID)
		gid := ""
		if index := strings.LastIndex(raw, "__"); index >= 0 {
			gid = raw[:index]
		}
		ann[i] = annotated{user: user, group: gid}
		if gid != "" {
			groupStat := groupStats[gid]
			groupStat.count++
			groupStat.msgs += user.Messages
			groupStats[gid] = groupStat
		}
	}
	groupName := func(gid string) string {
		keyID := gid
		if i := strings.Index(keyID, "@"); i >= 0 {
			keyID = keyID[:i]
		}
		for _, group := range groups {
			jidID := group.JID
			if i := strings.Index(jidID, "@"); i >= 0 {
				jidID = jidID[:i]
			}
			if group.JID == gid || jidID == keyID {
				return strings.ToLower(sanitizeText(group.Name))
			}
		}
		return ""
	}
	switch mode {
	case manageUserSortMessages:
		sort.SliceStable(ann, func(i, j int) bool {
			first, second := ann[i].user, ann[j].user
			if cmp := compareManageInt(first.Messages, second.Messages, desc); cmp != 0 {
				return cmp < 0
			}
			return first.UserID < second.UserID
		})
	case manageUserSortTokens:
		sort.SliceStable(ann, func(i, j int) bool {
			first, second := ann[i].user, ann[j].user
			if cmp := compareManageInt(first.EstTokens, second.EstTokens, desc); cmp != 0 {
				return cmp < 0
			}
			return first.UserID < second.UserID
		})
	case manageUserSortName:
		sort.SliceStable(ann, func(i, j int) bool {
			first, second := ann[i].user, ann[j].user
			if cmp := compareManageString(manageUserSortNameKey(first), manageUserSortNameKey(second), desc); cmp != 0 {
				return cmp < 0
			}
			return first.UserID < second.UserID
		})
	case manageUserSortRecent:
		sort.SliceStable(ann, func(i, j int) bool {
			first, second := ann[i].user, ann[j].user
			if cmp := compareManageString(first.UpdatedAt, second.UpdatedAt, desc); cmp != 0 {
				return cmp < 0
			}
			return first.UserID < second.UserID
		})
	default: // smart
		sort.SliceStable(ann, func(i, j int) bool {
			first, second := ann[i], ann[j]
			if (first.group == "") != (second.group == "") {
				return first.group == ""
			}
			if first.group != "" && second.group != "" && first.group != second.group {
				firstStat, secondStat := groupStats[first.group], groupStats[second.group]
				if firstStat.count != secondStat.count {
					return firstStat.count > secondStat.count
				}
				if firstStat.msgs != secondStat.msgs {
					return firstStat.msgs > secondStat.msgs
				}
				firstName, secondName := groupName(first.group), groupName(second.group)
				if firstName != secondName {
					return firstName < secondName
				}
				return first.group < second.group
			}
			if cmp := compareManageInt(first.user.Messages, second.user.Messages, desc); cmp != 0 {
				return cmp < 0
			}
			return first.user.UserID < second.user.UserID
		})
	}
	for i := range ann {
		users[i] = ann[i].user
	}
}

// sortManageGroups orders the Manage Groups list in place by name (default),
// unlock status, or number of managed user entries in the group. Direction
// applies to the primary key; name ascending is the tie-breaker.
func sortManageGroups(groups []ManageGroupItem, users []ManageUserItem, mode string, desc bool) {
	userCounts := make(map[string]int)
	for _, user := range users {
		raw := sanitizeText(user.UserID)
		index := strings.LastIndex(raw, "__")
		if index < 0 {
			continue
		}
		if key := manageNormalizeGroupKey(raw[:index]); key != "" {
			userCounts[key]++
		}
	}
	nameKey := func(group ManageGroupItem) string {
		if name := strings.ToLower(strings.TrimSpace(sanitizeText(group.Name))); name != "" {
			return name
		}
		return strings.ToLower(sanitizeText(group.JID))
	}
	switch mode {
	case manageGroupSortStatus:
		sort.SliceStable(groups, func(i, j int) bool {
			if cmp := compareManageBool(groups[i].Unlocked, groups[j].Unlocked, desc); cmp != 0 {
				return cmp < 0
			}
			if cmp := compareManageString(nameKey(groups[i]), nameKey(groups[j]), false); cmp != 0 {
				return cmp < 0
			}
			return groups[i].JID < groups[j].JID
		})
	case manageGroupSortUsers:
		sort.SliceStable(groups, func(i, j int) bool {
			first := userCounts[manageNormalizeGroupKey(groups[i].JID)]
			second := userCounts[manageNormalizeGroupKey(groups[j].JID)]
			if cmp := compareManageInt(first, second, desc); cmp != 0 {
				return cmp < 0
			}
			if cmp := compareManageString(nameKey(groups[i]), nameKey(groups[j]), false); cmp != 0 {
				return cmp < 0
			}
			return groups[i].JID < groups[j].JID
		})
	default: // name
		sort.SliceStable(groups, func(i, j int) bool {
			if cmp := compareManageString(nameKey(groups[i]), nameKey(groups[j]), desc); cmp != 0 {
				return cmp < 0
			}
			return groups[i].JID < groups[j].JID
		})
	}
}
