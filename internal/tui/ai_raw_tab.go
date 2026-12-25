package tui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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

// handleAIRawKey handles key presses while the AI Raw tab is active: ↑/↓
// (and k/j detail scroll) navigate, PgUp/PgDn scroll the payload, Alt+C /
// Ctrl+Y copies the selected payload, e exports the selected payload
// snapshot, c clears the capture ring, f cycles the direction filter
// (all -> req -> res -> all), and / enters live search input mode.
func (m Model) handleAIRawKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// isCopyKey must be checked before the plain "c" clear below: String()
	// hides the Alt modifier on Alt+C presses (see isCopyKey in model.go).
	if isCopyKey(msg) {
		return m.copySelectedAIRawPayload()
	}
	// While searching, printable chars edit the query; Enter keeps the
	// filter active, Esc clears it (see below when not searching).
	if m.aiRawSearching {
		switch msg.String() {
		case "enter":
			m.aiRawSearching = false
			return m, nil
		case "esc":
			m.aiRawSearch = ""
			m.aiRawSearching = false
			m.resetAIRawSelection()
			return m, nil
		case "backspace":
			if r := []rune(m.aiRawSearch); len(r) > 0 {
				m.aiRawSearch = string(r[:len(r)-1])
				m.resetAIRawSelection()
			}
			return m, nil
		}
		if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			text := msg.Text
			if text == "" {
				// Fall back to String() for messages carrying only Code.
				if msg.String() == "space" {
					text = " "
				} else if rs := []rune(msg.String()); len(rs) == 1 {
					text = msg.String()
				}
			}
			var b strings.Builder
			for _, r := range text {
				if !unicode.IsControl(r) {
					b.WriteRune(r)
				}
			}
			if b.Len() > 0 {
				m.aiRawSearch += b.String()
				m.resetAIRawSelection()
			}
		}
		return m, nil
	}
	l := m.aiRawLayout()
	switch msg.String() {
	case "f":
		switch strings.ToLower(strings.TrimSpace(m.aiRawFilter)) {
		case "all", "":
			m.aiRawFilter = "req"
		case "req":
			m.aiRawFilter = "res"
		default:
			m.aiRawFilter = "all"
		}
		m.resetAIRawSelection()
	case "/":
		m.aiRawSearching = true
		return m, nil
	case "e":
		return m, m.startAIRawExport()
	case "esc":
		if m.aiRawSearch != "" {
			m.aiRawSearch = ""
			m.resetAIRawSelection()
		}
	case "up":
		// Newest at top: Up selects the newer entry (storage +1).
		m.moveAIRawFocus(1)
	case "down":
		// Down selects the older entry (storage -1).
		m.moveAIRawFocus(-1)
	case "k":
		m.scrollAIRawDetail(-1)
	case "j":
		m.scrollAIRawDetail(1)
	case "pgup":
		step := 1
		if l.ok && l.detailH > 0 {
			step = l.detailH
		}
		m.scrollAIRawDetail(-step)
	case "pgdown":
		step := 1
		if l.ok && l.detailH > 0 {
			step = l.detailH
		}
		m.scrollAIRawDetail(step)
	case "c":
		n := len(m.aiRawEvents)
		m.aiRawEvents = nil
		m.aiRawFocus = 0
		m.aiRawScroll = 0
		m.aiRawDetailScroll = 0
		m.aiRawCopyNoticeUntil = time.Time{}
		if n > 0 {
			m.setAIRawStatus(fmt.Sprintf("✓ Cleared %d captured event(s)", n), false)
		} else {
			m.setAIRawStatus("✓ Nothing to clear", false)
		}
		return m, nil
	}
	return m, nil
}

// handleAIRawMouse handles left clicks on the captured-events list.
func (m Model) handleAIRawMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	l := m.aiRawLayout()
	if !l.ok {
		return m, nil
	}
	if msg.Y < l.listY || msg.Y >= l.listY+l.listH {
		return m, nil
	}
	if msg.X < l.leftX || msg.X >= l.leftX+l.leftW {
		return m, nil
	}
	filtered := m.filteredAIRawEvents()
	n := len(filtered)
	if n == 0 {
		return m, nil
	}
	scroll := clampInt(m.aiRawScroll, 0, max(0, n-l.listH))
	displayIdx := scroll + (msg.Y - l.listY)
	if displayIdx < 0 || displayIdx >= n {
		return m, nil
	}
	storageIdx := n - 1 - displayIdx
	if storageIdx != m.aiRawFocus {
		m.aiRawDetailScroll = 0
	}
	m.aiRawFocus = storageIdx
	return m, nil
}

