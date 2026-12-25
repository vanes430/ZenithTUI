package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// handleMouse dispatches mouse releases on the bottom-right 2x2 action
// buttons, the [ ↓ Bottom ] pill, and the expand/collapse badges in the Logs
// panel.
func (m Model) handleMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button == tea.MouseLeft && m.activeTab == TabPrompts && m.promptsSelActive {
		if m.promptsSelDragging {
			selected := m.promptsSelectedText()
			m.promptsSelActive = false
			m.promptsSelDragging = false
			if selected != "" {
				m.promptsStatus = "✓ copied selection"
				m.promptsStatusErr = false
				return m, tea.SetClipboard(selected)
			}
			return m, nil
		}
		m.promptsSelActive = false
	}
	if msg.Button == tea.MouseLeft && m.selActive {
		if m.selDragging {
			selected := m.selectedLogText()
			m.selActive = false
			m.selDragging = false
			if strings.TrimSpace(selected) != "" {
				m.copyNoticeUntil = time.Now().Add(2 * time.Second)
				return m, tea.SetClipboard(selected)
			}
			return m, nil
		}
		m.selActive = false
	}
	if msg.Button == tea.MouseRight {
		switch m.activeTab {
		case TabConfig:
			return m.handleConfigRightClick(msg)
		case TabPrompts:
			return m.handlePromptsRightClick(msg)
		case TabManage:
			return m, nil
		case TabAIRaw:
			return m.handleAIRawRightClick(msg)
		default:
			return m.handleLogRightClick(msg)
		}
	}
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	for _, tab := range m.layoutTabs() {
		if msg.Y == tab.hit.y && msg.X >= tab.hit.x && msg.X < tab.hit.x+tab.hit.w {
			return m.switchTab(tab.tab)
		}
	}
	if m.activeTab == TabConfig {
		return m.handleConfigMouse(msg)
	}
	if m.activeTab == TabManage {
		return m.handleManageMouse(msg)
	}
	if m.activeTab == TabPrompts {
		return m.handlePromptsMouse(msg)
	}
	if m.activeTab == TabAIRaw {
		return m.handleAIRawMouse(msg)
	}
	for i, hit := range m.buttonHits() {
		if msg.X >= hit.x && msg.X < hit.x+hit.w && msg.Y == hit.y {
			return m.activateButton(i + 1)
		}
	}
	for _, pill := range m.logFilterPills() {
		if msg.Y == pill.hit.y && msg.X >= pill.hit.x && msg.X < pill.hit.x+pill.hit.w {
			m.logFilter = pill.key
			m.logScroll = 0
			m.logPaused = false
			return m, nil
		}
	}
	if _, hit, ok := m.logBottomPill(); ok {
		if msg.Y == hit.y && msg.X >= hit.x && msg.X < hit.x+hit.w {
			m.logScroll = 0
			m.logPaused = false
			return m, nil
		}
	}
	lx, ly, lw, lh := m.logPanelBounds()
	if lw >= 3 && lh >= 3 {
		scrollX := lx + lw - 2
		if msg.X == scrollX && msg.Y >= ly+1 && msg.Y <= ly+lh-2 {
			_, ih := m.logInnerSize()
			limit := m.logScrollLimit()
			if ih > 1 {
				rel := clampInt(msg.Y-(ly+1), 0, ih-1)
				m.logScroll = clampInt(limit*(ih-1-rel)/(ih-1), 0, limit)
			} else {
				m.logScroll = 0
			}
			m.logPaused = m.logScroll > 0
			return m, nil
		}
	}
	if lw >= 2 && lh >= 2 {
		layout := m.layoutLogs(lx+1, ly+1, lw-3, lh-2)
		for _, hit := range layout.hits {
			if msg.Y == hit.y && msg.X >= hit.x && msg.X < hit.x+hit.w {
				if m.expandedLogs == nil {
					m.expandedLogs = make(map[int]bool)
				}
				expanding := !m.expandedLogs[hit.id]
				m.expandedLogs[hit.id] = expanding
				if expanding {
					m.logPaused = true
				}
				return m, nil
			}
		}
	}
	return m, nil
}

// handleWheel scrolls the Logs panel with the mouse wheel, clamping to the
// available scrollback.
func (m Model) handleWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.activeTab == TabConfig {
		return m.handleConfigWheel(msg)
	}
	if m.activeTab == TabManage {
		return m.handleManageWheel(msg)
	}
	if m.activeTab == TabPrompts {
		return m.handlePromptsWheel(msg)
	}
	if m.activeTab == TabAIRaw {
		return m.handleAIRawWheel(msg)
	}
	_, ly, _, lh := m.logPanelBounds()
	if msg.Y < ly || msg.Y >= ly+lh {
		return m, nil
	}
	switch msg.Button {
	case tea.MouseWheelUp:
		m.logScroll = clampInt(m.logScroll+3, 0, m.logScrollLimit())
		if m.logScroll > 0 {
			m.logPaused = true
		}
	case tea.MouseWheelDown:
		m.logScroll = clampInt(m.logScroll-3, 0, m.logScrollLimit())
		if m.logScroll == 0 {
			m.logPaused = false
		}
	}
	return m, nil
}
