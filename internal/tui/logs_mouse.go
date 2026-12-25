package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// handleMouseClick starts a potential Logs text selection when left-clicking
// inside the Logs inner text area; any other click clears selection state.
// On the Prompts tab a left press inside the editor instead anchors a
// Prompts drag selection (see handlePromptsMouseClick).
func (m Model) handleMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	m.selActive = false
	m.selDragging = false
	if m.activeTab == TabPrompts {
		return m.handlePromptsMouseClick(msg)
	}
	if m.activeTab == TabConfig || m.activeTab == TabManage || m.activeTab == TabAIRaw {
		return m, nil
	}
	lx, ly, lw, lh := m.logPanelBounds()
	if lw < 3 || lh < 3 {
		return m, nil
	}
	if msg.X >= lx+1 && msg.X < lx+lw-2 && msg.Y >= ly+1 && msg.Y < ly+lh-1 {
		m.selActive = true
		m.selAnchorX = msg.X - (lx + 1)
		m.selAnchorY = msg.Y - (ly + 1)
		m.selEndX = m.selAnchorX
		m.selEndY = m.selAnchorY
	}
	return m, nil
}

// handleMouseMotion extends an active Logs selection while dragging, clamped
// to the Logs inner text bounds. On the Prompts tab it instead extends an
// active Prompts drag selection, clamped to the editor text area.
func (m Model) handleMouseMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if m.activeTab == TabPrompts && m.promptsSelActive {
		return m.handlePromptsMouseMotion(msg)
	}
	if !m.selActive {
		return m, nil
	}
	lx, ly, _, _ := m.logPanelBounds()
	iw, ih := m.logInnerSize()
	if iw <= 0 || ih <= 0 {
		return m, nil
	}
	m.selEndX = clampInt(msg.X-(lx+1), 0, iw-1)
	m.selEndY = clampInt(msg.Y-(ly+1), 0, ih-1)
	if m.selEndX != m.selAnchorX || m.selEndY != m.selAnchorY {
		m.selDragging = true
		m.logPaused = true
	}
	return m, nil
}

// selectionBounds returns the selection endpoints normalized in reading order.
func (m Model) selectionBounds() (startX, startY, endX, endY int) {
	startX, startY, endX, endY = m.selAnchorX, m.selAnchorY, m.selEndX, m.selEndY
	if startY > endY || (startY == endY && startX > endX) {
		startX, endX = endX, startX
		startY, endY = endY, startY
	}
	return startX, startY, endX, endY
}

// selectedLogText extracts the plain text of the visible Logs rows covered by
// the current selection, trimming trailing spaces per line.
func (m Model) selectedLogText() string {
	lx, ly, lw, lh := m.logPanelBounds()
	if lw < 3 || lh < 3 {
		return ""
	}
	iw, ih := m.logInnerSize()
	if iw <= 0 || ih <= 0 {
		return ""
	}
	layout := m.layoutLogs(lx+1, ly+1, lw-3, lh-2)
	textW := iw
	startX, startY, endX, endY := m.selectionBounds()
	startY = clampInt(startY, 0, ih-1)
	endY = clampInt(endY, 0, ih-1)
	var out []string
	for row := startY; row <= endY; row++ {
		if row < 0 || row >= len(layout.lines) {
			continue
		}
		from, to := 0, textW-1
		if row == startY {
			from = clampInt(startX, 0, textW)
		}
		if row == endY {
			to = clampInt(endX, -1, textW-1)
		}
		if from > to || to < 0 {
			out = append(out, "")
			continue
		}
		// Select by terminal-cell columns, not rune indices, so wide runes
		// such as the incoming-message emoji prefixes copy cleanly.
		var b strings.Builder
		col := 0
		for _, r := range ansi.Strip(layout.lines[row]) {
			rw := runeWidth(r)
			if col >= textW || col+rw > textW {
				break
			}
			if col <= to && col+rw-1 >= from {
				b.WriteRune(r)
			}
			col += rw
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return strings.Join(out, "\n")
}

// handleLogRightClick copies the full raw message of the log entry under the
// cursor when right-clicking anywhere inside the Logs panel.
func (m Model) handleLogRightClick(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if m.activeTab == TabConfig || m.activeTab == TabManage || m.activeTab == TabPrompts || m.activeTab == TabAIRaw {
		return m, nil
	}
	lx, ly, lw, lh := m.logPanelBounds()
	if lw < 3 || lh < 3 {
		return m, nil
	}
	if msg.X < lx+1 || msg.X >= lx+lw-2 || msg.Y < ly+1 || msg.Y >= ly+lh-1 {
		return m, nil
	}
	layout := m.layoutLogs(lx+1, ly+1, lw-3, lh-2)
	row := msg.Y - (ly + 1)
	if row < 0 || row >= len(layout.rowLogID) {
		return m, nil
	}
	id := layout.rowLogID[row]
	for _, l := range m.logs {
		if l.ID == id {
			m.copyNoticeUntil = time.Now().Add(2 * time.Second)
			return m, tea.SetClipboard(l.Message)
		}
	}
	return m, nil
}
