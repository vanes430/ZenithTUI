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
func (model Model) handleMouseClick(message tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if model.activeTab == TabManage && model.manageNotes.open {
		return model, nil
	}
	if message.Button != tea.MouseLeft {
		return model, nil
	}
	model.selActive = false
	model.selDragging = false
	if model.activeTab == TabPrompts {
		return model.handlePromptsMouseClick(message)
	}
	if model.activeTab == TabConfig || model.activeTab == TabManage || model.activeTab == TabAIRaw {
		return model, nil
	}
	panelX, panelY, panelWidth, panelHeight := model.logPanelBounds()
	if panelWidth < 3 || panelHeight < 3 {
		return model, nil
	}
	if message.X >= panelX+1 && message.X < panelX+panelWidth-2 && message.Y >= panelY+1 && message.Y < panelY+panelHeight-1 {
		model.selActive = true
		model.selAnchorX = message.X - (panelX + 1)
		model.selAnchorY = message.Y - (panelY + 1)
		model.selEndX = model.selAnchorX
		model.selEndY = model.selAnchorY
	}
	return model, nil
}

// handleMouseMotion extends an active Logs selection while dragging, clamped
// to the Logs inner text bounds. On the Prompts tab it instead extends an
// active Prompts drag selection, clamped to the editor text area.
func (model Model) handleMouseMotion(message tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if model.activeTab == TabManage && model.manageNotes.open {
		return model, nil
	}
	if model.activeTab == TabPrompts && model.promptsSelActive {
		return model.handlePromptsMouseMotion(message)
	}
	if !model.selActive {
		return model, nil
	}
	panelX, panelY, _, _ := model.logPanelBounds()
	innerWidth, innerHeight := model.logInnerSize()
	if innerWidth <= 0 || innerHeight <= 0 {
		return model, nil
	}
	model.selEndX = clampInt(message.X-(panelX+1), 0, innerWidth-1)
	model.selEndY = clampInt(message.Y-(panelY+1), 0, innerHeight-1)
	if model.selEndX != model.selAnchorX || model.selEndY != model.selAnchorY {
		model.selDragging = true
		model.logPaused = true
	}
	return model, nil
}

// selectionBounds returns the selection endpoints normalized in reading order.
func (model Model) selectionBounds() (startX, startY, endX, endY int) {
	startX, startY, endX, endY = model.selAnchorX, model.selAnchorY, model.selEndX, model.selEndY
	if startY > endY || (startY == endY && startX > endX) {
		startX, endX = endX, startX
		startY, endY = endY, startY
	}
	return startX, startY, endX, endY
}

// selectedLogText extracts the plain text of the visible Logs rows covered by
// the current selection, trimming trailing spaces per line.
func (model Model) selectedLogText() string {
	panelX, panelY, panelWidth, panelHeight := model.logPanelBounds()
	if panelWidth < 3 || panelHeight < 3 {
		return ""
	}
	innerWidth, innerHeight := model.logInnerSize()
	if innerWidth <= 0 || innerHeight <= 0 {
		return ""
	}
	layout := model.layoutLogs(panelX+1, panelY+1, panelWidth-3, panelHeight-2)
	textWidth := innerWidth
	startX, startY, endX, endY := model.selectionBounds()
	startY = clampInt(startY, 0, innerHeight-1)
	endY = clampInt(endY, 0, innerHeight-1)
	var out []string
	for row := startY; row <= endY; row++ {
		if row < 0 || row >= len(layout.lines) {
			continue
		}
		from, to := 0, textWidth-1
		if row == startY {
			from = clampInt(startX, 0, textWidth)
		}
		if row == endY {
			to = clampInt(endX, -1, textWidth-1)
		}
		if from > to || to < 0 {
			out = append(out, "")
			continue
		}
		// Select by terminal-cell columns, not rune indices, so wide runes
		// such as the incoming-message emoji prefixes copy cleanly.
		var builder strings.Builder
		col := 0
		for _, char := range ansi.Strip(layout.lines[row]) {
			cellWidth := runeWidth(char)
			if col >= textWidth || col+cellWidth > textWidth {
				break
			}
			if col <= to && col+cellWidth-1 >= from {
				builder.WriteRune(char)
			}
			col += cellWidth
		}
		out = append(out, strings.TrimRight(builder.String(), " "))
	}
	return strings.Join(out, "\n")
}

// handleLogRightClick copies the full raw message of the log entry under the
// cursor when right-clicking anywhere inside the Logs panel.
func (model Model) handleLogRightClick(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if model.activeTab == TabConfig || model.activeTab == TabManage || model.activeTab == TabPrompts || model.activeTab == TabAIRaw {
		return model, nil
	}
	panelX, panelY, panelWidth, panelHeight := model.logPanelBounds()
	if panelWidth < 3 || panelHeight < 3 {
		return model, nil
	}
	if message.X < panelX+1 || message.X >= panelX+panelWidth-2 || message.Y < panelY+1 || message.Y >= panelY+panelHeight-1 {
		return model, nil
	}
	layout := model.layoutLogs(panelX+1, panelY+1, panelWidth-3, panelHeight-2)
	row := message.Y - (panelY + 1)
	if row < 0 || row >= len(layout.rowLogID) {
		return model, nil
	}
	id := layout.rowLogID[row]
	for _, entry := range model.logs {
		if entry.ID == id {
			model.copyNoticeUntil = time.Now().Add(2 * time.Second)
			return model, tea.SetClipboard(entry.Message)
		}
	}
	return model, nil
}
