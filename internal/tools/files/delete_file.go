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

// NewDeleteFileTool returns a tool that deletes one or more files inside the
// caller's sandboxed user workspace.
func NewDeleteFileTool() tools.Tool {
	return tools.Tool{
		Name:        "delete_file",
		Description: "Delete one or more files (1-50) inside your isolated user workspace. Refuses to delete directories or the workspace root. Every path is validated before anything is deleted.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"paths": map[string]any{
					"type":        "array",
					"description": "Relative paths of the files inside the user workspace to delete (1-50)",
					"minItems":    1,
					"maxItems":    50,
					"items": map[string]any{
						"type": "string",
					},
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Legacy: relative path of a single file inside the user workspace (used only when 'paths' is empty)",
				},
			},
			"required": []string{},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Paths []string `json:"paths"`
				Path  string   `json:"path"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse delete_file args: %w", err)
			}
			rawPaths := in.Paths
			if len(rawPaths) == 0 && strings.TrimSpace(in.Path) != "" {
				rawPaths = []string{in.Path}
			}
			if len(rawPaths) < 1 || len(rawPaths) > 50 {
				return "", fmt.Errorf("paths must contain between 1 and 50 items")
			}

			// Deduplicate cleaned relative paths, preserving first-seen order.
			seen := make(map[string]bool, len(rawPaths))
			cleaned := make([]string, 0, len(rawPaths))
			for _, p := range rawPaths {
				rel := filepath.Clean(strings.TrimSpace(p))
				if seen[rel] {
					continue
				}
				seen[rel] = true
				cleaned = append(cleaned, rel)
			}
			if len(cleaned) == 0 {
				return "", fmt.Errorf("paths must contain between 1 and 50 items")
			}

			// Validate every path before deleting anything so a bad path does
			// not result in a partial batch.
			root := tools.UserWorkspaceFromContext(requestContext)
			type validatedFile struct {
				rel string
				abs string
			}
			validated := make([]validatedFile, 0, len(cleaned))
			for _, rel := range cleaned {
				if rel == "." {
					return "", fmt.Errorf("refusing to delete workspace root")
				}
				target, err := tools.ResolveSandboxPath(root, rel)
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
				validated = append(validated, validatedFile{rel: rel, abs: target})
			}

			rels := make([]string, 0, len(validated))
			for _, f := range validated {
				if err := os.Remove(f.abs); err != nil {
					return "", fmt.Errorf("delete file %s: %w", f.rel, err)
				}
				rels = append(rels, f.rel)
			}
			if len(rels) == 1 {
				return fmt.Sprintf("deleted 1 file: %s", rels[0]), nil
			}
			return fmt.Sprintf("deleted %d files: %s", len(rels), strings.Join(rels, ", ")), nil
		},
	}
}
