package wa

import "strings"

// formatGroupXML builds the XML-wrapped context for a group chat message,
// including the group ID, sender role and sender label attributes.
func formatGroupXML(d incomingXMLData) string {
	var b strings.Builder
	writeIncomingBaseAttrs(&b, "group", d)
	writeXMLAttr(&b, "group_id", d.GroupID)
	writeXMLAttr(&b, "label", d.SenderLabel)
	writeXMLAttr(&b, "role", d.SenderRole)
	writeIncomingBody(&b, d)
	return b.String()
}
