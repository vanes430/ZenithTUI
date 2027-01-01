package tui

import (
	tea "charm.land/bubbletea/v2"
)

// activateManageButton runs one Manage tab capsule button.
func (model Model) activateManageButton(action string) (tea.Model, tea.Cmd) {
	switch action {
	case "refresh":
		return model, model.startManageRefresh()
	case "compact":
		user, ok := model.selectedManageUser()
		if !ok {
			model.setManageStatus("✗ no user selected", true)
			return model, nil
		}
		if model.onCompact == nil {
			model.setManageStatus("✗ compact handler not configured", true)
			return model, nil
		}
		handler := model.onCompact
		id := user.UserID
		model.setManageStatus("… compacting "+sanitizeText(id), false)
		return model, func() tea.Msg {
			out, err := handler(id)
			return manageActionResultMsg{action: "compact", user: id, out: out, err: err}
		}
	case "delete":
		user, ok := model.selectedManageUser()
		if !ok {
			model.setManageStatus("✗ no user selected", true)
			return model, nil
		}
		if model.onReset == nil {
			model.setManageStatus("✗ delete handler not configured", true)
			return model, nil
		}
		handler := model.onReset
		id := user.UserID
		model.setManageStatus("… deleting "+sanitizeText(id), false)
		return model, func() tea.Msg {
			out, err := handler(id)
			return manageActionResultMsg{action: "delete", user: id, out: out, err: err}
		}
	case "notes":
		return model.openManageNotes()
	case "toggle":
		group, ok := model.selectedManageGroup()
		if !ok {
			model.setManageStatus("✗ no group selected", true)
			return model, nil
		}
		if model.onToggleGroup == nil {
			model.setManageStatus("✗ toggle handler not configured", true)
			return model, nil
		}
		handler := model.onToggleGroup
		jid := group.JID
		model.setManageStatus("… updating group", false)
		return model, func() tea.Msg {
			unlocked, err := handler(jid)
			return manageToggleMsg{jid: jid, unlocked: unlocked, err: err}
		}
	}
	return model, nil
}
