package media

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"zenith-tui/internal/tools"
)

// NewSendFileTool returns a tool that sends one or more files from the caller's
// sandboxed user workspace to WhatsApp, each as a separate message.
func NewSendFileTool() tools.Tool {
	return tools.Tool{
		Name:        "send_file",
		Description: "Send one or more files from your isolated user workspace to WhatsApp. Each file is delivered as a separate file message with its own optional caption. Paths are relative to the workspace root.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"files": map[string]any{
					"type":        "array",
					"description": "Files to send (1-10); each becomes its own WhatsApp file message",
					"minItems":    1,
					"maxItems":    10,
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"path": map[string]any{
								"type":        "string",
								"description": "Relative path of the file inside the user workspace",
							},
							"caption": map[string]any{
								"type":        "string",
								"description": "Optional caption for this specific file",
							},
						},
						"required": []string{"path"},
					},
				},
			},
			"required": []string{"files"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Files []struct {
					Path    string `json:"path"`
					Caption string `json:"caption"`
				} `json:"files"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse send_file args: %w", err)
			}
			if len(in.Files) < 1 || len(in.Files) > 10 {
				return "", fmt.Errorf("files must contain between 1 and 10 items")
			}
			root := tools.UserWorkspaceFromContext(requestContext)
			if strings.TrimSpace(root) == "" {
				return "", fmt.Errorf("user workspace is unavailable")
			}
			sendFn := tools.FileSenderFromContext(requestContext)
			if sendFn == nil {
				return "", fmt.Errorf("file sender unavailable")
			}

			// Validate every path before sending anything so a bad path does not
			// result in a partial batch.
			type resolvedFile struct {
				absPath string
				caption string
			}
			resolved := make([]resolvedFile, 0, len(in.Files))
			for _, item := range in.Files {
				absPath, err := tools.ResolveSandboxPath(root, item.Path)
				if err != nil {
					return "", err
				}
				info, err := os.Stat(absPath)
				if err != nil {
					return "", fmt.Errorf("stat file %s: %w", strings.TrimSpace(item.Path), err)
				}
				if !info.Mode().IsRegular() {
					return "", fmt.Errorf("not a regular file: %s", strings.TrimSpace(item.Path))
				}
				resolved = append(resolved, resolvedFile{absPath: absPath, caption: strings.TrimSpace(item.Caption)})
			}

			names := make([]string, 0, len(resolved))
			for _, f := range resolved {
				name := filepath.Base(f.absPath)
				if err := sendFn(requestContext, f.absPath, name, f.caption); err != nil {
					return "", fmt.Errorf("send file %s: %w", name, err)
				}
				names = append(names, name)
			}
			return fmt.Sprintf("sent %d file(s): %s", len(names), strings.Join(names, ", ")), nil
		},
	}
}
