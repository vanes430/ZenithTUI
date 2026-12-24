// Package history stores per-user chat histories as JSON files, one file per
// sanitized WhatsApp JID, with per-user locking and atomic writes.
package history

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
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

var unsafeFilename = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// sanitizeJID maps a WhatsApp JID (e.g. "12345@s.whatsapp.net") to a safe
// filename component. Everything outside [A-Za-z0-9._-] becomes "_".
func sanitizeJID(jid string) string {
	name := unsafeFilename.ReplaceAllString(jid, "_")
	if name == "" || name == "." || name == ".." {
		name = "_"
	}
	return name
}

func (s *Store) userDir(jid string) string {
	return filepath.Join(s.dir, sanitizeJID(jid))
}

func (s *Store) pathFor(jid string) string {
	return filepath.Join(s.userDir(jid), "history.json")
}

func (s *Store) memoryPathFor(jid string) string {
	return filepath.Join(s.userDir(jid), "memory.json")
}

// userLock returns the per-user mutex, creating it on first use.
func (s *Store) userLock(jid string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.locks[jid]
	if !ok {
		m = &sync.Mutex{}
		s.locks[jid] = m
	}
	return m
}

// WithUserLock serializes fn for the given user JID.
func (s *Store) WithUserLock(jid string, fn func() error) error {
	m := s.userLock(jid)
	m.Lock()
	defer m.Unlock()
	return fn()
}

// Load returns the stored messages for jid (empty slice if none).
// Callers should hold WithUserLock when reading for mutation decisions.
func (s *Store) Load(jid string) ([]Message, error) {
	b, err := os.ReadFile(s.pathFor(jid))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("history: read %s: %w", jid, err)
	}
	var msgs []Message
	if err := json.Unmarshal(b, &msgs); err != nil {
		return nil, fmt.Errorf("history: parse %s: %w", jid, err)
	}
	return msgs, nil
}

// Append adds msg to jid's history and persists it atomically. When the
// history exceeds maxMessages, the oldest entries are dropped (front-trim).
func (s *Store) Append(jid string, msg Message) error {
	m := s.userLock(jid)
	m.Lock()
	defer m.Unlock()
	return s.appendLocked(jid, msg)
}

func (s *Store) appendLocked(jid string, msg Message) error {
	msgs, err := s.Load(jid)
	if err != nil {
		return err
	}
	msgs = append(msgs, msg)
	if s.maxMessages > 0 && len(msgs) > s.maxMessages {
		msgs = msgs[len(msgs)-s.maxMessages:]
	}
	return s.save(jid, msgs)
}

// AppendTurn is a convenience for appending a role/content pair with the
// current timestamp.
func (s *Store) AppendTurn(jid, role, content string) error {
	return s.Append(jid, Message{
		Role:      role,
		Content:   content,
		Timestamp: time.Now().UTC(),
	})
}

// AppendTurnLocked appends a role/content pair assuming the caller already
// holds WithUserLock(jid).
func (s *Store) AppendTurnLocked(jid, role, content string) error {
	return s.appendLocked(jid, Message{
		Role:      role,
		Content:   content,
		Timestamp: time.Now().UTC(),
	})
}

// AppendPairLocked appends the user and assistant turns together and persists
// both in a single atomic write, assuming the caller already holds
// WithUserLock(jid).
func (s *Store) AppendPairLocked(jid, userContent, assistantContent string) error {
	msgs, err := s.Load(jid)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	msgs = append(msgs,
		Message{Role: "user", Content: userContent, Timestamp: now},
		Message{Role: "assistant", Content: assistantContent, Timestamp: now},
	)
	if s.maxMessages > 0 && len(msgs) > s.maxMessages {
		msgs = msgs[len(msgs)-s.maxMessages:]
	}
	return s.save(jid, msgs)
}

type memoryFile struct {
	Content   string    `json:"content"`
	UpdatedAt time.Time `json:"updated_at"`
}

// LoadMemory returns the user's memory content ("" if none exists).
func (s *Store) LoadMemory(jid string) (string, error) {
	b, err := os.ReadFile(s.memoryPathFor(jid))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("history: read memory %s: %w", jid, err)
	}
	var mem memoryFile
	if err := json.Unmarshal(b, &mem); err != nil {
		return "", fmt.Errorf("history: parse memory %s: %w", jid, err)
	}
	return mem.Content, nil
}

