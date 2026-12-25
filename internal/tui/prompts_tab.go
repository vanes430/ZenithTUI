package tui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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

// handlePromptsKey handles key presses while the Prompts tab is active:
// ctrl+s saves, arrows/typing edit the focused prompt file, and tab cycles
// through the sorted file list.
func (m Model) handlePromptsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if isCopyKey(msg) {
		return m.copyPrompt()
	}
	switch msg.String() {
	case "ctrl+s":
		return m, m.startPromptSave()
	case "tab":
		if len(m.promptsFiles) > 0 && (m.promptsFocus+1)%len(m.promptsFiles) != m.promptsFocus {
			if m.guardDiscardUnsaved("switch-file") {
				return m, m.startPromptFileLoad((m.promptsFocus + 1) % len(m.promptsFiles))
			}
		}
		return m, nil
	case "shift+tab":
		if len(m.promptsFiles) > 0 && (m.promptsFocus-1+len(m.promptsFiles))%len(m.promptsFiles) != m.promptsFocus {
			if m.guardDiscardUnsaved("switch-file") {
				return m, m.startPromptFileLoad((m.promptsFocus - 1 + len(m.promptsFiles)) % len(m.promptsFiles))
			}
		}
		return m, nil
	case "up":
		m.movePromptsCursor(-1, 0)
		m.ensurePromptsCursorVisible()
		return m, nil
	case "down":
		m.movePromptsCursor(1, 0)
		m.ensurePromptsCursorVisible()
		return m, nil
	case "left":
		m.movePromptsCursor(0, -1)
		m.ensurePromptsCursorVisible()
		return m, nil
	case "right":
		m.movePromptsCursor(0, 1)
		m.ensurePromptsCursorVisible()
		return m, nil
	case "home":
		m.promptsCursorCol = 0
		m.ensurePromptsCursorVisible()
		return m, nil
	case "end":
		if len(m.promptsLines) > 0 {
			row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
			m.promptsCursorCol = len([]rune(m.promptsLines[row]))
		}
		m.ensurePromptsCursorVisible()
		return m, nil
	case "ctrl+home":
		if len(m.promptsLines) > 0 {
			m.promptsCursorRow = 0
			m.promptsCursorCol = 0
			m.ensurePromptsCursorVisible()
		}
		return m, nil
	case "ctrl+end":
		if len(m.promptsLines) > 0 {
			m.promptsCursorRow = len(m.promptsLines) - 1
			m.promptsCursorCol = len([]rune(m.promptsLines[m.promptsCursorRow]))
			m.ensurePromptsCursorVisible()
		}
		return m, nil
	case "enter":
		m.insertPromptNewline()
		m.ensurePromptsCursorVisible()
		return m, nil
	case "backspace":
		m.deletePromptBackward()
		m.ensurePromptsCursorVisible()
		return m, nil
	case "delete":
		m.deletePromptForward()
		m.ensurePromptsCursorVisible()
		return m, nil
	case "pgup", "pgdown":
		l := m.promptsLayout()
		if l.ok && l.bodyH > 0 {
			step := max(1, l.bodyH)
			delta := -step
			if msg.String() == "pgdown" {
				delta = step
			}
			m.promptsScroll = clampInt(m.promptsScroll+delta, 0, max(0, len(m.promptsLines)-l.bodyH))
		}
		return m, nil
	}

	if m.promptsCurrent == "" || len(m.promptsLines) == 0 {
		return m, nil
	}
	if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && msg.Text != "" {
		for _, r := range msg.Text {
			if r == '\r' {
				continue
			}
			if r == '\n' {
				m.insertPromptNewline()
				continue
			}
			if unicode.IsControl(r) {
				continue
			}
			m.insertPromptRune(r)
		}
		m.ensurePromptsCursorVisible()
	}
	return m, nil
}

// handlePromptsPaste inserts pasted text at the editor cursor, preserving
// line breaks, and scrolls so the cursor stays visible.
func (m Model) handlePromptsPaste(content string) (tea.Model, tea.Cmd) {
	if m.promptsCurrent == "" || len(m.promptsLines) == 0 {
		return m, nil
	}
	m.insertPromptsText(content)
	m.ensurePromptsCursorVisible()
	return m, nil
}

