package wa

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	waLog "go.mau.fi/whatsmeow/util/log"

	"zenith-tui/internal/tui"
)

// sinkLogger adapts waLog.Logger to the TUI event sink. Sub-loggers share the
// same sink; nothing is ever written to stdout/stderr.
type sinkLogger struct {
	sink tui.EventChannel
}

// newSinkLogger returns a waLog.Logger that emits every log line to sink.
func newSinkLogger(sink tui.EventChannel) waLog.Logger { return &sinkLogger{sink: sink} }

// logFormatted emits one formatted log line to the TUI sink at level.
func (l *sinkLogger) logFormatted(level, format string, args ...any) {
	l.sink.Emit(tui.LogEvent{Level: level, Message: fmt.Sprintf(format, args...), At: time.Now()})
}

// Errorf logs an error-level message.
func (l *sinkLogger) Errorf(format string, args ...any) { l.logFormatted("error", format, args...) }

// Warnf logs a warning-level message.
func (l *sinkLogger) Warnf(format string, args ...any) { l.logFormatted("warn", format, args...) }

// Infof logs an info-level message.
func (l *sinkLogger) Infof(format string, args ...any) { l.logFormatted("info", format, args...) }

// Debugf logs a humanized debug-level message, dropping pure noise.
func (l *sinkLogger) Debugf(format string, args ...any) {
	message, ok := humanizeDebug(fmt.Sprintf(format, args...))
	if !ok {
		return
	}
	l.logFormatted("debug", "%s", message)
}

// collectionNameRe captures the collection name attribute in app-state sync XML.
var collectionNameRe = regexp.MustCompile(`collection name="([^"]+)"`)

// retryNumRe captures the retry attempt number from whatsmeow retry logs.
var retryNumRe = regexp.MustCompile(`^Sent retry (#\d+)`)

// suppressedDebugPrefixes lists raw debug prefixes that are pure noise and
// should never reach the TUI.
var suppressedDebugPrefixes = []string{
	"<message ",
	"Decrypting message ",
	"Stored message secret key ",
	"<receipt ",
	"<ack class=\"receipt\"",
	"<chatstate ",
	"Found message in local cache to accept retry receipt ",
	"Unknown element in group node ",
	"Processed sender key distribution message from ",
	"Business name of ",
}

// humanizeDebug condenses noisy raw WhatsApp XML debug stanzas into short,
// single-line summaries. Pure noise returns "", false.
func humanizeDebug(message string) (string, bool) {
	for _, prefix := range suppressedDebugPrefixes {
		if strings.HasPrefix(message, prefix) {
			return "", false
		}
	}
	s := strings.TrimSpace(message)
	if m := retryNumRe.FindStringSubmatch(s); len(m) > 1 {
		return "wa: retry " + m[1], true
	}
	if !strings.HasPrefix(s, "<") {
		return message, true
	}
	switch {
	case strings.HasPrefix(s, "<success "):
		return "wa: handshake authenticated", true
	case strings.HasPrefix(s, `<ack class="message"`):
		return "wa: message ack", true
	}
	if strings.HasPrefix(s, "<iq ") {
		switch {
		case strings.Contains(s, `xmlns="w:sync:app:state"`):
			if m := collectionNameRe.FindStringSubmatch(s); len(m) > 1 {
				return fmt.Sprintf("sync: requesting app state (%s)", m[1]), true
			}
			return "sync: requesting app state", true
		case strings.Contains(s, "<sync><collection name="):
			if m := collectionNameRe.FindStringSubmatch(s); len(m) > 1 {
				return fmt.Sprintf("sync: received app state (%s)", m[1]), true
			}
			return "sync: received app state", true
		case strings.Contains(s, "privacy"):
			return "sync: privacy settings", true
		case strings.Contains(s, "encrypt") || strings.Contains(s, "<count"):
			return "sync: encryption prekeys", true
		case strings.Contains(s, "passive") || strings.Contains(s, "<active"):
			return "wa: session active", true
		}
	}
	if strings.HasPrefix(s, "<ib ") {
		switch {
		case strings.Contains(s, "edge_routing"):
			return "", false
		case strings.Contains(s, "<offline"):
			return "wa: offline sync done", true
		case strings.Contains(s, "<dirty"):
			return "sync: account state update", true
		}
	}
	tag := s[1:]
	if strings.HasPrefix(tag, "/") {
		tag = tag[1:]
	}
	if i := strings.IndexAny(tag, " \t\r\n/>"); i >= 0 {
		tag = tag[:i]
	}
	if tag == "" {
		tag = "unknown"
	}
	return "wa: protocol " + tag, true
}

// Sub returns a child logger writing to the same sink.
func (l *sinkLogger) Sub(module string) waLog.Logger {
	return &sinkLogger{sink: l.sink}
}
