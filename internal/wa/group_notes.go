package wa

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"go.mau.fi/whatsmeow/types"

	"zenith-tui/internal/tools"
	"zenith-tui/internal/tui"
)

// groupNotesStore persists one group's shared markdown notes on disk.
type groupNotesStore struct {
	client   *Client
	groupJID types.JID
	modified bool
}

// groupNotesStore returns a context store bound to the given group chat.
func (client *Client) groupNotesStore(groupJID types.JID) *groupNotesStore {
	return &groupNotesStore{client: client, groupJID: groupJID}
}

// groupNotesHash returns a stable SHA-256 hex digest of notes content, or ""
// for empty/missing notes so a new session with no notes compares equal.
func groupNotesHash(content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// injectGroupNotesNotice inserts the notice tag inside the incoming XML
// wrapper's opening block, right after its first newline.
func injectGroupNotesNotice(wrapped, notice string) string {
	tag := "  <group_notes_notice>" + notice + "</group_notes_notice>\n"
	if idx := strings.IndexByte(wrapped, '\n'); idx >= 0 {
		return wrapped[:idx+1] + tag + wrapped[idx+1:]
	}
	return wrapped + "\n" + tag
}

// prepareGroupTurnNotes compares the latest group notes hash with the hash
// last seen by this session and injects a <group_notes_notice> into the
// incoming XML when they differ. It returns the store and the hash seen now.
func (client *Client) prepareGroupTurnNotes(requestContext context.Context, userID string, groupJID types.JID, text string) (*groupNotesStore, string, string) {
	notesStore := client.groupNotesStore(groupJID)
	loadedNotes, err := notesStore.Load(requestContext)
	if err != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: load group notes for %s: %v", groupJID, err), At: time.Now()})
		return notesStore, "", text
	}
	startHash := groupNotesHash(loadedNotes)
	seenHash, err := client.historyStore.LoadGroupNotesSHA(userID)
	if err != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: load group notes sha for %s: %v", userID, err), At: time.Now()})
		return notesStore, startHash, text
	}
	if startHash != seenHash {
		detail := groupNotesChangeDetail(notesStore.client.groupNotesPath(groupJID))
		notice := "Group notes have changed since this session last saw them (another session may have updated them)."
		if detail != "" {
			notice = fmt.Sprintf("Group notes have changed since this session last saw them (%s).", detail)
		}
		notice += " Call group_notes with action='read' to get the latest shared info about this group and its members before replying when relevant."
		text = injectGroupNotesNotice(text, notice)
	}
	return notesStore, startHash, text
}

// saveGroupTurnNotesSHA records the notes hash seen by this session after a
// successful turn, refreshing it when the session itself modified the notes.
func (client *Client) saveGroupTurnNotesSHA(requestContext context.Context, userID string, notesStore *groupNotesStore, startHash string) {
	if notesStore == nil {
		return
	}
	hashToSave := startHash
	if notesStore.modified {
		if latest, err := notesStore.Load(requestContext); err == nil {
			hashToSave = groupNotesHash(latest)
		}
	}
	if err := client.historyStore.SaveGroupNotesSHALocked(userID, hashToSave); err != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: save group notes sha for %s: %v", userID, err), At: time.Now()})
	}
}

// groupNotesPath maps a group JID to data/group_notes/<group>.md.
func (client *Client) groupNotesPath(groupJID types.JID) string {
	key := digitsOnly(groupJID.User)
	if key == "" {
		key = sanitizeWorkspaceUser(groupJID.String())
	}
	dir := client.groupNotesDir
	if dir == "" {
		dir = filepath.Join("data", "group_notes")
	}
	return filepath.Join(dir, key+".md")
}

// backupGroupNotes best-effort copies existing notes to <path>.bak before a
// destructive replace/clear.
func backupGroupNotes(path, existing string) {
	existing = strings.TrimSpace(existing)
	if existing == "" {
		return
	}
	_ = tools.AtomicWriteFile(path+".bak", []byte(existing+"\n"), 0o644)
}

// UpsertMember creates or updates the sender's own "- Name (Number): ..."
// line without touching other notes.
func (store *groupNotesStore) UpsertMember(requestContext context.Context, name, number, content string) (string, error) {
	if err := requestContext.Err(); err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	number = strings.TrimSpace(number)
	content = strings.TrimSpace(content)
	if number == "" {
		return "", fmt.Errorf("member phone number is required")
	}
	if name == "" {
		name = number
	}
	if content == "" {
		return "", fmt.Errorf("group notes content is empty")
	}
	entry := "- " + name + " (" + number + "): " + content
	store.client.groupNotesMu.Lock()
	defer store.client.groupNotesMu.Unlock()
	path := store.client.groupNotesPath(store.groupJID)
	existing, err := readGroupNotesFile(path)
	if err != nil {
		return "", err
	}
	updated := upsertMemberNote(existing, number, entry)
	if err := validateStoredGroupNotes(updated); err != nil {
		return "", err
	}
	if err := writeGroupNotesFile(path, updated); err != nil {
		return "", err
	}
	writeGroupNotesMeta(path, requestContext, "updated")
	store.modified = true
	return updated, nil
}

