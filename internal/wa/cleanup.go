package wa

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"zenith-tui/internal/tui"
)

// SetSandboxLimits configures the sandbox auto-cleanup thresholds: a user
// workspace over maxMB is eligible for cleanup, and only files older than
// tempTTLHours are removed. Non-positive values fall back to the defaults
// (10 MB / 24h) in the accessors below.
func (c *Client) SetSandboxLimits(maxMB, tempTTLHours int) {
	c.sandboxMu.Lock()
	defer c.sandboxMu.Unlock()
	c.sandboxMaxMBValue = maxMB
	c.sandboxTempTTLHoursValue = tempTTLHours
}

// sandboxMaxMB returns the configured sandbox size threshold in MB
// (default 10).
func (c *Client) sandboxMaxMB() int {
	c.sandboxMu.Lock()
	defer c.sandboxMu.Unlock()
	if c.sandboxMaxMBValue <= 0 {
		return 10
	}
	return c.sandboxMaxMBValue
}

// sandboxTempTTLHours returns the configured cleanup age threshold in hours
// (default 24).
func (c *Client) sandboxTempTTLHours() int {
	c.sandboxMu.Lock()
	defer c.sandboxMu.Unlock()
	if c.sandboxTempTTLHoursValue <= 0 {
		return 24
	}
	return c.sandboxTempTTLHoursValue
}

// runSandboxCleanup ticks every minute until ctx is done, removing stale
// temp files and, for over-quota workspaces, stale sandbox files.
func (c *Client) runSandboxCleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.cleanupOnce()
		}
	}
}

// cleanupOnce performs one cleanup pass: files under data/temp/ older than
// the TTL are removed unconditionally, and per-user workspaces over the size
// threshold have their stale files removed too. Empty directories left
// behind are pruned, and freed space is reported to the TUI.
func (c *Client) cleanupOnce() {
	ttl := time.Duration(c.sandboxTempTTLHours()) * time.Hour
	maxBytes := int64(c.sandboxMaxMB()) * 1024 * 1024
	now := time.Now()

	tempFreed, tempCount := c.cleanupDir(filepath.Join("data", "temp"), now.Add(-ttl), true)
	if tempCount > 0 {
		c.emitCleanupLog(fmt.Sprintf("sandbox cleanup: freed %s from data/temp (%d file(s) older than %dh)", formatBytes(tempFreed), tempCount, c.sandboxTempTTLHours()))
	}
	c.removeEmptyDirs(filepath.Join("data", "temp"))

	workspacesRoot := filepath.Join("data", "workspaces")
	users, err := os.ReadDir(workspacesRoot)
	if err != nil {
		if !os.IsNotExist(err) {
			c.emitCleanupLog(fmt.Sprintf("sandbox cleanup: read workspaces: %v", err))
		}
		return
	}
	for _, u := range users {
		if !u.IsDir() {
			continue
		}
		userDir := filepath.Join(workspacesRoot, u.Name())
		total, err := directorySize(userDir)
		if err != nil {
			c.emitCleanupLog(fmt.Sprintf("sandbox cleanup: size %s: %v", userDir, err))
			continue
		}
		if total <= maxBytes {
			continue
		}
		freed, count := c.cleanupDir(userDir, now.Add(-ttl), false)
		c.removeEmptyDirs(userDir)
		if count > 0 {
			c.emitCleanupLog(fmt.Sprintf("sandbox cleanup: workspace %s over %d MB — freed %s (%d file(s) older than %dh)", u.Name(), c.sandboxMaxMB(), formatBytes(freed), count, c.sandboxTempTTLHours()))
		}
	}
}

// cleanupDir removes files under dir modified before cutoff, returning the
// freed bytes and removed count. When pruneRoot is false the root itself is
// never removed (only empty subdirectories, handled by removeEmptyDirs).
func (c *Client) cleanupDir(dir string, cutoff time.Time, pruneRoot bool) (freed int64, count int) {
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if !info.ModTime().Before(cutoff) {
			return nil
		}
		if err := os.Remove(path); err == nil {
			freed += info.Size()
			count++
		} else {
			c.emitCleanupLog(fmt.Sprintf("sandbox cleanup: remove %s: %v", path, err))
		}
		return nil
	})
	return freed, count
}

// directorySize returns the total size of regular files under dir.
func directorySize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		return nil
	})
	return total, err
}

// removeEmptyDirs removes empty subdirectories under dir, deepest first. The
// root dir itself is kept.
func (c *Client) removeEmptyDirs(dir string) {
	var dirs []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == dir {
			return nil
		}
		dirs = append(dirs, path)
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		entries, err := os.ReadDir(dirs[i])
		if err == nil && len(entries) == 0 {
			_ = os.Remove(dirs[i])
		}
	}
}

// emitCleanupLog reports a sandbox cleanup outcome to the TUI as an info log.
func (c *Client) emitCleanupLog(message string) {
	c.sink.Emit(tui.LogEvent{Level: "info", Message: message, At: time.Now()})
}

// formatBytes renders a byte count compactly: "0 B", "512 B", "1.4 MB", ...
func formatBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	if n < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1024*1024*1024))
}
