package wa

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"go.mau.fi/whatsmeow/types"

	"zenith-tui/internal/tui"
)

// reminder is one persisted one-time reminder. ChatJID is the destination
// WhatsApp chat; DisplayUser labels the reminder in the TUI.
type reminder struct {
	ID          string    `json:"id"`
	ChatJID     string    `json:"chat_jid"`
	DisplayUser string    `json:"display_user"`
	DueAt       time.Time `json:"due_at"`
	Message     string    `json:"message"`
}

func (c *Client) remindersFilePath() string {
	if c.remindersPath != "" {
		return c.remindersPath
	}
	c.reminderMu.Lock()
	defer c.reminderMu.Unlock()
	if c.remindersPath == "" {
		c.remindersPath = filepath.Join("data", "reminders.json")
	}
	return c.remindersPath
}

// remindersFilePathLocked returns the path, defaulting it if unset. The
// caller must hold reminderMu.
func (c *Client) remindersFilePathLocked() string {
	if c.remindersPath == "" {
		c.remindersPath = filepath.Join("data", "reminders.json")
	}
	return c.remindersPath
}

// loadReminders loads persisted reminders from disk. A missing file returns
// an os.ErrNotExist-wrapped error, which callers can ignore.
func (c *Client) loadReminders() error {
	path := c.remindersFilePath()
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("wa: read reminders %s: %w", path, err)
	}
	var loaded []reminder
	if err := json.Unmarshal(data, &loaded); err != nil {
		return fmt.Errorf("wa: parse reminders %s: %w", path, err)
	}
	c.reminderMu.Lock()
	c.reminders = loaded
	c.reminderMu.Unlock()
	return nil
}

// saveRemindersLocked writes the current reminders atomically to disk. The
// caller must hold reminderMu.
func (c *Client) saveRemindersLocked() error {
	path := c.remindersFilePathLocked()
	list := c.reminders
	if list == nil {
		list = []reminder{}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("wa: marshal reminders: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("wa: create reminders dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".reminders-*.tmp")
	if err != nil {
		return fmt.Errorf("wa: create temp reminders: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("wa: write temp reminders: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("wa: sync temp reminders: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: close temp reminders: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("wa: rename temp reminders: %w", err)
	}
	return nil
}

// listReminders returns copies of the persisted reminders for chatJID,
// sorted by due time then ID. They remain active until delivered.
func (c *Client) listReminders(chatJID types.JID) []reminder {
	c.reminderMu.Lock()
	defer c.reminderMu.Unlock()
	var out []reminder
	for _, r := range c.reminders {
		if r.ChatJID == chatJID.String() {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].DueAt.Equal(out[j].DueAt) {
			return out[i].DueAt.Before(out[j].DueAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// cancelReminder removes the reminder with the given ID from chatJID and
// persists the remainder atomically. It reports false when no such active
// reminder exists in that chat.
func (c *Client) cancelReminder(chatJID types.JID, id string) (bool, error) {
	c.reminderMu.Lock()
	defer c.reminderMu.Unlock()
	idx := -1
	chat := chatJID.String()
	for i, r := range c.reminders {
		if r.ID == id && r.ChatJID == chat {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false, nil
	}
	removed := c.reminders[idx]
	c.reminders = append(c.reminders[:idx], c.reminders[idx+1:]...)
	if err := c.saveRemindersLocked(); err != nil {
		c.reminders = append(c.reminders, reminder{})
		copy(c.reminders[idx+1:], c.reminders[idx:])
		c.reminders[idx] = removed
		return false, err
	}
	return true, nil
}

// addReminder appends a reminder for chatJID and persists it atomically.
func (c *Client) addReminder(chatJID types.JID, displayUser string, dueAt time.Time, message string) error {
	c.reminderMu.Lock()
	defer c.reminderMu.Unlock()
	c.reminderSeq++
	r := reminder{
		ID:          fmt.Sprintf("%d-%d", time.Now().UnixNano(), c.reminderSeq),
		ChatJID:     chatJID.String(),
		DisplayUser: displayUser,
		DueAt:       dueAt,
		Message:     message,
	}
	c.reminders = append(c.reminders, r)
	if err := c.saveRemindersLocked(); err != nil {
		c.reminders = c.reminders[:len(c.reminders)-1]
		return err
	}
	return nil
}

// runReminderScheduler checks for due reminders every minute until ctx is
// done and delivers each one to its chat.
func (c *Client) runReminderScheduler(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.deliverDueReminders(ctx)
		}
	}
}

// deliverDueReminders sends every reminder whose DueAt has been reached,
// removes the delivered ones, and persists the remainder atomically.
// Reminders that fail to send are kept for the next tick.
func (c *Client) deliverDueReminders(ctx context.Context) {
	now := time.Now().In(wibLocation())
	c.reminderMu.Lock()
	var due []reminder
	for _, r := range c.reminders {
		if !now.Before(r.DueAt) {
			due = append(due, r)
		}
	}
	c.reminderMu.Unlock()
	if len(due) == 0 {
		return
	}
	delivered := make(map[string]struct{}, len(due))
	for _, r := range due {
		text := "⏰ Reminder: " + r.Message
		jid, err := types.ParseJID(r.ChatJID)
		if err != nil || jid.IsEmpty() {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: reminder %s bad chat JID %q: %v", r.ID, r.ChatJID, err), At: time.Now()})
			delivered[r.ID] = struct{}{}
			continue
		}
		if c.cli == nil {
			c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: reminder %s not delivered: whatsapp client unavailable", r.ID), At: time.Now()})
			continue
		}
		if err := c.sendReply(ctx, jid, text, "", types.JID{}, nil); err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: deliver reminder %s to %s: %v", r.ID, r.ChatJID, err), At: time.Now()})
			continue
		}
		delivered[r.ID] = struct{}{}
		user := r.DisplayUser
		if user == "" {
			user = r.ChatJID
		}
		c.sink.Emit(tui.ChatEvent{User: user, Role: "assistant", Content: text, Timestamp: time.Now()})
		c.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("wa: reminder delivered to %s: %s", user, text), At: time.Now()})
	}
	if len(delivered) == 0 {
		return
	}
	c.reminderMu.Lock()
	kept := make([]reminder, 0, len(c.reminders))
	for _, r := range c.reminders {
		if _, done := delivered[r.ID]; !done {
			kept = append(kept, r)
		}
	}
	c.reminders = kept
	if err := c.saveRemindersLocked(); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: persist reminders after delivery: %v", err), At: time.Now()})
	}
	c.reminderMu.Unlock()
}
