package media

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"zenith-tui/internal/tools"
)

// NewImageVisionTool creates an image-only vision tool. It reads a local
// image from the caller's user sandbox (e.g. saved via download_media),
// falling back to data/temp/ for backward compatibility, detects its MIME
// type, and delegates the analysis to analyze.
func NewImageVisionTool(analyze func(requestContext context.Context, data []byte, mime, prompt string) (string, error)) tools.Tool {
	return tools.Tool{
		Name:        "image_vision",
		Description: "Inspect and analyze an image inside your user sandbox (e.g. downloaded via download_media from an incoming <media> tag). Legacy paths inside data/temp/ are also accepted.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Local image path inside the user sandbox (e.g. from download_media), or a legacy path inside data/temp/",
				},
				"prompt": map[string]any{
					"type":        "string",
					"description": "Optional question or focus for image analysis",
				},
			},
			"required": []string{"path"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			if analyze == nil {
				return "", fmt.Errorf("media vision client not configured")
			}
			var in struct {
				Path   string `json:"path"`
				Prompt string `json:"prompt"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse image_vision args: %w", err)
			}
			clean := filepath.Clean(strings.TrimSpace(in.Path))
			if clean == "." || clean == "" {
				return "", fmt.Errorf("path is required")
			}
			absPath, resolved, err := resolveImagePath(requestContext, clean)
			if err != nil {
				return "", err
			}
			_ = resolved
			data, err := os.ReadFile(absPath)
			if err != nil {
				return "", fmt.Errorf("read image file: %w", err)
			}
			mime, ok := detectImageMIME(absPath, data)
			if !ok {
				return "", fmt.Errorf("unsupported media type: %s is not an image", absPath)
			}
			return analyze(requestContext, data, mime, in.Prompt)
		},
	}
}

// resolveImagePath resolves clean first inside the caller's user sandbox
// (via tools.ResolveSandboxPath) and falls back to a path strictly inside
// data/temp/ for backward compatibility.
func resolveImagePath(requestContext context.Context, clean string) (string, bool, error) {
	if root := tools.UserWorkspaceFromContext(requestContext); root != "" {
		if abs, err := tools.ResolveSandboxPath(root, clean); err == nil {
			return abs, true, nil
		}
	}
	tempRoot, err := filepath.Abs(filepath.Join("data", "temp"))
	if err != nil {
		return "", false, fmt.Errorf("resolve temp root: %w", err)
	}
	if filepath.IsAbs(clean) {
		absPath, err := filepath.Abs(clean)
		if err != nil {
			return "", false, fmt.Errorf("resolve path: %w", err)
		}
		rel, err := filepath.Rel(tempRoot, absPath)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return "", false, fmt.Errorf("path must be inside the user sandbox or data/temp/")
		}
		return absPath, false, nil
	}
	// Relative paths are tried inside data/temp/ as a fallback.
	absPath, err := filepath.Abs(filepath.Join(tempRoot, clean))
	if err != nil {
		return "", false, fmt.Errorf("resolve path: %w", err)
	}
	rel, err := filepath.Rel(tempRoot, absPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false, fmt.Errorf("path must be inside the user sandbox or data/temp/")
	}
	return absPath, false, nil
}

func detectImageMIME(path string, data []byte) (string, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".png":
		return "image/png", true
	case ".webp":
		return "image/webp", true
	case ".gif":
		return "image/gif", true
	}
	detected := http.DetectContentType(data)
	if strings.HasPrefix(detected, "image/") {
		return detected, true
	}
	return "", false
}
