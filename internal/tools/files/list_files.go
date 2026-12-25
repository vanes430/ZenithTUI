package files

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"zenith-tui/internal/tools"
)

// NewListFilesTool returns a tool that lists files and directories inside the
// caller's sandboxed user workspace, relative to the workspace root.
func NewListFilesTool() tools.Tool {
	return tools.Tool{
		Name:        "list_files",
		Description: "List files and directories inside your isolated user workspace. Call without a path (or with path='.') to list the workspace root; pass a relative directory path to list inside it. Paths are relative to the workspace root.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Optional relative directory path inside the user workspace (default is the workspace root)",
				},
			},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse list_files args: %w", err)
			}

			root := tools.UserWorkspaceFromContext(requestContext)
			wanted := strings.TrimSpace(in.Path)

			if wanted == "" || wanted == "." {
				if strings.TrimSpace(root) == "" {
					return "", fmt.Errorf("user workspace is unavailable")
				}
				absRoot, err := filepath.Abs(root)
				if err != nil {
					return "", fmt.Errorf("resolve workspace root: %w", err)
				}
				if _, err := os.Stat(absRoot); err != nil {
					if os.IsNotExist(err) {
						return "no files in sandbox (" + sandboxSummaryText(requestContext, absRoot) + ")", nil
					}
					return "", fmt.Errorf("stat workspace root: %w", err)
				}
				return listSandboxDirectory(requestContext, absRoot, absRoot)
			}

			target, err := tools.ResolveSandboxPath(root, wanted)
			if err != nil {
				return "", err
			}
			absRoot, err := filepath.Abs(root)
			if err != nil {
				return "", fmt.Errorf("resolve workspace root: %w", err)
			}
			info, err := os.Stat(target)
			if err != nil {
				return "", fmt.Errorf("stat path %s: %w", filepath.Clean(wanted), err)
			}
			if !info.IsDir() {
				return "", fmt.Errorf("path is not a directory: %s", filepath.Clean(wanted))
			}
			return listSandboxDirectory(requestContext, target, absRoot)
		},
	}
}

// listSandboxDirectory walks dir recursively, returning one sorted line per entry.
// File lines are "<relpath> (<size> bytes)"; directory lines end with "/".
// Output is capped at 200 entries and ends with a one-line sandbox summary.
func listSandboxDirectory(requestContext context.Context, dir, root string) (string, error) {
	type entry struct {
		rel  string
		line string
	}
	var entries []entry
	total := 0
	totalBytes := int64(0)

	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path %s: %w", path, err)
		}
		rel = filepath.ToSlash(rel)

		var line string
		if d.IsDir() {
			line = rel + "/"
		} else {
			info, err := d.Info()
			if err != nil {
				return fmt.Errorf("stat entry %s: %w", rel, err)
			}
			totalBytes += info.Size()
			line = fmt.Sprintf("%s (%d bytes)", rel, info.Size())
		}
		total++
		if len(entries) < 200 {
			entries = append(entries, entry{rel: rel, line: line})
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("list files: %w", err)
	}
	if len(entries) == 0 {
		return "no files in sandbox (" + sandboxSummaryText(requestContext, root) + ")", nil
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })

	var b strings.Builder
	for _, e := range entries {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(e.line)
	}
	if total > 200 {
		b.WriteString("\n... (truncated at 200 entries)")
	}
	b.WriteString("\n" + sandboxSummaryText(requestContext, root))
	return b.String(), nil
}

// sandboxSummaryText renders the one-line sandbox quota summary appended to
// list_files output, e.g. "sandbox: 1.4 MB / 10 MB (14%) · files >24h
// auto-cleaned when over 10 MB". Sizes are formatted with formatSize.
func sandboxSummaryText(requestContext context.Context, root string) string {
	limits := tools.SandboxLimitsFromContext(requestContext)
	var used int64
	root = strings.TrimSpace(root)
	if root != "" {
		_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				used += info.Size()
			}
			return nil
		})
	}
	maxBytes := int64(limits.MaxMB) * 1024 * 1024
	pct := 0
	if maxBytes > 0 {
		pct = int(used * 100 / maxBytes)
	}
	return fmt.Sprintf("sandbox: %s / %s (%d%%) · files >%dh auto-cleaned when over %d MB", formatSize(used), formatSize(maxBytes), pct, limits.TempTTLHours, limits.MaxMB)
}

// formatSize renders a byte count compactly: "0 B", "512 B", "1.4 MB", ...
func formatSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	if n < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1024*1024*1024))
}
