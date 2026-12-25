package tools

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxZipFiles caps the total number of files archived by zip_files.
const maxZipFiles = 500

// maxExtractFiles and maxExtractBytes cap extracted files and total
// uncompressed bytes to prevent zip bombs.
const maxExtractFiles = 500
const maxExtractBytes int64 = 50 << 20 // 50 MB

// NewZipFilesTool returns a tool that creates (.zip archive) or extracts
// (.zip archive) files inside the caller's sandboxed user workspace.
func NewZipFilesTool() Tool {
	return Tool{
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
		Run: func(ctx context.Context, args json.RawMessage) (string, error) {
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
				return runZipExtract(ctx, in.Path, in.Dest, in.Overwrite)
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
			root := UserWorkspaceFromContext(ctx)
			if strings.TrimSpace(root) == "" {
				return "", fmt.Errorf("user workspace is unavailable")
			}
			absRoot, err := filepath.Abs(root)
			if err != nil {
				return "", fmt.Errorf("resolve workspace root: %w", err)
			}
			realRoot, err := filepath.EvalSymlinks(absRoot)
			if err != nil {
				// Root may not exist yet; resolveSandboxPath ensures it on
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

			absOutput, err := resolveSandboxPath(root, in.Output)
			if err != nil {
				return "", err
			}
			if info, err := os.Lstat(absOutput); err == nil {
				if info.IsDir() {
					return "", fmt.Errorf("output path is a directory: %s", strings.TrimSpace(in.Output))
				}
				if !in.Overwrite {
					return "", fmt.Errorf("file already exists: %s", strings.TrimSpace(in.Output))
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

			type zipCandidate struct {
				absPath   string
				entryName string
			}
			var candidates []zipCandidate
			seen := make(map[string]bool)

			addFile := func(absPath, entryName string) error {
				if len(candidates) >= maxZipFiles {
					return fmt.Errorf("too many files to archive (max %d)", maxZipFiles)
				}
				if seen[entryName] {
					return nil
				}
				seen[entryName] = true
				candidates = append(candidates, zipCandidate{absPath: absPath, entryName: entryName})
				return nil
			}

			for _, p := range in.Paths {
				trimmed := strings.TrimSpace(p)
				var absPath string
				if trimmed == "" || trimmed == "." {
					absPath = realRoot
				} else {
					resolved, err := resolveSandboxPath(root, p)
					if err != nil {
						return "", err
					}
					absPath = resolved
				}
				info, err := os.Lstat(absPath)
				if err != nil {
					return "", fmt.Errorf("stat path %s: %w", displayZipPath(trimmed), err)
				}
				// A requested path that is itself a symlink escaping the sandbox
				// is rejected by resolveSandboxPath for non-root paths; a symlink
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
						return "", walkErr
					}
				} else if info.Mode()&os.ModeSymlink != 0 {
					// Requested symlink file: resolveSandboxPath already
					// verified it stays inside (for non-root paths).
					realPath, err := filepath.EvalSymlinks(absPath)
					if err != nil {
						return "", fmt.Errorf("resolve symlink %s: %w", displayZipPath(trimmed), err)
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
							return "", fmt.Errorf("relative path %s: %w", trimmed, err)
						}
					}
					targetInfo, err := os.Stat(absPath)
					if err != nil {
						return "", fmt.Errorf("stat path %s: %w", displayZipPath(trimmed), err)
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
							return "", walkErr
						}
						continue
					}
					if !targetInfo.Mode().IsRegular() {
						return "", fmt.Errorf("not a regular file: %s", displayZipPath(trimmed))
					}
					if err := addFile(realPath, filepath.ToSlash(relToRoot)); err != nil {
						return "", err
					}
				} else if info.Mode().IsRegular() {
					if samePath(absPath, absOutput) {
						continue
					}
					relToRoot, err := filepath.Rel(realRoot, absPath)
					if err != nil {
						return "", fmt.Errorf("relative path %s: %w", trimmed, err)
					}
					if err := addFile(absPath, filepath.ToSlash(relToRoot)); err != nil {
						return "", err
					}
				} else {
					return "", fmt.Errorf("not a regular file or directory: %s", displayZipPath(trimmed))
				}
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
				if err := ctx.Err(); err != nil {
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
		},
	}
}

func runZipExtract(ctx context.Context, zipRel, destRel string, overwrite bool) (string, error) {
	root := UserWorkspaceFromContext(ctx)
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
	} else if resolved, err := resolveSandboxPath(root, destRel); err != nil {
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
			// resolveSandboxPath already guards symlink escapes, but a plain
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

	absZip, err := resolveSandboxPath(root, zipRel)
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
	// Follow symlink only if it stays inside (resolveSandboxPath already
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
		if err := ctx.Err(); err != nil {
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
			if _, err := ensureSandboxDir(root, joinedRel); err != nil {
				return "", err
			}
			continue
		}
		joinedRel := filepath.Join(destDisplay, filepath.FromSlash(name))
		absTarget, err := resolveSandboxPath(root, joinedRel)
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
		absTarget, err = resolveSandboxPath(root, joinedRel)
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
		if err := atomicWriteFile(absTarget, data, perm); err != nil {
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

func ensureSandboxDir(root, relSlash string) (string, error) {
	// relSlash may be "." when dest is root and entry is root-level dir.
	if relSlash == "" || relSlash == "." {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return "", err
		}
		return filepath.EvalSymlinks(absRoot)
	}
	resolved, err := resolveSandboxPath(root, relSlash)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(resolved, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", relSlash, err)
	}
	// Re-resolve in case a symlink ancestor appeared.
	resolved, err = resolveSandboxPath(root, relSlash)
	if err != nil {
		return "", err
	}
	return resolved, nil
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
