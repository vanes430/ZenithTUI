package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// handleConfigKey handles key presses while the Config tab is active. Typing
// edits the focused field and never reaches the Dashboard console input.
func (model Model) handleConfigKey(message tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if isCopyKey(message) {
		return model.copyConfigField()
	}
	if message.Keystroke() == "ctrl+r" ||
		(message.Mod&tea.ModCtrl != 0 && (message.Code == 'r' || message.Code == 'R' || message.Text == "r" || message.Text == "R")) {
		model.configRevealSecret = !model.configRevealSecret
		return model, nil
	}
	focusedValid := model.configFocus >= 0 && model.configFocus < len(model.configFields)
	if focusedValid {
		field := &model.configFields[model.configFocus]
		if field.isBool {
			switch message.String() {
			case "space", "left", "right", "enter":
				field.value = toggleConfigBoolValue(field.value)
				model.configDirty = true
				return model, nil
			}
			if message.Text == " " {
				field.value = toggleConfigBoolValue(field.value)
				model.configDirty = true
				return model, nil
			}
		} else if isConfigReasoningEffortKey(field.key) {
			switch message.String() {
			case "left":
				field.value = cycleConfigReasoningEffortValue(field.value, -1)
				model.configDirty = true
				return model, nil
			case "right":
				field.value = cycleConfigReasoningEffortValue(field.value, 1)
				model.configDirty = true
				return model, nil
			}
		}
	}
	switch message.String() {
	case "ctrl+s":
		return model, model.startConfigSave(false)
	case "up", "shift+tab":
		model.moveConfigFocus(-1)
		return model, nil
	case "down", "tab":
		model.moveConfigFocus(1)
		return model, nil
	case "pgup":
		model.configScroll = clampInt(model.configScroll-model.configPageStep(), 0, model.configScrollLimit())
		return model, nil
	case "pgdown":
		model.configScroll = clampInt(model.configScroll+model.configPageStep(), 0, model.configScrollLimit())
		return model, nil
	case "ctrl+u":
		if focusedValid {
			field := &model.configFields[model.configFocus]
			if !field.isBool && !isConfigReasoningEffortKey(field.key) && field.value != "" {
				field.value = ""
				model.configDirty = true
			}
		}
		return model, nil
	case "backspace":
		if focusedValid {
			field := &model.configFields[model.configFocus]
			if !field.isBool && !isConfigReasoningEffortKey(field.key) && field.value != "" {
				runes := []rune(field.value)
				field.value = string(runes[:len(runes)-1])
				model.configDirty = true
			}
		}
		return model, nil
	}
	if message.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && message.Text != "" && focusedValid {
		field := &model.configFields[model.configFocus]
		if field.isBool || isConfigReasoningEffortKey(field.key) {
			return model, nil
		}
		var builder strings.Builder
		for _, char := range message.Text {
			if !unicode.IsControl(char) {
				builder.WriteRune(char)
			}
		}
		if builder.Len() > 0 {
			field.value += builder.String()
			model.configDirty = true
		}
	}
	return model, nil
}

// handleConfigPaste inserts pasted text (flattened to one line) at the end
// of the focused field, where the Config cursor always sits, and marks the
// form dirty.
func (model Model) handleConfigPaste(content string) (tea.Model, tea.Cmd) {
	if model.configFocus < 0 || model.configFocus >= len(model.configFields) {
		return model, nil
	}
	if field := model.configFields[model.configFocus]; field.isBool || isConfigReasoningEffortKey(field.key) {
		return model, nil
	}
	flat := flattenPaste(content)
	if flat == "" {
		return model, nil
	}
	model.configFields[model.configFocus].value += flat
	model.configDirty = true
	return model, nil
}

// copyConfigField copies the focused field's value to the clipboard.
func (model Model) copyConfigField() (tea.Model, tea.Cmd) {
	if model.configFocus < 0 || model.configFocus >= len(model.configFields) {
		return model, nil
	}
	model.configStatus = "✓ Copied field value"
	model.configStatusErr = false
	return model, tea.SetClipboard(model.configFields[model.configFocus].value)
}

// handleConfigRightClick copies the focused field's value when right-clicking
// inside the Config panel (mirrors the Logs right-click copy).
func (model Model) handleConfigRightClick(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if message.Button != tea.MouseRight {
		return model, nil
	}
	x, y, width, height := model.configPanelBounds()
	if message.X < x || message.X >= x+width || message.Y < y || message.Y >= y+height {
		return model, nil
	}
	return model.copyConfigField()
}

// handleConfigMouse handles left-click releases on the Config tab: the
// Save/Reload/Save & Restart pills and the editable field rows.
func (model Model) handleConfigMouse(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	for _, pill := range model.configPills() {
		if message.Y == pill.hit.y && message.X >= pill.hit.x && message.X < pill.hit.x+pill.hit.width {
			switch pill.action {
			case "reload":
				if model.guardDiscardUnsaved("reload") {
					return model, model.startConfigLoad()
				}
			case "save":
				return model, model.startConfigSave(false)
			case "restart":
				return model, model.startConfigSave(true)
			}
			return model, nil
		}
	}
	panelX, panelY, panelWidth, panelHeight := model.configPanelBounds()
	innerX, innerY, innerWidth, innerHeight := panelX+1, panelY+1, panelWidth-2, panelHeight-2
	if innerWidth > 0 && innerHeight > 0 && message.X >= innerX && message.X < innerX+innerWidth && message.Y >= innerY && message.Y < innerY+innerHeight {
		row := model.configScroll + (message.Y - innerY)
		for _, configRow := range configRows {
			if configRow.index == row && configRow.kind == configRowField && configRow.fieldIdx >= 0 && configRow.fieldIdx < len(model.configFields) {
				if model.configFocus != configRow.fieldIdx {
					model.configRevealSecret = false
				}
				model.configFocus = configRow.fieldIdx
				model.ensureConfigFocusVisible()
				break
			}
		}
	}
	return model, nil
}

// handleConfigWheel scrolls the Config form with the mouse wheel.
func (model Model) handleConfigWheel(message tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if message.Y < tabHeight {
		return model, nil
	}
	switch message.Button {
	case tea.MouseWheelUp:
		model.configScroll = clampInt(model.configScroll-3, 0, model.configScrollLimit())
	case tea.MouseWheelDown:
		model.configScroll = clampInt(model.configScroll+3, 0, model.configScrollLimit())
	}
	return model, nil
}

// moveConfigFocus moves field focus by delta, wrapping at the ends, and
// scrolls the form so the focused row stays visible.
func (model *Model) moveConfigFocus(delta int) {
	count := len(model.configFields)
	if count == 0 {
		return
	}
	next := (model.configFocus + delta + count) % count
	if next != model.configFocus {
		model.configRevealSecret = false
	}
	model.configFocus = next
	model.ensureConfigFocusVisible()
}

// ensureConfigFocusVisible adjusts configScroll so the focused field row is
// inside the visible Config content area.
func (model *Model) ensureConfigFocusVisible() {
	_, innerHeight := model.configInnerSize()
	if innerHeight <= 0 {
		return
	}
	row := 0
	for _, configRow := range configRows {
		if configRow.kind == configRowField && configRow.fieldIdx == model.configFocus {
			row = configRow.index
			break
		}
	}
	if row < model.configScroll {
		model.configScroll = row
	}
	if row >= model.configScroll+innerHeight {
		model.configScroll = row - innerHeight + 1
	}
	model.configScroll = clampInt(model.configScroll, 0, max(0, len(configRows)-innerHeight))
}
