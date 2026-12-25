package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// NewImageVisionTool creates an image-only vision tool. It reads a local
// image strictly inside data/temp/, detects its MIME type, and delegates the
// analysis to analyze.
func NewImageVisionTool(analyze func(ctx context.Context, data []byte, mime, prompt string) (string, error)) Tool {
	return Tool{
		Name:        "image_vision",
		Description: "Inspect and analyze an image saved in data/temp/.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Local image path inside data/temp/ (from <image path=...>)",
				},
				"prompt": map[string]any{
					"type":        "string",
					"description": "Optional question or focus for image analysis",
				},
			},
			"required": []string{"path"},
		},
		Run: func(ctx context.Context, args json.RawMessage) (string, error) {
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
			tempRoot, err := filepath.Abs(filepath.Join("data", "temp"))
			if err != nil {
				return "", fmt.Errorf("resolve temp root: %w", err)
			}
			absPath, err := filepath.Abs(clean)
			if err != nil {
				return "", fmt.Errorf("resolve path: %w", err)
			}
			rel, err := filepath.Rel(tempRoot, absPath)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return "", fmt.Errorf("path must be inside data/temp/")
			}
			data, err := os.ReadFile(absPath)
			if err != nil {
				return "", fmt.Errorf("read image file: %w", err)
			}
			mime, ok := detectImageMIME(absPath, data)
			if !ok {
				return "", fmt.Errorf("unsupported media type: %s is not an image", absPath)
			}
			return analyze(ctx, data, mime, in.Prompt)
		},
	}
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
