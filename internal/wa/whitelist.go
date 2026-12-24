package wa

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nyaruka/phonenumbers/v2"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"zenith-tui/internal/tui"
)

// whitelistFile is the on-disk JSON representation of the sender and group
// whitelist. Enabled is a tri-state pointer so older files default to enabled.
type whitelistFile struct {
	Enabled *bool    `json:"enabled,omitempty"`
	Numbers []string `json:"numbers"`
	Groups  []string `json:"groups"`
}

// SetWhitelistPath sets the JSON file path used to load and persist allowed
// sender phone numbers (digits only) and unlocked group JIDs. A missing file
// is treated as an empty whitelist.
func (c *Client) SetWhitelistPath(path string) error {
	numbers := make(map[string]struct{})
	groups := make(map[string]struct{})
	enabled := true
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("wa: read whitelist %s: %w", path, err)
		}
		if err == nil {
			var wf whitelistFile
			if err := json.Unmarshal(data, &wf); err != nil {
				return fmt.Errorf("wa: parse whitelist %s: %w", path, err)
			}
			if wf.Enabled != nil {
				enabled = *wf.Enabled
			}
			for _, n := range wf.Numbers {
				if d := digitsOnly(n); d != "" {
					numbers[d] = struct{}{}
				}
			}
			for _, g := range wf.Groups {
				if s := strings.TrimSpace(g); s != "" {
					groups[s] = struct{}{}
				}
			}
		}
	}
	if len(numbers) == 0 {
		numbers = nil
	}
	if len(groups) == 0 {
		groups = nil
	}
	c.groupWhitelistMu.Lock()
	c.whitelist = numbers
	c.groupWhitelist = groups
	c.whitelistEnabled = enabled
	c.whitelistPath = path
	c.groupWhitelistMu.Unlock()
	return nil
}

// GroupInfo describes one WhatsApp group and whether it is unlocked for bot
// replies. It is the WhatsApp-side type; the TUI maps it to its own type.
type GroupInfo struct {
	JID      string
	Name     string
	Unlocked bool
}

// ListGroups returns the joined WhatsApp groups with their lock state, sorted
// by group name (falling back to the JID when the name is empty). When
// WhatsApp is not connected it falls back to the unlocked JIDs persisted in the
// group whitelist.
func (c *Client) ListGroups(ctx context.Context) ([]GroupInfo, error) {
	if c.cli != nil && c.cli.IsConnected() {
		joined, err := c.cli.GetJoinedGroups(ctx)
		if err != nil {
			return nil, fmt.Errorf("wa: list joined groups: %w", err)
		}
		groups := make([]GroupInfo, 0, len(joined))
		seen := make(map[string]struct{}, len(joined))
		for _, g := range joined {
			if g == nil {
				continue
			}
			jid := g.JID.String()
			seen[jid] = struct{}{}
			groups = append(groups, GroupInfo{
				JID:      jid,
				Name:     strings.TrimSpace(g.Name),
				Unlocked: c.isGroupWhitelisted(jid),
			})
		}
		// Include any unlocked JIDs persisted in whitelist.json that were not
		// returned by GetJoinedGroups so nothing unlocked is ever hidden.
		c.groupWhitelistMu.Lock()
		for jid := range c.groupWhitelist {
			if strings.TrimSpace(jid) == "" {
				continue
			}
			if _, ok := seen[jid]; ok {
				continue
			}
			groups = append(groups, GroupInfo{
				JID:      jid,
				Unlocked: true,
			})
		}
		c.groupWhitelistMu.Unlock()
		sort.SliceStable(groups, func(i, j int) bool {
			ki := groups[i].Name
			if ki == "" {
				ki = groups[i].JID
			}
			kj := groups[j].Name
			if kj == "" {
				kj = groups[j].JID
			}
			li, lj := strings.ToLower(ki), strings.ToLower(kj)
			if li != lj {
				return li < lj
			}
			return ki < kj
		})
		return groups, nil
	}

	c.groupWhitelistMu.Lock()
	jids := make([]string, 0, len(c.groupWhitelist))
	for jid := range c.groupWhitelist {
		if strings.TrimSpace(jid) != "" {
			jids = append(jids, jid)
		}
	}
	c.groupWhitelistMu.Unlock()

	sort.SliceStable(jids, func(i, j int) bool {
		li, lj := strings.ToLower(jids[i]), strings.ToLower(jids[j])
		if li != lj {
			return li < lj
		}
		return jids[i] < jids[j]
	})
	groups := make([]GroupInfo, len(jids))
	for i, jid := range jids {
		groups[i] = GroupInfo{JID: jid, Unlocked: true}
	}
	return groups, nil
}

