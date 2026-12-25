package xml

import "strings"

// FormatIncomingPrivate builds the XML-wrapped context for a private chat message.
func FormatIncomingPrivate(d IncomingData) string {
	var b strings.Builder
	WriteIncomingBaseAttributes(&b, "private", d)
	WriteIncomingBody(&b, d)
	return b.String()
}
