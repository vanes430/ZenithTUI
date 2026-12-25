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

// maxExtractFiles and maxExtractBytes cap extracted files and total
// uncompressed bytes to prevent zip bombs.
const maxExtractFiles = 500
const maxExtractBytes int64 = 50 << 20 // 50 MB

func runZipExtract(requestContext context.Context, zipRel, destRel string, overwrite bool) (string, error) {
	root := tools.UserWorkspaceFromContext(requestContext)
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("user workspace is unavailable")
	}
	if strings.TrimSpace(zipRel) == "" {
		return "", fmt.Errorf("path is required")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	if _, err := os.Stat(absRoot); err != nil {
		if os.IsNotExist(err) {
			if mkErr := os.MkdirAll(absRoot, 0o755); mkErr != nil {
				return "", fmt.Errorf("create workspace root: %w", mkErr)
			}
		} else {
			return "", fmt.Errorf("stat workspace root: %w", err)
		}
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root symlinks: %w", err)
	}

	// Resolve destination inside the sandbox. '.'/'' means the sandbox root.
	destRelTrim := strings.TrimSpace(destRel)
	var absDest string
	var destDisplay string
	if destRelTrim == "" || destRelTrim == "." {
		absDest = realRoot
		destDisplay = "."
	} else if resolved, err := tools.ResolveSandboxPath(root, destRel); err != nil {
		return "", err
	} else {
		absDest = resolved
		rel, rerr := filepath.Rel(realRoot, absDest)
		if rerr != nil {
			return "", fmt.Errorf("relative dest path: %w", rerr)
		}
		destDisplay = filepath.ToSlash(rel)
	}
	// Ensure dest directory exists and is a directory.
	if info, err := os.Lstat(absDest); err == nil {
		if !info.IsDir() {
			// tools.ResolveSandboxPath already guards symlink escapes, but a plain
			// file/symlink-to-file at dest must be rejected.
			stat, serr := os.Stat(absDest)
			if serr != nil || !stat.IsDir() {
				return "", fmt.Errorf("dest path is not a directory: %s", destDisplay)
			}
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(absDest, 0o755); err != nil {
			return "", fmt.Errorf("mkdir dest: %w", err)
		}
	} else {
		return "", fmt.Errorf("stat dest: %w", err)
	}

	absZip, err := tools.ResolveSandboxPath(root, zipRel)
	if err != nil {
		return "", err
	}
	zipInfo, err := os.Lstat(absZip)
	if err != nil {
		return "", fmt.Errorf("stat path %s: %w", displayZipPath(zipRel), err)
	}
	if zipInfo.IsDir() {
		return "", fmt.Errorf("path is a directory: %s", strings.TrimSpace(zipRel))
	}
	// Follow symlink only if it stays inside (tools.ResolveSandboxPath already
	// rejected escaping symlinks); open the resolved target.
	absZipReal := absZip
	if zipInfo.Mode()&os.ModeSymlink != 0 {
		real, err := filepath.EvalSymlinks(absZip)
		if err != nil {
			return "", fmt.Errorf("resolve symlink %s: %w", displayZipPath(zipRel), err)
		}
		if !isPathInside(realRoot, real) {
			return "", fmt.Errorf("path escapes user workspace via symlink")
		}
		absZipReal = real
	}
	if st, err := os.Stat(absZipReal); err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file: %s", strings.TrimSpace(zipRel))
	}

	rc, err := zip.OpenReader(absZipReal)
	if err != nil {
		return "", fmt.Errorf("open zip archive: %w", err)
	}
	defer rc.Close()

	// Pre-validate: file count, total uncompressed size, entry names.
	var totalUncompressed uint64
	fileCount := 0
	for _, f := range rc.File {
		if f.FileInfo().IsDir() {
			// Still validate the name below; directories don't count.
		} else {
			fileCount++
			if fileCount > maxExtractFiles {
				return "", fmt.Errorf("too many files in archive (max %d)", maxExtractFiles)
			}
			totalUncompressed += f.UncompressedSize64
			if totalUncompressed > uint64(maxExtractBytes) {
				return "", fmt.Errorf("archive uncompressed size exceeds %d bytes", maxExtractBytes)
			}
		}
		if err := validateZipEntryName(f.Name); err != nil {
			return "", err
		}
	}
	if fileCount == 0 {
		return "", fmt.Errorf("no files to extract")
	}

	// Extract each file.
	var totalWritten int64
	written := 0
	for _, f := range rc.File {
		if err := requestContext.Err(); err != nil {
			return "", err
		}
		name := f.Name
		if strings.HasSuffix(name, "/") {
			// Directory entry: create dir safely inside sandbox.
			dirRel := strings.TrimSuffix(name, "/")
			if dirRel == "" || dirRel == "." {
				continue
			}
			joinedRel := filepath.Join(destDisplay, filepath.FromSlash(dirRel))
			// destDisplay "." handling: filepath.Join(".", "a/b") = "a/b"
			if _, err := ensureSandboxDirectory(root, joinedRel); err != nil {
				return "", err
			}
			continue
		}
		joinedRel := filepath.Join(destDisplay, filepath.FromSlash(name))
		absTarget, err := tools.ResolveSandboxPath(root, joinedRel)
		if err != nil {
			return "", err
		}
		// Reject extraction over the source archive itself / a directory.
		if samePath(absTarget, absZipReal) || samePath(absTarget, absZip) {
			return "", fmt.Errorf("entry %q would overwrite the source archive", name)
		}
		if info, err := os.Lstat(absTarget); err == nil {
			if info.IsDir() {
				return "", fmt.Errorf("entry %q conflicts with existing directory", name)
			}
			if !overwrite {
				return "", fmt.Errorf("file already exists: %s", joinedRel)
			}
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("stat %s: %w", name, err)
		}
		if err := os.MkdirAll(filepath.Dir(absTarget), 0o755); err != nil {
			return "", fmt.Errorf("mkdir for %s: %w", name, err)
		}
		// Re-resolve after mkdir (guards symlink ancestors created meanwhile).
		absTarget, err = tools.ResolveSandboxPath(root, joinedRel)
		if err != nil {
			return "", err
		}
		r, err := f.Open()
		if err != nil {
			return "", fmt.Errorf("open zip entry %s: %w", name, err)
		}
		data, err := io.ReadAll(io.LimitReader(r, maxExtractBytes-totalWritten+1))
		r.Close()
		if err != nil {
			return "", fmt.Errorf("read zip entry %s: %w", name, err)
		}
		if int64(len(data)) > maxExtractBytes-totalWritten {
			return "", fmt.Errorf("archive uncompressed size exceeds %d bytes", maxExtractBytes)
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		perm &= 0o777
		if err := tools.AtomicWriteFile(absTarget, data, perm); err != nil {
			return "", fmt.Errorf("write %s: %w", name, err)
		}
		totalWritten += int64(len(data))
		written++
	}

	zipRelDisplay := filepath.ToSlash(strings.TrimSpace(zipRel))
	return fmt.Sprintf("extracted %s -> %s/ (%d files, %d bytes)", zipRelDisplay, destDisplay, written, totalWritten), nil
}

func validateZipEntryName(name string) error {
	if name == "" {
		return fmt.Errorf("zip entry with empty name")
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") || filepath.IsAbs(name) {
		return fmt.Errorf("zip entry %q has absolute path", name)
	}
	// Reject any '..' component (zip-slip), in either slash form.
	slash := strings.ReplaceAll(name, "\\", "/")
	for _, part := range strings.Split(slash, "/") {
		if part == ".." {
			return fmt.Errorf("zip entry %q escapes destination", name)
		}
	}
	cleaned := filepath.Clean(filepath.FromSlash(slash))
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("zip entry %q escapes destination", name)
	}
	return nil
}

func ensureSandboxDirectory(root, relSlash string) (string, error) {
	// relSlash may be "." when dest is root and entry is root-level dir.
	if relSlash == "" || relSlash == "." {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return "", err
		}
		return filepath.EvalSymlinks(absRoot)
	}
	resolved, err := tools.ResolveSandboxPath(root, relSlash)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(resolved, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", relSlash, err)
	}
	// Re-resolve in case a symlink ancestor appeared.
	resolved, err = tools.ResolveSandboxPath(root, relSlash)
	if err != nil {
		return "", err
	}
	return resolved, nil
}
