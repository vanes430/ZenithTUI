package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// NewSetReminderTool returns a tool that schedules a one-time reminder for
// the current chat via the context's reminder setter. The due time is a
// local date and time in 'YYYY-MM-DD HH:MM' format (no seconds).
func NewSetReminderTool() Tool {
	return Tool{
		Name:        "set_reminder",
		Description: "Set a one-time reminder to deliver a message to this chat at the given local date and time. 'at' must be in exact 'YYYY-MM-DD HH:MM' format (date, hour, minute only, no seconds) and in the future. Due reminders are checked and delivered every minute.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"at": map[string]any{
					"type":        "string",
					"description": "Exact local date and time in 'YYYY-MM-DD HH:MM' format (date, hour, minute only, no seconds), e.g. '2026-12-25 09:30'",
				},
				"message": map[string]any{
					"type":        "string",
					"description": "Reminder text to deliver when due",
				},
			},
			"required": []string{"at", "message"},
		},
		Run: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				At      string `json:"at"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse set_reminder args: %w", err)
			}
			msg := strings.TrimSpace(in.Message)
			if msg == "" {
				return "", fmt.Errorf("message is required")
			}
			due, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(in.At), time.Local)
			if err != nil {
				return "", fmt.Errorf("parse at %q: want 'YYYY-MM-DD HH:MM': %w", in.At, err)
			}
			if !due.After(time.Now().Truncate(time.Minute)) {
				return "", fmt.Errorf("at %q is in the past", due.Format("2006-01-02 15:04"))
			}
			set := ReminderSetterFromContext(ctx)
			if set == nil {
				return "", fmt.Errorf("reminder setter unavailable")
			}
			if err := set(ctx, due, msg); err != nil {
				return "", err
			}
			return fmt.Sprintf("reminder set for %s: %s", due.Format("2006-01-02 15:04"), msg), nil
		},
	}
}
