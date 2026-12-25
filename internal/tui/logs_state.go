package tui

import (
	"strings"
	"time"
	"unicode"
)

// addLog appends a log entry without an OSC 8 link.
func (model *Model) addLog(level, message string) {
	model.addLogLink(level, message, "")
}

// addLogLink appends a log entry with an optional OSC 8 link and keeps the
// bounded log window and paused scroll offset consistent.
func (model *Model) addLogLink(level, message, link string) {
	model.appendLog(LogEvent{
		Level:   level,
		Message: message,
		At:      time.Now(),
		Link:    link,
	})
}

// logCoalescible reports whether consecutive duplicates at level collapse
// into one entry. Chat levels (in/out/in_blocked) are exempt so repeated
// user messages like "ok" still show separately.
func logCoalescible(level string) bool {
	switch strings.ToLower(level) {
	case "in", "out", "in_blocked":
		return false
	default:
		return true
	}
}

// appendLog sanitizes e and appends it to the bounded log feed, coalescing
// consecutive entries with the same Level and Message: instead of a new
// row, the last entry's Repeat is incremented (x2, x3, …), its At (and
// Link, when present) is refreshed, and no new ID is consumed. A different
// Level or Message starts a fresh entry, resetting the count.
func (model *Model) appendLog(entry LogEvent) {
	entry.Level = sanitizeText(entry.Level)
	entry.Message = sanitizeText(entry.Message)
	if entry.At.IsZero() {
		entry.At = time.Now()
	}
	if logCoalescible(entry.Level) && len(model.logs) > 0 {
		last := &model.logs[len(model.logs)-1]
		if last.Level == entry.Level && last.Message == entry.Message {
			before := 0
			var innerWidth int
			if model.logPaused && model.expandedLogs[last.ID] {
				if width, _ := model.logInnerSize(); width > 0 {
					innerWidth = width
					lines, _, _ := model.expandedLogLayout(*last, innerWidth)
					before = len(lines)
				}
			}
			if last.Repeat < 2 {
				last.Repeat = 2
			} else {
				last.Repeat++
			}
			last.At = entry.At
			if entry.Link != "" {
				last.Link = entry.Link
			}
			// Collapsed entries stay one visual line; only an expanded
			// entry whose suffix wraps onto a new line moves the scroll.
			if before > 0 && model.logVisible(*last) {
				lines, _, _ := model.expandedLogLayout(*last, innerWidth)
				if len(lines) > before {
					model.logScroll += len(lines) - before
				}
			}
			return
		}
	}
	entry.ID = model.nextLogID
	model.nextLogID++
	entry.Repeat = 0
	model.logs = append(model.logs, entry)
	if model.logPaused && model.logVisible(entry) {
		if innerWidth, _ := model.logInnerSize(); innerWidth > 0 {
			added := 1
			if model.expandedLogs[entry.ID] {
				lines, _, _ := model.expandedLogLayout(entry, innerWidth)
				added = len(lines)
			}
			model.logScroll += added
		}
	}
	if len(model.logs) > model.maxLogs {
		drop := len(model.logs) - model.maxLogs
		for _, entry := range model.logs[:drop] {
			delete(model.expandedLogs, entry.ID)
		}
		model.logs = model.logs[drop:]
	}
}

// logMatchesFilter reports whether l belongs to the given Logs filter.
func logMatchesFilter(entry LogEvent, filter string) bool {
	level := strings.ToLower(entry.Level)
	message := strings.ToLower(entry.Message)
	switch filter {
	case "ai":
		if strings.EqualFold(level, "out") {
			return true
		}
		if strings.Contains(level, "cache") || strings.Contains(message, "cache") {
			return true
		}
		return containsLogWord(level, "ai") || containsLogWord(message, "ai")
	case "wa":
		if strings.EqualFold(level, "in") || strings.EqualFold(level, "in_blocked") {
			return true
		}
		if entry.Link != "" {
			return true
		}
		for _, word := range []string{"wa", "qr", "link", "whatsapp"} {
			if containsLogWord(level, word) || containsLogWord(message, word) {
				return true
			}
		}
		return false
	case "err":
		return level == "error" || level == "err" || level == "warn" || level == "warning"
	default:
		return true
	}
}

// logMatchesSearch reports whether l matches the live Logs search query: a
// case-insensitive substring match on Level + Message.
func logMatchesSearch(entry LogEvent, query string) bool {
	if query == "" {
		return true
	}
	haystack := strings.ToLower(entry.Level + " " + entry.Message)
	return strings.Contains(haystack, strings.ToLower(query))
}

// logVisible reports whether l passes both the Logs filter and the live
// search query.
func (model Model) logVisible(entry LogEvent) bool {
	return logMatchesFilter(entry, model.logFilter) && logMatchesSearch(entry, model.logSearch)
}

// containsLogWord reports whether s contains word as a whole token.
func containsLogWord(text, word string) bool {
	for _, field := range strings.FieldsFunc(text, func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	}) {
		if field == word {
			return true
		}
	}
	return false
}

// logPanelBounds returns the outer rectangle of the Logs panel, matching View.
func (model Model) logPanelBounds() (x, y, width, height int) {
	_, _, leftWidth, _, _, mainHeight := model.layoutDims()
	return 0, tabHeight, leftWidth, mainHeight
}

// isMetaLog reports whether l is a TUI/console bookkeeping entry rather than
// an actual application log line.
func isMetaLog(entry LogEvent) bool {
	if strings.HasPrefix(strings.ToLower(entry.Level), "console") {
		return true
	}
	message := strings.ToLower(entry.Message)
	return strings.HasPrefix(message, "[console]") || message == "copied to clipboard"
}
