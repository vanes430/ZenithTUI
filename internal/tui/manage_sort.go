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
