package wa

import "strings"

// formatPrivateXML builds the XML-wrapped context for a private chat message.
func formatPrivateXML(d incomingXMLData) string {
	var b strings.Builder
	writeIncomingBaseAttributes(&b, "private", d)
	writeIncomingBody(&b, d)
	return b.String()
}
