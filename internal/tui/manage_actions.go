package tui

import (
	tea "charm.land/bubbletea/v2"
)

// activateManageButton runs one Manage tab capsule button.
func (m Model) activateManageButton(action string) (tea.Model, tea.Cmd) {
	switch action {
	case "refresh":
		return m, m.startManageRefresh()
	case "compact":
		user, ok := m.selectedManageUser()
		if !ok {
			m.setManageStatus("✗ no user selected", true)
			return m, nil
		}
		if m.onCompact == nil {
			m.setManageStatus("✗ compact handler not configured", true)
			return m, nil
		}
		fn := m.onCompact
		id := user.UserID
		m.setManageStatus("… compacting "+sanitizeText(id), false)
		return m, func() tea.Msg {
			out, err := fn(id)
			return manageActionResultMsg{action: "compact", user: id, out: out, err: err}
		}
	case "delete":
		user, ok := m.selectedManageUser()
		if !ok {
			m.setManageStatus("✗ no user selected", true)
			return m, nil
		}
		if m.onReset == nil {
			m.setManageStatus("✗ delete handler not configured", true)
			return m, nil
		}
		fn := m.onReset
		id := user.UserID
		m.setManageStatus("… deleting "+sanitizeText(id), false)
		return m, func() tea.Msg {
			out, err := fn(id)
			return manageActionResultMsg{action: "delete", user: id, out: out, err: err}
		}
	case "toggle":
		group, ok := m.selectedManageGroup()
		if !ok {
			m.setManageStatus("✗ no group selected", true)
			return m, nil
		}
		if m.onToggleGroup == nil {
			m.setManageStatus("✗ toggle handler not configured", true)
			return m, nil
		}
		fn := m.onToggleGroup
		jid := group.JID
		m.setManageStatus("… updating group", false)
		return m, func() tea.Msg {
			unlocked, err := fn(jid)
			return manageToggleMsg{jid: jid, unlocked: unlocked, err: err}
		}
	}
	return m, nil
}
