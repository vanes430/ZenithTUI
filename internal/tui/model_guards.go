package tui

import (
	"fmt"
	"time"
)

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
