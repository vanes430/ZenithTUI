package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"zenith-tui/internal/tools"
)

// NewGroupNotesTool returns a tool that reads and updates the shared
// persistent notes for the current group chat, similar to a shared AGENTS.md.
// Admins/superadmins may edit all notes (carefully); regular members may only
// update notes about themselves, always stored as "- Name (Number): ...".
func NewGroupNotesTool() tools.Tool {
	return tools.Tool{
		Name: "group_notes",
		Description: "Read or update the persistent shared notes for this group chat (like a shared AGENTS.md). " +
			"Available only in group chats; notes are NOT auto-injected. When a <group_notes_notice> tells you notes changed, call action='read' to load the latest shared info about this group and its members. " +
			"Admins/superadmins may use 'read' (default), 'append', 'replace', or 'clear', but must keep notes concise, factual, deduplicated, preserve useful existing info, and only rewrite/remove outdated entries; always record member facts as '- Name (Number): ...' including both name and phone number. " +
			"Regular members may only use 'read' or 'append' content about themselves; their append is stored/updated automatically as their own '- Name (Number): ...' entry (name/number come from WhatsApp), and they cannot replace/clear or edit other members' notes. " +
			"Never store secrets (passwords, API keys, tokens) or fleeting chatter.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{
					"type":        "string",
					"description": "Action: 'read' (default), 'append', 'replace', or 'clear' (replace/clear admin-only)",
					"enum":        []string{"read", "append", "replace", "clear"},
				},
				"content": map[string]any{
					"type":        "string",
					"description": "Markdown notes content (required for action='append' and 'replace'; for 'replace' send the complete updated notes; regular members' append is scoped to themselves)",
				},
			},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Action  string `json:"action"`
				Content string `json:"content"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse group_notes args: %w", err)
			}
			store := tools.GroupNotesStoreFromContext(requestContext)
			if store == nil {
				return "", fmt.Errorf("group_notes is only available in group chats")
			}
			actor := tools.GroupNotesActorFromContext(requestContext)
			action := strings.ToLower(strings.TrimSpace(in.Action))
			if action == "" || action == "view" {
				action = "read"
			}
			content := normalizeGroupNoteContent(in.Content)
			switch action {
			case "read":
				notes, err := store.Load(requestContext)
				if err != nil {
					return "", err
				}
				if strings.TrimSpace(notes) == "" {
					return "no group notes yet", nil
				}
				return notes, nil
			case "append", "replace", "clear":
				if !actor.CanEditAll() {
					if action == "replace" || action == "clear" {
						return "", fmt.Errorf("only group admins/superadmins can %s group notes; regular members may only append notes about themselves", action)
					}
					name := strings.TrimSpace(actor.Name)
					number := strings.TrimSpace(actor.Number)
					if number == "" {
						return "", fmt.Errorf("cannot update group notes: sender phone number unavailable")
					}
					if name == "" {
						name = number
					}
					if content == "" {
						return "", fmt.Errorf("content is required for action='append'")
					}
					if err := validateGroupNoteSize(content); err != nil {
						return "", err
					}
					updated, err := store.UpsertMember(requestContext, name, number, content)
					if err != nil {
						return "", err
					}
					return fmt.Sprintf("group notes updated for %s (%s) (%d/%d chars)", name, number, utf8.RuneCountInString(updated), tools.MaxGroupNotesChars), nil
				}
				switch action {
				case "append":
					if content == "" {
						return "", fmt.Errorf("content is required for action='append'")
					}
					if err := validateGroupNoteSize(content); err != nil {
						return "", err
					}
					updated, err := store.Append(requestContext, content)
					if err != nil {
						return "", err
					}
					return fmt.Sprintf("group notes updated (%d/%d chars)", utf8.RuneCountInString(updated), tools.MaxGroupNotesChars), nil
				case "replace":
					if content == "" {
						return "", fmt.Errorf("content is required for action='replace' (use action='clear' to remove all notes)")
					}
					if err := validateGroupNoteSize(content); err != nil {
						return "", err
					}
					updated, err := store.Replace(requestContext, content)
					if err != nil {
						return "", err
					}
					return fmt.Sprintf("group notes replaced (%d/%d chars)", utf8.RuneCountInString(updated), tools.MaxGroupNotesChars), nil
				default: // clear
					if err := store.Clear(requestContext); err != nil {
						return "", err
					}
					return "group notes cleared", nil
				}
			default:
				return "", fmt.Errorf("unknown action %q: want 'read', 'append', 'replace', or 'clear'", action)
			}
		},
	}
}

// normalizeGroupNoteContent normalizes line endings and trims outer whitespace.
func normalizeGroupNoteContent(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	return strings.TrimSpace(content)
}

// validateGroupNoteSize rejects notes larger than the context budget.
func validateGroupNoteSize(content string) error {
	if count := utf8.RuneCountInString(content); count > tools.MaxGroupNotesChars {
		return fmt.Errorf("group notes too long: %d chars (max %d)", count, tools.MaxGroupNotesChars)
	}
	return nil
}
