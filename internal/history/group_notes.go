package history

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// groupNotesSHAPathFor returns the per-session file storing the SHA of the
// group notes last seen by that session.
func (store *Store) groupNotesSHAPathFor(jid string) string {
	return filepath.Join(store.userDirectory(jid), "group_notes.sha")
}

// LoadGroupNotesSHA returns the group-notes SHA last recorded for jid, or ""
// when the session has not seen group notes yet.
func (store *Store) LoadGroupNotesSHA(jid string) (string, error) {
	data, err := os.ReadFile(store.groupNotesSHAPathFor(jid))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("history: read group notes sha %s: %w", jid, err)
	}
	return strings.TrimSpace(string(data)), nil
}

// SaveGroupNotesSHALocked atomically records sha for jid, assuming the caller
// already holds WithUserLock(jid).
func (store *Store) SaveGroupNotesSHALocked(jid, sha string) error {
	userDir := store.userDirectory(jid)
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		return fmt.Errorf("history: mkdir %s: %w", userDir, err)
	}
	tmp, err := os.CreateTemp(userDir, ".group-notes-sha-*.tmp")
	if err != nil {
		return fmt.Errorf("history: temp group notes sha: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename
	if _, err := tmp.WriteString(strings.TrimSpace(sha) + "\n"); err != nil {
		tmp.Close()
		return fmt.Errorf("history: write group notes sha: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("history: sync group notes sha: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("history: close group notes sha: %w", err)
	}
	if err := os.Rename(tmpName, store.groupNotesSHAPathFor(jid)); err != nil {
		return fmt.Errorf("history: rename group notes sha: %w", err)
	}
	return nil
}
