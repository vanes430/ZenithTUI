package tools

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runFileTool(t *testing.T, tool Tool, ctx context.Context, args map[string]any) (string, error) {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return tool.Run(ctx, b)
}

func TestCreateFile(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	tool := NewCreateFileTool()

	if _, err := runFileTool(t, tool, ctx, map[string]any{"path": "notes/hello.txt", "content": "hello"}); err != nil {
		t.Fatalf("create new file: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "notes", "hello.txt"))
	if err != nil {
		t.Fatalf("read created file: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("content = %q, want %q", got, "hello")
	}

	if _, err := runFileTool(t, tool, ctx, map[string]any{"path": "notes/hello.txt", "content": "other"}); err == nil {
		t.Fatal("expected error when overwrite=false and file exists")
	}
	got, _ = os.ReadFile(filepath.Join(root, "notes", "hello.txt"))
	if string(got) != "hello" {
		t.Fatalf("file was overwritten without overwrite=true: %q", got)
	}

	if _, err := runFileTool(t, tool, ctx, map[string]any{"path": "notes/hello.txt", "content": "replaced", "overwrite": true}); err != nil {
		t.Fatalf("create with overwrite=true: %v", err)
	}
	got, err = os.ReadFile(filepath.Join(root, "notes", "hello.txt"))
	if err != nil || string(got) != "replaced" {
		t.Fatalf("after overwrite = %q, err = %v", got, err)
	}

	if _, err := runFileTool(t, tool, context.Background(), map[string]any{"path": "a.txt", "content": "x"}); err == nil {
		t.Fatal("expected error when workspace context is missing")
	}
}

func TestEditFile(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	create, edit := NewCreateFileTool(), NewEditFileTool()
	if _, err := runFileTool(t, create, ctx, map[string]any{
		"path": "doc.txt", "content": "alpha beta alpha gamma",
	}); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	if _, err := runFileTool(t, edit, ctx, map[string]any{
		"path": "doc.txt", "old_string": "beta", "new_string": "BETA",
	}); err != nil {
		t.Fatalf("exact edit: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "doc.txt"))
	if err != nil || string(got) != "alpha BETA alpha gamma" {
		t.Fatalf("after exact edit = %q, err = %v", got, err)
	}

	if _, err := runFileTool(t, edit, ctx, map[string]any{
		"path": "doc.txt", "old_string": "missing", "new_string": "x",
	}); err == nil {
		t.Fatal("expected error when old_string not found")
	}
	if _, err := runFileTool(t, edit, ctx, map[string]any{
		"path": "doc.txt", "old_string": "", "new_string": "x",
	}); err == nil {
		t.Fatal("expected error for empty old_string")
	}
	if _, err := runFileTool(t, edit, ctx, map[string]any{
		"path": "doc.txt", "old_string": "alpha", "new_string": "ALPHA",
	}); err == nil {
		t.Fatal("expected error for ambiguous old_string with replace_all=false")
	}
	got, _ = os.ReadFile(filepath.Join(root, "doc.txt"))
	if string(got) != "alpha BETA alpha gamma" {
		t.Fatalf("ambiguous edit modified file: %q", got)
	}

	if _, err := runFileTool(t, edit, ctx, map[string]any{
		"path": "doc.txt", "old_string": "alpha", "new_string": "ALPHA", "replace_all": true,
	}); err != nil {
		t.Fatalf("replace_all edit: %v", err)
	}
	got, err = os.ReadFile(filepath.Join(root, "doc.txt"))
	if err != nil || string(got) != "ALPHA BETA ALPHA gamma" {
		t.Fatalf("after replace_all = %q, err = %v", got, err)
	}
}

func TestDeleteFile(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	create, del := NewCreateFileTool(), NewDeleteFileTool()
	if _, err := runFileTool(t, create, ctx, map[string]any{"path": "sub/gone.txt", "content": "bye"}); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	if _, err := runFileTool(t, del, ctx, map[string]any{"path": "sub/gone.txt"}); err != nil {
		t.Fatalf("delete file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "sub", "gone.txt")); !os.IsNotExist(err) {
		t.Fatalf("file still exists after delete, stat err = %v", err)
	}
	if _, err := runFileTool(t, del, ctx, map[string]any{"path": "sub/gone.txt"}); err == nil {
		t.Fatal("expected error deleting missing file")
	}
	if _, err := runFileTool(t, del, ctx, map[string]any{"path": "."}); err == nil {
		t.Fatal("expected error deleting workspace root")
	}
	if _, err := runFileTool(t, del, ctx, map[string]any{"path": "sub"}); err == nil {
		t.Fatal("expected error deleting directory")
	}
}

func TestSandboxPathRejection(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	outside := filepath.Join(filepath.Dir(root), "escape.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
		t.Fatalf("create file symlink: %v", err)
	}
	outsideDir := filepath.Join(filepath.Dir(root), "outside_dir")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatalf("mkdir outside dir: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "link_dir")); err != nil {
		t.Fatalf("create dir symlink: %v", err)
	}

	tools := []Tool{NewCreateFileTool(), NewEditFileTool(), NewDeleteFileTool()}
	argSets := []map[string]any{
		{"path": "../escape.txt", "content": "pwned", "old_string": "a", "new_string": "b"},
		{"path": "/etc/passwd", "content": "pwned", "old_string": "root", "new_string": "b"},
		{"path": "link.txt", "content": "pwned", "old_string": "secret", "new_string": "b"},
		{"path": "link_dir/new.txt", "content": "pwned", "old_string": "a", "new_string": "b"},
	}
	for _, tool := range tools {
		for _, args := range argSets {
			if _, err := runFileTool(t, tool, ctx, args); err == nil {
				t.Errorf("%s accepted unsafe path %q", tool.Name, args["path"])
			}
		}
	}
	got, err := os.ReadFile(outside)
	if err != nil || string(got) != "secret" {
		t.Fatalf("outside file was modified: %q, err = %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(outsideDir, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("file created via dir symlink escape, stat err = %v", err)
	}
}

func TestPerUserIsolation(t *testing.T) {
	base := t.TempDir()
	rootA := filepath.Join(base, "alice")
	rootB := filepath.Join(base, "bob")
	ctxA := WithUserWorkspace(context.Background(), rootA)
	ctxB := WithUserWorkspace(context.Background(), rootB)
	create, edit, del := NewCreateFileTool(), NewEditFileTool(), NewDeleteFileTool()

	if _, err := runFileTool(t, create, ctxA, map[string]any{"path": "private.txt", "content": "alice only"}); err != nil {
		t.Fatalf("create in alice workspace: %v", err)
	}
	for _, tc := range []struct {
		tool Tool
		args map[string]any
	}{
		{create, map[string]any{"path": "../alice/private.txt", "content": "hijacked", "overwrite": true}},
		{edit, map[string]any{"path": "../alice/private.txt", "old_string": "alice", "new_string": "bob"}},
		{del, map[string]any{"path": "../alice/private.txt"}},
	} {
		if _, err := runFileTool(t, tc.tool, ctxB, tc.args); err == nil {
			t.Errorf("bob's %s reached alice's workspace", tc.tool.Name)
		}
	}
	got, err := os.ReadFile(filepath.Join(rootA, "private.txt"))
	if err != nil || string(got) != "alice only" {
		t.Fatalf("alice's file changed: %q, err = %v", got, err)
	}
	if _, err := runFileTool(t, create, ctxB, map[string]any{"path": "private.txt", "content": "bob only"}); err != nil {
		t.Fatalf("create in bob workspace: %v", err)
	}
	gotB, err := os.ReadFile(filepath.Join(rootB, "private.txt"))
	if err != nil || string(gotB) != "bob only" || !strings.Contains(string(gotB), "bob") {
		t.Fatalf("bob's file = %q, err = %v", gotB, err)
	}
}

func TestSendFileBatch(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatalf("seed a.txt: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "b.pdf"), []byte("pdf"), 0o644); err != nil {
		t.Fatalf("seed b.pdf: %v", err)
	}

	type sentFile struct {
		absPath, fileName, caption string
	}
	var calls []sentFile
	ctx := WithFileSender(WithUserWorkspace(context.Background(), root), func(_ context.Context, absPath, fileName, caption string) error {
		calls = append(calls, sentFile{absPath, fileName, caption})
		return nil
	})

	out, err := runFileTool(t, NewSendFileTool(), ctx, map[string]any{
		"files": []map[string]any{
			{"path": "a.txt", "caption": "  first file  "},
			{"path": "sub/b.pdf"},
		},
	})
	if err != nil {
		t.Fatalf("send_file batch: %v", err)
	}
	wantCalls := []sentFile{
		{filepath.Join(root, "a.txt"), "a.txt", "first file"},
		{filepath.Join(root, "sub", "b.pdf"), "b.pdf", ""},
	}
	if len(calls) != len(wantCalls) {
		t.Fatalf("sender called %d times (%+v), want %d", len(calls), calls, len(wantCalls))
	}
	for i, want := range wantCalls {
		if calls[i] != want {
			t.Errorf("call %d = %+v, want %+v", i, calls[i], want)
		}
	}
	if !strings.Contains(out, "sent 2 file(s): a.txt, b.pdf") {
		t.Errorf("summary = %q, want sent 2 file(s): a.txt, b.pdf", out)
	}
}

func TestSendFileRejectsUnsafeAndMissing(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("seed ok.txt: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatalf("mkdir dir: %v", err)
	}

	calls := 0
	ctx := WithFileSender(WithUserWorkspace(context.Background(), root), func(_ context.Context, _, _, _ string) error {
		calls++
		return nil
	})
	tool := NewSendFileTool()
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"traversal", map[string]any{"files": []map[string]any{{"path": "../outside.txt"}}}},
		{"traversal after valid file", map[string]any{"files": []map[string]any{{"path": "ok.txt"}, {"path": "../outside.txt"}}}},
		{"missing file", map[string]any{"files": []map[string]any{{"path": "missing.txt"}}}},
		{"directory", map[string]any{"files": []map[string]any{{"path": "dir"}}}},
		{"empty batch", map[string]any{"files": []map[string]any{}}},
		{"too many files", map[string]any{"files": make([]map[string]any, 11)}},
	} {
		if _, err := runFileTool(t, tool, ctx, tc.args); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
	if calls != 0 {
		t.Fatalf("sender invoked %d times despite validation failures", calls)
	}
	if _, err := runFileTool(t, tool, WithFileSender(context.Background(), func(_ context.Context, _, _, _ string) error { return nil }), map[string]any{
		"files": []map[string]any{{"path": "ok.txt"}},
	}); err == nil {
		t.Error("expected error when workspace context is missing")
	}
	if _, err := runFileTool(t, tool, WithUserWorkspace(context.Background(), root), map[string]any{
		"files": []map[string]any{{"path": "ok.txt"}},
	}); err == nil {
		t.Error("expected error when file sender context is missing")
	}
}

func TestReadFile(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	create, read := NewCreateFileTool(), NewReadFileTool()

	if _, err := runFileTool(t, create, ctx, map[string]any{"path": "notes/hello.txt", "content": "hello world"}); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	out, err := runFileTool(t, read, ctx, map[string]any{"path": "notes/hello.txt"})
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	if out != "hello world" {
		t.Fatalf("content = %q, want %q", out, "hello world")
	}

	// Missing file.
	if _, err := runFileTool(t, read, ctx, map[string]any{"path": "missing.txt"}); err == nil {
		t.Fatal("expected error reading missing file")
	}
	// Directory must be refused.
	if _, err := runFileTool(t, read, ctx, map[string]any{"path": "notes"}); err == nil {
		t.Fatal("expected error reading a directory")
	}
	// Workspace root must be refused.
	if _, err := runFileTool(t, read, ctx, map[string]any{"path": "."}); err == nil {
		t.Fatal("expected error reading workspace root")
	}
}

func TestReadFileTruncation(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	create, read := NewCreateFileTool(), NewReadFileTool()

	long := strings.Repeat("a", 300)
	if _, err := runFileTool(t, create, ctx, map[string]any{"path": "long.txt", "content": long}); err != nil {
		t.Fatalf("seed long file: %v", err)
	}
	out, err := runFileTool(t, read, ctx, map[string]any{"path": "long.txt", "max_chars": 100})
	if err != nil {
		t.Fatalf("read_file truncated: %v", err)
	}
	if !strings.HasSuffix(out, "\n...[truncated]") {
		t.Fatalf("truncated output lacks suffix: %q", out)
	}
	body := strings.TrimSuffix(out, "\n...[truncated]")
	if len([]rune(body)) != 100 {
		t.Fatalf("truncated body runes = %d, want 100", len([]rune(body)))
	}
	if body != strings.Repeat("a", 100) {
		t.Fatalf("truncated body = %q, want 100 'a' chars", body)
	}

	// max_chars below the clamp must be clamped to 100.
	out, err = runFileTool(t, read, ctx, map[string]any{"path": "long.txt", "max_chars": 5})
	if err != nil {
		t.Fatalf("read_file clamped: %v", err)
	}
	body = strings.TrimSuffix(out, "\n...[truncated]")
	if len([]rune(body)) != 100 {
		t.Fatalf("clamped body runes = %d, want 100", len([]rune(body)))
	}

	// A short file is returned in full without a truncation marker.
	if _, err := runFileTool(t, create, ctx, map[string]any{"path": "short.txt", "content": "hi"}); err != nil {
		t.Fatalf("seed short file: %v", err)
	}
	out, err = runFileTool(t, read, ctx, map[string]any{"path": "short.txt", "max_chars": 100})
	if err != nil {
		t.Fatalf("read_file short: %v", err)
	}
	if out != "hi" {
		t.Fatalf("short content = %q, want %q", out, "hi")
	}
}

func TestReadFileTraversalRejection(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	outside := filepath.Join(filepath.Dir(root), "escape.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
		t.Fatalf("create file symlink: %v", err)
	}

	read := NewReadFileTool()
	for _, path := range []string{"../escape.txt", "/etc/passwd", "link.txt"} {
		if _, err := runFileTool(t, read, ctx, map[string]any{"path": path}); err == nil {
			t.Errorf("read_file accepted unsafe path %q", path)
		}
	}
	if _, err := runFileTool(t, read, context.Background(), map[string]any{"path": "a.txt"}); err == nil {
		t.Fatal("expected error when workspace context is missing")
	}
}

func TestListFilesEmptyAndNested(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "nonexistent-root")
	ctx := WithUserWorkspace(context.Background(), root)
	list := NewListFilesTool()

	// Nonexistent sandbox root -> friendly empty message plus sandbox
	// summary, not an error.
	wantEmpty := "no files in sandbox (sandbox: 0 B / 10.0 MB (0%) · files >24h auto-cleaned when over 10 MB)"
	out, err := runFileTool(t, list, ctx, map[string]any{})
	if err != nil {
		t.Fatalf("list_files on nonexistent root: %v", err)
	}
	if out != wantEmpty {
		t.Fatalf("nonexistent root output = %q, want %q", out, wantEmpty)
	}
	// Explicit '.' behaves the same.
	out, err = runFileTool(t, list, ctx, map[string]any{"path": "."})
	if err != nil {
		t.Fatalf("list_files on '.': %v", err)
	}
	if out != wantEmpty {
		t.Fatalf("'.' output = %q, want %q", out, wantEmpty)
	}

	// Seed a nested tree.
	if err := os.MkdirAll(filepath.Join(root, "notes", "deep"), 0o755); err != nil {
		t.Fatalf("mkdir notes/deep: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatalf("seed a.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "hello.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("seed notes/hello.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "deep", "b.txt"), []byte("bb"), 0o644); err != nil {
		t.Fatalf("seed notes/deep/b.txt: %v", err)
	}

	out, err = runFileTool(t, list, ctx, map[string]any{})
	if err != nil {
		t.Fatalf("list_files root: %v", err)
	}
	wantLines := []string{
		"a.txt (5 bytes)",
		"notes/",
		"notes/deep/",
		"notes/deep/b.txt (2 bytes)",
		"notes/hello.txt (5 bytes)",
		"sandbox: 12 B / 10.0 MB (0%) · files >24h auto-cleaned when over 10 MB",
	}
	gotLines := strings.Split(out, "\n")
	if len(gotLines) != len(wantLines) {
		t.Fatalf("root listing = %q, want lines %v", out, wantLines)
	}
	for i, want := range wantLines {
		if gotLines[i] != want {
			t.Errorf("line %d = %q, want %q (full output %q)", i, gotLines[i], want, out)
		}
	}

	// Listing a subdirectory is relative to the sandbox root.
	out, err = runFileTool(t, list, ctx, map[string]any{"path": "notes"})
	if err != nil {
		t.Fatalf("list_files notes: %v", err)
	}
	wantLines = []string{
		"notes/deep/",
		"notes/deep/b.txt (2 bytes)",
		"notes/hello.txt (5 bytes)",
		"sandbox: 12 B / 10.0 MB (0%) · files >24h auto-cleaned when over 10 MB",
	}
	gotLines = strings.Split(out, "\n")
	if len(gotLines) != len(wantLines) {
		t.Fatalf("notes listing = %q, want lines %v", out, wantLines)
	}
	for i, want := range wantLines {
		if gotLines[i] != want {
			t.Errorf("notes line %d = %q, want %q (full output %q)", i, gotLines[i], want, out)
		}
	}

	// Listing a file (not a directory) is an error.
	if _, err := runFileTool(t, list, ctx, map[string]any{"path": "a.txt"}); err == nil {
		t.Fatal("expected error listing a file path")
	}
}

func TestListFilesTraversalRejection(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	outsideDir := filepath.Join(filepath.Dir(root), "outside_dir")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatalf("mkdir outside dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "link_dir")); err != nil {
		t.Fatalf("create dir symlink: %v", err)
	}

	list := NewListFilesTool()
	for _, path := range []string{"../outside_dir", "/etc", "link_dir"} {
		if _, err := runFileTool(t, list, ctx, map[string]any{"path": path}); err == nil {
			t.Errorf("list_files accepted unsafe path %q", path)
		}
	}
	if _, err := runFileTool(t, list, context.Background(), map[string]any{}); err == nil {
		t.Fatal("expected error when workspace context is missing")
	}
}

func TestZipFiles(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	tool := NewZipFilesTool()

	seed := func(rel, content string) {
		t.Helper()
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", rel, err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatalf("seed %s: %v", rel, err)
		}
	}
	seed("a.txt", "alpha")
	seed("notes/hello.txt", "hello")
	seed("notes/deep/b.txt", "bb")

	out, err := runFileTool(t, tool, ctx, map[string]any{
		"output": "bundle.zip",
		"paths":  []string{"a.txt", "notes"},
	})
	if err != nil {
		t.Fatalf("zip_files: %v", err)
	}
	if !strings.Contains(out, "bundle.zip") || !strings.Contains(out, "3 files") {
		t.Fatalf("summary = %q, want bundle.zip with 3 files", out)
	}
	info, err := os.Stat(filepath.Join(root, "bundle.zip"))
	if err != nil {
		t.Fatalf("stat bundle.zip: %v", err)
	}
	if !strings.Contains(out, "bytes") {
		t.Fatalf("summary = %q, want byte size", out)
	}
	_ = info

	rc, err := zip.OpenReader(filepath.Join(root, "bundle.zip"))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer rc.Close()
	got := make(map[string]string)
	for _, f := range rc.File {
		r, err := f.Open()
		if err != nil {
			t.Fatalf("open entry %s: %v", f.Name, err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatalf("read entry %s: %v", f.Name, err)
		}
		got[f.Name] = string(data)
		// Entry names must use forward slashes.
		if strings.Contains(f.Name, "\\") {
			t.Errorf("entry name uses backslash: %q", f.Name)
		}
	}
	want := map[string]string{
		"a.txt":            "alpha",
		"notes/hello.txt":  "hello",
		"notes/deep/b.txt": "bb",
	}
	if len(got) != len(want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	for name, content := range want {
		if got[name] != content {
			t.Errorf("entry %q = %q, want %q", name, got[name], content)
		}
	}
}

func TestZipFilesOverwrite(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	tool := NewZipFilesTool()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatalf("seed a.txt: %v", err)
	}
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"output": "bundle.zip", "paths": []string{"a.txt"},
	}); err != nil {
		t.Fatalf("first zip: %v", err)
	}
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"output": "bundle.zip", "paths": []string{"a.txt"},
	}); err == nil {
		t.Fatal("expected error when overwrite=false and output exists")
	}
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"output": "bundle.zip", "paths": []string{"a.txt"}, "overwrite": true,
	}); err != nil {
		t.Fatalf("zip with overwrite=true: %v", err)
	}
	// Output that is a directory must fail even with overwrite=true.
	if err := os.MkdirAll(filepath.Join(root, "outdir"), 0o755); err != nil {
		t.Fatalf("mkdir outdir: %v", err)
	}
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"output": "outdir", "paths": []string{"a.txt"}, "overwrite": true,
	}); err == nil {
		t.Fatal("expected error when output is a directory")
	}
	// Missing workspace context.
	if _, err := runFileTool(t, tool, context.Background(), map[string]any{
		"output": "bundle.zip", "paths": []string{"a.txt"},
	}); err == nil {
		t.Fatal("expected error when workspace context is missing")
	}
	// Empty and oversized paths arrays.
	for _, paths := range [][]string{{}, make([]string, 51)} {
		if _, err := runFileTool(t, tool, ctx, map[string]any{
			"output": "other.zip", "paths": paths,
		}); err == nil {
			t.Errorf("expected error for %d paths", len(paths))
		}
	}
	// Missing input path.
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"output": "other.zip", "paths": []string{"missing.txt"},
	}); err == nil {
		t.Fatal("expected error for missing input path")
	}
}

