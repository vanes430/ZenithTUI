package tui

import (
	"fmt"
	"time"
)

// guardBusyAction reports whether a disruptive action may proceed now.
// While workers are busy it defers the first attempt, logging a warning and
// allowing the same action to force through when triggered again within 5s.
func (model *Model) guardBusyAction(action string) bool {
	if model.workerBusy == 0 && model.workerQueued == 0 {
		model.pendingConfirmAction = ""
		return true
	}
	if model.pendingConfirmAction == action && time.Now().Before(model.pendingConfirmUntil) {
		model.pendingConfirmAction = ""
		return true
	}
	model.pendingConfirmAction = action
	model.pendingConfirmUntil = time.Now().Add(5 * time.Second)
	model.addLog("warn", fmt.Sprintf("⚠ %d worker(s) busy (%d queued) — trigger %s again within 5s to force", model.workerBusy, model.workerQueued, action))
	return false
}

// guardDiscardUnsaved reports whether an action that would discard unsaved
// Config or Prompts edits may proceed now. When the active tab is dirty it
// defers the first attempt with a warning status on that tab, allowing the
// same action to force through when triggered again within 5s (mirroring
// guardBusyAction).
func (model *Model) guardDiscardUnsaved(action string) bool {
	dirty := (model.activeTab == TabConfig && model.configDirty) ||
		(model.activeTab == TabPrompts && model.promptsDirty)
	if !dirty {
		return true
	}
	if model.pendingConfirmAction == action && time.Now().Before(model.pendingConfirmUntil) {
		model.pendingConfirmAction = ""
		return true
	}
	model.pendingConfirmAction = action
	model.pendingConfirmUntil = time.Now().Add(5 * time.Second)
	if model.activeTab == TabConfig {
		model.configStatus = "⚠ Unsaved changes — repeat within 5s to discard"
		model.configStatusErr = true
	} else {
		model.promptsStatus = "⚠ Unsaved changes — repeat within 5s to discard"
		model.promptsStatusErr = true
	}
	return false
}
