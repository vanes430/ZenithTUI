package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"zenith-tui/internal/tools"
)

var (
	wibLoc     *time.Location
	wibLocOnce sync.Once
)

// wibLocation returns the Asia/Jakarta (WIB, UTC+7) location, resolved
// once and falling back to a fixed UTC+7 zone when tzdata is unavailable.
// Reminder 'at' timestamps are parsed and formatted in WIB to match the
// <incoming_message time="... WIB"> attribute (the VPS local zone is UTC).
// Mirrors internal/wa's wibLocation; tools must not import internal/wa.
func wibLocation() *time.Location {
	wibLocOnce.Do(func() {
		if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
			wibLoc = loc
			return
		}
		wibLoc = time.FixedZone("WIB", 7*3600)
	})
	return wibLoc
}

// NewReminderTool returns a compact multi-action reminder tool for the
// current chat: action='set' (default) schedules a one-time reminder, action='list'
// lists the active reminders, and action='cancel' removes one by ID.
func NewReminderTool() tools.Tool {
	return tools.Tool{
		Name:        "reminder",
		Description: "Manage one-time reminders for this chat. action='set' (default) requires 'at' in exact Asia/Jakarta (WIB) 'YYYY-MM-DD HH:MM' format (date, hour, minute only, no seconds) in the future and 'message'; due reminders are checked and delivered every minute. action='list' lists the active reminders (ID, due time, message). action='cancel' requires 'id' and cancels that reminder in this chat.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{
					"type":        "string",
					"description": "tools.Reminder action: 'set' (default), 'list', or 'cancel'",
					"enum":        []string{"set", "list", "cancel"},
				},
				"at": map[string]any{
					"type":        "string",
					"description": "Exact Asia/Jakarta (WIB) date and time in 'YYYY-MM-DD HH:MM' format (date, hour, minute only, no seconds), e.g. '2026-12-25 09:30' (required for action='set')",
				},
				"message": map[string]any{
					"type":        "string",
					"description": "tools.Reminder text to deliver when due (required for action='set')",
				},
				"id": map[string]any{
					"type":        "string",
					"description": "Active reminder ID to cancel, as shown by action='list' (required for action='cancel')",
				},
			},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Action  string `json:"action"`
				At      string `json:"at"`
				Message string `json:"message"`
				ID      string `json:"id"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse reminder args: %w", err)
			}
			action := strings.TrimSpace(in.Action)
			if action == "" {
				action = "set"
			}
			switch action {
			case "set":
				message := strings.TrimSpace(in.Message)
				if message == "" {
					return "", fmt.Errorf("message is required")
				}
				due, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(in.At), wibLocation())
				if err != nil {
					return "", fmt.Errorf("parse at %q: want 'YYYY-MM-DD HH:MM': %w", in.At, err)
				}
				if !due.After(time.Now().Truncate(time.Minute)) {
					return "", fmt.Errorf("at %q is in the past", due.Format("2006-01-02 15:04"))
				}
				set := tools.ReminderSetterFromContext(requestContext)
				if set == nil {
					return "", fmt.Errorf("reminder setter unavailable")
				}
				if err := set(requestContext, due, message); err != nil {
					return "", err
				}
				return fmt.Sprintf("reminder set for %s: %s", due.Format("2006-01-02 15:04"), message), nil
			case "list":
				list := tools.ReminderListerFromContext(requestContext)
				if list == nil {
					return "", fmt.Errorf("reminder lister unavailable")
				}
				items, err := list(requestContext)
				if err != nil {
					return "", err
				}
				if len(items) == 0 {
					return "no active reminders in this chat", nil
				}
				sort.Slice(items, func(i, j int) bool {
					if !items[i].DueAt.Equal(items[j].DueAt) {
						return items[i].DueAt.Before(items[j].DueAt)
					}
					return items[i].ID < items[j].ID
				})
				var b strings.Builder
				b.WriteString(fmt.Sprintf("active reminders (%d):", len(items)))
				for _, r := range items {
					fmt.Fprintf(&b, "\n%s — %s — %s", r.ID, r.DueAt.In(wibLocation()).Format("2006-01-02 15:04"), r.Message)
				}
				return b.String(), nil
			case "cancel":
				id := strings.TrimSpace(in.ID)
				if id == "" {
					return "", fmt.Errorf("id is required")
				}
				cancel := tools.ReminderCancellerFromContext(requestContext)
				if cancel == nil {
					return "", fmt.Errorf("reminder canceller unavailable")
				}
				ok, err := cancel(requestContext, id)
				if err != nil {
					return "", err
				}
				if !ok {
					return "", fmt.Errorf("no active reminder with id %q in this chat", id)
				}
				return fmt.Sprintf("reminder %s cancelled", id), nil
			default:
				return "", fmt.Errorf("unknown action %q: want 'set', 'list', or 'cancel'", action)
			}
		},
	}
}

// NewSetReminderTool is kept as an alias for NewReminderTool: the tool was
// renamed from set_reminder to the unified reminder tool.
func NewSetReminderTool() tools.Tool {
	return NewReminderTool()
}
