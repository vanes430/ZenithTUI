package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// NewDeleteFileTool returns a tool that deletes a single file inside the
// caller's sandboxed user workspace.
func NewDeleteFileTool() Tool {
	return Tool{
		Name:        "delete_file",
		Description: "Delete a single file inside your isolated user workspace. Refuses to delete directories or the workspace root.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Relative path of the file inside the user workspace",
				},
			},
			"required": []string{"path"},
		},
		Run: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse delete_file args: %w", err)
			}
			rel := filepath.Clean(strings.TrimSpace(in.Path))
			if rel == "." {
				return "", fmt.Errorf("refusing to delete workspace root")
			}
			target, err := resolveSandboxPath(UserWorkspaceFromContext(ctx), in.Path)
			if err != nil {
				return "", err
			}
			info, err := os.Lstat(target)
			if err != nil {
				return "", fmt.Errorf("stat file %s: %w", rel, err)
			}
			if info.IsDir() {
				return "", fmt.Errorf("refusing to delete directory: %s", rel)
			}
			if err := os.Remove(target); err != nil {
				return "", fmt.Errorf("delete file %s: %w", rel, err)
			}
			return fmt.Sprintf("deleted %s", rel), nil
		},
	}
}
