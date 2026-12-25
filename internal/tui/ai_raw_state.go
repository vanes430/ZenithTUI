package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// maxAIRawEvents bounds the AI Raw capture ring (oldest events are dropped).
const maxAIRawEvents = 100

// setAIRawStatus updates the AI Raw tab's status pill.
func (m *Model) setAIRawStatus(msg string, isErr bool) {
	m.aiRawStatus = msg
	m.aiRawStatusErr = isErr
}

// aiRawExportedMsg carries the async result of exporting a payload snapshot.
type aiRawExportedMsg struct {
	path string
	err  error
}

// startAIRawExport launches an async write of the selected entry's payload
// to data/exports/ai_raw_<timestamp>_<direction>.json so Update never
// blocks on disk I/O.
func (m *Model) startAIRawExport() tea.Cmd {
	ev, ok := m.selectedAIRawEvent()
	if !ok {
		m.aiRawStatus = "no entry selected"
		m.aiRawStatusErr = true
		return nil
	}
	m.aiRawStatus = "exporting…"
	m.aiRawStatusErr = false
	dir := filepath.Join("data", "exports")
	path := filepath.Join(dir, fmt.Sprintf("ai_raw_%s_%s.json", ev.At.Format("20060102_150405"), strings.ToLower(ev.Direction)))
	payload := ev.Payload
	return func() tea.Msg {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return aiRawExportedMsg{err: err}
		}
		if err := writeFileAtomic(path, []byte(payload)); err != nil {
			return aiRawExportedMsg{err: err}
		}
		return aiRawExportedMsg{path: path}
	}
}

// handleAIRawExported applies a completed async payload export.
func (m Model) handleAIRawExported(msg aiRawExportedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.aiRawStatus = "✗ " + msg.err.Error()
		m.aiRawStatusErr = true
		return m, nil
	}
	m.aiRawStatus = "✓ Saved " + msg.path
	m.aiRawStatusErr = false
	return m, nil
}

// appendAIRawEvent stores one captured raw AI event in the bounded ring.
// When the view is following the newest entry (or empty) the selection snaps
// to the new entry and the detail scroll resets; otherwise the selection is
// shifted to keep pointing at the same captured event when the cap drops
// the oldest entries.
func (m *Model) appendAIRawEvent(e AIRawEvent) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.Direction = strings.ToUpper(sanitizeText(e.Direction))
	if e.Direction == "" {
		e.Direction = "REQ"
	}
	e.User = sanitizeUser(e.User)
	e.Model = sanitizeText(e.Model)
	e.Summary = sanitizeText(e.Summary)
	// Payload is shown verbatim (pretty JSON): only strip ANSI escapes and
	// normalize line endings; never collapse its whitespace.
	e.Payload = ansi.Strip(e.Payload)
	e.Payload = strings.ReplaceAll(e.Payload, "\r\n", "\n")
	e.Payload = strings.ReplaceAll(e.Payload, "\r", "\n")

	// "Following" is tracked in filtered-view index space: the selection
	// sits on the newest entry passing the active filter/search (or the
	// filtered list is empty).
	filteredBefore := m.filteredAIRawEvents()
	following := len(filteredBefore) == 0 || m.aiRawFocus == len(filteredBefore)-1
	m.aiRawEvents = append(m.aiRawEvents, e)
	if len(m.aiRawEvents) > maxAIRawEvents {
		drop := len(m.aiRawEvents) - maxAIRawEvents
		// Keep the selection on the same event: shift it left by the
		// number of dropped entries visible in the filtered view.
		droppedVisible := 0
		for _, old := range m.aiRawEvents[:drop] {
			if m.aiRawEventMatches(old) {
				droppedVisible++
			}
		}
		m.aiRawEvents = m.aiRawEvents[drop:]
		if !following {
			m.aiRawFocus -= droppedVisible
			if m.aiRawFocus < 0 {
				m.aiRawFocus = 0
			}
		}
	}
	if following {
		if n := len(m.filteredAIRawEvents()); n > 0 {
			m.aiRawFocus = n - 1
		} else {
			m.aiRawFocus = 0
		}
		m.aiRawScroll = 0
		m.aiRawDetailScroll = 0
	}
	m.clampAIRawState()
}

// aiRawEventMatches reports whether e passes the active direction
// filter (case-insensitive) and live search (case-insensitive substring
// over User, Model, Summary, Direction, and Payload).
func (m Model) aiRawEventMatches(e AIRawEvent) bool {
	dir := strings.ToLower(strings.TrimSpace(m.aiRawFilter))
	if dir != "" && dir != "all" {
		if !strings.EqualFold(e.Direction, dir) {
			return false
		}
	}
	q := strings.ToLower(strings.TrimSpace(m.aiRawSearch))
	if q == "" {
		return true
	}
	hay := strings.ToLower(e.User + " " + e.Model + " " + e.Summary + " " + e.Direction + " " + e.Payload)
	return strings.Contains(hay, q)
}

