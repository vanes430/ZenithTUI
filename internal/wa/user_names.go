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
	mu         sync.RWMutex
	names      map[string]string
	path       string
	dirty      atomic.Bool
	flushing   atomic.Bool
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
func (userNames *UserNames) SetErrorHandler(fn func(error)) {
	if userNames != nil {
		userNames.errHandler = fn
	}
}

// Load reads the persisted cache from disk. A missing file returns an
// os.ErrNotExist-wrapped error, which callers can ignore.
func (userNames *UserNames) Load() error {
	if userNames == nil {
		return nil
	}
	path := userNames.path
	if path == "" {
		path = defaultUserNamesPath
		userNames.path = path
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
	userNames.mu.Lock()
	userNames.names = names
	userNames.mu.Unlock()
	return nil
}

// Get returns the stored PushName for userDigits (a plain number, a JID, or
// any key normalizeMemberKey understands), or "" when unknown.
func (userNames *UserNames) Get(userDigits string) string {
	if userNames == nil {
		return ""
	}
	d := normalizeMemberKey(userDigits)
	if d == "" {
		return ""
	}
	userNames.mu.RLock()
	defer userNames.mu.RUnlock()
	return userNames.names[d]
}

// Observe records pushName for userDigits and reports whether the stored
// value changed. Empty names and unchanged names return false immediately
// under a read lock (zero write lock, zero disk I/O); a new or changed name
// updates the map under the write lock, marks the cache dirty, and kicks a
// coalesced asynchronous flush so the message hot path never blocks on disk.
func (userNames *UserNames) Observe(userDigits, pushName string) bool {
	if userNames == nil {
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
	userNames.mu.RLock()
	current, exists := userNames.names[d]
	userNames.mu.RUnlock()
	if exists && current == name {
		return false
	}
	userNames.mu.Lock()
	if userNames.names == nil {
		userNames.names = make(map[string]string)
	}
	if cur, ok := userNames.names[d]; ok && cur == name {
		userNames.mu.Unlock()
		return false
	}
	userNames.names[d] = name
	userNames.mu.Unlock()
	userNames.dirty.Store(true)
	userNames.kickFlush()
	return true
}

// Flush synchronously persists the cache when changes are pending. It is safe
// to call concurrently with the asynchronous flusher (writes go to unique
// temp files and land via atomic rename).
func (userNames *UserNames) Flush() error {
	if userNames == nil {
		return nil
	}
	for userNames.dirty.Load() {
		userNames.dirty.Store(false)
		if err := userNames.saveSnapshot(); err != nil {
			userNames.dirty.Store(true)
			return err
		}
	}
	return nil
}

// kickFlush starts the coalesced async flusher unless one is already running.
func (userNames *UserNames) kickFlush() {
	if userNames == nil || !userNames.flushing.CompareAndSwap(false, true) {
		return
	}
	go userNames.flushLoop()
}

// flushLoop persists snapshots while the cache is dirty. On a write failure
// the dirty flag is restored and the error reported, but no immediate retry
// happens (the next Observe or Flush retries). A change landing while the
// loop exits is picked up by the final dirty recheck.
func (userNames *UserNames) flushLoop() {
	failed := false
	for userNames.dirty.Load() {
		userNames.dirty.Store(false)
		if err := userNames.saveSnapshot(); err != nil {
			userNames.dirty.Store(true)
			failed = true
			if userNames.errHandler != nil {
				userNames.errHandler(err)
			}
			break
		}
	}
	userNames.flushing.Store(false)
	if !failed && userNames.dirty.Load() {
		userNames.kickFlush()
	}
}

// saveSnapshot copies the cache under a read lock and writes it atomically
// without holding the lock during disk I/O.
func (userNames *UserNames) saveSnapshot() error {
	userNames.mu.RLock()
	snap := make(map[string]string, len(userNames.names))
	for d, name := range userNames.names {
		snap[d] = name
	}
	userNames.mu.RUnlock()
	return userNames.writeSnapshot(snap)
}

// writeSnapshot atomically persists names: temp file in the same directory,
// Sync, then Rename (same pattern as member_labels.go).
func (userNames *UserNames) writeSnapshot(names map[string]string) error {
	path := userNames.path
	if path == "" {
		path = defaultUserNamesPath
		userNames.path = path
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
func (client *Client) UserName(userID string) string {
	if client == nil || client.userNames == nil {
		return ""
	}
	id := strings.TrimSpace(userID)
	if idx := strings.LastIndex(id, "__"); idx >= 0 {
		id = id[idx+2:]
	}
	return client.userNames.Get(id)
}

// observeUserName reconciles a sender's PushName into the user-names cache;
// unaffected by empty names and safe when the cache is not configured.
func (client *Client) observeUserName(userDigits, pushName string) {
	if client == nil || client.userNames == nil {
		return
	}
	client.userNames.Observe(userDigits, pushName)
}