// handleAIRawRightClick copies the selected payload when right-clicking
// anywhere inside the AI Raw panel (mirrors the Logs right-click copy).
func (m Model) handleAIRawRightClick(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseRight {
		return m, nil
	}
	x, y, w, h := m.aiRawPanelBounds()
	if msg.X < x || msg.X >= x+w || msg.Y < y || msg.Y >= y+h {
		return m, nil
	}
	return m.copySelectedAIRawPayload()
}

// handleAIRawWheel scrolls the hovered pane: the left list or the detail.
func (m Model) handleAIRawWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	l := m.aiRawLayout()
	if !l.ok {
		return m, nil
	}
	delta := 0
	switch msg.Button {
	case tea.MouseWheelUp:
		delta = -3
	case tea.MouseWheelDown:
		delta = 3
	default:
		return m, nil
	}
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		m.scrollAIRawDetail(delta)
	} else if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		m.aiRawScroll = clampInt(m.aiRawScroll+delta, 0, max(0, len(m.filteredAIRawEvents())-l.listH))
	}
	return m, nil
}

// aiRawGeometry holds the shared master-detail layout geometry for
// rendering, keys, and mouse hit-testing.
type aiRawGeometry struct {
	ok               bool
	x, y, w, h       int // outer panel
	ix, iy, iw, ih   int // inner panel
	leftX, leftW     int
	rightX, rightW   int
	dividerX         int
	listY, listH     int
	detailY, detailH int
}

// aiRawPanelBounds returns the outer rectangle of the AI Raw panel.
func (m Model) aiRawPanelBounds() (x, y, w, h int) {
	w = m.width
	if w <= 0 {
		w = 120
	}
	h = m.height
	if h <= 0 {
		h = 40
	}
	h -= tabH + m.footerHeight()
	if h < 0 {
		h = 0
	}
	return 0, tabH, w, h
}

// aiRawLayout computes the ~30/70 master-detail inner layout, reserving the
// header row above the list and detail panes.
func (m Model) aiRawLayout() aiRawGeometry {
	var g aiRawGeometry
	g.x, g.y, g.w, g.h = m.aiRawPanelBounds()
	if g.w < 5 || g.h < 4 {
		return g
	}
	g.ix, g.iy, g.iw, g.ih = g.x+1, g.y+1, g.w-2, g.h-2
	if g.iw < 5 || g.ih < 2 {
		return g
	}
	g.leftW = (g.iw - 1) * 30 / 100
	if g.leftW < 1 {
		g.leftW = 1
	}
	if g.leftW > g.iw-2 {
		g.leftW = g.iw - 2
	}
	g.rightW = g.iw - g.leftW - 1
	if g.leftW < 1 || g.rightW < 1 {
		return g
	}
	g.leftX = g.ix
	g.dividerX = g.ix + g.leftW
	g.rightX = g.dividerX + 1
	g.listY = g.iy + 1
	g.detailY = g.iy + 1
	g.listH = g.ih - 1
	if g.listH < 0 {
		g.listH = 0
	}
	g.detailH = g.listH
	g.ok = true
	return g
}

