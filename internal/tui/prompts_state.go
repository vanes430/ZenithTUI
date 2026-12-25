package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// SetPromptsDir sets the directory of *.md prompt files shown in the Prompts
// tab. Changing the directory invalidates any previously loaded listing.
func (m *Model) SetPromptsDir(dir string) {
	if m.promptsDir == dir {
		return
	}
	m.promptsDir = dir
	m.promptsLoaded = false
}

// promptsListMsg carries the async result of listing the prompts directory
// and reading the first (selected) file into the editor.
type promptsListMsg struct {
	files     []string
	firstFile string
	lines     []string
	err       error
}

// promptFileMsg carries the async result of reading one prompt file.
type promptFileMsg struct {
	idx   int
	name  string
	lines []string
	err   error
}

// promptSavedMsg carries the async result of saving the current prompt file.
type promptSavedMsg struct {
	err error
}

// ensurePromptsLoaded lazily loads the prompt file listing the first time the
// Prompts tab is opened.
func (m *Model) ensurePromptsLoaded() tea.Cmd {
	if m.promptsLoaded {
		return nil
	}
	return m.startPromptsLoad()
}

// startPromptsLoad resets the editor state and launches an async read of the
// prompts directory (sorted *.md files) plus the previously selected file so
// Update never blocks on disk I/O. It is called on tab open and Reload.
func (m *Model) startPromptsLoad() tea.Cmd {
	m.promptsLoaded = true
	m.promptsErr = ""
	previous := m.promptsCurrent
	m.promptsFiles = nil
	m.promptsFocus = 0
	m.promptsListScroll = 0
	m.promptsCursorRow = 0
	m.promptsCursorCol = 0
	m.promptsScroll = 0
	m.promptsHScroll = 0
	m.promptsDirty = false

	if m.promptsDir == "" {
		m.promptsErr = "prompts dir not set"
		m.promptsCurrent = ""
		m.promptsLines = nil
		m.promptsStatus = ""
		m.promptsStatusErr = false
		return nil
	}
	m.promptsStatus = "loading…"
	m.promptsStatusErr = false
	dir := m.promptsDir
	return func() tea.Msg {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return promptsListMsg{err: err}
		}
		files := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".md") {
				continue
			}
			files = append(files, name)
		}
		sort.Strings(files)
		if len(files) == 0 {
			return promptsListMsg{files: files}
		}
		idx := 0
		if previous != "" {
			for i, name := range files {
				if name == previous {
					idx = i
					break
				}
			}
		}
		name := files[idx]
		path := filepath.Join(dir, filepath.Base(name))
		data, err := os.ReadFile(path)
		if err != nil {
			return promptsListMsg{files: files, firstFile: name, err: err}
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		lines := strings.Split(text, "\n")
		if len(lines) == 0 {
			lines = []string{""}
		}
		return promptsListMsg{files: files, firstFile: name, lines: lines}
	}
}

// handlePromptsList applies a completed async prompts listing load.
func (m Model) handlePromptsList(msg promptsListMsg) (tea.Model, tea.Cmd) {
	m.promptsStatus = ""
	m.promptsStatusErr = false
	m.promptsFiles = msg.files
	if msg.err != nil {
		m.promptsErr = msg.err.Error()
		if msg.firstFile != "" {
			for i, name := range msg.files {
				if name == msg.firstFile {
					m.promptsFocus = i
					break
				}
			}
			m.promptsCurrent = msg.firstFile
		} else {
			m.promptsCurrent = ""
		}
		m.promptsLines = nil
		return m, nil
	}
	m.promptsErr = ""
	m.promptsCurrent = msg.firstFile
	m.promptsLines = msg.lines
	if msg.firstFile != "" {
		for i, name := range msg.files {
			if name == msg.firstFile {
				m.promptsFocus = i
				break
			}
		}
		l := m.promptsLayout()
		if l.ok && l.bodyH > 0 {
			m.promptsListScroll = ensurePromptsVisible(m.promptsFocus, m.promptsListScroll, l.bodyH, len(m.promptsFiles))
		}
	}
	return m, nil
}

// startPromptFileLoad resets the editor navigation and launches an async
// read of files[idx] from disk so Update never blocks on disk I/O.
func (m *Model) startPromptFileLoad(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.promptsFiles) {
		return nil
	}
	m.promptsFocus = idx
	name := m.promptsFiles[idx]
	m.promptsCurrent = name
	m.promptsErr = ""
	m.promptsCursorRow = 0
	m.promptsCursorCol = 0
	m.promptsScroll = 0
	m.promptsHScroll = 0
	m.promptsDirty = false
	m.promptsStatus = "loading…"
	m.promptsStatusErr = false
	path := filepath.Join(m.promptsDir, filepath.Base(name))
	return func() tea.Msg {
		data, err := os.ReadFile(path)
		if err != nil {
			return promptFileMsg{idx: idx, name: name, err: err}
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		lines := strings.Split(text, "\n")
		if len(lines) == 0 {
			lines = []string{""}
		}
		return promptFileMsg{idx: idx, name: name, lines: lines}
	}
}

// handlePromptFile applies a completed async prompt file read.
func (m Model) handlePromptFile(msg promptFileMsg) (tea.Model, tea.Cmd) {
	m.promptsCurrent = msg.name
	m.promptsStatus = ""
	m.promptsStatusErr = false
	if msg.err != nil {
		m.promptsErr = msg.err.Error()
		m.promptsLines = nil
		return m, nil
	}
	m.promptsErr = ""
	m.promptsLines = msg.lines
	l := m.promptsLayout()
	if l.ok && l.bodyH > 0 {
		m.promptsListScroll = ensurePromptsVisible(m.promptsFocus, m.promptsListScroll, l.bodyH, len(m.promptsFiles))
	}
	return m, nil
}

// promptFilePath returns the safe on-disk path of the currently edited file.
func (m Model) promptFilePath() string {
	if m.promptsCurrent == "" {
		return ""
	}
	return filepath.Join(m.promptsDir, filepath.Base(m.promptsCurrent))
}

// promptsSelectedFileSize returns the on-disk size of the current prompt
// file, falling back to the editor content length when the file cannot be
// stat'ed (e.g. a manually constructed model in tests).
func (m Model) promptsSelectedFileSize() (int64, bool) {
	if path := m.promptFilePath(); path != "" {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return info.Size(), true
		}
	}
	if m.promptsCurrent == "" {
		return 0, false
	}
	return int64(len(strings.Join(m.promptsLines, "\n"))), true
}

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