// upsertMemberNote replaces the first bullet line mentioning the member's
// "(number)" marker, or appends the new entry when none exists.
func upsertMemberNote(existing, number, entry string) string {
	lines := strings.Split(existing, "\n")
	marker := "(" + number + ")"
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- ") && strings.Contains(trimmed, marker) {
			lines[i] = entry
			return strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	return appendGroupNote(existing, entry)
}

// Load returns the group's notes, or "" when none exist yet.
func (store *groupNotesStore) Load(requestContext context.Context) (string, error) {
	if err := requestContext.Err(); err != nil {
		return "", err
	}
	path := store.client.groupNotesPath(store.groupJID)
	store.client.groupNotesMu.Lock()
	defer store.client.groupNotesMu.Unlock()
	return readGroupNotesFile(path)
}

// Append adds content to the existing notes atomically and returns the
// updated content.
func (store *groupNotesStore) Append(requestContext context.Context, content string) (string, error) {
	if err := requestContext.Err(); err != nil {
		return "", err
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "", fmt.Errorf("group notes content is empty")
	}
	store.client.groupNotesMu.Lock()
	defer store.client.groupNotesMu.Unlock()
	path := store.client.groupNotesPath(store.groupJID)
	existing, err := readGroupNotesFile(path)
	if err != nil {
		return "", err
	}
	updated := appendGroupNote(existing, content)
	if err := validateStoredGroupNotes(updated); err != nil {
		return "", err
	}
	if err := writeGroupNotesFile(path, updated); err != nil {
		return "", err
	}
	writeGroupNotesMeta(path, requestContext, "updated")
	store.modified = true
	return updated, nil
}

// Replace overwrites the group's notes atomically and returns the saved
// content.
func (store *groupNotesStore) Replace(requestContext context.Context, content string) (string, error) {
	if err := requestContext.Err(); err != nil {
		return "", err
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "", fmt.Errorf("group notes content is empty")
	}
	if err := validateStoredGroupNotes(content); err != nil {
		return "", err
	}
	store.client.groupNotesMu.Lock()
	defer store.client.groupNotesMu.Unlock()
	path := store.client.groupNotesPath(store.groupJID)
	if existing, err := readGroupNotesFile(path); err == nil {
		backupGroupNotes(path, existing)
	}
	if err := writeGroupNotesFile(path, content); err != nil {
		return "", err
	}
	writeGroupNotesMeta(path, requestContext, "replaced")
	store.modified = true
	return content, nil
}

// Clear removes the group's notes file; a missing file is treated as success.
func (store *groupNotesStore) Clear(requestContext context.Context) error {
	if err := requestContext.Err(); err != nil {
		return err
	}
	store.client.groupNotesMu.Lock()
	defer store.client.groupNotesMu.Unlock()
	path := store.client.groupNotesPath(store.groupJID)
	if existing, err := readGroupNotesFile(path); err == nil {
		backupGroupNotes(path, existing)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove group notes: %w", err)
	}
	writeGroupNotesMeta(path, requestContext, "cleared")
	store.modified = true
	return nil
}

// readGroupNotesFile returns the trimmed notes content, or "" if missing.
func readGroupNotesFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("read group notes: %w", err)
	}
	return strings.TrimRight(string(data), "\n"), nil
}

// writeGroupNotesFile writes notes atomically with a trailing newline.
func writeGroupNotesFile(path, content string) error {
	if err := tools.AtomicWriteFile(path, []byte(content+"\n"), 0o644); err != nil {
		return fmt.Errorf("write group notes: %w", err)
	}
	return nil
}

// appendGroupNote joins existing notes and a new note with a blank line.
func appendGroupNote(existing, note string) string {
	existing = strings.TrimSpace(existing)
	note = strings.TrimSpace(note)
	if existing == "" {
		return note
	}
	if note == "" {
		return existing
	}
	return existing + "\n\n" + note
}

// validateStoredGroupNotes enforces the shared notes size budget.
func validateStoredGroupNotes(content string) error {
	if count := utf8.RuneCountInString(content); count > tools.MaxGroupNotesChars {
		return fmt.Errorf("group notes too long: %d chars (max %d)", count, tools.MaxGroupNotesChars)
	}
	return nil
}
