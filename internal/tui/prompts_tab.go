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
			rows := m.promptVisualRows(m.promptsEditorTextWidth())
			m.promptsScroll = clampInt(m.promptsScroll+delta, 0, max(0, len(rows)-l.bodyH))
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

// movePromptsCursor moves the editor cursor by dRow visual rows or dCol
// columns. Vertical motion steps through soft-wrapped visual rows at the
// current editor width (clamping the visual column offset to the target
// segment) and falls back to logical-line motion when the width is
// unknown; horizontal motion past start/end wraps to the adjacent line.
func (m *Model) movePromptsCursor(dRow, dCol int) {
	if len(m.promptsLines) == 0 {
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	if dRow != 0 {
		tw := m.promptsEditorTextWidth()
		if tw >= 1 {
			rows := m.promptVisualRows(tw)
			if len(rows) > 0 {
				visRow, visOff := promptCursorVisualRow(rows, row, col)
				target := clampInt(visRow+dRow, 0, len(rows)-1)
				tvr := rows[target]
				trunes := []rune(m.promptsLines[tvr.lineIdx])
				tcol := tvr.start + visOff
				if tcol > tvr.end {
					tcol = tvr.end
				}
				m.promptsCursorRow = tvr.lineIdx
				m.promptsCursorCol = clampInt(tcol, 0, len(trunes))
				return
			}
		}
		row = clampInt(row+dRow, 0, len(m.promptsLines)-1)
		lineRunes := []rune(m.promptsLines[row])
		if col > len(lineRunes) {
			col = len(lineRunes)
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

// promptsEditorPosAt maps a screen position to a logical (row, runeCol) in
// the Prompts editor, strictly clamped to the right editor pane's text
// region: ok is false outside the body rows or when there is nothing to
// edit, and the returned position never lands in the gutter, the left
// file-list sidebar, or outside the editor body. A pointer dragged above,
// below, left of, or right of the text area clamps to the corresponding
// edge instead of leaking out.
func (m Model) promptsEditorPosAt(x, y int) (row, col int, ok bool) {
	if m.promptsCurrent == "" || len(m.promptsLines) == 0 {
		return 0, 0, false
	}
	l := m.promptsLayout()
	if !l.ok || l.bodyH <= 0 || l.rightW <= 0 {
		return 0, 0, false
	}
	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	textW := l.rightW - gw
	if textW < 1 {
		textW = l.rightW
		gw = 0
	}
	rows := m.promptVisualRows(textW)
	if len(rows) == 0 {
		return 0, 0, false
	}
	scroll := clampInt(m.promptsScroll, 0, max(0, len(rows)-l.bodyH))
	visRow := clampInt(scroll+(y-l.bodyY), 0, len(rows)-1)
	vr := rows[visRow]
	targetDisp := clampInt(x-(l.rightX+gw), 0, textW)
	runes := []rune(m.promptsLines[vr.lineIdx])
	return vr.lineIdx, clampInt(promptColAtDisplay(runes, vr.start, vr.end, targetDisp), 0, len(runes)), true
}

// handlePromptsMouseClick anchors a potential Prompts drag selection on a
// left press strictly inside the editor text area (not the file-list
// sidebar, not the gutter), placing the editor cursor at the pressed
// logical position. Presses elsewhere clear any pending selection. The
// cursor-placement-on-press is the editor-focus behavior; the matching
// release (handlePromptsMouse) only finalizes click vs. drag.
func (m Model) handlePromptsMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	m.promptsSelActive = false
	m.promptsSelDragging = false
	l := m.promptsLayout()
	if !l.ok || l.bodyH <= 0 {
		return m, nil
	}
	if msg.X < l.rightX || msg.X >= l.rightX+l.rightW || msg.Y < l.bodyY || msg.Y >= l.bodyY+l.bodyH {
		return m, nil
	}
	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	if msg.X < l.rightX+gw {
		return m, nil
	}
	row, col, ok := m.promptsEditorPosAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}
	m.promptsCursorRow = row
	m.promptsCursorCol = col
	m.promptsHScroll = 0
	m.ensurePromptsCursorVisible()
	m.promptsSelActive = true
	m.promptsSelDragging = false
	m.promptsSelAnchorRow = row
	m.promptsSelAnchorCol = col
	m.promptsSelEndRow = row
	m.promptsSelEndCol = col
	return m, nil
}

// handlePromptsMouseMotion extends an active Prompts drag selection while
// the left button is held. The end position is mapped through
// promptsEditorPosAt, so it is strictly clamped to the editor text area:
// dragging into the left sidebar or outside the pane clamps to the nearest
// text edge and never highlights or selects outside the editor.
func (m Model) handlePromptsMouseMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if !m.promptsSelActive {
		return m, nil
	}
	row, col, ok := m.promptsEditorPosAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}
	m.promptsSelEndRow = row
	m.promptsSelEndCol = col
	if row != m.promptsSelAnchorRow || col != m.promptsSelAnchorCol {
		m.promptsSelDragging = true
	}
	return m, nil
}

