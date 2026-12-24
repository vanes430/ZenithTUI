package prompt

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// LoadSystem reads the system prompt file and returns it as an immutable,
// byte-stable string. The file's exact bytes are preserved except that a
// single trailing newline is trimmed, so the prefix is deterministic across
// platforms regardless of how the file was written. This string must never
// contain dynamic content (timestamps, IDs, per-request data) — it is the
// cached prompt prefix for the OpenAI API.
func LoadSystem(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("prompt: read %s: %w", path, err)
	}
	s := string(b)
	for len(s) > 0 && s[len(s)-1] == '\n' {
		s = s[:len(s)-1]
	}
	return s, nil
}

// HotPrompt reloads a prompt file whenever its modification time changes,
// while returning the cached string untouched when the file is unchanged so
// the prompt-cache prefix stays byte-stable.
type HotPrompt struct {
	path     string
	fallback string

	mu      sync.Mutex
	cached  string
	modTime time.Time
	loaded  bool
}

// NewHotPrompt creates a hot-reloading prompt reader for path. fallback is
// returned when the file cannot be read before any successful load.
func NewHotPrompt(path, fallback string) *HotPrompt {
	return &HotPrompt{path: path, fallback: fallback}
}

// Get returns the current prompt text. It stats the backing file and reloads
// it only when the modification time changed (or the file has not loaded yet).
func (h *HotPrompt) Get() string {
	h.mu.Lock()
	defer h.mu.Unlock()

	info, err := os.Stat(h.path)
	if err != nil {
		if h.loaded {
			return h.cached
		}
		return h.fallback
	}
	if h.loaded && info.ModTime().Equal(h.modTime) {
		return h.cached
	}
	text, err := LoadSystem(h.path)
	if err != nil {
		if h.loaded {
			return h.cached
		}
		return h.fallback
	}
	h.cached = text
	h.modTime = info.ModTime()
	h.loaded = true
	return h.cached
}
