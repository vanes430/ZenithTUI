package wa

import (
	"html"
	"strconv"
	"strings"
	"time"
)

// incomingXMLData holds the fields rendered into the XML-wrapped incoming
// message context passed to the AI and stored in history. SenderRole and
// SenderLabel are emitted only for group messages.
type incomingXMLData struct {
	At            time.Time
	Number        string
	Name          string
	Trigger       string
	GroupID       string
	SenderRole    string
	SenderLabel   string
	QuotedText    string
	QuotedNumber  string
	QuotedName    string
	QuotedIsSelf  bool
	ImageAnalysis string
	ImagePath     string
	ImageMime     string
	IsSticker     bool
	FilePath      string
	FileName      string
	FileMime      string
	FileSize      uint64
	FileSizeSet   bool
	Text          string
}

// writeXMLAttr appends ` key="escaped"` to b when val is non-empty.
func writeXMLAttr(b *strings.Builder, key, val string) {
	if val == "" {
		return
	}
	b.WriteString(` `)
	b.WriteString(key)
	b.WriteString(`="`)
	b.WriteString(html.EscapeString(val))
	b.WriteString(`"`)
}

// writeIncomingBaseAttrs writes the opening <incoming_message> tag and the
// attributes shared by private and group messages.
func writeIncomingBaseAttrs(b *strings.Builder, msgType string, d incomingXMLData) {
	b.WriteString(`<incoming_message`)
	writeXMLAttr(b, "type", msgType)
	writeXMLAttr(b, "time", d.At.Format("2006-01-02 15:04:05"))
	writeXMLAttr(b, "number", d.Number)
	writeXMLAttr(b, "name", d.Name)
	writeXMLAttr(b, "trigger", d.Trigger)
}

// writeIncomingBody writes the child elements and closing tag of an incoming
// message. The opening tag must already have been written to b.
func writeIncomingBody(b *strings.Builder, d incomingXMLData) {
	b.WriteString(">\n")
	if d.QuotedText != "" {
		b.WriteString(`  <reply_on_message`)
		if d.QuotedIsSelf {
			writeXMLAttr(b, "from", "self")
		}
		writeXMLAttr(b, "number", d.QuotedNumber)
		writeXMLAttr(b, "name", d.QuotedName)
		b.WriteString(`>`)
		b.WriteString(html.EscapeString(d.QuotedText))
		b.WriteString("</reply_on_message>\n")
	}
	if d.ImagePath != "" {
		b.WriteString(`  <image`)
		writeXMLAttr(b, "path", d.ImagePath)
		writeXMLAttr(b, "mime", d.ImageMime)
		if d.IsSticker {
			writeXMLAttr(b, "sticker", "true")
		}
		if d.ImageAnalysis != "" {
			b.WriteString(`>`)
			b.WriteString(html.EscapeString(d.ImageAnalysis))
			b.WriteString("</image>\n")
		} else {
			b.WriteString(" />\n")
		}
	}
	if d.FilePath != "" || d.FileName != "" {
		b.WriteString(`  <file`)
		writeXMLAttr(b, "path", d.FilePath)
		writeXMLAttr(b, "name", d.FileName)
		writeXMLAttr(b, "mime", d.FileMime)
		if d.FileSizeSet {
			writeXMLAttr(b, "size", strconv.FormatUint(d.FileSize, 10))
		}
		b.WriteString(" />\n")
	}
	b.WriteString("  <text>")
	b.WriteString(html.EscapeString(d.Text))
	b.WriteString("</text>\n")
	b.WriteString("</incoming_message>")
}