// ToggleGroupLock toggles jid in the group whitelist and persists the whitelist
// file atomically. It returns the new unlocked state.
func (c *Client) ToggleGroupLock(jid string) (unlocked bool, err error) {
	jid = strings.TrimSpace(jid)
	if jid == "" {
		return false, fmt.Errorf("wa: toggle group lock: empty jid")
	}
	c.groupWhitelistMu.Lock()
	defer c.groupWhitelistMu.Unlock()
	if c.groupWhitelist == nil {
		c.groupWhitelist = make(map[string]struct{})
	}
	if _, ok := c.groupWhitelist[jid]; ok {
		delete(c.groupWhitelist, jid)
		unlocked = false
	} else {
		c.groupWhitelist[jid] = struct{}{}
		unlocked = true
	}
	if err := c.persistWhitelistLocked(); err != nil {
		// Restore the previous state when the atomic write fails.
		if unlocked {
			delete(c.groupWhitelist, jid)
		} else {
			c.groupWhitelist[jid] = struct{}{}
		}
		return false, err
	}
	return unlocked, nil
}

// isGroupWhitelisted reports whether chat is an unlocked group JID.
func (c *Client) isGroupWhitelisted(chat string) bool {
	c.groupWhitelistMu.Lock()
	defer c.groupWhitelistMu.Unlock()
	_, ok := c.groupWhitelist[chat]
	return ok
}

// setGroupAllowed adds or removes chat from the group whitelist and persists
// both the sorted numbers and sorted groups atomically to the JSON whitelist
// file.
func (c *Client) setGroupAllowed(chat string, allowed bool) error {
	c.groupWhitelistMu.Lock()
	defer c.groupWhitelistMu.Unlock()
	if c.groupWhitelist == nil {
		c.groupWhitelist = make(map[string]struct{})
	}
	if allowed {
		c.groupWhitelist[chat] = struct{}{}
	} else {
		delete(c.groupWhitelist, chat)
	}
	return c.persistWhitelistLocked()
}

// setWhitelistEnabled toggles the global whitelist check and persists the
// whitelist file atomically.
func (c *Client) setWhitelistEnabled(enabled bool) error {
	c.groupWhitelistMu.Lock()
	defer c.groupWhitelistMu.Unlock()
	c.whitelistEnabled = enabled
	return c.persistWhitelistLocked()
}

// setNumberAllowed adds or removes a digits-only phone number from the sender
// whitelist and persists the whitelist file atomically.
func (c *Client) setNumberAllowed(phone string, allowed bool) error {
	c.groupWhitelistMu.Lock()
	defer c.groupWhitelistMu.Unlock()
	if c.whitelist == nil {
		c.whitelist = make(map[string]struct{})
	}
	if allowed {
		c.whitelist[phone] = struct{}{}
	} else {
		delete(c.whitelist, phone)
	}
	return c.persistWhitelistLocked()
}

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

// handleWhitelistCommand executes /whitelist on|off|add|del for whitelisted
// senders. On/off are private-DM only; add/del work in DMs and groups.
func (c *Client) handleWhitelistCommand(ctx context.Context, info types.MessageInfo, evt *events.Message, text string) {
	fields := strings.Fields(text)
	sub := ""
	if len(fields) >= 2 {
		sub = strings.ToLower(fields[1])
	}
	arg := ""
	if len(fields) >= 3 {
		arg = strings.Join(fields[2:], " ")
	}
	switch sub {
	case "off", "on":
		if info.IsGroup {
			return
		}
		enabled := sub == "on"
		if err := c.setWhitelistEnabled(enabled); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("whitelist persist: %v", err), At: time.Now()})
		}
		c.reactToMessage(ctx, info, "✅")
		state := "disabled"
		if enabled {
			state = "enabled"
		}
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist %s", state), At: time.Now()})
	case "add", "del":
		allowed := sub == "add"
		phone := c.resolveWhitelistTarget(ctx, arg, evt)
		if phone == "" {
			c.reactToMessage(ctx, info, "❌")
			c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("whitelist %s: unresolved target %q", sub, arg), At: time.Now()})
			return
		}
		if err := c.setNumberAllowed(phone, allowed); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("whitelist persist: %v", err), At: time.Now()})
		}
		c.reactToMessage(ctx, info, "✅")
		if allowed {
			c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist add: %s", phone), At: time.Now()})
		} else {
			c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("whitelist del: %s", phone), At: time.Now()})
		}
	default:
		c.reactToMessage(ctx, info, "❌")
	}
}

