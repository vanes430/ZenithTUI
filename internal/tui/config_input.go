package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// handleConfigKey handles key presses while the Config tab is active. Typing
// edits the focused field and never reaches the Dashboard console input.
func (m Model) handleConfigKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if isCopyKey(msg) {
		return m.copyConfigField()
	}
	if msg.Keystroke() == "ctrl+r" ||
		(msg.Mod&tea.ModCtrl != 0 && (msg.Code == 'r' || msg.Code == 'R' || msg.Text == "r" || msg.Text == "R")) {
		m.configRevealSecret = !m.configRevealSecret
		return m, nil
	}
	focusedValid := m.configFocus >= 0 && m.configFocus < len(m.configFields)
	if focusedValid {
		f := &m.configFields[m.configFocus]
		if f.isBool {
			switch msg.String() {
			case "space", "left", "right", "enter":
				f.value = toggleConfigBoolValue(f.value)
				m.configDirty = true
				return m, nil
			}
			if msg.Text == " " {
				f.value = toggleConfigBoolValue(f.value)
				m.configDirty = true
				return m, nil
			}
		} else if isConfigReasoningEffortKey(f.key) {
			switch msg.String() {
			case "left":
				f.value = cycleConfigReasoningEffortValue(f.value, -1)
				m.configDirty = true
				return m, nil
			case "right":
				f.value = cycleConfigReasoningEffortValue(f.value, 1)
				m.configDirty = true
				return m, nil
			}
		}
	}
	switch msg.String() {
	case "ctrl+s":
		return m, m.startConfigSave(false)
	case "up", "shift+tab":
		m.moveConfigFocus(-1)
		return m, nil
	case "down", "tab":
		m.moveConfigFocus(1)
		return m, nil
	case "pgup":
		m.configScroll = clampInt(m.configScroll-m.configPageStep(), 0, m.configScrollLimit())
		return m, nil
	case "pgdown":
		m.configScroll = clampInt(m.configScroll+m.configPageStep(), 0, m.configScrollLimit())
		return m, nil
	case "ctrl+u":
		if focusedValid {
			f := &m.configFields[m.configFocus]
			if !f.isBool && !isConfigReasoningEffortKey(f.key) && f.value != "" {
				f.value = ""
				m.configDirty = true
			}
		}
		return m, nil
	case "backspace":
		if focusedValid {
			f := &m.configFields[m.configFocus]
			if !f.isBool && !isConfigReasoningEffortKey(f.key) && f.value != "" {
				r := []rune(f.value)
				f.value = string(r[:len(r)-1])
				m.configDirty = true
			}
		}
		return m, nil
	}
	if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && msg.Text != "" && focusedValid {
		f := &m.configFields[m.configFocus]
		if f.isBool || isConfigReasoningEffortKey(f.key) {
			return m, nil
		}
		var b strings.Builder
		for _, r := range msg.Text {
			if !unicode.IsControl(r) {
				b.WriteRune(r)
			}
		}
		if b.Len() > 0 {
			f.value += b.String()
			m.configDirty = true
		}
	}
	return m, nil
}

// handleConfigPaste inserts pasted text (flattened to one line) at the end
// of the focused field, where the Config cursor always sits, and marks the
// form dirty.
func (m Model) handleConfigPaste(content string) (tea.Model, tea.Cmd) {
	if m.configFocus < 0 || m.configFocus >= len(m.configFields) {
		return m, nil
	}
	if f := m.configFields[m.configFocus]; f.isBool || isConfigReasoningEffortKey(f.key) {
		return m, nil
	}
	flat := flattenPaste(content)
	if flat == "" {
		return m, nil
	}
	m.configFields[m.configFocus].value += flat
	m.configDirty = true
	return m, nil
}

// copyConfigField copies the focused field's value to the clipboard.
func (m Model) copyConfigField() (tea.Model, tea.Cmd) {
	if m.configFocus < 0 || m.configFocus >= len(m.configFields) {
		return m, nil
	}
	m.configStatus = "✓ Copied field value"
	m.configStatusErr = false
	return m, tea.SetClipboard(m.configFields[m.configFocus].value)
}

// handleConfigRightClick copies the focused field's value when right-clicking
// inside the Config panel (mirrors the Logs right-click copy).
func (m Model) handleConfigRightClick(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseRight {
		return m, nil
	}
	x, y, w, h := m.configPanelBounds()
	if msg.X < x || msg.X >= x+w || msg.Y < y || msg.Y >= y+h {
		return m, nil
	}
	return m.copyConfigField()
}

// handleConfigMouse handles left-click releases on the Config tab: the
// Save/Reload/Save & Restart pills and the editable field rows.
func (m Model) handleConfigMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	for _, p := range m.configPills() {
		if msg.Y == p.hit.y && msg.X >= p.hit.x && msg.X < p.hit.x+p.hit.w {
			switch p.action {
			case "reload":
				if m.guardDiscardUnsaved("reload") {
					return m, m.startConfigLoad()
				}
			case "save":
				return m, m.startConfigSave(false)
			case "restart":
				return m, m.startConfigSave(true)
			}
			return m, nil
		}
	}
	px, py, pw, ph := m.configPanelBounds()
	ix, iy, iw, ih := px+1, py+1, pw-2, ph-2
	if iw > 0 && ih > 0 && msg.X >= ix && msg.X < ix+iw && msg.Y >= iy && msg.Y < iy+ih {
		row := m.configScroll + (msg.Y - iy)
		for _, r := range configRows {
			if r.idx == row && r.kind == configRowField && r.fieldIdx >= 0 && r.fieldIdx < len(m.configFields) {
				if m.configFocus != r.fieldIdx {
					m.configRevealSecret = false
				}
				m.configFocus = r.fieldIdx
				m.ensureConfigFocusVisible()
				break
			}
		}
	}
	return m, nil
}

// handleConfigWheel scrolls the Config form with the mouse wheel.
func (m Model) handleConfigWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if msg.Y < tabHeight {
		return m, nil
	}
	switch msg.Button {
	case tea.MouseWheelUp:
		m.configScroll = clampInt(m.configScroll-3, 0, m.configScrollLimit())
	case tea.MouseWheelDown:
		m.configScroll = clampInt(m.configScroll+3, 0, m.configScrollLimit())
	}
	return m, nil
}

// moveConfigFocus moves field focus by delta, wrapping at the ends, and
// scrolls the form so the focused row stays visible.
func (m *Model) moveConfigFocus(delta int) {
	n := len(m.configFields)
	if n == 0 {
		return
	}
	next := (m.configFocus + delta + n) % n
	if next != m.configFocus {
		m.configRevealSecret = false
	}
	m.configFocus = next
	m.ensureConfigFocusVisible()
}

// ensureConfigFocusVisible adjusts configScroll so the focused field row is
// inside the visible Config content area.
func (m *Model) ensureConfigFocusVisible() {
	_, ih := m.configInnerSize()
	if ih <= 0 {
		return
	}
	row := 0
	for _, r := range configRows {
		if r.kind == configRowField && r.fieldIdx == m.configFocus {
			row = r.idx
			break
		}
	}
	if row < m.configScroll {
		m.configScroll = row
	}
	if row >= m.configScroll+ih {
		m.configScroll = row - ih + 1
	}
	m.configScroll = clampInt(m.configScroll, 0, max(0, len(configRows)-ih))
}
