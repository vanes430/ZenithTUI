package wa

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	signalLog "go.mau.fi/libsignal/logger"
	waLog "go.mau.fi/whatsmeow/util/log"

	"zenith-tui/internal/logfile"
	"zenith-tui/internal/tui"
)

// sinkLogger adapts waLog.Logger to the TUI event sink. Sub-loggers share the
// same sink; nothing is ever written to stdout/stderr. Lines filtered out of
// the TUI are written to fileLog so they remain available for debugging.
type sinkLogger struct {
	sink    tui.EventChannel
	fileLog *logfile.Writer
}

// newSinkLogger returns a waLog.Logger that emits every log line to sink.
func newSinkLogger(sink tui.EventChannel, fileLog *logfile.Writer) waLog.Logger {
	return &sinkLogger{sink: sink, fileLog: fileLog}
}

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

// Debugf logs a humanized debug-level message, dropping pure noise from the
// TUI while preserving the raw line in the log file.
func (l *sinkLogger) Debugf(format string, args ...any) {
	rawMessage := fmt.Sprintf(format, args...)
	message, ok := humanizeDebug(rawMessage)
	if !ok {
		if l.fileLog != nil {
			l.fileLog.WriteLine("debug", rawMessage, time.Now())
		}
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
	return &sinkLogger{sink: l.sink, fileLog: l.fileLog}
}

// signalLogSink adapts libsignal's global logger to the TUI event sink.
// libsignal's default logger writes to stdout with fmt.Println, which corrupts
// the Bubble Tea terminal rendering (e.g. "Unable to verify ciphertext mac"
// errors from SessionCipher).
type signalLogSink struct {
	sink    tui.EventChannel
	fileLog *logfile.Writer
}

// installSignalLogger routes libsignal's global logger into sink. It must be
// called before any WhatsApp session/decrypt work starts.
func installSignalLogger(sink tui.EventChannel, fileLog *logfile.Writer) {
	var loggable signalLog.Loggable = &signalLogSink{sink: sink, fileLog: fileLog}
	signalLog.Setup(&loggable)
}

// emit sends one libsignal log line to the TUI sink, never stdout.
func (l *signalLogSink) emit(level, caller, message string) {
	message = strings.TrimSpace(message)
	if message == "" {
		return
	}
	l.sink.Emit(tui.LogEvent{Level: level, Message: signalLogMessage(caller, message), At: time.Now()})
}

// Debug keeps libsignal debug chatter (ciphertext bodies and session dumps)
// out of the TUI like the whatsmeow noise filter, but records it in the log
// file for diagnosis.
func (l *signalLogSink) Debug(caller, message string) {
	if l.fileLog == nil {
		return
	}
	l.fileLog.WriteLine("debug", signalLogMessage(caller, message), time.Now())
}

// signalLogMessage formats a caller-prefixed libsignal log message.
func signalLogMessage(caller, message string) string {
	message = strings.TrimSpace(message)
	if caller != "" {
		return "signal " + caller + ": " + message
	}
	return "signal: " + message
}

// Info logs an info-level libsignal message.
func (l *signalLogSink) Info(caller, message string) { l.emit("info", caller, message) }

// Warning logs a warning-level libsignal message.
func (l *signalLogSink) Warning(caller, message string) { l.emit("warn", caller, message) }

// Error logs an error-level libsignal message.
func (l *signalLogSink) Error(caller, message string) { l.emit("error", caller, message) }

// Configure accepts libsignal logger configuration; filtering is fixed here.
func (l *signalLogSink) Configure(_ string) {}
