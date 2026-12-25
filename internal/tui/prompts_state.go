package tui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// SetPromptsDir sets the directory of *.md prompt files shown in the Prompts
// tab. Changing the directory invalidates any previously loaded listing.
func (model *Model) SetPromptsDir(dir string) {
	if model.promptsDir == dir {
		return
	}
	model.promptsDir = dir
	model.promptsLoaded = false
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
	index int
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
func (model *Model) ensurePromptsLoaded() tea.Cmd {
	if model.promptsLoaded {
		return nil
	}
	return model.startPromptsLoad()
}

// startPromptsLoad resets the editor state and launches an async read of the
// prompts directory (sorted *.md files) plus the previously selected file so
// Update never blocks on disk I/O. It is called on tab open and Reload.
func (model *Model) startPromptsLoad() tea.Cmd {
	model.promptsLoaded = true
	model.promptsErr = ""
	previous := model.promptsCurrent
	model.promptsFiles = nil
	model.promptsFocus = 0
	model.promptsListScroll = 0
	model.promptsCursorRow = 0
	model.promptsCursorCol = 0
	model.promptsScroll = 0
	model.promptsHScroll = 0
	model.promptsDirty = false

	if model.promptsDir == "" {
		model.promptsErr = "prompts dir not set"
		model.promptsCurrent = ""
		model.promptsLines = nil
		model.promptsStatus = ""
		model.promptsStatusErr = false
		return nil
	}
	model.promptsStatus = "loading…"
	model.promptsStatusErr = false
	dir := model.promptsDir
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
		index := 0
		if previous != "" {
			for i, name := range files {
				if name == previous {
					index = i
					break
				}
			}
		}
		name := files[index]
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
func (model Model) handlePromptsList(message promptsListMsg) (tea.Model, tea.Cmd) {
	model.promptsStatus = ""
	model.promptsStatusErr = false
	model.promptsFiles = message.files
	if message.err != nil {
		model.promptsErr = message.err.Error()
		if message.firstFile != "" {
			for i, name := range message.files {
				if name == message.firstFile {
					model.promptsFocus = i
					break
				}
			}
			model.promptsCurrent = message.firstFile
		} else {
			model.promptsCurrent = ""
		}
		model.promptsLines = nil
		return model, nil
	}
	model.promptsErr = ""
	model.promptsCurrent = message.firstFile
	model.promptsLines = message.lines
	if message.firstFile != "" {
		for i, name := range message.files {
			if name == message.firstFile {
				model.promptsFocus = i
				break
			}
		}
		layout := model.promptsLayout()
		if layout.ok && layout.bodyHeight > 0 {
			model.promptsListScroll = ensurePromptsVisible(model.promptsFocus, model.promptsListScroll, layout.bodyHeight, len(model.promptsFiles))
		}
	}
	return model, nil
}

// startPromptFileLoad resets the editor navigation and launches an async
// read of files[idx] from disk so Update never blocks on disk I/O.
func (model *Model) startPromptFileLoad(index int) tea.Cmd {
	if index < 0 || index >= len(model.promptsFiles) {
		return nil
	}
	model.promptsFocus = index
	name := model.promptsFiles[index]
	model.promptsCurrent = name
	model.promptsErr = ""
	model.promptsCursorRow = 0
	model.promptsCursorCol = 0
	model.promptsScroll = 0
	model.promptsHScroll = 0
	model.promptsDirty = false
	model.promptsStatus = "loading…"
	model.promptsStatusErr = false
	path := filepath.Join(model.promptsDir, filepath.Base(name))
	return func() tea.Msg {
		data, err := os.ReadFile(path)
		if err != nil {
			return promptFileMsg{index: index, name: name, err: err}
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		lines := strings.Split(text, "\n")
		if len(lines) == 0 {
			lines = []string{""}
		}
		return promptFileMsg{index: index, name: name, lines: lines}
	}
}

// handlePromptFile applies a completed async prompt file read.
func (model Model) handlePromptFile(message promptFileMsg) (tea.Model, tea.Cmd) {
	model.promptsCurrent = message.name
	model.promptsStatus = ""
	model.promptsStatusErr = false
	if message.err != nil {
		model.promptsErr = message.err.Error()
		model.promptsLines = nil
		return model, nil
	}
	model.promptsErr = ""
	model.promptsLines = message.lines
	layout := model.promptsLayout()
	if layout.ok && layout.bodyHeight > 0 {
		model.promptsListScroll = ensurePromptsVisible(model.promptsFocus, model.promptsListScroll, layout.bodyHeight, len(model.promptsFiles))
	}
	return model, nil
}

// promptFilePath returns the safe on-disk path of the currently edited file.
func (model Model) promptFilePath() string {
	if model.promptsCurrent == "" {
		return ""
	}
	return filepath.Join(model.promptsDir, filepath.Base(model.promptsCurrent))
}

// promptsSelectedFileSize returns the on-disk size of the current prompt
// file, falling back to the editor content length when the file cannot be
// stat'ed (e.g. a manually constructed model in tests).
func (model Model) promptsSelectedFileSize() (int64, bool) {
	if path := model.promptFilePath(); path != "" {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return info.Size(), true
		}
	}
	if model.promptsCurrent == "" {
		return 0, false
	}
	return int64(len(strings.Join(model.promptsLines, "\n"))), true
}
