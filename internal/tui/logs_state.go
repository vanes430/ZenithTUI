package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// addLog appends a log entry without an OSC 8 link.
func (m *Model) addLog(level, message string) {
	m.addLogLink(level, message, "")
}

// addLogLink appends a log entry with an optional OSC 8 link and keeps the
// bounded log window and paused scroll offset consistent.
func (m *Model) addLogLink(level, message, link string) {
	m.appendLog(LogEvent{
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
func (m *Model) appendLog(entry LogEvent) {
	entry.Level = sanitizeText(entry.Level)
	entry.Message = sanitizeText(entry.Message)
	if entry.At.IsZero() {
		entry.At = time.Now()
	}
	if logCoalescible(entry.Level) && len(m.logs) > 0 {
		last := &m.logs[len(m.logs)-1]
		if last.Level == entry.Level && last.Message == entry.Message {
			before := 0
			var iw int
			if m.logPaused && m.expandedLogs[last.ID] {
				if w, _ := m.logInnerSize(); w > 0 {
					iw = w
					lines, _, _ := m.expandedLogLayout(*last, iw)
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
			if before > 0 && m.logVisible(*last) {
				lines, _, _ := m.expandedLogLayout(*last, iw)
				if len(lines) > before {
					m.logScroll += len(lines) - before
				}
			}
			return
		}
	}
	entry.ID = m.nextLogID
	m.nextLogID++
	entry.Repeat = 0
	m.logs = append(m.logs, entry)
	if m.logPaused && m.logVisible(entry) {
		if iw, _ := m.logInnerSize(); iw > 0 {
			added := 1
			if m.expandedLogs[entry.ID] {
				lines, _, _ := m.expandedLogLayout(entry, iw)
				added = len(lines)
			}
			m.logScroll += added
		}
	}
	if len(m.logs) > m.maxLogs {
		drop := len(m.logs) - m.maxLogs
		for _, l := range m.logs[:drop] {
			delete(m.expandedLogs, l.ID)
		}
		m.logs = m.logs[drop:]
	}
}

// logMatchesFilter reports whether l belongs to the given Logs filter.
func logMatchesFilter(l LogEvent, filter string) bool {
	level := strings.ToLower(l.Level)
	msg := strings.ToLower(l.Message)
	switch filter {
	case "ai":
		if strings.EqualFold(level, "out") {
			return true
		}
		if strings.Contains(level, "cache") || strings.Contains(msg, "cache") {
			return true
		}
		return containsLogWord(level, "ai") || containsLogWord(msg, "ai")
	case "wa":
		if strings.EqualFold(level, "in") || strings.EqualFold(level, "in_blocked") {
			return true
		}
		if l.Link != "" {
			return true
		}
		for _, word := range []string{"wa", "qr", "link", "whatsapp"} {
			if containsLogWord(level, word) || containsLogWord(msg, word) {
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
func logMatchesSearch(l LogEvent, query string) bool {
	if query == "" {
		return true
	}
	haystack := strings.ToLower(l.Level + " " + l.Message)
	return strings.Contains(haystack, strings.ToLower(query))
}

// logVisible reports whether l passes both the Logs filter and the live
// search query.
func (m Model) logVisible(l LogEvent) bool {
	return logMatchesFilter(l, m.logFilter) && logMatchesSearch(l, m.logSearch)
}

// containsLogWord reports whether s contains word as a whole token.
func containsLogWord(s, word string) bool {
	for _, field := range strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if field == word {
			return true
		}
	}
	return false
}

// logPanelBounds returns the outer rectangle of the Logs panel, matching View.
func (m Model) logPanelBounds() (x, y, w, h int) {
	_, _, leftW, _, _, mainH := m.layoutDims()
	return 0, tabH, leftW, mainH
}

// isMetaLog reports whether l is a TUI/console bookkeeping entry rather than
// an actual application log line.
func isMetaLog(l LogEvent) bool {
	if strings.HasPrefix(strings.ToLower(l.Level), "console") {
		return true
	}
	msg := strings.ToLower(l.Message)
	return strings.HasPrefix(msg, "[console]") || msg == "copied to clipboard"
}

// logBadgeHit is the screen rectangle of one visible log badge.
type logBadgeHit struct {
	id      int
	x, y, w int
}

// logsLayout is the visible Logs panel content plus its badge hit boxes.
type logsLayout struct {
	lines      []string
	rowLogID   []int // log ID for each visible row
	hits       []logBadgeHit
	scroll     int // effective scroll offset after clamping
	totalLines int
}

// logEntryLayout is one log entry rendered for a given inner width.
type logEntryLayout struct {
	lines    []string
	badgeCol int
	badgeW   int
	id       int
}

// logEntries lays out every log entry for the given inner width and returns
// the entries plus the total number of visual lines.
func (m Model) logEntries(iw int) ([]logEntryLayout, int) {
	entries := make([]logEntryLayout, 0, len(m.logs))
	totalLines := 0
	for _, l := range m.logs {
		if !m.logVisible(l) {
			continue
		}
		var lines []string
		badgeCol, badgeW := -1, 0
		if m.expandedLogs[l.ID] {
			lines, badgeCol, badgeW = m.expandedLogLayout(l, iw)
		} else {
			var line string
			line, badgeCol, badgeW = collapsedLogLine(l, iw)
			lines = []string{line}
		}
		entries = append(entries, logEntryLayout{
			lines:    lines,
			badgeCol: badgeCol,
			badgeW:   badgeW,
			id:       l.ID,
		})
		totalLines += len(lines)
	}
	return entries, totalLines
}

// logScrollLimit returns the maximum scroll offset for the current Logs panel
// size and content.
func (m Model) logScrollLimit() int {
	iw, ih := m.logInnerSize()
	if iw <= 0 || ih <= 0 {
		return 0
	}
	_, totalLines := m.logEntries(iw)
	if totalLines > ih {
		return totalLines - ih
	}
	return 0
}

// logInnerSize returns the usable Logs text width (inner width minus the
// scrollbar column) and inner height, matching View.
func (m Model) logInnerSize() (iw, ih int) {
	_, _, w, h := m.logPanelBounds()
	if w < 3 || h < 2 {
		return 0, 0
	}
	return w - 3, h - 2
}

// logPageStep is the number of lines pgup/pgdown scroll the Logs panel.
func (m Model) logPageStep() int {
	_, ih := m.logInnerSize()
	step := ih / 2
	if step < 1 {
		step = 1
	}
	return step
}

// layoutLogs computes the visible Logs panel lines and the exact hit boxes of
// the visible expand/collapse badges. renderLogs and handleMouse both use it
// so rendered cells and mouse targets always agree.
func (m Model) layoutLogs(ix, iy, iw, ih int) logsLayout {
	if iw <= 0 || ih <= 0 {
		return logsLayout{}
	}
	entries, totalLines := m.logEntries(iw)
	scroll := clampInt(m.logScroll, 0, max(0, totalLines-ih))
	start := 0
	if totalLines > ih {
		start = totalLines - ih
	}
	start -= scroll
	if start < 0 {
		start = 0
	}
	out := logsLayout{scroll: scroll, totalLines: totalLines}
	lineIdx := 0
	for _, el := range entries {
		for j, ln := range el.lines {
			row := lineIdx - start
			if row >= 0 && row < ih {
				out.lines = append(out.lines, ln)
				out.rowLogID = append(out.rowLogID, el.id)
				if j == 0 && el.badgeCol >= 0 {
					out.hits = append(out.hits, logBadgeHit{
						id: el.id,
						x:  ix + el.badgeCol,
						y:  iy + row,
						w:  el.badgeW,
					})
				}
			}
			lineIdx++
		}
	}
	return out
}

// repeatSuffixPlain returns the plain coalesced-duplicate counter for l
// (" x2", " x3", …), or "" for a single occurrence.
func repeatSuffixPlain(l LogEvent) string {
	if l.Repeat > 1 {
		return fmt.Sprintf(" x%d", l.Repeat)
	}
	return ""
}
