package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"zenith-tui/internal/tools"
)

// NewSendProgressTool returns a tool that sends a short intermediate progress
// message to the user via the context's progress sender.
func NewSendProgressTool() tools.Tool {
	return tools.Tool{
		Name:        "send_progress",
		Description: "Send a short intermediate progress message to the user on WhatsApp while continuing to run other tools.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"message": map[string]any{
					"type":        "string",
					"description": "Short status update text for the user",
				},
			},
			"required": []string{"message"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse send_progress args: %w", err)
			}
			message := strings.TrimSpace(in.Message)
			if message == "" {
				return "", fmt.Errorf("message is required")
			}
			send := tools.ProgressSenderFromContext(requestContext)
			if send == nil {
				return "", fmt.Errorf("progress sender unavailable")
			}
			if err := send(requestContext, message); err != nil {
				return "", err
			}
			return "progress message sent", nil
		},
	}
}
