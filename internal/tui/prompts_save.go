package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// writeFileAtomic writes data to path via a synced temporary file in the same
// directory followed by an atomic rename.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	perm := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	remove := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		remove()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		remove()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}

// startPromptSave launches an async atomic write of the editor contents to
// the current prompt file so Update never blocks on disk I/O. HotPrompt
// reloads it on mtime change.
func (model *Model) startPromptSave() tea.Cmd {
	path := model.promptFilePath()
	if path == "" {
		model.promptsStatus = "✗ no prompt file selected"
		model.promptsStatusErr = true
		return nil
	}
	content := strings.Join(model.promptsLines, "\n")
	model.promptsStatus = "saving…"
	model.promptsStatusErr = false
	return func() tea.Msg {
		if err := writeFileAtomic(path, []byte(content)); err != nil {
			return promptSavedMsg{err: err}
		}
		return promptSavedMsg{}
	}
}

// handlePromptSaved applies a completed async prompt save.
func (model Model) handlePromptSaved(message promptSavedMsg) (tea.Model, tea.Cmd) {
	if message.err != nil {
		model.promptsStatus = "✗ " + message.err.Error()
		model.promptsStatusErr = true
		return model, nil
	}
	model.promptsStatus = "✓ Saved (live!)"
	model.promptsStatusErr = false
	model.promptsDirty = false
	return model, nil
}