// insertPromptsText splices pasted text into promptsLines at the cursor.
// CRLF/CR normalize to LF, ANSI sequences and control runes (except tab)
// are stripped, and the cursor lands right after the inserted text.
func (m *Model) insertPromptsText(content string) {
	content = ansi.Strip(content)
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	parts := strings.Split(content, "\n")
	for i, part := range parts {
		var b strings.Builder
		b.Grow(len(part))
		for _, r := range part {
			if r == '\t' || !unicode.IsControl(r) {
				b.WriteRune(r)
			}
		}
		parts[i] = b.String()
	}
	changed := len(parts) > 1
	if !changed {
		for _, part := range parts {
			if part != "" {
				changed = true
				break
			}
		}
	}
	if changed {
		m.promptsDirty = true
	}
	if len(m.promptsLines) == 0 {
		m.promptsLines = []string{""}
		m.promptsCursorRow = 0
		m.promptsCursorCol = 0
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	prefix, suffix := string(rs[:col]), string(rs[col:])
	if len(parts) == 1 {
		m.promptsLines[row] = prefix + parts[0] + suffix
		m.promptsCursorRow = row
		m.promptsCursorCol = col + len([]rune(parts[0]))
		return
	}
	inserted := make([]string, 0, len(parts))
	inserted = append(inserted, prefix+parts[0])
	inserted = append(inserted, parts[1:len(parts)-1]...)
	inserted = append(inserted, parts[len(parts)-1]+suffix)
	lines := make([]string, 0, len(m.promptsLines)+len(inserted)-1)
	lines = append(lines, m.promptsLines[:row]...)
	lines = append(lines, inserted...)
	lines = append(lines, m.promptsLines[row+1:]...)
	m.promptsLines = lines
	m.promptsCursorRow = row + len(parts) - 1
	m.promptsCursorCol = len([]rune(parts[len(parts)-1]))
}

// copyPrompt copies the current prompt file content to the clipboard.
func (m Model) copyPrompt() (tea.Model, tea.Cmd) {
	if m.promptsCurrent == "" {
		m.promptsStatus = "✗ no prompt file selected"
		m.promptsStatusErr = true
		return m, nil
	}
	m.promptsStatus = "✓ Copied prompt"
	m.promptsStatusErr = false
	return m, tea.SetClipboard(strings.Join(m.promptsLines, "\n"))
}

// handlePromptsRightClick copies the current prompt when right-clicking
// inside the Prompts panel (mirrors the Logs right-click copy).
func (m Model) handlePromptsRightClick(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseRight {
		return m, nil
	}
	x, y, w, h := m.promptsPanelBounds()
	if msg.X < x || msg.X >= x+w || msg.Y < y || msg.Y >= y+h {
		return m, nil
	}
	return m.copyPrompt()
}

// movePromptsCursor moves the editor cursor by dRow rows or dCol columns.
// Moving past the start/end of a line wraps to the adjacent line.
func (m *Model) movePromptsCursor(dRow, dCol int) {
	if len(m.promptsLines) == 0 {
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	if dRow != 0 {
		row = clampInt(row+dRow, 0, len(m.promptsLines)-1)
		lineLen := len([]rune(m.promptsLines[row]))
		if col > lineLen {
			col = lineLen
		}
	} else if dCol != 0 {
		col += dCol
		if col < 0 {
			if row > 0 {
				row--
				col = len([]rune(m.promptsLines[row]))
			} else {
				col = 0
			}
		} else if col > len(rs) {
			if row < len(m.promptsLines)-1 {
				row++
				col = 0
			} else {
				col = len(rs)
			}
		}
	}
	m.promptsCursorRow = row
	m.promptsCursorCol = col
}

// insertPromptRune inserts r at the editor cursor.
func (m *Model) insertPromptRune(r rune) {
	if len(m.promptsLines) == 0 {
		m.promptsLines = []string{""}
		m.promptsCursorRow = 0
		m.promptsCursorCol = 0
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	next := make([]rune, 0, len(rs)+1)
	next = append(next, rs[:col]...)
	next = append(next, r)
	next = append(next, rs[col:]...)
	m.promptsLines[row] = string(next)
	m.promptsDirty = true
	m.promptsCursorRow = row
	m.promptsCursorCol = col + 1
}

// insertPromptNewline splits the current line at the cursor.
func (m *Model) insertPromptNewline() {
	m.promptsDirty = true
	if len(m.promptsLines) == 0 {
		m.promptsLines = []string{"", ""}
		m.promptsCursorRow = 1
		m.promptsCursorCol = 0
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	lines := make([]string, len(m.promptsLines)+1)
	copy(lines, m.promptsLines[:row+1])
	lines[row] = string(rs[:col])
	lines[row+1] = string(rs[col:])
	copy(lines[row+2:], m.promptsLines[row+1:])
	m.promptsLines = lines
	m.promptsCursorRow = row + 1
	m.promptsCursorCol = 0
}

// deletePromptBackward deletes the rune before the cursor or joins with the
// previous line when the cursor is at column zero.
func (m *Model) deletePromptBackward() {
	if len(m.promptsLines) == 0 {
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	if col > 0 {
		next := make([]rune, 0, len(rs)-1)
		next = append(next, rs[:col-1]...)
		next = append(next, rs[col:]...)
		m.promptsLines[row] = string(next)
		m.promptsDirty = true
		m.promptsCursorRow = row
		m.promptsCursorCol = col - 1
		return
	}
	if row == 0 {
		m.promptsCursorCol = 0
		return
	}
	prev := []rune(m.promptsLines[row-1])
	merged := make([]rune, 0, len(prev)+len(rs))
	merged = append(merged, prev...)
	merged = append(merged, rs...)
	m.promptsLines[row-1] = string(merged)
	m.promptsLines = append(m.promptsLines[:row], m.promptsLines[row+1:]...)
	m.promptsDirty = true
	m.promptsCursorRow = row - 1
	m.promptsCursorCol = len(prev)
}

// deletePromptForward deletes the rune under the cursor or joins with the
// next line when the cursor is at the end of the current line.
func (m *Model) deletePromptForward() {
	if len(m.promptsLines) == 0 {
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	if col < len(rs) {
		next := make([]rune, 0, len(rs)-1)
		next = append(next, rs[:col]...)
		next = append(next, rs[col+1:]...)
		m.promptsLines[row] = string(next)
		m.promptsDirty = true
		return
	}
	if row >= len(m.promptsLines)-1 {
		return
	}
	merged := append(rs, []rune(m.promptsLines[row+1])...)
	m.promptsLines[row] = string(merged)
	m.promptsDirty = true
	m.promptsLines = append(m.promptsLines[:row+1], m.promptsLines[row+2:]...)
}

// handlePromptsMouse handles left-click releases on the Prompts tab: the
// Save/Reload pills and the sorted file list.
func (m Model) handlePromptsMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	for _, p := range m.promptsPills() {
		if msg.Y == p.hit.y && msg.X >= p.hit.x && msg.X < p.hit.x+p.hit.w {
			switch p.action {
			case "reload":
				if m.guardDiscardUnsaved("reload") {
					return m, m.startPromptsLoad()
				}
			case "save":
				return m, m.startPromptSave()
			}
			return m, nil
		}
	}
	l := m.promptsLayout()
	if !l.ok || l.bodyH <= 0 {
		return m, nil
	}
	if msg.Y < l.bodyY || msg.Y >= l.bodyY+l.bodyH {
		return m, nil
	}
	if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		row := msg.Y - l.bodyY
		idx := m.promptsListScroll + row
		if idx >= 0 && idx < len(m.promptsFiles) && idx != m.promptsFocus {
			if m.guardDiscardUnsaved("switch-file") {
				return m, m.startPromptFileLoad(idx)
			}
		}
	}
	return m, nil
}

// handlePromptsWheel scrolls the hovered pane with the mouse wheel: the file
// list, or the editor vertically and horizontally.
func (m Model) handlePromptsWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if msg.Y < tabH {
		return m, nil
	}
	l := m.promptsLayout()
	if !l.ok {
		return m, nil
	}
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		switch msg.Button {
		case tea.MouseWheelUp:
			m.promptsScroll = clampInt(m.promptsScroll-3, 0, max(0, len(m.promptsLines)-max(1, l.bodyH)))
		case tea.MouseWheelDown:
			m.promptsScroll = clampInt(m.promptsScroll+3, 0, max(0, len(m.promptsLines)-max(1, l.bodyH)))
		case tea.MouseWheelLeft:
			m.promptsHScroll = max(0, m.promptsHScroll-3)
		case tea.MouseWheelRight:
			m.promptsHScroll += 3
		}
		return m, nil
	}
	if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		switch msg.Button {
		case tea.MouseWheelUp:
			m.promptsListScroll = clampInt(m.promptsListScroll-3, 0, max(0, len(m.promptsFiles)-max(1, l.bodyH)))
		case tea.MouseWheelDown:
			m.promptsListScroll = clampInt(m.promptsListScroll+3, 0, max(0, len(m.promptsFiles)-max(1, l.bodyH)))
		}
	}
	return m, nil
}

// promptsGeometry holds the shared layout geometry for rendering, keys, and
// mouse hit-testing on the Prompts tab.
type promptsGeometry struct {
	ok             bool
	x, y, w, h     int // outer panel
	ix, iy, iw, ih int // inner panel
	leftX, leftW   int
	rightX, rightW int
	headerY        int
	bodyY, bodyH   int
	statusY        int // bottom inner row for the editor status line, or -1
}

// promptsPanelBounds returns the outer rectangle of the Prompts panel.
func (m Model) promptsPanelBounds() (x, y, w, h int) {
	w = m.width
	if w <= 0 {
		w = 120
	}
	h = m.height
	if h <= 0 {
		h = 40
	}
	h -= tabH + m.footerHeight()
	if h < 0 {
		h = 0
	}
	return 0, tabH, w, h
}

// promptsLayout computes the two-column inner layout: a ~25% file list with
// a 22-cell minimum and the remaining width for the editor.
func (m Model) promptsLayout() promptsGeometry {
	var g promptsGeometry
	g.x, g.y, g.w, g.h = m.promptsPanelBounds()
	if g.w < 5 || g.h < 4 {
		return g
	}
	g.ix, g.iy, g.iw, g.ih = g.x+1, g.y+1, g.w-2, g.h-2
	if g.iw < 5 || g.ih < 2 {
		return g
	}
	g.leftW = g.iw / 4
	if g.leftW < 22 {
		g.leftW = 22
	}
	if g.leftW > g.iw-2 {
		g.leftW = g.iw - 2
	}
	if g.leftW < 1 {
		return g
	}
	g.rightW = g.iw - g.leftW - 1
	if g.rightW < 1 {
		return g
	}
	g.leftX = g.ix
	g.rightX = g.ix + g.leftW + 1
	g.headerY = g.iy
	g.bodyY = g.iy + 1
	g.statusY = -1
	if g.ih >= 3 {
		// Reserve the bottom inner row for the editor status line.
		g.bodyH = g.ih - 2
		g.statusY = g.bodyY + g.bodyH
	} else {
		g.bodyH = g.ih - 1
	}
	if g.bodyH < 0 {
		g.bodyH = 0
	}
	g.ok = true
	return g
}

// ensurePromptsVisible adjusts scroll so focus stays inside a listH-row window.
func ensurePromptsVisible(focus, scroll, listH, n int) int {
	if listH <= 0 {
		return scroll
	}
	if focus < scroll {
		scroll = focus
	}
	if focus >= scroll+listH {
		scroll = focus - listH + 1
	}
	return clampInt(scroll, 0, max(0, n-listH))
}

// promptsGutterWidth returns the line-number gutter width used for lineCount
// lines, or 0 when the editor is too narrow to show a gutter.
func promptsGutterWidth(lineCount, rightW int) int {
	digits := len(strconv.Itoa(max(1, lineCount)))
	if digits < 2 {
		digits = 2
	}
	gw := digits + 3 // "<num> │ "
	if gw+2 > rightW {
		return 0
	}
	return gw
}

// promptLineDisplayWidth returns the cell width of runes as rendered in the
// editor (tabs expand to four spaces, control runes are skipped).
func promptLineDisplayWidth(runes []rune) int {
	w := 0
	for _, r := range runes {
		switch {
		case r == '\r':
			continue
		case r == '\t':
			w += 4
		case unicode.IsControl(r):
			continue
		default:
			w += runeWidth(r)
		}
	}
	return w
}

// ensurePromptsCursorVisible scrolls the editor so the cursor row and column
// stay inside the visible text area.
func (m *Model) ensurePromptsCursorVisible() {
	if len(m.promptsLines) == 0 {
		return
	}
	m.promptsCursorRow = clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	lineRunes := []rune(m.promptsLines[m.promptsCursorRow])
	m.promptsCursorCol = clampInt(m.promptsCursorCol, 0, len(lineRunes))
	l := m.promptsLayout()
	if !l.ok || l.bodyH <= 0 {
		return
	}
	if m.promptsCursorRow < m.promptsScroll {
		m.promptsScroll = m.promptsCursorRow
	}
	if m.promptsCursorRow >= m.promptsScroll+l.bodyH {
		m.promptsScroll = m.promptsCursorRow - l.bodyH + 1
	}
	m.promptsScroll = clampInt(m.promptsScroll, 0, max(0, len(m.promptsLines)-l.bodyH))
	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	textW := l.rightW - gw
	if textW < 1 {
		m.promptsHScroll = 0
		return
	}
	curX := promptLineDisplayWidth(lineRunes[:m.promptsCursorCol])
	if curX < m.promptsHScroll {
		m.promptsHScroll = curX
	}
	if curX >= m.promptsHScroll+textW {
		m.promptsHScroll = curX - textW + 1
	}
	if m.promptsHScroll < 0 {
		m.promptsHScroll = 0
	}
}

// promptPill is one action pill on the Prompts panel's bottom border.
type promptPill struct {
	action   string
	rendered string
	hit      btnHit
}

// promptsPills renders the Save and Reload pills right-aligned on the Prompts
// panel's bottom border and returns their exact screen hit boxes.
func (m Model) promptsPills() []promptPill {
	x, y, w, h := m.promptsPanelBounds()
	if w < 2 || h < 2 {
		return nil
	}
	saveFg := cDim
	if m.promptsDirty {
		saveFg = cEmerald
	}
	defs := []struct {
		label  string
		action string
		fg     color.Color
	}{
		{"[Ctrl+S] Save", "save", saveFg},
		{"Reload", "reload", cIndigo},
	}
	rendered := make([]string, len(defs))
	total := 0
	for i, d := range defs {
		rendered[i] = renderPill(cPillBg, d.fg, false, d.label)
		total += lipgloss.Width(rendered[i])
		if i > 0 {
			total++
		}
	}
	by := y + h - 1
	cursor := x + w - 1 - total
	if cursor < x+1 {
		cursor = x + 1
	}
	var pills []promptPill
	for i, d := range defs {
		pw := lipgloss.Width(rendered[i])
		if cursor+pw > x+w-1 {
			continue
		}
		pills = append(pills, promptPill{
			action:   d.action,
			rendered: rendered[i],
			hit:      btnHit{x: cursor, y: by, w: pw},
		})
		cursor += pw + 1
	}
	return pills
}

// renderPrompts draws the Prompts tab: sorted *.md file list on the left and a
// multi-line text editor with line numbers and cursor on the right.
func (m Model) renderPrompts(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}
	title := ""
	titleFg := cMuted
	if m.promptsDirty {
		title = "* Unsaved changes"
		titleFg = cAmber
	}
	g.panelPill(x, y, w, h, title, cPillBg, titleFg, false)
	if m.promptsStatus != "" {
		style := lipgloss.NewStyle().Foreground(cEmerald)
		if m.promptsStatusErr {
			style = lipgloss.NewStyle().Foreground(cRose)
		}
		g.put(x+2, y+h-1, truncateStyled(style.Render(m.promptsStatus), max(0, w-4)))
	}
	for _, p := range m.promptsPills() {
		g.put(p.hit.x, p.hit.y, p.rendered)
	}

	l := m.promptsLayout()
	if !l.ok {
		return
	}
	sepStyle := lipgloss.NewStyle().Foreground(cBorder)
	for row := 0; row < l.ih; row++ {
		g.put(l.leftX+l.leftW, l.iy+row, sepStyle.Render("│"))
	}

	g.put(l.leftX, l.headerY, sectionDivider(fmt.Sprintf("Files · %d", len(m.promptsFiles)), l.leftW))
	editorTitle := "Select a prompt"
	if m.promptsCurrent != "" {
		editorTitle = sanitizeText(m.promptsCurrent)
		if size, ok := m.promptsSelectedFileSize(); ok {
			meta := fmt.Sprintf("%d B", size)
			if size >= 1024 {
				meta = fmt.Sprintf("%d B (%.1f KB)", size, float64(size)/1024.0)
			}
			editorTitle += " · " + meta
		}
	}
	g.put(l.rightX, l.headerY, sectionDivider(editorTitle, l.rightW))

	// Left column: sorted file list.
	if len(m.promptsFiles) == 0 {
		msg := dimHint.Render("no .md prompts")
		if !m.promptsLoaded {
			msg = dimHint.Render("loading…")
		} else if m.promptsErr != "" {
			msg = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(m.promptsErr))
		}
		if l.bodyH > 0 {
			g.put(l.leftX, l.bodyY, fitStyled(msg, l.leftW))
		}
	} else {
		scroll := clampInt(m.promptsListScroll, 0, max(0, len(m.promptsFiles)-max(1, l.bodyH)))
		for row := 0; row < l.bodyH; row++ {
			idx := scroll + row
			if idx >= len(m.promptsFiles) {
				break
			}
			line := m.renderPromptsFileRow(m.promptsFiles[idx], idx == m.promptsFocus)
			g.put(l.leftX, l.bodyY+row, fitStyled(line, l.leftW))
		}
		// No standalone file-size row: the size lives in the editor header.
	}

	// Right column: editor.
	if m.promptsErr != "" {
		msg := lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(m.promptsErr))
		if l.bodyH > 0 {
			g.put(l.rightX, l.bodyY, fitStyled(msg, l.rightW))
		}
		return
	}
	if !m.promptsLoaded {
		if l.bodyH > 0 {
			g.put(l.rightX, l.bodyY, fitStyled(dimHint.Render("prompts not loaded"), l.rightW))
		}
		return
	}
	if m.promptsCurrent == "" {
		if l.bodyH > 0 {
			g.put(l.rightX, l.bodyY, fitStyled(dimHint.Render("select a prompt file"), l.rightW))
		}
		return
	}
	if l.bodyH <= 0 && l.statusY < 0 {
		return
	}

	scroll := clampInt(m.promptsScroll, 0, max(0, len(m.promptsLines)-l.bodyH))
	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	digits := clampInt(gw-3, 0, 12)
	textW := l.rightW - gw
	if textW < 1 {
		textW = l.rightW
	}
	lineNumStyle := lipgloss.NewStyle().Foreground(cDim)
	curNumStyle := lipgloss.NewStyle().Foreground(cText)
	gutterSepStyle := lipgloss.NewStyle().Foreground(cBorder)
	for row := 0; row < l.bodyH; row++ {
		idx := scroll + row
		if idx >= len(m.promptsLines) {
			break
		}
		isCurrent := idx == m.promptsCursorRow
		var gutter string
		if gw > 0 {
			numStyle := lineNumStyle
			if isCurrent {
				numStyle = curNumStyle
			}
			num := fmt.Sprintf("%*d", digits, idx+1)
			gutter = numStyle.Render(num) + " " + gutterSepStyle.Render("│") + " "
		}
		editorLine := renderPromptEditorLine(
			m.promptsLines[idx],
			m.promptsCursorCol,
			isCurrent,
			m.promptsHScroll,
			textW,
		)
		g.put(l.rightX, l.bodyY+row, fitStyled(gutter+editorLine, l.rightW))
	}

	// Editor status line on the reserved bottom inner row of the right pane.
	if l.statusY >= 0 {
		row := 0
		col := 0
		if len(m.promptsLines) > 0 {
			row = clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
			col = clampInt(m.promptsCursorCol, 0, len([]rune(m.promptsLines[row])))
		}
		content := strings.Join(m.promptsLines, "\n")
		totalChars := len([]rune(content))
		tokens := totalChars / 4
		if content != "" && tokens < 1 {
			tokens = 1
		}
		status := fmt.Sprintf("Ln %d, Col %d  ·  %d lines  ·  ~%d tokens", row+1, col+1, len(m.promptsLines), tokens)
		statusLine := lipgloss.NewStyle().Foreground(cDim).Render(status)
		g.put(l.rightX, l.statusY, fitStyled(statusLine, l.rightW))
	}
}