// SaveMemoryLocked atomically writes content to the user's memory.json,
// assuming the caller already holds WithUserLock(jid).
func (s *Store) SaveMemoryLocked(jid, content string) error {
	userDir := s.userDir(jid)
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		return fmt.Errorf("history: mkdir %s: %w", userDir, err)
	}
	b, err := json.MarshalIndent(memoryFile{
		Content:   content,
		UpdatedAt: time.Now().UTC(),
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("history: marshal memory %s: %w", jid, err)
	}
	tmp, err := os.CreateTemp(userDir, ".memory-*.tmp")
	if err != nil {
		return fmt.Errorf("history: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("history: write memory %s: %w", jid, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("history: sync memory %s: %w", jid, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("history: close memory %s: %w", jid, err)
	}
	if err := os.Rename(tmpName, s.memoryPathFor(jid)); err != nil {
		return fmt.Errorf("history: rename memory %s: %w", jid, err)
	}
	return nil
}

// ReplaceLocked atomically replaces the user's history with msgs, assuming the
// caller already holds WithUserLock(jid).
func (s *Store) ReplaceLocked(jid string, msgs []Message) error {
	return s.save(jid, msgs)
}

// estimateTokens approximates the prompt token cost of a single message.
func estimateTokens(m Message) int {
	t := len(m.Content) / 4
	if t < 1 {
		t = 1
	}
	return t + 6
}

// SplitForCompaction splits msgs into older (to be summarized) and keep
// (recent context). It walks backward from the newest message accumulating
// estimated tokens until reaching keepTokens, then aligns the boundary so keep
// starts on a user message whenever possible. If msgs can be compacted (more
// than 2 messages), at least 2 messages remain in older.
func SplitForCompaction(msgs []Message, keepTokens int) (older []Message, keep []Message) {
	n := len(msgs)
	if n == 0 {
		return nil, nil
	}
	if n <= 2 {
		return nil, msgs
	}
	keepStart := n
	tokens := 0
	for i := n - 1; i >= 0; i-- {
		tokens += estimateTokens(msgs[i])
		keepStart = i
		if tokens >= keepTokens {
			break
		}
	}
	// Align keep start to a user turn when possible.
	if keepStart > 0 && keepStart < n && msgs[keepStart].Role != "user" {
		for j := keepStart - 1; j > 0; j-- {
			if msgs[j].Role == "user" {
				keepStart = j
				break
			}
		}
	}
	if keepStart < 2 {
		keepStart = 2
	}
	if keepStart > n {
		keepStart = n
	}
	return msgs[:keepStart], msgs[keepStart:]
}

// SessionInfo describes one persisted per-user history file.
type SessionInfo struct {
	UserID    string
	Messages  int
	UpdatedAt time.Time
}

// ListSessions returns one SessionInfo per user subdirectory containing a
// history.json file, sorted newest first by UpdatedAt.
func (s *Store) ListSessions() ([]SessionInfo, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("history: list %s: %w", s.dir, err)
	}
	sessions := make([]SessionInfo, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(s.dir, entry.Name(), "history.json")
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("history: stat %s: %w", path, err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("history: read %s: %w", path, err)
		}
		var msgs []Message
		if err := json.Unmarshal(b, &msgs); err != nil {
			return nil, fmt.Errorf("history: parse %s: %w", path, err)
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

// Reset removes the user's directory for userID. If no exact sanitized match
// exists, it falls back to a unique substring match on sanitized directory
// names (e.g. a partial phone number).
func (s *Store) Reset(userID string) error {
	target := strings.TrimSpace(userID)
	if target == "" {
		return fmt.Errorf("history: reset requires a user")
	}
	exactBase := sanitizeJID(target)
	exactDir := filepath.Join(s.dir, exactBase)
	if _, err := os.Stat(exactDir); err == nil {
		return s.WithUserLock(target, func() error {
			if err := os.RemoveAll(exactDir); err != nil {
				return fmt.Errorf("history: remove %s: %w", target, err)
			}
			return nil
		})
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("history: stat %s: %w", target, err)
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("history: no session found for %q", target)
		}
		return fmt.Errorf("history: list %s: %w", s.dir, err)
	}
	needle := sanitizeJID(target)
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
		return fmt.Errorf("history: ambiguous reset target %q matches %d sessions: %s", target, len(matches), strings.Join(matches, ", "))
	}
	base := matches[0]
	dir := filepath.Join(s.dir, base)
	return s.WithUserLock(base, func() error {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("history: remove %s: %w", base, err)
		}
		return nil
	})
}

// ResetAll removes every user directory in the store directory and returns
// the number removed.
func (s *Store) ResetAll() (int, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("history: list %s: %w", s.dir, err)
	}
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(s.dir, entry.Name())
		if err := os.RemoveAll(path); err != nil && !os.IsNotExist(err) {
			return removed, fmt.Errorf("history: remove %s: %w", entry.Name(), err)
		}
		removed++
	}
	return removed, nil
}

// save writes msgs atomically: temp file in the same directory, fsync via
// Close, then rename over the target.
func (s *Store) save(jid string, msgs []Message) error {
	userDir := s.userDir(jid)
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		return fmt.Errorf("history: mkdir %s: %w", userDir, err)
	}
	path := s.pathFor(jid)

	b, err := json.MarshalIndent(msgs, "", "  ")
	if err != nil {
		return fmt.Errorf("history: marshal %s: %w", jid, err)
	}

	tmp, err := os.CreateTemp(userDir, ".history-*.tmp")
	if err != nil {
		return fmt.Errorf("history: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename

	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("history: write %s: %w", jid, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("history: sync %s: %w", jid, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("history: close %s: %w", jid, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("history: rename %s: %w", jid, err)
	}
	return nil
}
