package xml

import "strings"

// FormatIncomingGroup builds the XML-wrapped context for a group chat message,
// including the group ID, sender role and sender label attributes.
func FormatIncomingGroup(d IncomingData) string {
	var b strings.Builder
	WriteIncomingBaseAttributes(&b, "group", d)
	WriteXMLAttribute(&b, "group_id", d.GroupID)
	WriteXMLAttribute(&b, "label", d.SenderLabel)
	WriteXMLAttribute(&b, "role", d.SenderRole)
	WriteIncomingBody(&b, d)
	return b.String()
}
