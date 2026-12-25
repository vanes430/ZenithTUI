package wa

import (
	"html"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	wibLoc     *time.Location
	wibLocOnce sync.Once
)

// wibLocation returns the Asia/Jakarta (WIB, UTC+7) location, resolved
// once and falling back to a fixed UTC+7 zone when tzdata is unavailable.
// The VPS system timezone is UTC, so incoming timestamps and reminder
// times use WIB explicitly instead of time.Local.
func wibLocation() *time.Location {
	wibLocOnce.Do(func() {
		if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
			wibLoc = loc
			return
		}
		wibLoc = time.FixedZone("WIB", 7*3600)
	})
	return wibLoc
}

// incomingXMLData holds the fields rendered into the XML-wrapped incoming
// message context passed to the AI and stored in history. SenderRole and
// SenderLabel are emitted only for group messages. MediaID/MediaKind/
// MediaMime/MediaName/MediaSize/MediaQuoted describe a pending
// downloadable media item (see media_store.go) that the model can fetch
// on demand with the download_media tool.
type incomingXMLData struct {
	At           time.Time
	Number       string
	Name         string
	Trigger      string
	GroupID      string
	SenderRole   string
	SenderLabel  string
	QuotedText   string
	QuotedNumber string
	QuotedName   string
	QuotedIsSelf bool
	MediaID      string
	MediaKind    string
	MediaMime    string
	MediaName    string
	MediaSize    uint64
	MediaSizeSet bool
	MediaQuoted  bool
	Text         string
}

// writeXMLAttribute appends ` key="escaped"` to b when val is non-empty.
func writeXMLAttribute(b *strings.Builder, key, val string) {
	if val == "" {
		return
	}
	b.WriteString(` `)
	b.WriteString(key)
	b.WriteString(`="`)
	b.WriteString(html.EscapeString(val))
	b.WriteString(`"`)
}

// writeIncomingBaseAttributes writes the opening <incoming_message> tag and the
// attributes shared by private and group messages.
func writeIncomingBaseAttributes(b *strings.Builder, msgType string, d incomingXMLData) {
	b.WriteString(`<incoming_message`)
	writeXMLAttribute(b, "type", msgType)
	writeXMLAttribute(b, "time", d.At.In(wibLocation()).Format("Monday, 2006-01-02 15:04:05 WIB"))
	writeXMLAttribute(b, "number", d.Number)
	writeXMLAttribute(b, "name", d.Name)
	writeXMLAttribute(b, "trigger", d.Trigger)
}

// writeIncomingBody writes the child elements and closing tag of an incoming
// message. The opening tag must already have been written to b.
func writeIncomingBody(b *strings.Builder, d incomingXMLData) {
	b.WriteString(">\n")
	if d.QuotedText != "" {
		b.WriteString(`  <reply_on_message`)
		if d.QuotedIsSelf {
			writeXMLAttribute(b, "from", "self")
		}
		writeXMLAttribute(b, "number", d.QuotedNumber)
		writeXMLAttribute(b, "name", d.QuotedName)
		b.WriteString(`>`)
		b.WriteString(html.EscapeString(d.QuotedText))
		b.WriteString("</reply_on_message>\n")
	}
	if d.MediaID != "" {
		b.WriteString(`  <media`)
		writeXMLAttribute(b, "id", d.MediaID)
		writeXMLAttribute(b, "kind", d.MediaKind)
		writeXMLAttribute(b, "mime", d.MediaMime)
		writeXMLAttribute(b, "name", d.MediaName)
		if d.MediaSizeSet {
			writeXMLAttribute(b, "size", strconv.FormatUint(d.MediaSize, 10))
		}
		if d.MediaQuoted {
			writeXMLAttribute(b, "quoted", "true")
		}
		b.WriteString(" />\n")
	}
	b.WriteString("  <text>")
	b.WriteString(html.EscapeString(d.Text))
	b.WriteString("</text>\n")
	b.WriteString("</incoming_message>")
}
