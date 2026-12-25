package wa

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zenith-tui/internal/tui"
)

// memberLabelsFile is the on-disk JSON representation of per-group member
// labels, keyed by group digits -> user digits -> label.
type memberLabelsFile map[string]map[string]string

// normalizeMemberKey strips @server and :device from a JID or raw key and
// returns the remaining digits.
func normalizeMemberKey(key string) string {
	key = strings.TrimSpace(key)
	if at := strings.IndexByte(key, '@'); at >= 0 {
		key = key[:at]
	}
	if colon := strings.IndexByte(key, ':'); colon >= 0 {
		key = key[:colon]
	}
	return digitsOnly(key)
}

// setMemberLabel records label for userKey in groupJID and persists the cache
// atomically to data/member_labels.json.
func (c *Client) setMemberLabel(groupJID, userKey, label string) {
	c.setMemberLabelsBatch(map[string]map[string]string{groupJID: {userKey: label}})
}

// setMemberLabelsBatch applies group -> user -> label updates and persists the
// cache atomically once. Callers must not hold memberLabelsMu.
func (c *Client) setMemberLabelsBatch(updates map[string]map[string]string) {
	if len(updates) == 0 {
		return
	}
	type previous struct {
		group  string
		user   string
		label  string
		exists bool
	}
	var changed []previous
	c.memberLabelsMu.Lock()
	defer c.memberLabelsMu.Unlock()
	if c.memberLabels == nil {
		c.memberLabels = make(map[string]map[string]string)
	}
	for groupJID, users := range updates {
		g := normalizeMemberKey(groupJID)
		if g == "" {
			continue
		}
		for userKey, label := range users {
			u := normalizeMemberKey(userKey)
			label = strings.TrimSpace(label)
			if u == "" || label == "" {
				continue
			}
			byUser := c.memberLabels[g]
			old, exists := "", false
			if byUser != nil {
				old, exists = byUser[u]
			}
			if exists && old == label {
				continue
			}
			if byUser == nil {
				byUser = make(map[string]string)
				c.memberLabels[g] = byUser
			}
			changed = append(changed, previous{g, u, old, exists})
			byUser[u] = label
		}
	}
	if len(changed) == 0 {
		return
	}
	if err := c.saveMemberLabelsLocked(); err != nil {
		for i := len(changed) - 1; i >= 0; i-- {
			p := changed[i]
			if p.exists {
				c.memberLabels[p.group][p.user] = p.label
			} else {
				delete(c.memberLabels[p.group], p.user)
				if len(c.memberLabels[p.group]) == 0 {
					delete(c.memberLabels, p.group)
				}
			}
		}
		if c.sink != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: persist member labels: %v", err), At: time.Now()})
		}
	}
}

// getMemberLabel returns the first non-empty stored label for groupJID among
// the given user keys (tried in order).
func (c *Client) getMemberLabel(groupJID string, userKeys ...string) string {
	g := normalizeMemberKey(groupJID)
	if g == "" {
		return ""
	}
	c.memberLabelsMu.Lock()
	defer c.memberLabelsMu.Unlock()
	byUser := c.memberLabels[g]
	for _, userKey := range userKeys {
		if u := normalizeMemberKey(userKey); u != "" {
			if label := byUser[u]; label != "" {
				return label
			}
		}
	}
	return ""
}

// loadMemberLabels loads the persisted member labels from disk. A missing file
// returns an os.ErrNotExist-wrapped error, which callers can ignore.
func (c *Client) loadMemberLabels() error {
	if c.memberLabelsPath == "" {
		c.memberLabelsPath = filepath.Join("data", "member_labels.json")
	}
	data, err := os.ReadFile(c.memberLabelsPath)
	if err != nil {
		return fmt.Errorf("wa: read member labels %s: %w", c.memberLabelsPath, err)
	}
	var loaded memberLabelsFile
	if err := json.Unmarshal(data, &loaded); err != nil {
		return fmt.Errorf("wa: parse member labels %s: %w", c.memberLabelsPath, err)
	}
	labels := make(map[string]map[string]string, len(loaded))
	for groupJID, users := range loaded {
		g := normalizeMemberKey(groupJID)
		if g == "" {
			continue
		}
		for userKey, label := range users {
			u := normalizeMemberKey(userKey)
			label = strings.TrimSpace(label)
			if u == "" || label == "" {
				continue
			}
			if labels[g] == nil {
				labels[g] = make(map[string]string)
			}
			labels[g][u] = label
		}
		if len(labels[g]) == 0 {
			delete(labels, g)
		}
	}
	c.memberLabelsMu.Lock()
	c.memberLabels = labels
	c.memberLabelsMu.Unlock()
	return nil
}

// saveMemberLabelsLocked writes the current member label cache atomically.
// The caller must hold memberLabelsMu.
func (c *Client) saveMemberLabelsLocked() error {
	path := c.memberLabelsPath
	if path == "" {
		path = filepath.Join("data", "member_labels.json")
		c.memberLabelsPath = path
	}
	data, err := json.MarshalIndent(c.memberLabels, "", "  ")
	if err != nil {
		return fmt.Errorf("wa: marshal member labels: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("wa: create member labels dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".member-labels-*.tmp")
	if err != nil {
		return fmt.Errorf("wa: create temp member labels: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("wa: write temp member labels: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("wa: sync temp member labels: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: close temp member labels: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: rename temp member labels: %w", err)
	}
	return nil
}
