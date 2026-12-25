// Package history stores per-user chat histories as JSON files, one file per
// sanitized WhatsApp JID, with per-user locking and atomic writes.
package history

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Message is a single chat turn. Append-only: older entries are never
// rewritten until window compaction drops them from the front.
type Message struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	Timestamp time.Time `json:"timestamp"`
}

// Store manages per-user history files under a single directory.
type Store struct {
	dir         string
	maxMessages int
	mu          sync.Mutex
	locks       map[string]*sync.Mutex
}

// NewStore creates a Store persisting histories in dir, keeping at most
// maxMessages per user when maxMessages > 0. A maxMessages <= 0 disables the
// message-count cap (history is bounded by token compaction instead). dir is
// created lazily on first append.
func NewStore(dir string, maxMessages int) *Store {
	return &Store{
		dir:         dir,
		maxMessages: maxMessages,
		locks:       make(map[string]*sync.Mutex),
	}
}

var unsafeFilenamePattern = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// sanitizeJIDForFilename maps a WhatsApp JID (e.g. "12345@store.whatsapp.net") to
// a safe filename component. Everything outside [A-Za-z0-9._-] becomes "_".
func sanitizeJIDForFilename(jid string) string {
	name := unsafeFilenamePattern.ReplaceAllString(jid, "_")
	if name == "" || name == "." || name == ".." {
		name = "_"
	}
	return name
}

func (store *Store) userDirectory(jid string) string {
	return filepath.Join(store.dir, sanitizeJIDForFilename(jid))
}

func (store *Store) historyPathFor(jid string) string {
	return filepath.Join(store.userDirectory(jid), "history.json")
}

func (store *Store) memoryFilePathFor(jid string) string {
	return filepath.Join(store.userDirectory(jid), "memory.json")
}

// userMutexFor returns the per-user mutex, creating it on first use.
func (store *Store) userMutexFor(jid string) *sync.Mutex {
	store.mu.Lock()
	defer store.mu.Unlock()
	m, ok := store.locks[jid]
	if !ok {
		m = &sync.Mutex{}
		store.locks[jid] = m
	}
	return m
}

// WithUserLock serializes fn for the given user JID.
func (store *Store) WithUserLock(jid string, fn func() error) error {
	m := store.userMutexFor(jid)
	m.Lock()
	defer m.Unlock()
	return fn()
}

// Load returns the stored messages for jid (empty slice if none).
// Callers should hold WithUserLock when reading for mutation decisions.
func (store *Store) Load(jid string) ([]Message, error) {
	b, err := os.ReadFile(store.historyPathFor(jid))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("history: read %store: %w", jid, err)
	}
	var msgs []Message
	if err := json.Unmarshal(b, &msgs); err != nil {
		return nil, fmt.Errorf("history: parse %store: %w", jid, err)
	}
	return msgs, nil
}

// Append adds message to jid'store history and persists it atomically. When the
// history exceeds maxMessages, the oldest entries are dropped (front-trim).
func (store *Store) Append(jid string, message Message) error {
	m := store.userMutexFor(jid)
	m.Lock()
	defer m.Unlock()
	return store.appendMessageLocked(jid, message)
}

func (store *Store) appendMessageLocked(jid string, message Message) error {
	msgs, err := store.Load(jid)
	if err != nil {
		return err
	}
	msgs = append(msgs, message)
	if store.maxMessages > 0 && len(msgs) > store.maxMessages {
		msgs = msgs[len(msgs)-store.maxMessages:]
	}
	return store.saveHistory(jid, msgs)
}

// AppendTurn is a convenience for appending a role/content pair with the
// current timestamp.
func (store *Store) AppendTurn(jid, role, content string) error {
	return store.Append(jid, Message{
		Role:      role,
		Content:   content,
		Timestamp: time.Now().UTC(),
	})
}

// AppendTurnLocked appends a role/content pair assuming the caller already
// holds WithUserLock(jid).
func (store *Store) AppendTurnLocked(jid, role, content string) error {
	return store.appendMessageLocked(jid, Message{
		Role:      role,
		Content:   content,
		Timestamp: time.Now().UTC(),
	})
}

// AppendPairLocked appends the user and assistant turns together and persists
// both in a single atomic write, assuming the caller already holds
// WithUserLock(jid).
func (store *Store) AppendPairLocked(jid, userContent, assistantContent string) error {
	msgs, err := store.Load(jid)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	msgs = append(msgs,
		Message{Role: "user", Content: userContent, Timestamp: now},
		Message{Role: "assistant", Content: assistantContent, Timestamp: now},
	)
	if store.maxMessages > 0 && len(msgs) > store.maxMessages {
		msgs = msgs[len(msgs)-store.maxMessages:]
	}
	return store.saveHistory(jid, msgs)
}

// ReplaceLocked atomically replaces the user'store history with msgs, assuming the
// caller already holds WithUserLock(jid).
func (store *Store) ReplaceLocked(jid string, msgs []Message) error {
	return store.saveHistory(jid, msgs)
}

// saveHistory writes msgs atomically: temp file in the same directory, fsync
// via Close, then rename over the target.
func (store *Store) saveHistory(jid string, msgs []Message) error {
	userDir := store.userDirectory(jid)
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		return fmt.Errorf("history: mkdir %store: %w", userDir, err)
	}
	path := store.historyPathFor(jid)

	b, err := json.MarshalIndent(msgs, "", "  ")
	if err != nil {
		return fmt.Errorf("history: marshal %store: %w", jid, err)
	}

	tmp, err := os.CreateTemp(userDir, ".history-*.tmp")
	if err != nil {
		return fmt.Errorf("history: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename

	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("history: write %store: %w", jid, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("history: sync %store: %w", jid, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("history: close %store: %w", jid, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("history: rename %store: %w", jid, err)
	}
	return nil
}