// promptsSelBounds returns the Prompts selection endpoints normalized in
// reading order (start <= end by logical line, then column).
func (m Model) promptsSelBounds() (startRow, startCol, endRow, endCol int) {
	startRow, startCol = m.promptsSelAnchorRow, m.promptsSelAnchorCol
	endRow, endCol = m.promptsSelEndRow, m.promptsSelEndCol
	if startRow > endRow || (startRow == endRow && startCol > endCol) {
		startRow, endRow = endRow, startRow
		startCol, endCol = endCol, startCol
	}
	return startRow, startCol, endRow, endCol
}

// promptsSelectedText extracts the plain text of the current Prompts drag
// selection across logical lines: the first line runs from the selection
// start to its end, middle lines are taken whole, and the last line up to
// the selection end. Soft-wrap breaks inside a line contribute no
// characters, so wrapped rows copy accurately.
func (m Model) promptsSelectedText() string {
	if len(m.promptsLines) == 0 {
		return ""
	}
	startRow, startCol, endRow, endCol := m.promptsSelBounds()
	startRow = clampInt(startRow, 0, len(m.promptsLines)-1)
	endRow = clampInt(endRow, 0, len(m.promptsLines)-1)
	var out []string
	for row := startRow; row <= endRow; row++ {
		rs := []rune(m.promptsLines[row])
		from, to := 0, len(rs)
		if row == startRow {
			from = clampInt(startCol, 0, len(rs))
		}
		if row == endRow {
			to = clampInt(endCol, 0, len(rs))
		}
		if from > to {
			from = to
		}
		out = append(out, string(rs[from:to]))
	}
	return strings.Join(out, "\n")
}

// handlePromptsMouse handles left-click releases on the Prompts tab: the
// Save/Reload pills, the sorted file list, and clicks inside the editor
// (which place the cursor on the wrapped visual row's logical position).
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
		return m, nil
	}
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		if m.promptsCurrent == "" || len(m.promptsLines) == 0 {
			return m, nil
		}
		gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
		if msg.X < l.rightX+gw {
			return m, nil
		}
		row, col, ok := m.promptsEditorPosAt(msg.X, msg.Y)
		if !ok {
			return m, nil
		}
		// A single click (no drag) just places the cursor; the press in
		// handlePromptsMouseClick already anchored it here, so the
		// release keeps the cursor at the clicked position and touches
		// nothing else. Re-applying the mapped position also covers
		// releases delivered without a preceding press.
		m.promptsCursorRow = row
		m.promptsCursorCol = col
		m.promptsHScroll = 0
		m.ensurePromptsCursorVisible()
	}
	return m, nil
}

