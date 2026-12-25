package archive

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"zenith-tui/internal/tools"
)

// maxZipFiles caps the total number of files archived by zip_files.
const maxZipFiles = 500

func runZipArchive(requestContext context.Context, output string, paths []string, overwrite bool) (string, error) {
	root := tools.UserWorkspaceFromContext(requestContext)
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("user workspace is unavailable")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		// Root may not exist yet; tools.ResolveSandboxPath ensures it on
		// subsequent calls, but we need the real root up front.
		if os.IsNotExist(err) {
			if mkErr := os.MkdirAll(absRoot, 0o755); mkErr != nil {
				return "", fmt.Errorf("create workspace root: %w", mkErr)
			}
			realRoot, err = filepath.EvalSymlinks(absRoot)
			if err != nil {
				return "", fmt.Errorf("resolve workspace root symlinks: %w", err)
			}
		} else {
			return "", fmt.Errorf("resolve workspace root symlinks: %w", err)
		}
	}

	absOutput, err := tools.ResolveSandboxPath(root, output)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(absOutput); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("output path is a directory: %s", strings.TrimSpace(output))
		}
		if !overwrite {
			return "", fmt.Errorf("file already exists: %s", strings.TrimSpace(output))
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("stat output file: %w", err)
	}
	// Archive entry names and output display value are relative to the
	// sandbox root in slash form.
	outputRel, err := filepath.Rel(realRoot, absOutput)
	if err != nil {
		return "", fmt.Errorf("relative output path: %w", err)
	}
	outputRelSlash := filepath.ToSlash(outputRel)

	candidates, err := collectZipArchiveCandidates(root, realRoot, absOutput, paths)
	if err != nil {
		return "", err
	}

	if len(candidates) == 0 {
		return "", fmt.Errorf("no files to archive")
	}

	outDir := filepath.Dir(absOutput)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", outDir, err)
	}
	tmp, err := os.CreateTemp(outDir, ".zip-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename

	zw := zip.NewWriter(tmp)
	for _, c := range candidates {
		if err := requestContext.Err(); err != nil {
			zw.Close()
			tmp.Close()
			return "", err
		}
		f, err := os.Open(c.absPath)
		if err != nil {
			zw.Close()
			tmp.Close()
			return "", fmt.Errorf("open file %s: %w", c.entryName, err)
		}
		info, err := f.Stat()
		if err != nil {
			f.Close()
			zw.Close()
			tmp.Close()
			return "", fmt.Errorf("stat file %s: %w", c.entryName, err)
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			f.Close()
			zw.Close()
			tmp.Close()
			return "", fmt.Errorf("zip header %s: %w", c.entryName, err)
		}
		hdr.Name = c.entryName
		hdr.Method = zip.Deflate
		hdr.Modified = info.ModTime()
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			f.Close()
			zw.Close()
			tmp.Close()
			return "", fmt.Errorf("create zip entry %s: %w", c.entryName, err)
		}
		if _, err := io.Copy(w, f); err != nil {
			f.Close()
			zw.Close()
			tmp.Close()
			return "", fmt.Errorf("write zip entry %s: %w", c.entryName, err)
		}
		f.Close()
	}
	if err := zw.Close(); err != nil {
		tmp.Close()
		return "", fmt.Errorf("close zip archive: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, absOutput); err != nil {
		return "", fmt.Errorf("rename temp file: %w", err)
	}

	info, err := os.Stat(absOutput)
	if err != nil {
		return "", fmt.Errorf("stat output file: %w", err)
	}
	return fmt.Sprintf("created %s (%d files, %d bytes)", outputRelSlash, len(candidates), info.Size()), nil
}
