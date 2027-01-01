package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// switchTab activates tab, triggering the same lazy load as clicking its
// tab pill. Switching to the already-active tab is a no-op (as with clicks).
func (model Model) switchTab(tab Tab) (tea.Model, tea.Cmd) {
	if model.activeTab == tab {
		return model, nil
	}
	if !model.guardDiscardUnsaved("switch-tab") {
		return model, nil
	}
	model.activeTab = tab
	model.configRevealSecret = false
	switch tab {
	case TabConfig:
		return model, model.startConfigLoad()
	case TabManage:
		model.manageLoaded = false
		return model, model.startManageRefresh()
	case TabPrompts:
		return model, model.ensurePromptsLoaded()
	}
	return model, nil
}

// tabSwitchKey reports whether msg is a global tab-switch key:
// alt+1/f1..alt+5/f5 select Dashboard/Config/Manage/Prompts/AIRaw. Alt+digit
// is checked via Mod/Code/Text as well as Keystroke()/String(), because
// String() hides the Alt modifier on some Alt+key presses (see isCopyKey).
func tabSwitchKey(message tea.KeyPressMsg) (Tab, bool) {
	switch message.Code {
	case tea.KeyF1:
		return TabDashboard, true
	case tea.KeyF2:
		return TabConfig, true
	case tea.KeyF3:
		return TabManage, true
	case tea.KeyF4:
		return TabPrompts, true
	case tea.KeyF5:
		return TabAIRaw, true
	}
	if message.Mod&tea.ModAlt != 0 && message.Mod&tea.ModCtrl == 0 {
		code := message.Code
		if code == 0 && len(message.Text) == 1 {
			code = rune(message.Text[0])
		}
		switch code {
		case '1':
			return TabDashboard, true
		case '2':
			return TabConfig, true
		case '3':
			return TabManage, true
		case '4':
			return TabPrompts, true
		case '5':
			return TabAIRaw, true
		}
	}
	for _, candidate := range []string{message.Keystroke(), message.String()} {
		switch candidate {
		case "alt+1", "f1":
			return TabDashboard, true
		case "alt+2", "f2":
			return TabConfig, true
		case "alt+3", "f3":
			return TabManage, true
		case "alt+4", "f4":
			return TabPrompts, true
		case "alt+5", "f5":
			return TabAIRaw, true
		}
	}
	return TabDashboard, false
}

