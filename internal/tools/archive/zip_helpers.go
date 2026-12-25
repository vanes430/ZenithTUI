package archive

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"zenith-tui/internal/tools"
)

type zipArchiveCandidate struct {
	absPath   string
	entryName string
}

func collectZipArchiveCandidates(root, realRoot, absOutput string, paths []string) ([]zipArchiveCandidate, error) {
	var candidates []zipArchiveCandidate
	seen := make(map[string]bool)

	addFile := func(absPath, entryName string) error {
		if len(candidates) >= maxZipFiles {
			return fmt.Errorf("too many files to archive (max %d)", maxZipFiles)
		}
		if seen[entryName] {
			return nil
		}
		seen[entryName] = true
		candidates = append(candidates, zipArchiveCandidate{absPath: absPath, entryName: entryName})
		return nil
	}

	for _, p := range paths {
		trimmed := strings.TrimSpace(p)
		var absPath string
		if trimmed == "" || trimmed == "." {
			absPath = realRoot
		} else {
			resolved, err := tools.ResolveSandboxPath(root, p)
			if err != nil {
				return nil, err
			}
			absPath = resolved
		}
		info, err := os.Lstat(absPath)
		if err != nil {
			return nil, fmt.Errorf("stat path %s: %w", displayZipPath(trimmed), err)
		}
		// A requested path that is itself a symlink escaping the sandbox
		// is rejected by tools.ResolveSandboxPath for non-root paths; a symlink
		// at the requested root path inside the sandbox is skipped below.
		if info.IsDir() {
			// Directory tree: include recursively, skipping the output
			// file, the temp file (created later, so not present yet),
			// and symlinks escaping the sandbox.
			walkErr := filepath.WalkDir(absPath, func(path string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				// Skip the output archive itself (e.g. packing ".").
				if samePath(path, absOutput) {
					if d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				relToRoot, err := filepath.Rel(realRoot, path)
				if err != nil {
					return fmt.Errorf("relative path %s: %w", path, err)
				}
				relSlash := filepath.ToSlash(relToRoot)
				if d.Type()&os.ModeSymlink != 0 {
					// Skip symlinks that escape the sandbox; symlinks
					// staying inside are archived as the target file
					// content under the symlink's archive name.
					resolvedTarget, err := filepath.EvalSymlinks(path)
					if err != nil {
						return nil // dangling symlink: skip
					}
					if !isPathInside(realRoot, resolvedTarget) {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
					targetInfo, err := os.Stat(path)
					if err != nil {
						return nil
					}
					if targetInfo.IsDir() {
						// WalkDir does not descend into symlinked dirs;
						// treat as a plain directory entry skip.
						return filepath.SkipDir
					}
					if !targetInfo.Mode().IsRegular() {
						return nil
					}
					return addFile(resolvedTarget, relSlash)
				}
				if d.IsDir() {
					return nil
				}
				info, err := d.Info()
				if err != nil {
					return fmt.Errorf("stat entry %s: %w", relSlash, err)
				}
				if !info.Mode().IsRegular() {
					return nil
				}
				// Resolve the concrete file path (handles the root
				// itself being a symlinked dir given via ".").
				return addFile(path, relSlash)
			})
			if walkErr != nil {
				return nil, walkErr
			}
		} else if info.Mode()&os.ModeSymlink != 0 {
			// Requested symlink file: tools.ResolveSandboxPath already
			// verified it stays inside (for non-root paths).
			realPath, err := filepath.EvalSymlinks(absPath)
			if err != nil {
				return nil, fmt.Errorf("resolve symlink %s: %w", displayZipPath(trimmed), err)
			}
			if samePath(realPath, absOutput) || samePath(absPath, absOutput) {
				continue
			}
			relToRoot, err := filepath.Rel(realRoot, absPath)
			if err != nil {
				// Symlink target path may differ; fall back to the
				// resolved real path relative to the root.
				relToRoot, err = filepath.Rel(realRoot, realPath)
				if err != nil {
					return nil, fmt.Errorf("relative path %s: %w", trimmed, err)
				}
			}
			targetInfo, err := os.Stat(absPath)
			if err != nil {
				return nil, fmt.Errorf("stat path %s: %w", displayZipPath(trimmed), err)
			}
			if targetInfo.IsDir() {
				// Symlink to a directory explicitly requested: pack
				// it recursively under its relative path.
				baseRel := filepath.ToSlash(relToRoot)
				walkErr := filepath.WalkDir(realPath, func(path string, d os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if samePath(path, absOutput) {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
					rel, err := filepath.Rel(realPath, path)
					if err != nil {
						return fmt.Errorf("relative path %s: %w", path, err)
					}
					entry := baseRel
					if rel != "." {
						entry = baseRel + "/" + filepath.ToSlash(rel)
					}
					if d.Type()&os.ModeSymlink != 0 {
						resolvedTarget, err := filepath.EvalSymlinks(path)
						if err != nil {
							return nil
						}
						if !isPathInside(realRoot, resolvedTarget) {
							if d.IsDir() {
								return filepath.SkipDir
							}
							return nil
						}
						targetInfo, err := os.Stat(path)
						if err != nil {
							return nil
						}
						if targetInfo.IsDir() {
							return filepath.SkipDir
						}
						if !targetInfo.Mode().IsRegular() {
							return nil
						}
						return addFile(resolvedTarget, entry)
					}
					if d.IsDir() {
						return nil
					}
					fi, err := d.Info()
					if err != nil {
						return fmt.Errorf("stat entry %s: %w", entry, err)
					}
					if !fi.Mode().IsRegular() {
						return nil
					}
					return addFile(path, entry)
				})
				if walkErr != nil {
					return nil, walkErr
				}
				continue
			}
			if !targetInfo.Mode().IsRegular() {
				return nil, fmt.Errorf("not a regular file: %s", displayZipPath(trimmed))
			}
			if err := addFile(realPath, filepath.ToSlash(relToRoot)); err != nil {
				return nil, err
			}
		} else if info.Mode().IsRegular() {
			if samePath(absPath, absOutput) {
				continue
			}
			relToRoot, err := filepath.Rel(realRoot, absPath)
			if err != nil {
				return nil, fmt.Errorf("relative path %s: %w", trimmed, err)
			}
			if err := addFile(absPath, filepath.ToSlash(relToRoot)); err != nil {
				return nil, err
			}
		} else {
			return nil, fmt.Errorf("not a regular file or directory: %s", displayZipPath(trimmed))
		}
	}
	return candidates, nil
}

func displayZipPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "."
	}
	return filepath.Clean(p)
}

func samePath(a, b string) bool {
	if a == b {
		return true
	}
	// Compare cleaned absolute forms without following symlinks.
	ca, err1 := filepath.Abs(filepath.Clean(a))
	cb, err2 := filepath.Abs(filepath.Clean(b))
	return err1 == nil && err2 == nil && ca == cb
}

func isPathInside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
