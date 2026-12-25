package wa

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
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
func (client *Client) SetWhitelistPath(path string) error {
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
	client.groupWhitelistMu.Lock()
	client.whitelist = numbers
	client.groupWhitelist = groups
	client.whitelistEnabled = enabled
	client.whitelistPath = path
	client.groupWhitelistMu.Unlock()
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
func (client *Client) ListGroups(requestContext context.Context) ([]GroupInfo, error) {
	if client.cli != nil && client.cli.IsConnected() {
		joined, err := client.cli.GetJoinedGroups(requestContext)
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
				Unlocked: client.isGroupWhitelisted(jid),
			})
		}
		// Include any unlocked JIDs persisted in whitelist.json that were not
		// returned by GetJoinedGroups so nothing unlocked is ever hidden.
		client.groupWhitelistMu.Lock()
		for jid := range client.groupWhitelist {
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
		client.groupWhitelistMu.Unlock()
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

	client.groupWhitelistMu.Lock()
	jids := make([]string, 0, len(client.groupWhitelist))
	for jid := range client.groupWhitelist {
		if strings.TrimSpace(jid) != "" {
			jids = append(jids, jid)
		}
	}
	client.groupWhitelistMu.Unlock()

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
func (client *Client) ToggleGroupLock(jid string) (unlocked bool, err error) {
	jid = strings.TrimSpace(jid)
	if jid == "" {
		return false, fmt.Errorf("wa: toggle group lock: empty jid")
	}
	client.groupWhitelistMu.Lock()
	defer client.groupWhitelistMu.Unlock()
	if client.groupWhitelist == nil {
		client.groupWhitelist = make(map[string]struct{})
	}
	if _, ok := client.groupWhitelist[jid]; ok {
		delete(client.groupWhitelist, jid)
		unlocked = false
	} else {
		client.groupWhitelist[jid] = struct{}{}
		unlocked = true
	}
	if err := client.persistWhitelistLocked(); err != nil {
		// Restore the previous state when the atomic write fails.
		if unlocked {
			delete(client.groupWhitelist, jid)
		} else {
			client.groupWhitelist[jid] = struct{}{}
		}
		return false, err
	}
	return unlocked, nil
}

// isGroupWhitelisted reports whether chat is an unlocked group JID.
func (client *Client) isGroupWhitelisted(chat string) bool {
	client.groupWhitelistMu.Lock()
	defer client.groupWhitelistMu.Unlock()
	_, ok := client.groupWhitelist[chat]
	return ok
}

// setGroupAllowed adds or removes chat from the group whitelist and persists
// both the sorted numbers and sorted groups atomically to the JSON whitelist
// file.
func (client *Client) setGroupAllowed(chat string, allowed bool) error {
	client.groupWhitelistMu.Lock()
	defer client.groupWhitelistMu.Unlock()
	if client.groupWhitelist == nil {
		client.groupWhitelist = make(map[string]struct{})
	}
	if allowed {
		client.groupWhitelist[chat] = struct{}{}
	} else {
		delete(client.groupWhitelist, chat)
	}
	return client.persistWhitelistLocked()
}

// setWhitelistEnabled toggles the global whitelist check and persists the
// whitelist file atomically.
func (client *Client) setWhitelistEnabled(enabled bool) error {
	client.groupWhitelistMu.Lock()
	defer client.groupWhitelistMu.Unlock()
	client.whitelistEnabled = enabled
	return client.persistWhitelistLocked()
}

// setNumberAllowed adds or removes a digits-only phone number from the sender
// whitelist and persists the whitelist file atomically.
func (client *Client) setNumberAllowed(phone string, allowed bool) error {
	client.groupWhitelistMu.Lock()
	defer client.groupWhitelistMu.Unlock()
	if client.whitelist == nil {
		client.whitelist = make(map[string]struct{})
	}
	if allowed {
		client.whitelist[phone] = struct{}{}
	} else {
		delete(client.whitelist, phone)
	}
	return client.persistWhitelistLocked()
}