// renderPromptsFileRow renders one selectable file row in the left list.
func (m Model) renderPromptsFileRow(name string, selected bool) string {
	if selected {
		marker := lipgloss.NewStyle().Foreground(cDim).Render("· ")
		nameStyle := lipgloss.NewStyle().Foreground(cBright)
		return marker + nameStyle.Render(sanitizeText(name))
	}
	prefix := "  "
	style := lipgloss.NewStyle().Foreground(cText)
	return prefix + style.Render(sanitizeText(name))
}

// renderPromptEditorLine renders one editor line with horizontal scrolling,
// tab expansion, a highlighted cursor cell, subtle markdown/XML tinting, and
// a dim '…' overflow indicator at any clipped edge.
func renderPromptEditorLine(line string, cursorCol int, isCursor bool, hscroll, width int) string {
	if width <= 0 {
		return ""
	}
	if hscroll < 0 {
		hscroll = 0
	}
	runes := []rune(line)
	cursorCol = clampInt(cursorCol, 0, len(runes))
	textStyle := lipgloss.NewStyle().Foreground(cText)
	trimmed := strings.TrimLeft(line, " \t")
	switch {
	case strings.HasPrefix(trimmed, "#"):
		textStyle = lipgloss.NewStyle().Foreground(cIndigo)
	case strings.HasPrefix(trimmed, "<") && strings.Contains(trimmed, ">"):
		textStyle = lipgloss.NewStyle().Foreground(cViolet)
	}
	cursorStyle := lipgloss.NewStyle().Foreground(cBg).Background(cCyan)
	type editorCell struct {
		text   string
		style  lipgloss.Style
		cursor bool
	}
	var cells []editorCell
	col := 0
	endCol := hscroll + width
	writeCell := func(r rune, rw int, cursor bool) {
		style := textStyle
		if cursor {
			style = cursorStyle
		}
		if col+rw <= hscroll {
			col += rw
			return
		}
		if col >= endCol {
			col += rw
			return
		}
		if col < hscroll {
			vis := col + rw - hscroll
			if vis > endCol-hscroll {
				vis = endCol - hscroll
			}
			if vis > 0 {
				cells = append(cells, editorCell{text: strings.Repeat(" ", vis), style: style, cursor: cursor})
			}
		} else if col+rw > endCol {
			n := endCol - col
			if n > 0 {
				cells = append(cells, editorCell{text: strings.Repeat(" ", n), style: style, cursor: cursor})
			}
		} else {
			cells = append(cells, editorCell{text: string(r), style: style, cursor: cursor})
		}
		col += rw
	}
	for i, r := range runes {
		switch {
		case r == '\r':
			continue
		case r == '\t':
			for k := 0; k < 4; k++ {
				writeCell(' ', 1, isCursor && i == cursorCol && k == 0)
			}
		case unicode.IsControl(r):
			continue
		default:
			writeCell(r, runeWidth(r), isCursor && i == cursorCol)
		}
	}
	if isCursor && cursorCol >= len(runes) {
		writeCell(' ', 1, true)
	}

	lineW := promptLineDisplayWidth(runes)
	leftOverflow := hscroll > 0 && lineW > 0
	rightOverflow := lineW > hscroll+width
	indicatorStyle := lipgloss.NewStyle().Foreground(cDim)
	if len(cells) == 0 {
		if leftOverflow || rightOverflow {
			cells = append(cells, editorCell{text: "…", style: indicatorStyle})
		}
	} else {
		if leftOverflow && !cells[0].cursor {
			cells[0].text = "…"
			cells[0].style = indicatorStyle
		}
		if rightOverflow && !cells[len(cells)-1].cursor {
			cells[len(cells)-1].text = "…"
			cells[len(cells)-1].style = indicatorStyle
		}
	}

	var b strings.Builder
	for _, cell := range cells {
		b.WriteString(cell.style.Render(cell.text))
	}
	return fitStyled(b.String(), width)
}