// wrapAIRawPayload splits a raw payload into visual lines of at most width
// cells, preserving blank lines. Tabs become two spaces so JSON alignment
// is not expanded by the terminal.
func wrapAIRawPayload(payload string, width int) []string {
	if width <= 0 {
		width = 1
	}
	if payload == "" {
		return []string{""}
	}
	rawLines := strings.Split(payload, "\n")
	out := make([]string, 0, len(rawLines))
	for _, rl := range rawLines {
		rl = ansi.Strip(rl)
		rl = strings.ReplaceAll(rl, "\t", "  ")
		if rl == "" {
			out = append(out, "")
			continue
		}
		out = append(out, strings.Split(ansi.Wrap(rl, width, ""), "\n")...)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// renderAIRaw draws the full-screen AI Raw tab: captured REQ/RES list on the
// left (~30%) and the selected raw payload on the right (~70%), separated by
// a crisp vertical divider like the Manage tab.
func (m Model) renderAIRaw(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}
	g.panel(x, y, w, h, "")

	l := m.aiRawLayout()
	sepStyle := lipgloss.NewStyle().Foreground(cBorder)
	if l.ok {
		g.put(l.dividerX, y, sepStyle.Render("┬"))
		for row := 0; row < l.ih; row++ {
			g.put(l.dividerX, l.iy+row, sepStyle.Render("│"))
		}
		if y+h-1 < g.h {
			g.put(l.dividerX, y+h-1, sepStyle.Render("┴"))
		}
	}

	// Status pill on the top-right border (like Manage), or the transient
	// "✓ Copied!" notice right after a copy.
	topLeftLimit := x + w - 1
	statusText := m.aiRawStatus
	statusErr := m.aiRawStatusErr
	if statusText == "" && time.Now().Before(m.aiRawCopyNoticeUntil) {
		statusText = "✓ Copied!"
		statusErr = false
	}
	if statusText != "" {
		fg := color.Color(cEmerald)
		if statusErr {
			fg = color.Color(cRose)
		}
		pill := renderPill(cPillBg, fg, false, " "+sanitizeText(statusText)+" ")
		if maxW := w - 4; maxW > 0 {
			if lipgloss.Width(pill) > maxW {
				pill = truncateStyled(pill, maxW)
			}
			if sx := x + w - 1 - lipgloss.Width(pill); sx >= x+1 {
				g.put(sx, y, pill)
				topLeftLimit = sx - 1
			}
		}
	}
	// Live-search pill on the top border while searching or while the
	// query stays active.
	if m.aiRawSearching || m.aiRawSearch != "" {
		label := "/ " + sanitizeText(m.aiRawSearch)
		if m.aiRawSearching {
			label += "█"
		}
		searchPill := renderPill(cCyan, cBg, true, label)
		// Leave one border cell between the search bar and the status pill.
		if maxW := topLeftLimit - (x + 2) - 1; maxW > 0 {
			if lipgloss.Width(searchPill) > maxW {
				searchPill = truncateStyled(searchPill, maxW)
			}
			g.put(x+2, y, searchPill)
			topLeftLimit = x + 2 + lipgloss.Width(searchPill)
		}
	}
	// Subtle direction-filter indicator pill on the top border when a
	// non-"all" filter is active, right-aligned before the status pill.
	filterNorm := strings.ToLower(strings.TrimSpace(m.aiRawFilter))
	if filterNorm != "" && filterNorm != "all" {
		filterPill := renderPill(cPillBg, cMuted, false, " "+strings.ToUpper(filterNorm)+" ")
		pw := lipgloss.Width(filterPill)
		if maxW := topLeftLimit - (x + 2); maxW > 0 {
			if pw > maxW {
				filterPill = truncateStyled(filterPill, maxW)
				pw = lipgloss.Width(filterPill)
			}
			if sx := topLeftLimit - pw; sx >= x+2 {
				g.put(sx, y, filterPill)
			}
		}
	}

	if !l.ok {
		return
	}

	// Headers.
	filtered := m.filteredAIRawEvents()
	leftTitle := fmt.Sprintf("Captured · %d", len(m.aiRawEvents))
	if len(filtered) != len(m.aiRawEvents) {
		leftTitle = fmt.Sprintf("Captured · %d/%d", len(filtered), len(m.aiRawEvents))
	}
	if fn := strings.ToLower(strings.TrimSpace(m.aiRawFilter)); fn != "" && fn != "all" {
		leftTitle += " [" + strings.ToUpper(fn) + "]"
	}
	g.put(l.leftX, l.iy, sectionDivider(leftTitle, l.leftW))
	ev, has := m.selectedAIRawEvent()
	rightTitle := "Payload"
	if has {
		dir := sanitizeText(ev.Direction)
		if dir == "" {
			dir = "REQ"
		}
		rightTitle = "Payload · " + dir
		if model := sanitizeText(ev.Model); model != "" {
			rightTitle += " · " + model
		}
		if summary := sanitizeText(ev.Summary); summary != "" {
			rightTitle += " · " + summary
		}
		if m.aiRawDetailScroll > 0 {
			rightTitle += fmt.Sprintf(" ↑%d", m.aiRawDetailScroll)
		}
	}
	g.put(l.rightX, l.iy, sectionDivider(rightTitle, l.rightW))

	// Left pane: newest entry at the top.
	n := len(filtered)
	if n == 0 {
		if l.listH > 0 {
			msg := "no captured AI traffic yet"
			if len(m.aiRawEvents) > 0 {
				msg = "no matching AI traffic"
			}
			g.put(l.leftX, l.listY, fitStyled(dimHint.Render(msg), l.leftW))
		}
	} else {
		scroll := clampInt(m.aiRawScroll, 0, max(0, n-l.listH))
		for row := 0; row < l.listH; row++ {
			displayIdx := scroll + row
			if displayIdx >= n {
				break
			}
			storageIdx := n - 1 - displayIdx
			line := m.renderAIRawRow(filtered[storageIdx], storageIdx == m.aiRawFocus, l.leftW)
			g.put(l.leftX, l.listY+row, fitStyled(line, l.leftW))
		}
	}

	// Right pane: scrollable raw payload for the selected entry.
	if !has {
		if l.detailH > 0 {
			g.put(l.rightX, l.detailY, fitStyled(dimHint.Render("waiting for AI traffic…"), l.rightW))
		}
		return
	}
	lines := wrapAIRawPayload(ev.Payload, l.rightW)
	detailScroll := clampInt(m.aiRawDetailScroll, 0, max(0, len(lines)-l.detailH))
	textStyle := lipgloss.NewStyle().Foreground(cText)
	for row := 0; row < l.detailH; row++ {
		idx := detailScroll + row
		if idx >= len(lines) {
			break
		}
		g.put(l.rightX, l.detailY+row, fitStyled(textStyle.Render(lines[idx]), l.rightW))
	}
}

// renderAIRawRow renders one captured entry: selection prefix, timestamp,
// colored direction (REQ cyan, RES emerald), user, and summary.
func (m Model) renderAIRawRow(ev AIRawEvent, selected bool, width int) string {
	dir := sanitizeText(ev.Direction)
	if dir == "" {
		dir = "REQ"
	}
	dirStyle := lipgloss.NewStyle().Foreground(cMuted)
	switch strings.ToUpper(dir) {
	case "REQ":
		dirStyle = lipgloss.NewStyle().Foreground(cCyan)
	case "RES":
		dirStyle = lipgloss.NewStyle().Foreground(cEmerald)
	}
	ts := ev.At.Format("15:04:05")
	user := sanitizeText(ev.User)
	summary := sanitizeText(ev.Summary)

	var prefix string
	userStyle := lipgloss.NewStyle().Foreground(cText)
	if selected {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		userStyle = lipgloss.NewStyle().Foreground(cBright)
	} else {
		prefix = "  "
	}
	head := prefix + lipgloss.NewStyle().Foreground(cDim).Render(ts) + " " + dirStyle.Render(dir)
	headW := lipgloss.Width(head)
	if width <= 0 || headW >= width {
		return truncateStyled(head, max(width, 0))
	}
	// Remaining room for " user summary" (one separator space before user,
	// one before summary).
	room := width - headW - 1
	if room <= 0 {
		return truncateStyled(head, width)
	}
	userShown := user
	if lipgloss.Width(userShown) > room {
		if room == 1 {
			userShown = ansi.Truncate(userShown, room, "")
		} else {
			userShown = ansi.Truncate(userShown, room, "…")
		}
		summary = ""
	} else if summary != "" {
		sumRoom := room - lipgloss.Width(userShown) - 1
		if sumRoom <= 0 {
			summary = ""
		} else if lipgloss.Width(summary) > sumRoom {
			if sumRoom == 1 {
				summary = ansi.Truncate(summary, sumRoom, "")
			} else {
				summary = ansi.Truncate(summary, sumRoom, "…")
			}
		}
	}
	line := head
	if userShown != "" {
		line += " " + userStyle.Render(userShown)
	}
	if summary != "" {
		line += " " + lipgloss.NewStyle().Foreground(cMuted).Render(summary)
	}
	return truncateStyled(line, width)
}
