package archive

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"zenith-tui/internal/tools"
)

// NewZipFilesTool returns a tool that creates (.zip archive) or extracts
// (.zip archive) files inside the caller's sandboxed user workspace.
func NewZipFilesTool() tools.Tool {
	return tools.Tool{
		Name:        "zip_files",
		Description: "Create a .zip archive from files/directories in the sandbox (action='archive', default), or extract a .zip archive inside the sandbox (action='extract').",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{
					"type":        "string",
					"enum":        []string{"archive", "extract"},
					"description": "Operation to perform: 'archive' (default, create a zip) or 'extract' (unpack a zip)",
				},
				"output": map[string]any{
					"type":        "string",
					"description": "Relative path for the output .zip file inside the sandbox (archive action only; e.g. 'bundle.zip')",
				},
				"paths": map[string]any{
					"type":        "array",
					"description": "Relative file or directory paths inside the sandbox to pack (directories are included recursively; '.' packs the sandbox root; archive action only)",
					"minItems":    1,
					"maxItems":    50,
					"items": map[string]any{
						"type": "string",
					},
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Relative path to the .zip file inside the sandbox to extract (extract action only)",
				},
				"dest": map[string]any{
					"type":        "string",
					"description": "Relative destination directory inside the sandbox for extraction (extract action only; default '.')",
				},
				"overwrite": map[string]any{
					"type":        "boolean",
					"description": "Allow overwriting existing files (default false)",
				},
			},
			"required": []string{},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Action    string   `json:"action"`
				Output    string   `json:"output"`
				Paths     []string `json:"paths"`
				Path      string   `json:"path"`
				Dest      string   `json:"dest"`
				Overwrite bool     `json:"overwrite"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse zip_files args: %w", err)
			}
			action := strings.TrimSpace(strings.ToLower(in.Action))
			if action == "" {
				action = "archive"
			}
			switch action {
			case "extract":
				return runZipExtract(requestContext, in.Path, in.Dest, in.Overwrite)
			case "archive":
				// fall through to existing archive behavior below
			default:
				return "", fmt.Errorf("invalid action %q: must be 'archive' or 'extract'", in.Action)
			}
			if len(in.Paths) < 1 || len(in.Paths) > 50 {
				return "", fmt.Errorf("paths must contain between 1 and 50 items")
			}
			if strings.TrimSpace(in.Output) == "" {
				return "", fmt.Errorf("output is required for archive action")
			}
			return runZipArchive(requestContext, in.Output, in.Paths, in.Overwrite)
		},
	}
}
