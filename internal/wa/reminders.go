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
	"zenith-tui/internal/wa/xml"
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

func (client *Client) remindersFilePath() string {
	if client.remindersPath != "" {
		return client.remindersPath
	}
	client.reminderMu.Lock()
	defer client.reminderMu.Unlock()
	if client.remindersPath == "" {
		client.remindersPath = filepath.Join("data", "reminders.json")
	}
	return client.remindersPath
}

// remindersFilePathLocked returns the path, defaulting it if unset. The
// caller must hold reminderMu.
func (client *Client) remindersFilePathLocked() string {
	if client.remindersPath == "" {
		client.remindersPath = filepath.Join("data", "reminders.json")
	}
	return client.remindersPath
}

// loadReminders loads persisted reminders from disk. A missing file returns
// an os.ErrNotExist-wrapped error, which callers can ignore.
func (client *Client) loadReminders() error {
	path := client.remindersFilePath()
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("wa: read reminders %s: %w", path, err)
	}
	var loaded []reminder
	if err := json.Unmarshal(data, &loaded); err != nil {
		return fmt.Errorf("wa: parse reminders %s: %w", path, err)
	}
	client.reminderMu.Lock()
	client.reminders = loaded
	client.reminderMu.Unlock()
	return nil
}

// saveRemindersLocked writes the current reminders atomically to disk. The
// caller must hold reminderMu.
func (client *Client) saveRemindersLocked() error {
	path := client.remindersFilePathLocked()
	list := client.reminders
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
func (client *Client) listReminders(chatJID types.JID) []reminder {
	client.reminderMu.Lock()
	defer client.reminderMu.Unlock()
	var out []reminder
	for _, reminder := range client.reminders {
		if reminder.ChatJID == chatJID.String() {
			out = append(out, reminder)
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
func (client *Client) cancelReminder(chatJID types.JID, id string) (bool, error) {
	client.reminderMu.Lock()
	defer client.reminderMu.Unlock()
	idx := -1
	chat := chatJID.String()
	for i, reminder := range client.reminders {
		if reminder.ID == id && reminder.ChatJID == chat {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false, nil
	}
	removed := client.reminders[idx]
	client.reminders = append(client.reminders[:idx], client.reminders[idx+1:]...)
	if err := client.saveRemindersLocked(); err != nil {
		client.reminders = append(client.reminders, reminder{})
		copy(client.reminders[idx+1:], client.reminders[idx:])
		client.reminders[idx] = removed
		return false, err
	}
	return true, nil
}

// addReminder appends a reminder for chatJID and persists it atomically.
func (client *Client) addReminder(chatJID types.JID, displayUser string, dueAt time.Time, message string) error {
	client.reminderMu.Lock()
	defer client.reminderMu.Unlock()
	client.reminderSeq++
	reminder := reminder{
		ID:          fmt.Sprintf("%d-%d", time.Now().UnixNano(), client.reminderSeq),
		ChatJID:     chatJID.String(),
		DisplayUser: displayUser,
		DueAt:       dueAt,
		Message:     message,
	}
	client.reminders = append(client.reminders, reminder)
	if err := client.saveRemindersLocked(); err != nil {
		client.reminders = client.reminders[:len(client.reminders)-1]
		return err
	}
	return nil
}

// runReminderScheduler checks for due reminders every minute until requestContext is
// done and delivers each one to its chat.
func (client *Client) runReminderScheduler(requestContext context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-requestContext.Done():
			return
		case <-ticker.C:
			client.deliverDueReminders(requestContext)
		}
	}
}

// deliverDueReminders sends every reminder whose DueAt has been reached,
// removes the delivered ones, and persists the remainder atomically.
// Reminders that fail to send are kept for the next tick.
func (client *Client) deliverDueReminders(requestContext context.Context) {
	now := time.Now().In(xml.WIBLocation())
	client.reminderMu.Lock()
	var due []reminder
	for _, reminder := range client.reminders {
		if !now.Before(reminder.DueAt) {
			due = append(due, reminder)
		}
	}
	client.reminderMu.Unlock()
	if len(due) == 0 {
		return
	}
	delivered := make(map[string]struct{}, len(due))
	for _, reminder := range due {
		text := "⏰ Reminder: " + reminder.Message
		jid, err := types.ParseJID(reminder.ChatJID)
		if err != nil || jid.IsEmpty() {
			client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: reminder %s bad chat JID %q: %v", reminder.ID, reminder.ChatJID, err), At: time.Now()})
			delivered[reminder.ID] = struct{}{}
			continue
		}
		if client.cli == nil {
			client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: reminder %s not delivered: whatsapp client unavailable", reminder.ID), At: time.Now()})
			continue
		}
		if err := client.sendReply(requestContext, jid, text, "", types.JID{}, nil); err != nil {
			client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: deliver reminder %s to %s: %v", reminder.ID, reminder.ChatJID, err), At: time.Now()})
			continue
		}
		delivered[reminder.ID] = struct{}{}
		user := reminder.DisplayUser
		if user == "" {
			user = reminder.ChatJID
		}
		client.sink.Emit(tui.ChatEvent{User: user, Role: "assistant", Content: text, Timestamp: time.Now()})
		client.sink.Emit(tui.LogEvent{Level: "info", Message: fmt.Sprintf("wa: reminder delivered to %s: %s", user, text), At: time.Now()})
	}
	if len(delivered) == 0 {
		return
	}
	client.reminderMu.Lock()
	kept := make([]reminder, 0, len(client.reminders))
	for _, reminder := range client.reminders {
		if _, done := delivered[reminder.ID]; !done {
			kept = append(kept, reminder)
		}
	}
	client.reminders = kept
	if err := client.saveRemindersLocked(); err != nil {
		client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa: persist reminders after delivery: %v", err), At: time.Now()})
	}
	client.reminderMu.Unlock()
}