// handlePromptsWheel scrolls the hovered pane with the mouse wheel: the file
// list, or the editor's wrapped visual rows vertically. Horizontal wheel
// motion maps to the same vertical visual scroll because long lines now
// soft-wrap instead of scrolling sideways.
func (m Model) handlePromptsWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if msg.Y < tabH {
		return m, nil
	}
	l := m.promptsLayout()
	if !l.ok {
		return m, nil
	}
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		rows := m.promptVisualRows(m.promptsEditorTextWidthFor(l))
		maxScroll := max(0, len(rows)-max(1, l.bodyH))
		m.promptsHScroll = 0
		switch msg.Button {
		case tea.MouseWheelUp, tea.MouseWheelLeft:
			m.promptsScroll = clampInt(m.promptsScroll-3, 0, maxScroll)
		case tea.MouseWheelDown, tea.MouseWheelRight:
			m.promptsScroll = clampInt(m.promptsScroll+3, 0, maxScroll)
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
	minTextW := 8
	if gw+minTextW > rightW {
		if rightW > 2 {
			return rightW - 2
		}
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

// promptRuneDisplayWidth returns the display width of a single rune in the
// editor (tabs occupy four cells, '\r' and other control runes occupy none).
func promptRuneDisplayWidth(r rune) int {
	switch {
	case r == '\r':
		return 0
	case r == '\t':
		return 4
	case unicode.IsControl(r):
		return 0
	default:
		return runeWidth(r)
	}
}

// promptVisualRow is one soft-wrapped visual row of a logical editor line.
// The first row of a logical line carries its line number; continuation rows
// leave the gutter blank.
type promptVisualRow struct {
	lineIdx int // logical line index in promptsLines
	start   int // rune index of the first rune on this visual row
	end     int // rune index just past the last rune on this visual row
	isFirst bool
}

// promptTextStyle returns the logical line's syntax tint: indigo for
// markdown headings, violet for XML-looking lines, terminal text otherwise.
func promptTextStyle(line string) lipgloss.Style {
	trimmed := strings.TrimLeft(line, " \t")
	switch {
	case strings.HasPrefix(trimmed, "#"):
		return lipgloss.NewStyle().Foreground(cIndigo)
	case strings.HasPrefix(trimmed, "<") && strings.Contains(trimmed, ">"):
		return lipgloss.NewStyle().Foreground(cViolet)
	default:
		return lipgloss.NewStyle().Foreground(cText)
	}
}

// promptsEditorTextWidth returns the editor content width: right pane width
// minus the line-number gutter (or the full width when no gutter fits).
func (m Model) promptsEditorTextWidth() int { return m.promptsEditorTextWidthFor(m.promptsLayout()) }

// promptsEditorTextWidthFor is promptsEditorTextWidth for a given layout.
func (m Model) promptsEditorTextWidthFor(l promptsGeometry) int {
	if !l.ok || l.rightW <= 0 {
		return 0
	}
	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	tw := l.rightW - gw
	if tw < 1 {
		return l.rightW
	}
	return tw
}

// wrapPromptLine soft-wraps runes into visual rows of at most width display
// cells. It prefers breaking at the last space inside the fitting prefix
// (skipping the break space to the next row, like a word processor); a word
// longer than the width falls back to hard character wrap. Empty lines
// yield one empty row.
func wrapPromptLine(line string, width int) []promptVisualRow {
	runes := []rune(line)
	w := width
	if w < 1 {
		w = 1
	}
	var segs [][2]int
	if len(runes) == 0 {
		segs = append(segs, [2]int{0, 0})
	} else {
		start := 0
		for start < len(runes) {
			fitEnd, fitW := 0, 0
			for i := start; i < len(runes); i++ {
				rw := promptRuneDisplayWidth(runes[i])
				if fitW+rw > w {
					break
				}
				fitW += rw
				fitEnd = i + 1
			}
			if fitEnd == start {
				// Single rune wider than the row: force it onto its own row.
				fitEnd = start + 1
			}
			end := fitEnd
			if fitEnd < len(runes) {
				breakAt := -1
				for i := fitEnd - 1; i > start; i-- {
					if runes[i] == ' ' || runes[i] == '\t' {
						breakAt = i
						break
					}
				}
				if breakAt > start {
					end = breakAt
					segEnd := breakAt
					next := segEnd + 1
					segs = append(segs, [2]int{start, segEnd})
					start = next
					continue
				}
			}
			segs = append(segs, [2]int{start, end})
			start = end
		}
	}
	rows := make([]promptVisualRow, len(segs))
	for i, s := range segs {
		rows[i] = promptVisualRow{start: s[0], end: s[1], isFirst: i == 0}
	}
	return rows
}

// promptVisualRows builds the visual-row map for the whole buffer at width.
func (m Model) promptVisualRows(width int) []promptVisualRow {
	if len(m.promptsLines) == 0 {
		return nil
	}
	if width < 1 {
		width = 1
	}
	var rows []promptVisualRow
	for idx, line := range m.promptsLines {
		segs := wrapPromptLine(line, width)
		for _, seg := range segs {
			seg.lineIdx = idx
			rows = append(rows, seg)
		}
	}
	return rows
}

// promptCursorVisualRow returns the index into rows where the cursor
// (cursorRow, cursorCol) falls, plus its rune offset within that row.
// Boundaries prefer the following row except for a cursor at the very end
// of the logical line, which stays on the last row.
func promptCursorVisualRow(rows []promptVisualRow, cursorRow, cursorCol int) (int, int) {
	last := -1
	for i, vr := range rows {
		if vr.lineIdx != cursorRow {
			continue
		}
		last = i
		if cursorCol < vr.start || cursorCol > vr.end {
			continue
		}
		// An equal boundary belongs to the next row when a following row of
		// the same logical line starts exactly here (hard wrap) or further
		// along (soft wrap after a skipped space), unless the cursor is at
		// the logical line end (this is the last row, handled above).
		if cursorCol == vr.end && i+1 < len(rows) && rows[i+1].lineIdx == cursorRow {
			continue
		}
		return i, cursorCol - vr.start
	}
	if last >= 0 {
		vr := rows[last]
		if cursorCol > vr.end {
			return last, vr.end - vr.start
		}
		return last, 0
	}
	return 0, 0
}

// promptColAtDisplay maps a target display cell within a logical line to
// the nearest rune-column boundary in [start, end]. Clicking past the last
// cell lands at end; clicking inside a tab lands at its trailing edge.
func promptColAtDisplay(runes []rune, start, end, targetDisp int) int {
	if targetDisp < 0 {
		targetDisp = 0
	}
	disp := 0
	for i := start; i < end && i < len(runes); i++ {
		rw := promptRuneDisplayWidth(runes[i])
		if rw == 0 {
			continue
		}
		if disp+rw > targetDisp {
			// Target cell lies inside this rune (or its exact right edge
			// when disp+rw == targetDisp+1 handled by < below): the
			// boundary before the rune wins when the click is on its
			// first cell, otherwise the boundary after it.
			if disp >= targetDisp {
				return i
			}
			return i + 1
		}
		disp += rw
		if disp == targetDisp {
			return i + 1
		}
	}
	return end
}

// ensurePromptsCursorVisible scrolls the editor so the cursor's visual row
// stays inside the visible text area. promptsScroll is a visual-row index
// (wrapped lines occupy several rows), so the cursor is mapped through the
// soft-wrap row map at the current editor width.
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
	m.promptsHScroll = 0
	textW := m.promptsEditorTextWidthFor(l)
	if textW < 1 {
		return
	}
	rows := m.promptVisualRows(textW)
	if len(rows) == 0 {
		return
	}
	visRow, _ := promptCursorVisualRow(rows, m.promptsCursorRow, m.promptsCursorCol)
	m.promptsScroll = clampInt(m.promptsScroll, 0, max(0, len(rows)-l.bodyH))
	if visRow < m.promptsScroll {
		m.promptsScroll = visRow
	}
	if visRow >= m.promptsScroll+l.bodyH {
		m.promptsScroll = visRow - l.bodyH + 1
	}
	m.promptsScroll = clampInt(m.promptsScroll, 0, max(0, len(rows)-l.bodyH))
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

	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	digits := clampInt(gw-3, 0, 12)
	textW := l.rightW - gw
	if textW < 1 {
		textW = l.rightW
		gw = 0
	}
	rows := m.promptVisualRows(textW)
	scroll := clampInt(m.promptsScroll, 0, max(0, len(rows)-l.bodyH))
	lineNumStyle := lipgloss.NewStyle().Foreground(cDim)
	curNumStyle := lipgloss.NewStyle().Foreground(cText)
	gutterSepStyle := lipgloss.NewStyle().Foreground(cBorder)
	cursorVisRow, _ := -1, 0
	if len(rows) > 0 {
		cursorVisRow, _ = promptCursorVisualRow(rows, clampInt(m.promptsCursorRow, 0, max(0, len(m.promptsLines)-1)), m.promptsCursorCol)
	}
	for row := 0; row < l.bodyH; row++ {
		visIdx := scroll + row
		if visIdx >= len(rows) {
			break
		}
		vr := rows[visIdx]
		idx := vr.lineIdx
		isCurrent := idx == m.promptsCursorRow
		var gutter string
		if gw > 0 {
			if vr.isFirst {
				numStyle := lineNumStyle
				if isCurrent {
					numStyle = curNumStyle
				}
				num := fmt.Sprintf("%*d", digits, idx+1)
				gutter = numStyle.Render(num) + " " + gutterSepStyle.Render("│") + " "
			} else {
				blank := strings.Repeat(" ", max(0, digits))
				gutter = blank + " " + gutterSepStyle.Render("│") + " "
			}
		}
		showCursorHere := isCurrent && visIdx == cursorVisRow
		selStart, selEnd := -1, -1
		if m.promptsSelActive && m.promptsSelDragging {
			sRow, sCol, eRow, eCol := m.promptsSelBounds()
			if idx >= sRow && idx <= eRow {
				selStart, selEnd = 0, len([]rune(m.promptsLines[idx]))
				if idx == sRow {
					selStart = sCol
				}
				if idx == eRow {
					selEnd = eCol
				}
			}
		}
		editorLine := renderPromptEditorSegment(
			m.promptsLines[idx],
			vr.start,
			vr.end,
			m.promptsCursorCol,
			showCursorHere,
			textW,
			selStart,
			selEnd,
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

// renderPromptEditorSegment renders one soft-wrapped visual segment
// [start,end) of a logical line: tab expansion, the logical line's syntax
// tint, and a highlighted cursor cell when the cursor falls on this
// segment. When selStart >= 0 the runes in [selStart,selEnd) of the logical
// line get the Dracula selection background instead (rendered only inside
// the returned editor text cells, so the highlight can never bleed into
// the gutter or the file-list sidebar). No ellipsis truncation: segments
// never exceed width cells.
func renderPromptEditorSegment(line string, start, end, cursorCol int, isCursor bool, width int, selStart, selEnd int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(line)
	start = clampInt(start, 0, len(runes))
	end = clampInt(end, start, len(runes))
	cursorCol = clampInt(cursorCol, 0, len(runes))
	if selStart >= 0 {
		selStart = clampInt(selStart, 0, len(runes))
		selEnd = clampInt(selEnd, selStart, len(runes))
	}
	textStyle := promptTextStyle(line)
	cursorStyle := lipgloss.NewStyle().Foreground(cBg).Background(cCyan)
	selStyle := lipgloss.NewStyle().Foreground(cText).Background(cPillBg)
	type editorCell struct {
		text   string
		style  lipgloss.Style
		cursor bool
	}
	var cells []editorCell
	col := 0
	for i := start; i < end && i < len(runes); i++ {
		r := runes[i]
		sel := selStart >= 0 && i >= selStart && i < selEnd
		switch {
		case r == '\r':
			continue
		case r == '\t':
			for k := 0; k < 4; k++ {
				style := textStyle
				cur := isCursor && i == cursorCol && k == 0
				if sel {
					style = selStyle
				} else if cur {
					style = cursorStyle
				}
				cells = append(cells, editorCell{text: " ", style: style, cursor: cur})
				col++
				_ = col
			}
		case unicode.IsControl(r):
			continue
		default:
			style := textStyle
			cur := isCursor && i == cursorCol
			if sel {
				style = selStyle
			} else if cur {
				style = cursorStyle
			}
			cells = append(cells, editorCell{text: string(r), style: style, cursor: cur})
		}
	}
	// Trailing block cell: the cursor is at the very end of the logical
	// line, or sits on the space skipped at this segment's soft-wrap break.
	if isCursor && cursorCol == end {
		tstyle := cursorStyle
		if selStart >= 0 && cursorCol >= selStart && cursorCol < selEnd {
			tstyle = selStyle
		}
		cells = append(cells, editorCell{text: " ", style: tstyle, cursor: true})
	}
	var b strings.Builder
	for _, cell := range cells {
		b.WriteString(cell.style.Render(cell.text))
	}
	return fitStyled(b.String(), width)
}