// handleGroupWhitelistCommand handles /unlock and /lock from whitelisted senders
// in groups. It reports whether the message was consumed as an admin command.
func (c *Client) handleGroupWhitelistCommand(ctx context.Context, info types.MessageInfo, evt *events.Message) bool {
	if !info.IsGroup || !c.isWhitelisted(ctx, info) || evt.Message == nil {
		return false
	}
	chat := info.Chat
	cmd := strings.TrimSpace(strings.ToLower(extractText(evt.Message)))
	if cmd != "/unlock" && cmd != "/lock" {
		return false
	}
	unlock := cmd == "/unlock"
	if err := c.setGroupAllowed(chat.String(), unlock); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("group whitelist persist %s: %v", chat.String(), err), At: time.Now()})
	}
	if c.cli != nil {
		if _, err := c.cli.SendMessage(ctx, info.Chat, c.cli.BuildReaction(info.Chat, info.Sender, info.ID, "✅")); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("group whitelist react %s: %v", chat.String(), err), At: time.Now()})
		}
	}
	if unlock {
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("group unlocked: %s", chat.String()), At: time.Now()})
	} else {
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("group locked: %s", chat.String()), At: time.Now()})
	}
	return true
}

// reactToMessage reacts to an incoming message with emoji.
func (c *Client) reactToMessage(ctx context.Context, info types.MessageInfo, emoji string) {
	if c.cli == nil {
		return
	}
	if _, err := c.cli.SendMessage(ctx, info.Chat, c.cli.BuildReaction(info.Chat, info.Sender, info.ID, emoji)); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("whitelist react: %v", err), At: time.Now()})
	}
}

// resolveWhitelistTarget resolves /whitelist add|del's argument to a
// digits-only phone number, falling back to ContextInfo mentioned JIDs.
func (c *Client) resolveWhitelistTarget(ctx context.Context, arg string, evt *events.Message) string {
	if p := c.resolveWhitelistPhoneArg(ctx, arg); p != "" {
		return p
	}
	if evt == nil || evt.Message == nil {
		return ""
	}
	ctxInfo := evt.Message.GetExtendedTextMessage().GetContextInfo()
	if ctxInfo == nil {
		return ""
	}
	for _, raw := range ctxInfo.GetMentionedJID() {
		j, err := types.ParseJID(raw)
		if err != nil || j.IsEmpty() {
			continue
		}
		if j.Server == types.HiddenUserServer {
			if p := c.lidToPN(ctx, j.User); p != "" {
				return p
			}
		}
		if p := digitsOnly(j.User); p != "" {
			return p
		}
	}
	return ""
}

// resolveWhitelistPhoneArg parses a whitelist command argument (phone number,
// @mention or JID) into a digits-only phone number.
func (c *Client) resolveWhitelistPhoneArg(ctx context.Context, arg string) string {
	s := strings.TrimSpace(arg)
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "@")
	if s == "" {
		return ""
	}
	if strings.Contains(s, "@") {
		if j, err := types.ParseJID(s); err == nil && !j.IsEmpty() {
			if j.Server == types.HiddenUserServer {
				if p := c.lidToPN(ctx, j.User); p != "" {
					return p
				}
			}
			if p := digitsOnly(j.User); p != "" {
				return p
			}
		}
		return digitsOnly(s)
	}
	if p := c.lidToPN(ctx, s); p != "" {
		return p
	}
	if num, err := phonenumbers.Parse("+"+s, ""); err == nil && phonenumbers.IsValidNumber(num) {
		if p := digitsOnly(s); p != "" {
			return p
		}
	}
	return digitsOnly(s)
}

// lidToPN resolves a LID user part to its digits-only phone number via the
// whatsmeow LID store, returning "" when unresolvable.
func (c *Client) lidToPN(ctx context.Context, user string) string {
	d := digitsOnly(user)
	if d == "" {
		return ""
	}
	if c.cli != nil && c.cli.Store != nil && c.cli.Store.LIDs != nil {
		if pn, err := c.cli.Store.LIDs.GetPNForLID(ctx, types.NewJID(d, types.HiddenUserServer)); err == nil && !pn.IsEmpty() {
			return digitsOnly(pn.User)
		}
	}
	return ""
}
