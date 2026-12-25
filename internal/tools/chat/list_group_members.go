package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"zenith-tui/internal/tools"
)

// NewListGroupMembersTool returns a tool that lists members of the current
// WhatsApp group filtered by a required case-insensitive regex.
func NewListGroupMembersTool() tools.Tool {
	return tools.Tool{
		Name:        "list_group_members",
		Description: "List members of the current WhatsApp group (phone number, name, and admin/superadmin status) filtered by a required case-insensitive regex to save tokens.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"regex": map[string]any{
					"type":        "string",
					"description": "Required case-insensitive regex matched against formatted member lines like '<number> - <name> [admin]' (e.g. 'budi', '^62812', 'admin')",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "Maximum number of matched members to return (1-100, default 30)",
				},
			},
			"required": []string{"regex"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Regex string `json:"regex"`
				Limit *int   `json:"limit"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse list_group_members args: %w", err)
			}
			pattern := strings.TrimSpace(in.Regex)
			if pattern == "" {
				return "", fmt.Errorf("regex is required to filter group members")
			}
			re, err := regexp.Compile("(?i)" + pattern)
			if err != nil {
				return "", fmt.Errorf("invalid regex %q: %w", pattern, err)
			}
			limit := 30
			if in.Limit != nil {
				limit = *in.Limit
			}
			if limit < 1 {
				limit = 1
			}
			if limit > 100 {
				limit = 100
			}
			listFn := tools.GroupMemberListerFromContext(requestContext)
			if listFn == nil {
				return "", fmt.Errorf("list_group_members unavailable in this chat")
			}
			members, err := listFn(requestContext)
			if err != nil {
				return "", err
			}
			total := len(members)
			matched := make([]tools.GroupMember, 0, min(total, limit))
			totalMatched := 0
			format := func(m tools.GroupMember) string {
				line := m.Number
				if m.Name != "" {
					line += " - " + m.Name
				}
				switch {
				case m.IsSuperAdmin:
					line += " [superadmin]"
				case m.IsAdmin:
					line += " [admin]"
				}
				return line
			}
			for _, m := range members {
				line := format(m)
				if !re.MatchString(line) {
					continue
				}
				totalMatched++
				if len(matched) < limit {
					matched = append(matched, m)
				}
			}
			if totalMatched == 0 {
				return fmt.Sprintf("no members matched regex %q (total: %d)", pattern, total), nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "matches: %d/%d", totalMatched, total)
			for _, m := range matched {
				fmt.Fprintf(&b, "\n%s", format(m))
			}
			if totalMatched > len(matched) {
				fmt.Fprintf(&b, "\n... (showing %d of %d matches; narrow your regex)", len(matched), totalMatched)
			}
			return b.String(), nil
		},
	}
}