// handleKey routes key presses to the active tab and the console input.
func (model Model) handleKey(message tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := message.String()

	if key == "ctrl+c" {
		if !model.guardBusyAction("quit") {
			return model, nil
		}
		return model.exitWith(ExitQuit)
	}
	if tab, ok := tabSwitchKey(message); ok {
		return model.switchTab(tab)
	}
	if model.activeTab == TabConfig {
		return model.handleConfigKey(message)
	}
	if model.activeTab == TabManage {
		if model.manageNotes.open {
			return model.handleManageNotesKey(message)
		}
		return model.handleManageKey(message)
	}
	if model.activeTab == TabPrompts {
		return model.handlePromptsKey(message)
	}
	if model.activeTab == TabAIRaw {
		return model.handleAIRawKey(message)
	}

	// Alt+F cycles the Logs filter (String() hides Alt on letter presses,
	// so check Keystroke()/Mod+Code like isCopyKey).
	if message.Keystroke() == "alt+f" ||
		(message.Mod&tea.ModAlt != 0 && message.Mod&tea.ModCtrl == 0 &&
			(message.Code == 'f' || message.Code == 'F' || message.Text == "f" || message.Text == "F")) {
		switch model.logFilter {
		case "all":
			model.logFilter = "ai"
		case "ai":
			model.logFilter = "wa"
		case "wa":
			model.logFilter = "err"
		default:
			model.logFilter = "all"
		}
		model.logScroll = 0
		model.logPaused = false
		return model, nil
	}

	// Ctrl+F toggles live Logs search input mode (Keystroke() plus Mod+Code,
	// like the Alt+F filter above).
	isLogSearchKey := message.Keystroke() == "ctrl+f" ||
		(message.Mod&tea.ModCtrl != 0 && message.Mod&tea.ModAlt == 0 &&
			(message.Code == 'f' || message.Code == 'F' || message.Text == "f" || message.Text == "F"))
	if isLogSearchKey {
		model.logSearching = true
		return model, nil
	}

	// While searching, printable characters edit the query; Enter keeps the
	// filter active, Esc clears it (see below when not searching).
	if model.logSearching {
		switch key {
		case "enter":
			model.logSearching = false
			return model, nil
		case "esc":
			model.logSearch = ""
			model.logSearching = false
			return model, nil
		case "backspace":
			if runes := []rune(model.logSearch); len(runes) > 0 {
				model.logSearch = string(runes[:len(runes)-1])
				model.logScroll = 0
				model.logPaused = false
			}
			return model, nil
		}
		if message.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			text := message.Text
			if text == "" {
				// Fall back to String() for messages carrying only Code.
				if key == "space" {
					text = " "
				} else if runes := []rune(key); len(runes) == 1 {
					text = key
				}
			}
			var builder strings.Builder
			for _, char := range text {
				if !unicode.IsControl(char) {
					builder.WriteRune(char)
				}
			}
			if builder.Len() > 0 {
				model.logSearch += builder.String()
				model.logScroll = 0
				model.logPaused = false
			}
		}
		return model, nil
	}

	switch key {
	case "enter":
		return model.runCommand()
	case "backspace":
		if len(model.input) > 0 {
			model.input = model.input[:len(model.input)-1]
		}
		return model, nil
	case "esc":
		if model.logSearch != "" {
			model.logSearch = ""
			model.logScroll = 0
			model.logPaused = false
			return model, nil
		}
		model.input = nil
		return model, nil
	case "up":
		if len(model.cmdHistory) > 0 {
			if model.cmdHistIdx == -1 {
				model.cmdDraft = string(model.input)
				model.cmdHistIdx = len(model.cmdHistory) - 1
			} else if model.cmdHistIdx > len(model.cmdHistory)-1 {
				model.cmdHistIdx = len(model.cmdHistory) - 1
			} else if model.cmdHistIdx > 0 {
				model.cmdHistIdx--
			}
			model.input = []rune(model.cmdHistory[model.cmdHistIdx])
		}
		return model, nil
	case "down":
		if model.cmdHistIdx != -1 {
			model.cmdHistIdx++
			if model.cmdHistIdx >= len(model.cmdHistory) || model.cmdHistIdx < 0 {
				model.cmdHistIdx = -1
				model.input = []rune(model.cmdDraft)
			} else {
				model.input = []rune(model.cmdHistory[model.cmdHistIdx])
			}
		}
		return model, nil
	case "pgup":
		model.logScroll = clampInt(model.logScroll+model.logPageStep(), 0, model.logScrollLimit())
		if model.logScroll > 0 {
			model.logPaused = true
		}
		return model, nil
	case "pgdown":
		model.logScroll = clampInt(model.logScroll-model.logPageStep(), 0, model.logScrollLimit())
		if model.logScroll == 0 {
			model.logPaused = false
		}
		return model, nil
	}

	// Printable text goes to the console input.
	switch key {
	case "space":
		model.input = append(model.input, ' ')
	case "":
	default:
		if !strings.Contains(key, "+") {
			model.input = append(model.input, []rune(key)...)
		}
	}
	return model, nil
}

// isCopyKey reports whether msg is the copy shortcut (alt+c or ctrl+y).
// Keystroke() is used because String() returns the plain text ("c") for
// Alt+letter presses, hiding the modifier. ctrl+c is never matched here:
// it stays the global quit key handled in handleKey.
func isCopyKey(message tea.KeyPressMsg) bool {
	switch message.Keystroke() {
	case "alt+c", "ctrl+y":
		return true
	}
	if message.Mod&tea.ModAlt != 0 && message.Mod&tea.ModCtrl == 0 {
		if message.Code == 'c' || message.Code == 'C' || message.Text == "c" || message.Text == "C" {
			return true
		}
	}
	if message.Mod&tea.ModCtrl != 0 && message.Mod&tea.ModAlt == 0 {
		if message.Code == 'y' || message.Code == 'Y' || message.Text == "y" || message.Text == "Y" {
			return true
		}
	}
	return false
}
