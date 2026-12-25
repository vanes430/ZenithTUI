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

// NewCreateFileTool returns a tool that creates a file inside the caller's
// sandboxed user workspace, optionally overwriting an existing file.
func NewCreateFileTool() tools.Tool {
	return tools.Tool{
		Name:        "create_file",
		Description: "Create a file with the given content inside your isolated user workspace. Paths are relative to the workspace root; set overwrite=true only to replace an existing file.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Relative path of the file inside the user workspace",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "Full content to write to the file",
				},
				"overwrite": map[string]any{
					"type":        "boolean",
					"description": "Allow replacing an existing file (default false)",
				},
			},
			"required": []string{"path", "content"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path      string  `json:"path"`
				Content   *string `json:"content"`
				Overwrite bool    `json:"overwrite"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse create_file args: %w", err)
			}
			if in.Content == nil {
				return "", fmt.Errorf("content is required")
			}
			target, err := tools.ResolveSandboxPath(tools.UserWorkspaceFromContext(requestContext), in.Path)
			if err != nil {
				return "", err
			}
			if info, err := os.Lstat(target); err == nil {
				if info.IsDir() {
					return "", fmt.Errorf("path is a directory: %s", strings.TrimSpace(in.Path))
				}
				if !in.Overwrite {
					return "", fmt.Errorf("file already exists: %s", strings.TrimSpace(in.Path))
				}
			} else if !os.IsNotExist(err) {
				return "", fmt.Errorf("stat file: %w", err)
			}
			if err := tools.AtomicWriteFile(target, []byte(*in.Content), 0o644); err != nil {
				return "", fmt.Errorf("create file %s: %w", filepath.Clean(in.Path), err)
			}
			return fmt.Sprintf("created %s (%d bytes)", filepath.Clean(strings.TrimSpace(in.Path)), len(*in.Content)), nil
		},
	}
}
