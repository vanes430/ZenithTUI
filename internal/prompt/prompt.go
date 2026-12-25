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
func (hotPrompt *HotPrompt) Get() string {
	hotPrompt.mu.Lock()
	defer hotPrompt.mu.Unlock()

	info, err := os.Stat(hotPrompt.path)
	if err != nil {
		if hotPrompt.loaded {
			return hotPrompt.cached
		}
		return hotPrompt.fallback
	}
	if hotPrompt.loaded && info.ModTime().Equal(hotPrompt.modTime) {
		return hotPrompt.cached
	}
	text, err := LoadSystem(hotPrompt.path)
	if err != nil {
		if hotPrompt.loaded {
			return hotPrompt.cached
		}
		return hotPrompt.fallback
	}
	hotPrompt.cached = text
	hotPrompt.modTime = info.ModTime()
	hotPrompt.loaded = true
	return hotPrompt.cached
}
