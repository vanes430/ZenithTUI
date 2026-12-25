package tools

import (
	"context"
	"encoding/json"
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

func TestDefaultToolsIncludeFileTools(t *testing.T) {
	r := NewRegistry(DefaultTools()...)
	for _, name := range []string{"create_file", "edit_file", "delete_file", "send_file"} {
		if _, ok := r.tools[name]; !ok {
			t.Errorf("missing tool %q in DefaultTools", name)
		}
	}
}