func TestZipFilesTraversalRejection(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	outside := filepath.Join(filepath.Dir(root), "escape.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("seed ok.txt: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
		t.Fatalf("create file symlink: %v", err)
	}
	outsideDir := filepath.Join(filepath.Dir(root), "outside_dir")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatalf("mkdir outside dir: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "link_dir")); err != nil {
		t.Fatalf("create dir symlink: %v", err)
	}

	tool := NewZipFilesTool()
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"output traversal", map[string]any{"output": "../evil.zip", "paths": []string{"ok.txt"}}},
		{"output absolute", map[string]any{"output": "/tmp/evil.zip", "paths": []string{"ok.txt"}}},
		{"paths traversal", map[string]any{"output": "bundle.zip", "paths": []string{"../escape.txt"}}},
		{"paths absolute", map[string]any{"output": "bundle.zip", "paths": []string{"/etc/passwd"}}},
		{"paths symlink file", map[string]any{"output": "bundle.zip", "paths": []string{"link.txt"}}},
		{"paths symlink dir", map[string]any{"output": "bundle.zip", "paths": []string{"link_dir"}}},
	} {
		if _, err := runFileTool(t, tool, ctx, tc.args); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "evil.zip")); !os.IsNotExist(err) {
		t.Fatalf("zip written outside sandbox, stat err = %v", err)
	}
	// No partial archive inside the sandbox from rejected calls.
	if _, err := os.Stat(filepath.Join(root, "bundle.zip")); !os.IsNotExist(err) {
		t.Fatalf("bundle.zip exists despite rejected paths, stat err = %v", err)
	}
}

