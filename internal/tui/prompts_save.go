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
func (m *Model) startPromptSave() tea.Cmd {
	path := m.promptFilePath()
	if path == "" {
		m.promptsStatus = "✗ no prompt file selected"
		m.promptsStatusErr = true
		return nil
	}
	content := strings.Join(m.promptsLines, "\n")
	m.promptsStatus = "saving…"
	m.promptsStatusErr = false
	return func() tea.Msg {
		if err := writeFileAtomic(path, []byte(content)); err != nil {
			return promptSavedMsg{err: err}
		}
		return promptSavedMsg{}
	}
}

// handlePromptSaved applies a completed async prompt save.
func (m Model) handlePromptSaved(msg promptSavedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.promptsStatus = "✗ " + msg.err.Error()
		m.promptsStatusErr = true
		return m, nil
	}
	m.promptsStatus = "✓ Saved (live!)"
	m.promptsStatusErr = false
	m.promptsDirty = false
	return m, nil
}
