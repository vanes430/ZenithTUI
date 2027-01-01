package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// handleMouse dispatches mouse releases on the bottom-right 2x2 action
// buttons, the [ ↓ Bottom ] pill, and the expand/collapse badges in the Logs
// panel.
func (model Model) handleMouse(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if model.activeTab == TabManage && model.manageNotes.open {
		return model, nil
	}
	if message.Button == tea.MouseLeft && model.activeTab == TabPrompts && model.promptsSelActive {
		if model.promptsSelDragging {
			selected := model.promptsSelectedText()
			model.promptsSelActive = false
			model.promptsSelDragging = false
			if selected != "" {
				model.promptsStatus = "✓ copied selection"
				model.promptsStatusErr = false
				return model, tea.SetClipboard(selected)
			}
			return model, nil
		}
		model.promptsSelActive = false
	}
	if message.Button == tea.MouseLeft && model.selActive {
		if model.selDragging {
			selected := model.selectedLogText()
			model.selActive = false
			model.selDragging = false
			if strings.TrimSpace(selected) != "" {
				model.copyNoticeUntil = time.Now().Add(2 * time.Second)
				return model, tea.SetClipboard(selected)
			}
			return model, nil
		}
		model.selActive = false
	}
	if message.Button == tea.MouseRight {
		switch model.activeTab {
		case TabConfig:
			return model.handleConfigRightClick(message)
		case TabPrompts:
			return model.handlePromptsRightClick(message)
		case TabManage:
			return model, nil
		case TabAIRaw:
			return model.handleAIRawRightClick(message)
		default:
			return model.handleLogRightClick(message)
		}
	}
	if message.Button != tea.MouseLeft {
		return model, nil
	}
	for _, tab := range model.layoutTabs() {
		if message.Y == tab.hit.y && message.X >= tab.hit.x && message.X < tab.hit.x+tab.hit.width {
			return model.switchTab(tab.tab)
		}
	}
	if model.activeTab == TabConfig {
		return model.handleConfigMouse(message)
	}
	if model.activeTab == TabManage {
		return model.handleManageMouse(message)
	}
	if model.activeTab == TabPrompts {
		return model.handlePromptsMouse(message)
	}
	if model.activeTab == TabAIRaw {
		return model.handleAIRawMouse(message)
	}
	for i, hit := range model.buttonHits() {
		if message.X >= hit.x && message.X < hit.x+hit.width && message.Y == hit.y {
			return model.activateButton(i + 1)
		}
	}
	for _, pill := range model.logFilterPills() {
		if message.Y == pill.hit.y && message.X >= pill.hit.x && message.X < pill.hit.x+pill.hit.width {
			model.logFilter = pill.key
			model.logScroll = 0
			model.logPaused = false
			return model, nil
		}
	}
	if _, hit, ok := model.logBottomPill(); ok {
		if message.Y == hit.y && message.X >= hit.x && message.X < hit.x+hit.width {
			model.logScroll = 0
			model.logPaused = false
			return model, nil
		}
	}
	panelX, panelY, panelWidth, panelHeight := model.logPanelBounds()
	if panelWidth >= 3 && panelHeight >= 3 {
		scrollX := panelX + panelWidth - 2
		if message.X == scrollX && message.Y >= panelY+1 && message.Y <= panelY+panelHeight-2 {
			_, innerHeight := model.logInnerSize()
			limit := model.logScrollLimit()
			if innerHeight > 1 {
				rel := clampInt(message.Y-(panelY+1), 0, innerHeight-1)
				model.logScroll = clampInt(limit*(innerHeight-1-rel)/(innerHeight-1), 0, limit)
			} else {
				model.logScroll = 0
			}
			model.logPaused = model.logScroll > 0
			return model, nil
		}
	}
	if panelWidth >= 2 && panelHeight >= 2 {
		layout := model.layoutLogs(panelX+1, panelY+1, panelWidth-3, panelHeight-2)
		for _, hit := range layout.hits {
			if message.Y == hit.y && message.X >= hit.x && message.X < hit.x+hit.width {
				if model.expandedLogs == nil {
					model.expandedLogs = make(map[int]bool)
				}
				expanding := !model.expandedLogs[hit.id]
				model.expandedLogs[hit.id] = expanding
				if expanding {
					model.logPaused = true
				}
				return model, nil
			}
		}
	}
	return model, nil
}

// handleWheel scrolls the Logs panel with the mouse wheel, clamping to the
// available scrollback.
func (model Model) handleWheel(message tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if model.activeTab == TabManage && model.manageNotes.open {
		return model.handleManageNotesWheel(message)
	}
	if model.activeTab == TabConfig {
		return model.handleConfigWheel(message)
	}
	if model.activeTab == TabManage {
		return model.handleManageWheel(message)
	}
	if model.activeTab == TabPrompts {
		return model.handlePromptsWheel(message)
	}
	if model.activeTab == TabAIRaw {
		return model.handleAIRawWheel(message)
	}
	_, panelY, _, panelHeight := model.logPanelBounds()
	if message.Y < panelY || message.Y >= panelY+panelHeight {
		return model, nil
	}
	switch message.Button {
	case tea.MouseWheelUp:
		model.logScroll = clampInt(model.logScroll+3, 0, model.logScrollLimit())
		if model.logScroll > 0 {
			model.logPaused = true
		}
	case tea.MouseWheelDown:
		model.logScroll = clampInt(model.logScroll-3, 0, model.logScrollLimit())
		if model.logScroll == 0 {
			model.logPaused = false
		}
	}
	return model, nil
}
