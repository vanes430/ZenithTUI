package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestScratchClipboard(t *testing.T) {
	// copy-key detection, incl. alt+c where String() hides the modifier
	if !isCopyKey(tea.KeyPressMsg{Code: 'c', Mod: tea.ModAlt, Text: "c"}) {
		t.Fatal("alt+c not detected")
	}
	if !isCopyKey(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl}) {
		t.Fatal("ctrl+y not detected")
	}
	if isCopyKey(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}) {
		t.Fatal("ctrl+c must stay quit, not copy")
	}

	// Config paste: newlines flattened, dirty marked
	m := NewModel(nil, 10)
	m.activeTab = TabConfig
	m.configFields = []configField{{value: "ab"}}
	m.configFocus = 0
	out, _ := m.Update(tea.PasteMsg{Content: "x\r\ny\nz\tw"})
	mm := out.(Model)
	if mm.configFields[0].value != "abx y z w" || !mm.configDirty {
		t.Fatalf("config paste: %q dirty=%v", mm.configFields[0].value, mm.configDirty)
	}
	// Config copy: alt+c -> status + clipboard cmd; ctrl+c still quits handled earlier
	out, cmd := mm.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModAlt, Text: "c"})
	mm = out.(Model)
	if cmd == nil || mm.configStatus != "✓ Copied field value" {
		t.Fatalf("config copy: status=%q cmd=%v", mm.configStatus, cmd)
	}
	out, cmd = mm.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	mm = out.(Model)
	if cmd == nil || mm.configStatus != "✓ Copied field value" {
		t.Fatalf("config ctrl+y copy: status=%q", mm.configStatus)
	}
	// Config right-click inside panel copies focused field
	out, cmd = mm.Update(tea.MouseReleaseMsg{Button: tea.MouseRight, X: 5, Y: 5})
	if cmd == nil {
		t.Fatal("config right-click copy: nil cmd")
	}
	_ = out

	// Prompts paste: multi-line splice at cursor
	p := NewModel(nil, 10)
	p.activeTab = TabPrompts
	p.promptsCurrent = "a.md"
	p.promptsLines = []string{"XY", "tail"}
	p.promptsCursorRow = 0
	p.promptsCursorCol = 1
	out, _ = p.Update(tea.PasteMsg{Content: "a\r\nb\nc"})
	pm := out.(Model)
	want := []string{"Xa", "b", "cY", "tail"}
	if len(pm.promptsLines) != len(want) {
		t.Fatalf("prompts paste lines=%q", pm.promptsLines)
	}
	for i := range want {
		if pm.promptsLines[i] != want[i] {
			t.Fatalf("line %d = %q want %q (all %q)", i, pm.promptsLines[i], want[i], pm.promptsLines)
		}
	}
	if pm.promptsCursorRow != 2 || pm.promptsCursorCol != 1 {
		t.Fatalf("cursor=%d,%d want 2,1", pm.promptsCursorRow, pm.promptsCursorCol)
	}
	// Prompts copy
	out, cmd = pm.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	pm = out.(Model)
	if cmd == nil || pm.promptsStatus != "✓ Copied prompt" {
		t.Fatalf("prompts copy: status=%q cmd=%v", pm.promptsStatus, cmd)
	}
	// Prompts right-click
	if _, cmd = pm.Update(tea.MouseReleaseMsg{Button: tea.MouseRight, X: 5, Y: 5}); cmd == nil {
		t.Fatal("prompts right-click copy: nil cmd")
	}
	// Trailing newline paste
	p2 := NewModel(nil, 10)
	p2.activeTab = TabPrompts
	p2.promptsCurrent = "a.md"
	p2.promptsLines = []string{"hi"}
	p2.promptsCursorRow, p2.promptsCursorCol = 0, 2
	out2, _ := p2.handlePromptsPaste("!\n")
	pm2 := out2.(Model)
	if len(pm2.promptsLines) != 2 || pm2.promptsLines[0] != "hi!" || pm2.promptsLines[1] != "" {
		t.Fatalf("trailing-newline paste: %q cursor=%d,%d", pm2.promptsLines, pm2.promptsCursorRow, pm2.promptsCursorCol)
	}
	if pm2.promptsCursorRow != 1 || pm2.promptsCursorCol != 0 {
		t.Fatalf("trailing-newline cursor=%d,%d want 1,0", pm2.promptsCursorRow, pm2.promptsCursorCol)
	}

	// Dashboard paste bonus
	d := NewModel(nil, 10)
	out, _ = d.Update(tea.PasteMsg{Content: "hello\r\nworld"})
	if string(out.(Model).input) != "hello world" {
		t.Fatalf("dashboard paste input=%q", string(out.(Model).input))
	}
}
