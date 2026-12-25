package wa

import "strings"

// formatGroupXML builds the XML-wrapped context for a group chat message,
// including the group ID, sender role and sender label attributes.
func formatGroupXML(d incomingXMLData) string {
	var b strings.Builder
	writeIncomingBaseAttributes(&b, "group", d)
	writeXMLAttribute(&b, "group_id", d.GroupID)
	writeXMLAttribute(&b, "label", d.SenderLabel)
	writeXMLAttribute(&b, "role", d.SenderRole)
	writeIncomingBody(&b, d)
	return b.String()
}
