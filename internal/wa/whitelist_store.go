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
func (client *Client) persistWhitelistLocked() error {
	numbers := make([]string, 0, len(client.whitelist))
	for n := range client.whitelist {
		numbers = append(numbers, n)
	}
	sort.Strings(numbers)
	groups := make([]string, 0, len(client.groupWhitelist))
	for g := range client.groupWhitelist {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	if client.whitelistPath == "" {
		return fmt.Errorf("whitelist path is empty")
	}
	enabled := client.whitelistEnabled
	data, err := json.Marshal(whitelistFile{Enabled: &enabled, Numbers: numbers, Groups: groups})
	if err != nil {
		return fmt.Errorf("wa: marshal whitelist: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(client.whitelistPath)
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
	if err := os.Rename(tmpName, client.whitelistPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: rename temp whitelist: %w", err)
	}
	return nil
}

// isWhitelistEnabled reports whether the global whitelist check is active.
func (client *Client) isWhitelistEnabled() bool {
	client.groupWhitelistMu.Lock()
	defer client.groupWhitelistMu.Unlock()
	return client.whitelistEnabled
}

// isAllowed enforces the exact access priority for normal chat:
//  1. Global whitelist disabled (/whitelist off) → allow everyone
//  2. Number whitelist (priority 1) → allow in DM and all groups (even locked)
//  3. Group whitelist (priority 2) → allow any member in unlocked groups (DM still blocked)
func (client *Client) isAllowed(requestContext context.Context, info types.MessageInfo) bool {
	if !client.isWhitelistEnabled() {
		return true
	}
	if client.isWhitelisted(requestContext, info) {
		return true
	}
	return info.IsGroup && client.isGroupWhitelisted(info.Chat.String())
}

// digitsOnly returns s with every non-digit rune removed.
func digitsOnly(s string) string {
	var b strings.Builder
	for _, runeValue := range s {
		if runeValue >= '0' && runeValue <= '9' {
			b.WriteRune(runeValue)
		}
	}
	return b.String()
}

// isWhitelisted reports whether the sender's resolved phone number is explicitly
// listed in whitelist.json's "numbers" array. Safe for concurrent map access
// and returns false when the list is empty (so admin commands are never open
// to strangers).
func (client *Client) isWhitelisted(requestContext context.Context, info types.MessageInfo) bool {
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
		if client.cli != nil && client.cli.Store != nil && client.cli.Store.LIDs != nil {
			if pn, err := client.cli.Store.LIDs.GetPNForLID(requestContext, info.Sender); err == nil {
				addCandidate(pn)
			}
		}
	}

	client.groupWhitelistMu.Lock()
	defer client.groupWhitelistMu.Unlock()
	if len(client.whitelist) == 0 {
		return false
	}
	for _, d := range candidates {
		if _, ok := client.whitelist[d]; ok {
			return true
		}
	}
	return false
}
