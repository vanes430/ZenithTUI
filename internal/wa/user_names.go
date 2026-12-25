package wa

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// userNamesFile is the on-disk JSON representation of the user PushName cache:
// user digits -> trimmed PushName.
type userNamesFile map[string]string

// defaultUserNamesPath is the persistence path used when none is configured.
const defaultUserNamesPath = "data/user_names.json"

// UserNames is an O(1) in-memory cache of WhatsApp users' PushNames keyed by
// phone digits, persisted atomically to a JSON file. Observe is safe to call
// on the incoming-message hot path: unchanged or empty names return under a
// read lock with no disk I/O, and real changes are flushed asynchronously by
// a single coalesced goroutine (see Flush for the synchronous path).
type UserNames struct {
	mu        sync.RWMutex
	names     map[string]string
	path      string
	dirty     atomic.Bool
	flushing  atomic.Bool
	errHandler func(error)
}

// NewUserNames creates an empty UserNames cache persisted at path (the
// default data/user_names.json when path is empty). Call Load to populate it.
func NewUserNames(path string) *UserNames {
	if path == "" {
		path = defaultUserNamesPath
	}
	return &UserNames{names: make(map[string]string), path: path}
}

// SetErrorHandler registers the callback invoked when an asynchronous flush
// fails; the dirty flag stays set so the next change or Flush retries.
func (u *UserNames) SetErrorHandler(fn func(error)) {
	if u != nil {
		u.errHandler = fn
	}
}

// Load reads the persisted cache from disk. A missing file returns an
// os.ErrNotExist-wrapped error, which callers can ignore.
func (u *UserNames) Load() error {
	if u == nil {
		return nil
	}
	path := u.path
	if path == "" {
		path = defaultUserNamesPath
		u.path = path
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("wa: read user names %s: %w", path, err)
	}
	var loaded userNamesFile
	if err := json.Unmarshal(data, &loaded); err != nil {
		return fmt.Errorf("wa: parse user names %s: %w", path, err)
	}
	names := make(map[string]string, len(loaded))
	for key, name := range loaded {
		d := normalizeMemberKey(key)
		name = strings.TrimSpace(name)
		if d == "" || name == "" {
			continue
		}
		names[d] = name
	}
	u.mu.Lock()
	u.names = names
	u.mu.Unlock()
	return nil
}

// Get returns the stored PushName for userDigits (a plain number, a JID, or
// any key normalizeMemberKey understands), or "" when unknown.
func (u *UserNames) Get(userDigits string) string {
	if u == nil {
		return ""
	}
	d := normalizeMemberKey(userDigits)
	if d == "" {
		return ""
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.names[d]
}

// Observe records pushName for userDigits and reports whether the stored
// value changed. Empty names and unchanged names return false immediately
// under a read lock (zero write lock, zero disk I/O); a new or changed name
// updates the map under the write lock, marks the cache dirty, and kicks a
// coalesced asynchronous flush so the message hot path never blocks on disk.
func (u *UserNames) Observe(userDigits, pushName string) bool {
	if u == nil {
		return false
	}
	name := strings.TrimSpace(pushName)
	if name == "" {
		return false
	}
	d := normalizeMemberKey(userDigits)
	if d == "" {
		return false
	}
	u.mu.RLock()
	current, exists := u.names[d]
	u.mu.RUnlock()
	if exists && current == name {
		return false
	}
	u.mu.Lock()
	if u.names == nil {
		u.names = make(map[string]string)
	}
	if cur, ok := u.names[d]; ok && cur == name {
		u.mu.Unlock()
		return false
	}
	u.names[d] = name
	u.mu.Unlock()
	u.dirty.Store(true)
	u.kickFlush()
	return true
}

// Flush synchronously persists the cache when changes are pending. It is safe
// to call concurrently with the asynchronous flusher (writes go to unique
// temp files and land via atomic rename).
func (u *UserNames) Flush() error {
	if u == nil {
		return nil
	}
	for u.dirty.Load() {
		u.dirty.Store(false)
		if err := u.saveSnapshot(); err != nil {
			u.dirty.Store(true)
			return err
		}
	}
	return nil
}

// kickFlush starts the coalesced async flusher unless one is already running.
func (u *UserNames) kickFlush() {
	if u == nil || !u.flushing.CompareAndSwap(false, true) {
		return
	}
	go u.flushLoop()
}

// flushLoop persists snapshots while the cache is dirty. On a write failure
// the dirty flag is restored and the error reported, but no immediate retry
// happens (the next Observe or Flush retries). A change landing while the
// loop exits is picked up by the final dirty recheck.
func (u *UserNames) flushLoop() {
	failed := false
	for u.dirty.Load() {
		u.dirty.Store(false)
		if err := u.saveSnapshot(); err != nil {
			u.dirty.Store(true)
			failed = true
			if u.errHandler != nil {
				u.errHandler(err)
			}
			break
		}
	}
	u.flushing.Store(false)
	if !failed && u.dirty.Load() {
		u.kickFlush()
	}
}

// saveSnapshot copies the cache under a read lock and writes it atomically
// without holding the lock during disk I/O.
func (u *UserNames) saveSnapshot() error {
	u.mu.RLock()
	snap := make(map[string]string, len(u.names))
	for d, name := range u.names {
		snap[d] = name
	}
	u.mu.RUnlock()
	return u.writeSnapshot(snap)
}

// writeSnapshot atomically persists names: temp file in the same directory,
// Sync, then Rename (same pattern as member_labels.go).
func (u *UserNames) writeSnapshot(names map[string]string) error {
	path := u.path
	if path == "" {
		path = defaultUserNamesPath
		u.path = path
	}
	data, err := json.MarshalIndent(names, "", "  ")
	if err != nil {
		return fmt.Errorf("wa: marshal user names: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("wa: create user names dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".user-names-*.tmp")
	if err != nil {
		return fmt.Errorf("wa: create temp user names: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("wa: write temp user names: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("wa: sync temp user names: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: close temp user names: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: rename temp user names: %w", err)
	}
	return nil
}

// UserName returns the stored PushName for a user ID: either a plain user ID
// ('6281276274398', possibly a JID) or a group-scoped history key
// ('<groupDigits>__<userDigits>'), whose user part is extracted first.
func (c *Client) UserName(userID string) string {
	if c == nil || c.userNames == nil {
		return ""
	}
	id := strings.TrimSpace(userID)
	if idx := strings.LastIndex(id, "__"); idx >= 0 {
		id = id[idx+2:]
	}
	return c.userNames.Get(id)
}

// observeUserName reconciles a sender's PushName into the user-names cache;
// unaffected by empty names and safe when the cache is not configured.
func (c *Client) observeUserName(userDigits, pushName string) {
	if c == nil || c.userNames == nil {
		return
	}
	c.userNames.Observe(userDigits, pushName)
}
