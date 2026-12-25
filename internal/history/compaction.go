package history

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type memoryFile struct {
	Content   string    `json:"content"`
	UpdatedAt time.Time `json:"updated_at"`
}

// LoadMemory returns the user'store memory content ("" if none exists).
func (store *Store) LoadMemory(jid string) (string, error) {
	b, err := os.ReadFile(store.memoryFilePathFor(jid))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("history: read memory %store: %w", jid, err)
	}
	var mem memoryFile
	if err := json.Unmarshal(b, &mem); err != nil {
		return "", fmt.Errorf("history: parse memory %store: %w", jid, err)
	}
	return mem.Content, nil
}

// SaveMemoryLocked atomically writes content to the user'store memory.json,
// assuming the caller already holds WithUserLock(jid).
func (store *Store) SaveMemoryLocked(jid, content string) error {
	userDir := store.userDirectory(jid)
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		return fmt.Errorf("history: mkdir %store: %w", userDir, err)
	}
	b, err := json.MarshalIndent(memoryFile{
		Content:   content,
		UpdatedAt: time.Now().UTC(),
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("history: marshal memory %store: %w", jid, err)
	}
	tmp, err := os.CreateTemp(userDir, ".memory-*.tmp")
	if err != nil {
		return fmt.Errorf("history: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("history: write memory %store: %w", jid, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("history: sync memory %store: %w", jid, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("history: close memory %store: %w", jid, err)
	}
	if err := os.Rename(tmpName, store.memoryFilePathFor(jid)); err != nil {
		return fmt.Errorf("history: rename memory %store: %w", jid, err)
	}
	return nil
}

// estimateMessageTokens approximates the prompt token cost of a single message.
func estimateMessageTokens(m Message) int {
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
		tokens += estimateMessageTokens(msgs[i])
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
