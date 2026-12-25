package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveSandboxPath resolves relPath strictly inside root. It rejects empty
// roots/paths, absolute paths, lexical traversal, and symlinks (on the root or
// any existing ancestor of the target) that point outside the root.
func ResolveSandboxPath(root, relPath string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("user workspace is unavailable")
	}
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return "", fmt.Errorf("path is required")
	}
	if filepath.IsAbs(relPath) || strings.HasPrefix(relPath, "/") || strings.HasPrefix(relPath, `\`) {
		return "", fmt.Errorf("path must be relative to the user workspace")
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	if _, err := os.Stat(absRoot); err != nil {
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("stat workspace root: %w", err)
		}
		if err := os.MkdirAll(absRoot, 0o755); err != nil {
			return "", fmt.Errorf("create workspace root: %w", err)
		}
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root symlinks: %w", err)
	}

	target := filepath.Join(absRoot, relPath)
	rel, err := filepath.Rel(absRoot, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes user workspace")
	}

	// Find the nearest existing ancestor of target (possibly target itself) and
	// evaluate its symlinks, then re-append the missing path components.
	ancestor := target
	var tail []string
	for {
		if _, err := os.Lstat(ancestor); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("stat path: %w", err)
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", fmt.Errorf("resolve path ancestor: %w", err)
		}
		tail = append([]string{filepath.Base(ancestor)}, tail...)
		ancestor = parent
	}
	realAncestor, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return "", fmt.Errorf("resolve path symlinks: %w", err)
	}
	resolved := filepath.Join(append([]string{realAncestor}, tail...)...)
	relResolved, err := filepath.Rel(realRoot, resolved)
	if err != nil || relResolved == ".." || strings.HasPrefix(relResolved, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes user workspace via symlink")
	}
	return resolved, nil
}

// AtomicWriteFile writes data to path via a temp file in the same directory,
// syncs it, and renames it into place. The temp file is removed on any error.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".file-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if perm != 0 {
		if err := tmp.Chmod(perm); err != nil {
			tmp.Close()
			return fmt.Errorf("chmod temp file: %w", err)
		}
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}