func writeZipForTest(t *testing.T, absPath string, entries map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		t.Fatalf("mkdir zip dir: %v", err)
	}
	f, err := os.Create(absPath)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close zip file: %v", err)
	}
}

func TestZipExtract(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	tool := NewZipFilesTool()

	writeZipForTest(t, filepath.Join(root, "archive.zip"), map[string]string{
		"a.txt":          "alpha",
		"sub/b.txt":      "bravo",
		"sub/deep/c.txt": "charlie",
	})

	out, err := runFileTool(t, tool, ctx, map[string]any{
		"action": "extract", "path": "archive.zip", "dest": "out",
	})
	if err != nil {
		t.Fatalf("zip extract: %v", err)
	}
	if !strings.Contains(out, "archive.zip") || !strings.Contains(out, "out/") || !strings.Contains(out, "3 files") {
		t.Fatalf("summary = %q, want archive.zip -> out/ (3 files, ...)", out)
	}
	for rel, want := range map[string]string{
		"out/a.txt":          "alpha",
		"out/sub/b.txt":      "bravo",
		"out/sub/deep/c.txt": "charlie",
	} {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Fatalf("extracted %s = %q, err = %v, want %q", rel, got, err, want)
		}
	}

	// Default action stays archive (backward compat): no action + output/paths.
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"output": "bundle.zip", "paths": []string{"out/a.txt"},
	}); err != nil {
		t.Fatalf("default-action archive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "bundle.zip")); err != nil {
		t.Fatalf("bundle.zip missing after default archive: %v", err)
	}
}

