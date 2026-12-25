package media

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"zenith-tui/internal/tools"
)

var downloadMediaUnsafeChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// mimeTypeToExtension maps a media mime type to a fallback file extension.
func mimeTypeToExtension(mimeType string) string {
	mt := strings.ToLower(strings.TrimSpace(strings.SplitN(mimeType, ";", 2)[0]))
	switch mt {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "application/pdf":
		return ".pdf"
	case "application/zip", "application/x-zip-compressed":
		return ".zip"
	case "text/plain":
		return ".txt"
	case "text/csv":
		return ".csv"
	case "application/json":
		return ".json"
	case "application/msword":
		return ".doc"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return ".docx"
	case "application/vnd.ms-excel":
		return ".xls"
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return ".xlsx"
	case "application/vnd.ms-powerpoint":
		return ".ppt"
	case "application/vnd.openxmlformats-officedocument.presentationml.presentation":
		return ".pptx"
	}
	if exts, err := mime.ExtensionsByType(mt); err == nil && len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// sanitizeMediaFileName maps a sender-supplied file name to a safe single
// path component, appending ext when the name has no extension.
func sanitizeMediaFileName(raw, ext string) string {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = downloadMediaUnsafeChars.ReplaceAllString(name, "_")
	name = strings.TrimLeft(name, ".")
	if name == "" || name == "_" {
		return ""
	}
	if filepath.Ext(name) == "" {
		name += ext
	}
	return name
}

// NewDownloadMediaTool returns a tool that downloads a pending incoming
// WhatsApp media item (image, sticker, or document) into the caller's
// sandbox. Media is never auto-downloaded; the model decides when to call
// this with the media_id from the incoming <media> tag.
func NewDownloadMediaTool() tools.Tool {
	return tools.Tool{
		Name:        "download_media",
		Description: "Download a pending incoming WhatsApp media item (image, sticker, or document) into your sandbox. Use the media_id from the <media id=\"...\"> tag in the incoming message. The file is saved under incoming/ by default; pass path to choose a relative destination inside your sandbox. After downloading an image/sticker, inspect it with image_vision; process documents with read_file/zip_files.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"media_id": map[string]any{
					"type":        "string",
					"description": "Short media ID from the incoming <media id=\"...\"> tag (e.g. \"m1\")",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Optional relative destination path inside the user sandbox; defaults to incoming/<safeFileName_or_mediaID><ext>",
				},
			},
			"required": []string{"media_id"},
		},
		Run: func(requestContext context.Context, args json.RawMessage) (string, error) {
			var in struct {
				MediaID string `json:"media_id"`
				Path    string `json:"path"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("parse download_media args: %w", err)
			}
			mediaID := strings.TrimSpace(in.MediaID)
			if mediaID == "" {
				return "", fmt.Errorf("media_id is required")
			}
			downloader := tools.MediaDownloaderFromContext(requestContext)
			if downloader == nil {
				return "", fmt.Errorf("media downloader unavailable")
			}
			data, mediaMime, fileName, kind, err := downloader(requestContext, mediaID)
			if err != nil {
				return "", err
			}
			relPath := strings.TrimSpace(in.Path)
			if relPath == "" {
				safeName := sanitizeMediaFileName(fileName, mimeTypeToExtension(mediaMime))
				if safeName == "" {
					safeName = mediaID + mimeTypeToExtension(mediaMime)
				}
				relPath = "incoming/" + safeName
			}
			target, err := tools.ResolveSandboxPath(tools.UserWorkspaceFromContext(requestContext), relPath)
			if err != nil {
				return "", err
			}
			if info, err := os.Stat(target); err == nil && info.IsDir() {
				return "", fmt.Errorf("path is a directory: %s", filepath.Clean(relPath))
			} else if err != nil && !os.IsNotExist(err) {
				return "", fmt.Errorf("stat destination: %w", err)
			}
			if err := tools.AtomicWriteFile(target, data, 0o644); err != nil {
				return "", fmt.Errorf("write media file %s: %w", filepath.Clean(relPath), err)
			}
			return fmt.Sprintf("downloaded %s (%s, %s, %d bytes)", filepath.Clean(relPath), kind, mediaMime, len(data)), nil
		},
	}
}
