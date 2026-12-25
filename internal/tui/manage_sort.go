package tui

import (
	"sort"
	"strings"
)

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
		if first.user.Messages != second.user.Messages {
			return first.user.Messages > second.user.Messages
		}
		return first.user.UserID < second.user.UserID
	})
	for i := range ann {
		users[i] = ann[i].user
	}
}
