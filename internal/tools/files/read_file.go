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

// NewReadFileTool returns a tool that reads a file inside the caller's
// sandboxed user workspace, truncating long output.
func NewReadFileTool() tools.Tool {
	return tools.Tool{
		Name:        "read_file",
		Description: "Read a file inside your isolated user workspace and return its content. Paths are relative to the workspace root. Output is truncated if longer than max_chars.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Relative path of the file inside the user workspace",
				},
				"max_chars": map[string]any{
					"type":        "integer",
					"description": "Maximum number of characters to return (100-50000, default 12000)",
				},
			},
			"required": []string{"path"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path     string `json:"path"`
				MaxChars *int   `json:"max_chars"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse read_file args: %w", err)
			}
			maxChars := 12000
			if in.MaxChars != nil {
				maxChars = *in.MaxChars
			}
			if maxChars < 100 {
				maxChars = 100
			}
			if maxChars > 50000 {
				maxChars = 50000
			}

			target, err := tools.ResolveSandboxPath(tools.UserWorkspaceFromContext(requestContext), in.Path)
			if err != nil {
				return "", err
			}
			rel := filepath.Clean(strings.TrimSpace(in.Path))
			info, err := os.Stat(target)
			if err != nil {
				return "", fmt.Errorf("stat file %s: %w", rel, err)
			}
			if info.IsDir() {
				return "", fmt.Errorf("path is a directory: %s", rel)
			}
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("not a regular file: %s", rel)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				return "", fmt.Errorf("read file %s: %w", rel, err)
			}
			content := string(data)
			runes := []rune(content)
			if len(runes) > maxChars {
				return string(runes[:maxChars]) + "\n...[truncated]", nil
			}
			return content, nil
		},
	}
}