func TestZipExtractOverwrite(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	tool := NewZipFilesTool()

	writeZipForTest(t, filepath.Join(root, "archive.zip"), map[string]string{
		"a.txt": "new",
	})
	if err := os.MkdirAll(filepath.Join(root, "out"), 0o755); err != nil {
		t.Fatalf("seed out: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "out", "a.txt"), []byte("old"), 0o644); err != nil {
		t.Fatalf("seed out/a.txt: %v", err)
	}

	// overwrite=false (default) must fail and leave the file untouched.
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"action": "extract", "path": "archive.zip", "dest": "out",
	}); err == nil {
		t.Fatal("expected error when overwrite=false and file exists")
	}
	got, err := os.ReadFile(filepath.Join(root, "out", "a.txt"))
	if err != nil || string(got) != "old" {
		t.Fatalf("out/a.txt = %q, err = %v, want untouched %q", got, err, "old")
	}

	// overwrite=true replaces it.
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"action": "extract", "path": "archive.zip", "dest": "out", "overwrite": true,
	}); err != nil {
		t.Fatalf("zip extract overwrite=true: %v", err)
	}
	got, err = os.ReadFile(filepath.Join(root, "out", "a.txt"))
	if err != nil || string(got) != "new" {
		t.Fatalf("out/a.txt = %q, err = %v, want %q", got, err, "new")
	}
}

