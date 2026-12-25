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
func (model *Model) setAIRawStatus(message string, isError bool) {
	model.aiRawStatus = message
	model.aiRawStatusErr = isError
}

// aiRawExportedMsg carries the async result of exporting a payload snapshot.
type aiRawExportedMsg struct {
	path string
	err  error
}

// startAIRawExport launches an async write of the selected entry's payload
// to data/exports/ai_raw_<timestamp>_<direction>.json so Update never
// blocks on disk I/O.
func (model *Model) startAIRawExport() tea.Cmd {
	event, ok := model.selectedAIRawEvent()
	if !ok {
		model.aiRawStatus = "no entry selected"
		model.aiRawStatusErr = true
		return nil
	}
	model.aiRawStatus = "exporting…"
	model.aiRawStatusErr = false
	dir := filepath.Join("data", "exports")
	path := filepath.Join(dir, fmt.Sprintf("ai_raw_%s_%s.json", event.At.Format("20060102_150405"), strings.ToLower(event.Direction)))
	payload := event.Payload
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
func (model Model) handleAIRawExported(message aiRawExportedMsg) (tea.Model, tea.Cmd) {
	if message.err != nil {
		model.aiRawStatus = "✗ " + message.err.Error()
		model.aiRawStatusErr = true
		return model, nil
	}
	model.aiRawStatus = "✓ Saved " + message.path
	model.aiRawStatusErr = false
	return model, nil
}

// appendAIRawEvent stores one captured raw AI event in the bounded ring.
// When the view is following the newest entry (or empty) the selection snaps
// to the new entry and the detail scroll resets; otherwise the selection is
// shifted to keep pointing at the same captured event when the cap drops
// the oldest entries.
func (model *Model) appendAIRawEvent(event AIRawEvent) {
	if event.At.IsZero() {
		event.At = time.Now()
	}
	event.Direction = strings.ToUpper(sanitizeText(event.Direction))
	if event.Direction == "" {
		event.Direction = "REQ"
	}
	event.User = sanitizeUser(event.User)
	event.Model = sanitizeText(event.Model)
	event.Summary = sanitizeText(event.Summary)
	// Payload is shown verbatim (pretty JSON): only strip ANSI escapes and
	// normalize line endings; never collapse its whitespace.
	event.Payload = ansi.Strip(event.Payload)
	event.Payload = strings.ReplaceAll(event.Payload, "\r\n", "\n")
	event.Payload = strings.ReplaceAll(event.Payload, "\r", "\n")

	// "Following" is tracked in filtered-view index space: the selection
	// sits on the newest entry passing the active filter/search (or the
	// filtered list is empty).
	filteredBefore := model.filteredAIRawEvents()
	following := len(filteredBefore) == 0 || model.aiRawFocus == len(filteredBefore)-1
	model.aiRawEvents = append(model.aiRawEvents, event)
	if len(model.aiRawEvents) > maxAIRawEvents {
		drop := len(model.aiRawEvents) - maxAIRawEvents
		// Keep the selection on the same event: shift it left by the
		// number of dropped entries visible in the filtered view.
		droppedVisible := 0
		for _, old := range model.aiRawEvents[:drop] {
			if model.aiRawEventMatches(old) {
				droppedVisible++
			}
		}
		model.aiRawEvents = model.aiRawEvents[drop:]
		if !following {
			model.aiRawFocus -= droppedVisible
			if model.aiRawFocus < 0 {
				model.aiRawFocus = 0
			}
		}
	}
	if following {
		if count := len(model.filteredAIRawEvents()); count > 0 {
			model.aiRawFocus = count - 1
		} else {
			model.aiRawFocus = 0
		}
		model.aiRawScroll = 0
		model.aiRawDetailScroll = 0
	}
	model.clampAIRawState()
}

// aiRawEventMatches reports whether e passes the active direction
// filter (case-insensitive) and live search (case-insensitive substring
// over User, Model, Summary, Direction, and Payload).
func (model Model) aiRawEventMatches(event AIRawEvent) bool {
	dir := strings.ToLower(strings.TrimSpace(model.aiRawFilter))
	if dir != "" && dir != "all" {
		if !strings.EqualFold(event.Direction, dir) {
			return false
		}
	}
	query := strings.ToLower(strings.TrimSpace(model.aiRawSearch))
	if query == "" {
		return true
	}
	hay := strings.ToLower(event.User + " " + event.Model + " " + event.Summary + " " + event.Direction + " " + event.Payload)
	return strings.Contains(hay, query)
}

// filteredAIRawEvents returns m.aiRawEvents filtered by aiRawFilter and
// aiRawSearch, in storage order (oldest first).
func (model Model) filteredAIRawEvents() []AIRawEvent {
	if strings.TrimSpace(model.aiRawSearch) == "" &&
		(model.aiRawFilter == "" || strings.EqualFold(model.aiRawFilter, "all")) {
		return model.aiRawEvents
	}
	out := make([]AIRawEvent, 0, len(model.aiRawEvents))
	for _, event := range model.aiRawEvents {
		if model.aiRawEventMatches(event) {
			out = append(out, event)
		}
	}
	return out
}

// resetAIRawSelection clears focus and scroll offsets when the filter/search changes.
func (model *Model) resetAIRawSelection() {
	model.aiRawFocus = 0
	model.aiRawScroll = 0
	model.aiRawDetailScroll = 0
}

// selectedAIRawEvent returns the highlighted captured event, if any.
// aiRawFocus indexes filteredAIRawEvents() in storage order (oldest first).
func (model Model) selectedAIRawEvent() (AIRawEvent, bool) {
	filtered := model.filteredAIRawEvents()
	if model.aiRawFocus < 0 || model.aiRawFocus >= len(filtered) {
		return AIRawEvent{}, false
	}
	return filtered[model.aiRawFocus], true
}

// clampAIRawState keeps the focus and scroll offsets within bounds. It does
// not snap the list scroll to the focus: wheel scrolling may move away from
// the selected entry (keyboard navigation re-ensures visibility instead).
func (model *Model) clampAIRawState() {
	count := len(model.filteredAIRawEvents())
	if count == 0 {
		model.aiRawFocus = 0
		model.aiRawScroll = 0
		model.aiRawDetailScroll = 0
		return
	}
	model.aiRawFocus = clampInt(model.aiRawFocus, 0, count-1)
	layout := model.aiRawLayout()
	listHeight := 0
	if layout.ok {
		listHeight = layout.listHeight
	}
	model.aiRawScroll = clampInt(model.aiRawScroll, 0, max(0, count-listHeight))
	if layout.ok {
		if event, ok := model.selectedAIRawEvent(); ok {
			lines := wrapAIRawPayload(event.Payload, layout.rightWidth)
			model.aiRawDetailScroll = clampInt(model.aiRawDetailScroll, 0, max(0, len(lines)-layout.detailHeight))
			return
		}
	}
	if model.aiRawDetailScroll < 0 {
		model.aiRawDetailScroll = 0
	}
}

// ensureAIRawFocusVisible adjusts the list scroll so the selected entry
// (displayed newest-at-top) stays inside the visible window.
func (model *Model) ensureAIRawFocusVisible() {
	count := len(model.filteredAIRawEvents())
	if count == 0 {
		return
	}
	layout := model.aiRawLayout()
	if !layout.ok || layout.listHeight <= 0 {
		return
	}
	displayFocus := count - 1 - model.aiRawFocus
	model.aiRawScroll = ensureManageVisible(displayFocus, model.aiRawScroll, layout.listHeight, count)
}

// moveAIRawFocus moves the selection in storage order (oldest first) and
// resets the detail scroll. The list is shown newest-at-top, so a visual
// press of Up moves toward newer entries (storage +1) and Down toward older
// entries (storage -1); callers map keys accordingly.
func (model *Model) moveAIRawFocus(delta int) {
	count := len(model.filteredAIRawEvents())
	if count == 0 {
		return
	}
	model.aiRawFocus = clampInt(model.aiRawFocus+delta, 0, count-1)
	model.aiRawDetailScroll = 0
	model.ensureAIRawFocusVisible()
	model.clampAIRawState()
}

// scrollAIRawDetail scrolls the selected payload by delta visual lines.
func (model *Model) scrollAIRawDetail(delta int) {
	layout := model.aiRawLayout()
	if !layout.ok || layout.rightWidth <= 0 {
		return
	}
	event, ok := model.selectedAIRawEvent()
	if !ok {
		return
	}
	lines := wrapAIRawPayload(event.Payload, layout.rightWidth)
	model.aiRawDetailScroll = clampInt(model.aiRawDetailScroll+delta, 0, max(0, len(lines)-layout.detailHeight))
}

// copySelectedAIRawPayload copies the selected entry's raw payload.
func (model Model) copySelectedAIRawPayload() (tea.Model, tea.Cmd) {
	event, ok := model.selectedAIRawEvent()
	if !ok {
		model.setAIRawStatus("✗ no captured event selected", true)
		return model, nil
	}
	model.aiRawStatus = ""
	model.aiRawStatusErr = false
	model.aiRawCopyNoticeUntil = time.Now().Add(2 * time.Second)
	return model, tea.SetClipboard(event.Payload)
}
