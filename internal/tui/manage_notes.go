package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// manageNotesState is the Manage tab's group-notes editor modal state.
type manageNotesState struct {
	open      bool
	jid       string
	groupName string
	updated   string
	lines     []string
	cursorRow int
	cursorCol int
	scroll    int
	dirty     bool
	loading   bool
	status    string
	statusErr bool
}

type manageNotesLoadedMsg struct {
	jid     string
	content string
	err     error
}

type manageNotesSavedMsg struct {
	jid string
	err error
}

type manageNotesClearedMsg struct {
	jid string
	err error
}

// SetManageNotesHandlers registers the callbacks used by the Manage tab's
// group-notes viewer/editor.
func (model *Model) SetManageNotesHandlers(
	load func(jid string) (string, error),
	save func(jid, content string) error,
	clear func(jid string) error,
) {
	model.onManageNotesLoad = load
	model.onManageNotesSave = save
	model.onManageNotesClear = clear
}

// openManageNotes starts loading the selected group's notes into the modal.
func (model Model) openManageNotes() (tea.Model, tea.Cmd) {
	group, ok := model.selectedManageGroup()
	if !ok {
		model.setManageStatus("✗ no group selected", true)
		return model, nil
	}
	if model.onManageNotesLoad == nil {
		model.setManageStatus("✗ group notes handler not configured", true)
		return model, nil
	}
	name := sanitizeText(group.Name)
	if name == "" {
		name = sanitizeText(group.JID)
	}
	model.manageNotes = manageNotesState{
		open:      true,
		jid:       group.JID,
		groupName: name,
		updated:   group.NotesUpdated,
		lines:     []string{""},
		loading:   true,
		status:    "loading…",
	}
	loader := model.onManageNotesLoad
	jid := group.JID
	return model, func() tea.Msg {
		content, err := loader(jid)
		return manageNotesLoadedMsg{jid: jid, content: content, err: err}
	}
}

func (model Model) handleManageNotesLoaded(message manageNotesLoadedMsg) (tea.Model, tea.Cmd) {
	if !model.manageNotes.open || model.manageNotes.jid != message.jid {
		return model, nil
	}
	model.manageNotes.loading = false
	if message.err != nil {
		model.manageNotes.status = "✗ " + message.err.Error()
		model.manageNotes.statusErr = true
		return model, nil
	}
	content := strings.ReplaceAll(message.content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	model.manageNotes.lines = strings.Split(content, "\n")
	if len(model.manageNotes.lines) == 0 {
		model.manageNotes.lines = []string{""}
	}
	model.manageNotes.cursorRow = 0
	model.manageNotes.cursorCol = 0
	model.manageNotes.scroll = 0
	model.manageNotes.dirty = false
	model.manageNotes.status = ""
	model.manageNotes.statusErr = false
	return model, nil
}

func (model Model) handleManageNotesSaved(message manageNotesSavedMsg) (tea.Model, tea.Cmd) {
	if !model.manageNotes.open || model.manageNotes.jid != message.jid {
		return model, nil
	}
	if message.err != nil {
		model.manageNotes.status = "✗ " + message.err.Error()
		model.manageNotes.statusErr = true
		return model, nil
	}
	model.manageNotes.dirty = false
	model.manageNotes.status = "✓ Saved"
	model.manageNotes.statusErr = false
	return model, model.startManageRefresh()
}

func (model Model) handleManageNotesCleared(message manageNotesClearedMsg) (tea.Model, tea.Cmd) {
	if !model.manageNotes.open || model.manageNotes.jid != message.jid {
		return model, nil
	}
	if message.err != nil {
		model.manageNotes.status = "✗ " + message.err.Error()
		model.manageNotes.statusErr = true
		return model, nil
	}
	model.manageNotes.lines = []string{""}
	model.manageNotes.cursorRow = 0
	model.manageNotes.cursorCol = 0
	model.manageNotes.scroll = 0
	model.manageNotes.dirty = false
	model.manageNotes.status = "✓ Cleared"
	model.manageNotes.statusErr = false
	return model, model.startManageRefresh()
}

// handleManageNotesKey handles key presses while the notes modal is open.
func (model Model) handleManageNotesKey(message tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := message.String()
	switch key {
	case "ctrl+s":
		if model.onManageNotesSave == nil || model.manageNotes.loading {
			return model, nil
		}
		jid := model.manageNotes.jid
		content := strings.Join(model.manageNotes.lines, "\n")
		saver := model.onManageNotesSave
		model.manageNotes.status = "saving…"
		model.manageNotes.statusErr = false
		return model, func() tea.Msg {
			return manageNotesSavedMsg{jid: jid, err: saver(jid, content)}
		}
	case "ctrl+x":
		if model.onManageNotesClear == nil || model.manageNotes.loading {
			return model, nil
		}
		if !model.manageNotesConfirm("clear-manage-notes", "⚠ Press Ctrl+X again within 5s to clear group notes") {
			return model, nil
		}
		jid := model.manageNotes.jid
		clearer := model.onManageNotesClear
		model.manageNotes.status = "clearing…"
		model.manageNotes.statusErr = false
		return model, func() tea.Msg {
			return manageNotesClearedMsg{jid: jid, err: clearer(jid)}
		}
	case "esc":
		if model.manageNotes.dirty && !model.manageNotesConfirm("close-manage-notes", "⚠ Unsaved changes — press Esc again within 5s to discard") {
			return model, nil
		}
		model.manageNotes = manageNotesState{}
		return model, nil
	case "up":
		model.moveManageNotesCursor(-1, 0)
	case "down":
		model.moveManageNotesCursor(1, 0)
	case "left":
		model.moveManageNotesCursor(0, -1)
	case "right":
		model.moveManageNotesCursor(0, 1)
	case "home":
		model.manageNotes.cursorCol = 0
	case "end":
		model.manageNotes.cursorCol = len([]rune(model.manageNotesCurrentLine()))
	case "pgup":
		model.moveManageNotesCursor(-model.manageNotesBodyHeight(), 0)
	case "pgdown":
		model.moveManageNotesCursor(model.manageNotesBodyHeight(), 0)
	case "enter":
		model.manageNotesInsertNewline()
	case "backspace":
		model.manageNotesBackspace()
	case "delete":
		model.manageNotesDelete()
	default:
		if message.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && message.Text != "" {
			model.insertManageNotesText(message.Text)
		}
	}
	model.ensureManageNotesCursorVisible()
	return model, nil
}

// manageNotesConfirm implements a 5-second repeat-to-confirm guard for modal
// destructive/close actions using the shared pending-confirm slot.
func (model *Model) manageNotesConfirm(action, warning string) bool {
	if model.pendingConfirmAction == action && time.Now().Before(model.pendingConfirmUntil) {
		model.pendingConfirmAction = ""
		return true
	}
	model.pendingConfirmAction = action
	model.pendingConfirmUntil = time.Now().Add(5 * time.Second)
	model.manageNotes.status = warning
	model.manageNotes.statusErr = true
	return false
}

// handleManageNotesPaste splices pasted text preserving line breaks.
func (model Model) handleManageNotesPaste(content string) (tea.Model, tea.Cmd) {
	model.insertManageNotesText(content)
	model.ensureManageNotesCursorVisible()
	return model, nil
}
