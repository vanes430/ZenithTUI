package wa

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.mau.fi/whatsmeow/types"
)

// persistWhitelistLocked writes the current whitelist state atomically. The
// caller must hold groupWhitelistMu.
func (c *Client) persistWhitelistLocked() error {
	numbers := make([]string, 0, len(c.whitelist))
	for n := range c.whitelist {
		numbers = append(numbers, n)
	}
	sort.Strings(numbers)
	groups := make([]string, 0, len(c.groupWhitelist))
	for g := range c.groupWhitelist {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	if c.whitelistPath == "" {
		return fmt.Errorf("whitelist path is empty")
	}
	enabled := c.whitelistEnabled
	data, err := json.Marshal(whitelistFile{Enabled: &enabled, Numbers: numbers, Groups: groups})
	if err != nil {
		return fmt.Errorf("wa: marshal whitelist: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(c.whitelistPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("wa: create whitelist dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".whitelist-*.tmp")
	if err != nil {
		return fmt.Errorf("wa: create temp whitelist: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("wa: write temp whitelist: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("wa: sync temp whitelist: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: close temp whitelist: %w", err)
	}
	if err := os.Rename(tmpName, c.whitelistPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: rename temp whitelist: %w", err)
	}
	return nil
}

// isWhitelistEnabled reports whether the global whitelist check is active.
func (c *Client) isWhitelistEnabled() bool {
	c.groupWhitelistMu.Lock()
	defer c.groupWhitelistMu.Unlock()
	return c.whitelistEnabled
}

// isAllowed enforces the exact access priority for normal chat:
//  1. Global whitelist disabled (/whitelist off) → allow everyone
//  2. Number whitelist (priority 1) → allow in DM and all groups (even locked)
//  3. Group whitelist (priority 2) → allow any member in unlocked groups (DM still blocked)
func (c *Client) isAllowed(ctx context.Context, info types.MessageInfo) bool {
	if !c.isWhitelistEnabled() {
		return true
	}
	if c.isWhitelisted(ctx, info) {
		return true
	}
	return info.IsGroup && c.isGroupWhitelisted(info.Chat.String())
}

// digitsOnly returns s with every non-digit rune removed.
func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isWhitelisted reports whether the sender's resolved phone number is explicitly
// listed in whitelist.json's "numbers" array. Safe for concurrent map access
// and returns false when the list is empty (so admin commands are never open
// to strangers).
func (c *Client) isWhitelisted(ctx context.Context, info types.MessageInfo) bool {
	candidates := make([]string, 0, 5)
	addCandidate := func(j types.JID) {
		if d := digitsOnly(j.User); d != "" {
			candidates = append(candidates, d)
		}
	}
	addCandidate(info.Sender)
	addCandidate(info.SenderAlt)
	if !info.IsGroup {
		addCandidate(info.Chat)
		addCandidate(info.RecipientAlt)
	}
	if info.Sender.Server == types.HiddenUserServer {
		if c.cli != nil && c.cli.Store != nil && c.cli.Store.LIDs != nil {
			if pn, err := c.cli.Store.LIDs.GetPNForLID(ctx, info.Sender); err == nil {
				addCandidate(pn)
			}
		}
	}

	c.groupWhitelistMu.Lock()
	defer c.groupWhitelistMu.Unlock()
	if len(c.whitelist) == 0 {
		return false
	}
	for _, d := range candidates {
		if _, ok := c.whitelist[d]; ok {
			return true
		}
	}
	return false
}
