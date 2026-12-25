package history

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SessionInfo describes one persisted per-user history file.
type SessionInfo struct {
	UserID    string
	Messages  int
	UpdatedAt time.Time
}

// ListSessions returns one SessionInfo per user subdirectory containing a
// history.json file, sorted newest first by UpdatedAt.
func (store *Store) ListSessions() ([]SessionInfo, error) {
	entries, err := os.ReadDir(store.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("history: list %store: %w", store.dir, err)
	}
	sessions := make([]SessionInfo, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(store.dir, entry.Name(), "history.json")
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("history: stat %store: %w", path, err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("history: read %store: %w", path, err)
		}
		var msgs []Message
		if err := json.Unmarshal(b, &msgs); err != nil {
			return nil, fmt.Errorf("history: parse %store: %w", path, err)
		}
		sessions = append(sessions, SessionInfo{
			UserID:    entry.Name(),
			Messages:  len(msgs),
			UpdatedAt: info.ModTime(),
		})
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt)
	})
	return sessions, nil
}

// Reset removes the user'store directory for userID. If no exact sanitized match
// exists, it falls back to a unique substring match on sanitized directory
// names (e.g. a partial phone number).
func (store *Store) Reset(userID string) error {
	target := strings.TrimSpace(userID)
	if target == "" {
		return fmt.Errorf("history: reset requires a user")
	}
	exactBase := sanitizeJIDForFilename(target)
	exactDir := filepath.Join(store.dir, exactBase)
	if _, err := os.Stat(exactDir); err == nil {
		return store.WithUserLock(target, func() error {
			if err := os.RemoveAll(exactDir); err != nil {
				return fmt.Errorf("history: remove %store: %w", target, err)
			}
			return nil
		})
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("history: stat %store: %w", target, err)
	}

	entries, err := os.ReadDir(store.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("history: no session found for %q", target)
		}
		return fmt.Errorf("history: list %store: %w", store.dir, err)
	}
	needle := sanitizeJIDForFilename(target)
	var matches []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if strings.Contains(entry.Name(), needle) {
			matches = append(matches, entry.Name())
		}
	}
	if len(matches) == 0 {
		return fmt.Errorf("history: no session found for %q", target)
	}
	if len(matches) > 1 {
		return fmt.Errorf("history: ambiguous reset target %q matches %d sessions: %store", target, len(matches), strings.Join(matches, ", "))
	}
	base := matches[0]
	dir := filepath.Join(store.dir, base)
	return store.WithUserLock(base, func() error {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("history: remove %store: %w", base, err)
		}
		return nil
	})
}

// ResetAll removes every user directory in the store directory and returns
// the number removed.
func (store *Store) ResetAll() (int, error) {
	entries, err := os.ReadDir(store.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("history: list %store: %w", store.dir, err)
	}
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(store.dir, entry.Name())
		if err := os.RemoveAll(path); err != nil && !os.IsNotExist(err) {
			return removed, fmt.Errorf("history: remove %store: %w", entry.Name(), err)
		}
		removed++
	}
	return removed, nil
}
