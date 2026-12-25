package files

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"zenith-tui/internal/tools"
)

// NewEditFileTool returns a tool that performs an exact search-and-replace on a
// file inside the caller's sandboxed user workspace and writes it atomically.
func NewEditFileTool() tools.Tool {
	return tools.Tool{
		Name:        "edit_file",
		Description: "Replace an exact old_string with new_string in a file inside your isolated user workspace. Fails unless old_string matches exactly once, unless replace_all=true.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Relative path of the file inside the user workspace",
				},
				"old_string": map[string]any{
					"type":        "string",
					"description": "Exact text to find in the file (must be unique unless replace_all=true)",
				},
				"new_string": map[string]any{
					"type":        "string",
					"description": "Exact replacement text",
				},
				"replace_all": map[string]any{
					"type":        "boolean",
					"description": "Replace every occurrence of old_string (default false)",
				},
			},
			"required": []string{"path", "old_string", "new_string"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path       string  `json:"path"`
				OldString  *string `json:"old_string"`
				NewString  *string `json:"new_string"`
				ReplaceAll bool    `json:"replace_all"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse edit_file args: %w", err)
			}
			if in.OldString == nil || *in.OldString == "" {
				return "", fmt.Errorf("old_string is required and must not be empty")
			}
			if in.NewString == nil {
				return "", fmt.Errorf("new_string is required")
			}
			target, err := tools.ResolveSandboxPath(tools.UserWorkspaceFromContext(requestContext), in.Path)
			if err != nil {
				return "", err
			}
			data, err := os.ReadFile(target)
			if err != nil {
				return "", fmt.Errorf("read file %s: %w", filepath.Clean(in.Path), err)
			}
			content := string(data)
			count := strings.Count(content, *in.OldString)
			if count == 0 {
				return "", fmt.Errorf("old_string not found in %s", filepath.Clean(in.Path))
			}
			if count > 1 && !in.ReplaceAll {
				return "", fmt.Errorf("old_string matches %d times in %s; provide more context or set replace_all=true", count, filepath.Clean(in.Path))
			}
			updated := content
			if in.ReplaceAll {
				updated = strings.ReplaceAll(content, *in.OldString, *in.NewString)
			} else {
				updated = strings.Replace(content, *in.OldString, *in.NewString, 1)
			}
			perm := os.FileMode(0o644)
			if info, err := os.Stat(target); err == nil {
				perm = info.Mode().Perm()
			}
			if err := tools.AtomicWriteFile(target, []byte(updated), perm); err != nil {
				return "", fmt.Errorf("write file %s: %w", filepath.Clean(in.Path), err)
			}
			return fmt.Sprintf("updated %s (%d replacement(s))", filepath.Clean(strings.TrimSpace(in.Path)), count), nil
		},
	}
}