func TestZipExtractZipSlipRejection(t *testing.T) {
	root := t.TempDir()
	ctx := WithUserWorkspace(context.Background(), root)
	tool := NewZipFilesTool()

	writeZipForTest(t, filepath.Join(root, "evil.zip"), map[string]string{
		"../evil.txt": "pwned",
	})

	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"action": "extract", "path": "evil.zip", "dest": "out",
	}); err == nil {
		t.Fatal("expected error for zip-slip entry ../evil.txt")
	}
	if _, err := os.Stat(filepath.Join(root, "..", "evil.txt")); !os.IsNotExist(err) {
		// root's parent dir holding evil.txt means extraction escaped; also
		// guard against a file landing anywhere under the sandbox root.
		t.Fatalf("zip-slip wrote outside sandbox: ../evil.txt stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("zip-slip wrote outside sandbox: stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("zip-slip wrote inside sandbox root: stat err = %v", err)
	}

	// Absolute-path entry must also be rejected.
	writeZipForTest(t, filepath.Join(root, "abs.zip"), map[string]string{
		"/tmp/evil.txt": "pwned",
	})
	if _, err := runFileTool(t, tool, ctx, map[string]any{
		"action": "extract", "path": "abs.zip", "dest": "out",
	}); err == nil {
		t.Fatal("expected error for absolute-path zip entry")
	}
}

func TestDefaultToolsIncludeFileTools(t *testing.T) {
	r := NewRegistry(DefaultTools()...)
	for _, name := range []string{"create_file", "edit_file", "delete_file", "send_file", "read_file", "list_files", "zip_files"} {
		if _, ok := r.tools[name]; !ok {
			t.Errorf("missing tool %q in DefaultTools", name)
		}
	}
}