// filteredAIRawEvents returns m.aiRawEvents filtered by aiRawFilter and
// aiRawSearch, in storage order (oldest first).
func (m Model) filteredAIRawEvents() []AIRawEvent {
	if strings.TrimSpace(m.aiRawSearch) == "" &&
		(m.aiRawFilter == "" || strings.EqualFold(m.aiRawFilter, "all")) {
		return m.aiRawEvents
	}
	out := make([]AIRawEvent, 0, len(m.aiRawEvents))
	for _, e := range m.aiRawEvents {
		if m.aiRawEventMatches(e) {
			out = append(out, e)
		}
	}
	return out
}

// resetAIRawSelection clears focus and scroll offsets when the filter/search changes.
func (m *Model) resetAIRawSelection() {
	m.aiRawFocus = 0
	m.aiRawScroll = 0
	m.aiRawDetailScroll = 0
}

// selectedAIRawEvent returns the highlighted captured event, if any.
// aiRawFocus indexes filteredAIRawEvents() in storage order (oldest first).
func (m Model) selectedAIRawEvent() (AIRawEvent, bool) {
	filtered := m.filteredAIRawEvents()
	if m.aiRawFocus < 0 || m.aiRawFocus >= len(filtered) {
		return AIRawEvent{}, false
	}
	return filtered[m.aiRawFocus], true
}

// clampAIRawState keeps the focus and scroll offsets within bounds. It does
// not snap the list scroll to the focus: wheel scrolling may move away from
// the selected entry (keyboard navigation re-ensures visibility instead).
func (m *Model) clampAIRawState() {
	n := len(m.filteredAIRawEvents())
	if n == 0 {
		m.aiRawFocus = 0
		m.aiRawScroll = 0
		m.aiRawDetailScroll = 0
		return
	}
	m.aiRawFocus = clampInt(m.aiRawFocus, 0, n-1)
	l := m.aiRawLayout()
	listH := 0
	if l.ok {
		listH = l.listH
	}
	m.aiRawScroll = clampInt(m.aiRawScroll, 0, max(0, n-listH))
	if l.ok {
		if ev, ok := m.selectedAIRawEvent(); ok {
			lines := wrapAIRawPayload(ev.Payload, l.rightW)
			m.aiRawDetailScroll = clampInt(m.aiRawDetailScroll, 0, max(0, len(lines)-l.detailH))
			return
		}
	}
	if m.aiRawDetailScroll < 0 {
		m.aiRawDetailScroll = 0
	}
}

// ensureAIRawFocusVisible adjusts the list scroll so the selected entry
// (displayed newest-at-top) stays inside the visible window.
func (m *Model) ensureAIRawFocusVisible() {
	n := len(m.filteredAIRawEvents())
	if n == 0 {
		return
	}
	l := m.aiRawLayout()
	if !l.ok || l.listH <= 0 {
		return
	}
	displayFocus := n - 1 - m.aiRawFocus
	m.aiRawScroll = ensureManageVisible(displayFocus, m.aiRawScroll, l.listH, n)
}

// moveAIRawFocus moves the selection in storage order (oldest first) and
// resets the detail scroll. The list is shown newest-at-top, so a visual
// press of Up moves toward newer entries (storage +1) and Down toward older
// entries (storage -1); callers map keys accordingly.
func (m *Model) moveAIRawFocus(delta int) {
	n := len(m.filteredAIRawEvents())
	if n == 0 {
		return
	}
	m.aiRawFocus = clampInt(m.aiRawFocus+delta, 0, n-1)
	m.aiRawDetailScroll = 0
	m.ensureAIRawFocusVisible()
	m.clampAIRawState()
}

// scrollAIRawDetail scrolls the selected payload by delta visual lines.
func (m *Model) scrollAIRawDetail(delta int) {
	l := m.aiRawLayout()
	if !l.ok || l.rightW <= 0 {
		return
	}
	ev, ok := m.selectedAIRawEvent()
	if !ok {
		return
	}
	lines := wrapAIRawPayload(ev.Payload, l.rightW)
	m.aiRawDetailScroll = clampInt(m.aiRawDetailScroll+delta, 0, max(0, len(lines)-l.detailH))
}

// copySelectedAIRawPayload copies the selected entry's raw payload.
func (m Model) copySelectedAIRawPayload() (tea.Model, tea.Cmd) {
	ev, ok := m.selectedAIRawEvent()
	if !ok {
		m.setAIRawStatus("✗ no captured event selected", true)
		return m, nil
	}
	m.aiRawStatus = ""
	m.aiRawStatusErr = false
	m.aiRawCopyNoticeUntil = time.Now().Add(2 * time.Second)
	return m, tea.SetClipboard(ev.Payload)
}
