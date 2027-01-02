package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"zenith-tui/internal/tools"
	"zenith-tui/internal/tui"
)

// groupNotesFileKey extracts the digits-only group part of a JID for the
// data/group_notes/<key>.md filename, matching internal/wa/group_notes.go.
func groupNotesFileKey(jid string) string {
	user := jid
	if at := strings.IndexByte(user, '@'); at >= 0 {
		user = user[:at]
	}
	var b strings.Builder
	for _, r := range user {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	key := b.String()
	if key == "" {
		for _, r := range jid {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
				b.WriteRune(r)
			} else {
				b.WriteByte('_')
			}
		}
		key = b.String()
	}
	if key == "" || key == "." || key == ".." {
		key = "_"
	}
	return key
}

func groupNotesFilePath(jid string) string {
	return filepath.Join("data", "group_notes", groupNotesFileKey(jid)+".md")
}

// attachManageGroupNotes fills NotesChars/NotesUpdated for Manage tab rows.
func attachManageGroupNotes(groups []tui.ManageGroupItem) {
	for i := range groups {
		path := groupNotesFilePath(groups[i].JID)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		content := strings.TrimSpace(string(data))
		if content == "" {
			continue
		}
		groups[i].NotesChars = utf8.RuneCountInString(content)
		if info, err := os.Stat(path); err == nil {
			groups[i].NotesUpdated = info.ModTime().Format("2006-01-02 15:04")
		}
	}
}

func loadGroupNotesFile(jid string) (string, string, error) {
	path := groupNotesFilePath(jid)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", nil
		}
		return "", "", err
	}
	updated := ""
	if info, statErr := os.Stat(path); statErr == nil {
		updated = info.ModTime().Format("2006-01-02 15:04")
	}
	return strings.TrimRight(string(data), "\n"), updated, nil
}

func loadGroupNotesForTUI(jid string) (string, error) {
	content, _, err := loadGroupNotesFile(jid)
	return content, err
}

func writeGroupNotesMeta(path, actor, action string) {
	if actor == "" {
		actor = "TUI"
	}
	meta := map[string]string{
		"updated_at": time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02 15:04:05 WIB"),
		"updated_by": actor,
		"action":     action,
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return
	}
	_ = tools.AtomicWriteFile(path+".meta.json", append(data, '\n'), 0o644)
}

func saveGroupNotesFile(jid, content, actor string) error {
	content = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n"))
	if utf8.RuneCountInString(content) > tools.MaxGroupNotesChars {
		return fmt.Errorf("group notes too long: %d chars (max %d)", utf8.RuneCountInString(content), tools.MaxGroupNotesChars)
	}
	path := groupNotesFilePath(jid)
	if existing, _, err := loadGroupNotesFile(jid); err == nil && strings.TrimSpace(existing) != "" {
		_ = tools.AtomicWriteFile(path+".bak", []byte(strings.TrimSpace(existing)+"\n"), 0o644)
	}
	if content == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		writeGroupNotesMeta(path, actor, "cleared")
		return nil
	}
	if err := tools.AtomicWriteFile(path, []byte(content+"\n"), 0o644); err != nil {
		return err
	}
	writeGroupNotesMeta(path, actor, "replaced")
	return nil
}

func saveGroupNotesForTUI(jid, content string) error {
	return saveGroupNotesFile(jid, content, "TUI")
}

func clearGroupNotesFile(jid, actor string) error {
	path := groupNotesFilePath(jid)
	if existing, _, err := loadGroupNotesFile(jid); err == nil && strings.TrimSpace(existing) != "" {
		_ = tools.AtomicWriteFile(path+".bak", []byte(strings.TrimSpace(existing)+"\n"), 0o644)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	writeGroupNotesMeta(path, actor, "cleared")
	return nil
}

func clearGroupNotesForTUI(jid string) error {
	return clearGroupNotesFile(jid, "TUI")
}
