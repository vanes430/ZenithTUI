package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// switchTab activates tab, triggering the same lazy load as clicking its
// tab pill. Switching to the already-active tab is a no-op (as with clicks).
func (m Model) switchTab(tab Tab) (tea.Model, tea.Cmd) {
	if m.activeTab == tab {
		return m, nil
	}
	if !m.guardDiscardUnsaved("switch-tab") {
		return m, nil
	}
	m.activeTab = tab
	m.configRevealSecret = false
	switch tab {
	case TabConfig:
		return m, m.startConfigLoad()
	case TabManage:
		m.manageLoaded = false
		return m, m.startManageRefresh()
	case TabPrompts:
		return m, m.ensurePromptsLoaded()
	}
	return m, nil
}

// tabSwitchKey reports whether msg is a global tab-switch key:
// alt+1/f1..alt+5/f5 select Dashboard/Config/Manage/Prompts/AIRaw. Alt+digit
// is checked via Mod/Code/Text as well as Keystroke()/String(), because
// String() hides the Alt modifier on some Alt+key presses (see isCopyKey).
func tabSwitchKey(msg tea.KeyPressMsg) (Tab, bool) {
	switch msg.Code {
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
	if msg.Mod&tea.ModAlt != 0 && msg.Mod&tea.ModCtrl == 0 {
		code := msg.Code
		if code == 0 && len(msg.Text) == 1 {
			code = rune(msg.Text[0])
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
	for _, s := range []string{msg.Keystroke(), msg.String()} {
		switch s {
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
func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "ctrl+c" {
		if !m.guardBusyAction("quit") {
			return m, nil
		}
		return m.exitWith(ExitQuit)
	}
	if tab, ok := tabSwitchKey(msg); ok {
		return m.switchTab(tab)
	}
	if m.activeTab == TabConfig {
		return m.handleConfigKey(msg)
	}
	if m.activeTab == TabManage {
		return m.handleManageKey(msg)
	}
	if m.activeTab == TabPrompts {
		return m.handlePromptsKey(msg)
	}
	if m.activeTab == TabAIRaw {
		return m.handleAIRawKey(msg)
	}

	// Alt+F cycles the Logs filter (String() hides Alt on letter presses,
	// so check Keystroke()/Mod+Code like isCopyKey).
	if msg.Keystroke() == "alt+f" ||
		(msg.Mod&tea.ModAlt != 0 && msg.Mod&tea.ModCtrl == 0 &&
			(msg.Code == 'f' || msg.Code == 'F' || msg.Text == "f" || msg.Text == "F")) {
		switch m.logFilter {
		case "all":
			m.logFilter = "ai"
		case "ai":
			m.logFilter = "wa"
		case "wa":
			m.logFilter = "err"
		default:
			m.logFilter = "all"
		}
		m.logScroll = 0
		m.logPaused = false
		return m, nil
	}

	// Ctrl+F toggles live Logs search input mode (Keystroke() plus Mod+Code,
	// like the Alt+F filter above).
	isLogSearchKey := msg.Keystroke() == "ctrl+f" ||
		(msg.Mod&tea.ModCtrl != 0 && msg.Mod&tea.ModAlt == 0 &&
			(msg.Code == 'f' || msg.Code == 'F' || msg.Text == "f" || msg.Text == "F"))
	if isLogSearchKey {
		m.logSearching = true
		return m, nil
	}

	// While searching, printable characters edit the query; Enter keeps the
	// filter active, Esc clears it (see below when not searching).
	if m.logSearching {
		switch key {
		case "enter":
			m.logSearching = false
			return m, nil
		case "esc":
			m.logSearch = ""
			m.logSearching = false
			return m, nil
		case "backspace":
			if r := []rune(m.logSearch); len(r) > 0 {
				m.logSearch = string(r[:len(r)-1])
				m.logScroll = 0
				m.logPaused = false
			}
			return m, nil
		}
		if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			text := msg.Text
			if text == "" {
				// Fall back to String() for messages carrying only Code.
				if key == "space" {
					text = " "
				} else if rs := []rune(key); len(rs) == 1 {
					text = key
				}
			}
			var b strings.Builder
			for _, r := range text {
				if !unicode.IsControl(r) {
					b.WriteRune(r)
				}
			}
			if b.Len() > 0 {
				m.logSearch += b.String()
				m.logScroll = 0
				m.logPaused = false
			}
		}
		return m, nil
	}

	switch key {
	case "enter":
		return m.runCommand()
	case "backspace":
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
		return m, nil
	case "esc":
		if m.logSearch != "" {
			m.logSearch = ""
			m.logScroll = 0
			m.logPaused = false
			return m, nil
		}
		m.input = nil
		return m, nil
	case "up":
		if len(m.cmdHistory) > 0 {
			if m.cmdHistIdx == -1 {
				m.cmdDraft = string(m.input)
				m.cmdHistIdx = len(m.cmdHistory) - 1
			} else if m.cmdHistIdx > len(m.cmdHistory)-1 {
				m.cmdHistIdx = len(m.cmdHistory) - 1
			} else if m.cmdHistIdx > 0 {
				m.cmdHistIdx--
			}
			m.input = []rune(m.cmdHistory[m.cmdHistIdx])
		}
		return m, nil
	case "down":
		if m.cmdHistIdx != -1 {
			m.cmdHistIdx++
			if m.cmdHistIdx >= len(m.cmdHistory) || m.cmdHistIdx < 0 {
				m.cmdHistIdx = -1
				m.input = []rune(m.cmdDraft)
			} else {
				m.input = []rune(m.cmdHistory[m.cmdHistIdx])
			}
		}
		return m, nil
	case "pgup":
		m.logScroll = clampInt(m.logScroll+m.logPageStep(), 0, m.logScrollLimit())
		if m.logScroll > 0 {
			m.logPaused = true
		}
		return m, nil
	case "pgdown":
		m.logScroll = clampInt(m.logScroll-m.logPageStep(), 0, m.logScrollLimit())
		if m.logScroll == 0 {
			m.logPaused = false
		}
		return m, nil
	}

	// Printable text goes to the console input.
	switch key {
	case "space":
		m.input = append(m.input, ' ')
	case "":
	default:
		if !strings.Contains(key, "+") {
			m.input = append(m.input, []rune(key)...)
		}
	}
	return m, nil
}

// handlePaste routes bracketed-paste text to the active tab: the focused
// Config field, the Prompts editor cursor, or the Dashboard console input.
func (m Model) handlePaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	switch m.activeTab {
	case TabConfig:
		return m.handleConfigPaste(msg.Content)
	case TabPrompts:
		return m.handlePromptsPaste(msg.Content)
	case TabManage, TabAIRaw:
		return m, nil
	default:
		flat := flattenPaste(msg.Content)
		if flat == "" {
			return m, nil
		}
		m.input = append(m.input, []rune(flat)...)
		return m, nil
	}
}

// flattenPaste turns pasted text into a single line: ANSI/control runes are
// stripped and every newline (CRLF, CR, or LF) and tab becomes one space.
func flattenPaste(s string) string {
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// isCopyKey reports whether msg is the copy shortcut (alt+c or ctrl+y).
// Keystroke() is used because String() returns the plain text ("c") for
// Alt+letter presses, hiding the modifier. ctrl+c is never matched here:
// it stays the global quit key handled in handleKey.
func isCopyKey(msg tea.KeyPressMsg) bool {
	switch msg.Keystroke() {
	case "alt+c", "ctrl+y":
		return true
	}
	if msg.Mod&tea.ModAlt != 0 && msg.Mod&tea.ModCtrl == 0 {
		if msg.Code == 'c' || msg.Code == 'C' || msg.Text == "c" || msg.Text == "C" {
			return true
		}
	}
	if msg.Mod&tea.ModCtrl != 0 && msg.Mod&tea.ModAlt == 0 {
		if msg.Code == 'y' || msg.Code == 'Y' || msg.Text == "y" || msg.Text == "Y" {
			return true
		}
	}
	return false
}

// guardBusyAction reports whether a disruptive action may proceed now.
// While workers are busy it defers the first attempt, logging a warning and
// allowing the same action to force through when triggered again within 5s.
func (m *Model) guardBusyAction(action string) bool {
	if m.workerBusy == 0 && m.workerQueued == 0 {
		m.pendingConfirmAction = ""
		return true
	}
	if m.pendingConfirmAction == action && time.Now().Before(m.pendingConfirmUntil) {
		m.pendingConfirmAction = ""
		return true
	}
	m.pendingConfirmAction = action
	m.pendingConfirmUntil = time.Now().Add(5 * time.Second)
	m.addLog("warn", fmt.Sprintf("⚠ %d worker(s) busy (%d queued) — trigger %s again within 5s to force", m.workerBusy, m.workerQueued, action))
	return false
}

// guardDiscardUnsaved reports whether an action that would discard unsaved
// Config or Prompts edits may proceed now. When the active tab is dirty it
// defers the first attempt with a warning status on that tab, allowing the
// same action to force through when triggered again within 5s (mirroring
// guardBusyAction).
func (m *Model) guardDiscardUnsaved(action string) bool {
	dirty := (m.activeTab == TabConfig && m.configDirty) ||
		(m.activeTab == TabPrompts && m.promptsDirty)
	if !dirty {
		return true
	}
	if m.pendingConfirmAction == action && time.Now().Before(m.pendingConfirmUntil) {
		m.pendingConfirmAction = ""
		return true
	}
	m.pendingConfirmAction = action
	m.pendingConfirmUntil = time.Now().Add(5 * time.Second)
	if m.activeTab == TabConfig {
		m.configStatus = "⚠ Unsaved changes — repeat within 5s to discard"
		m.configStatusErr = true
	} else {
		m.promptsStatus = "⚠ Unsaved changes — repeat within 5s to discard"
		m.promptsStatusErr = true
	}
	return false
}
