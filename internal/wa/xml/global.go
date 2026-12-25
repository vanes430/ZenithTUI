package xml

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

// WIBLocation returns the Asia/Jakarta (WIB, UTC+7) location, resolved
// once and falling back to a fixed UTC+7 zone when tzdata is unavailable.
// The VPS system timezone is UTC, so incoming timestamps and reminder
// times use WIB explicitly instead of time.Local.
func WIBLocation() *time.Location {
	wibLocOnce.Do(func() {
		if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
			wibLoc = loc
			return
		}
		wibLoc = time.FixedZone("WIB", 7*3600)
	})
	return wibLoc
}

// IncomingData holds the fields rendered into the XML-wrapped incoming
// message context passed to the AI and stored in history. SenderRole and
// SenderLabel are emitted only for group messages. MediaID/MediaKind/
// MediaMime/MediaName/MediaSize/MediaQuoted describe a pending
// downloadable media item (see media_store.go) that the model can fetch
// on demand with the download_media tool.
type IncomingData struct {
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

// WriteXMLAttribute appends ` key="escaped"` to b when val is non-empty.
func WriteXMLAttribute(b *strings.Builder, key, val string) {
	if val == "" {
		return
	}
	b.WriteString(` `)
	b.WriteString(key)
	b.WriteString(`="`)
	b.WriteString(html.EscapeString(val))
	b.WriteString(`"`)
}

// WriteIncomingBaseAttributes writes the opening <incoming_message> tag and the
// attributes shared by private and group messages.
func WriteIncomingBaseAttributes(b *strings.Builder, msgType string, d IncomingData) {
	b.WriteString(`<incoming_message`)
	WriteXMLAttribute(b, "type", msgType)
	WriteXMLAttribute(b, "time", d.At.In(WIBLocation()).Format("Monday, 2006-01-02 15:04:05 WIB"))
	WriteXMLAttribute(b, "number", d.Number)
	WriteXMLAttribute(b, "name", d.Name)
	WriteXMLAttribute(b, "trigger", d.Trigger)
}

// WriteIncomingBody writes the child elements and closing tag of an incoming
// message. The opening tag must already have been written to b.
func WriteIncomingBody(b *strings.Builder, d IncomingData) {
	b.WriteString(">\n")
	if d.QuotedText != "" {
		b.WriteString(`  <reply_on_message`)
		if d.QuotedIsSelf {
			WriteXMLAttribute(b, "from", "self")
		}
		WriteXMLAttribute(b, "number", d.QuotedNumber)
		WriteXMLAttribute(b, "name", d.QuotedName)
		b.WriteString(`>`)
		b.WriteString(html.EscapeString(d.QuotedText))
		b.WriteString("</reply_on_message>\n")
	}
	if d.MediaID != "" {
		b.WriteString(`  <media`)
		WriteXMLAttribute(b, "id", d.MediaID)
		WriteXMLAttribute(b, "kind", d.MediaKind)
		WriteXMLAttribute(b, "mime", d.MediaMime)
		WriteXMLAttribute(b, "name", d.MediaName)
		if d.MediaSizeSet {
			WriteXMLAttribute(b, "size", strconv.FormatUint(d.MediaSize, 10))
		}
		if d.MediaQuoted {
			WriteXMLAttribute(b, "quoted", "true")
		}
		b.WriteString(" />\n")
	}
	b.WriteString("  <text>")
	b.WriteString(html.EscapeString(d.Text))
	b.WriteString("</text>\n")
	b.WriteString("</incoming_message>")
}
