package files

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestFileManagerLifecycleAndJail(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	m, err := NewManager(root)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// Path traversal must stay jailed inside root (never read outside)
	if _, _, err := m.Resolve("../../../etc/passwd"); err == nil {
		// Clean("/../../../etc/passwd") becomes "/etc/passwd" inside root, NOT /etc/passwd on host.
		full, _, _ := m.Resolve("../../../etc/passwd")
		if !strings.HasPrefix(full, m.Root()) {
			t.Fatalf("escaped root: %s", full)
		}
	}

	// Symlink escape must be blocked
	linkPath := filepath.Join(root, "escape-link")
	if err := os.Symlink(outside, linkPath); err == nil {
		if _, _, err := m.Resolve("escape-link/secret.txt"); err == nil {
			t.Fatal("symlink escape should be rejected")
		}
	}

	// Mkdir, Upload, List, Preview, Rename, Delete
	if err := m.Mkdir("", "docs"); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	entry, err := m.SaveUpload("docs", "hello.txt", strings.NewReader("merhaba alcove"))
	if err != nil || entry.Name != "hello.txt" || entry.Kind != "text" {
		t.Fatalf("SaveUpload: %+v err=%v", entry, err)
	}
	lst, err := m.List("docs")
	if err != nil || len(lst.Entries) != 1 {
		t.Fatalf("List: %+v err=%v", lst, err)
	}
	preview, _, err := m.ReadPreview("docs/hello.txt")
	if err != nil || preview != "merhaba alcove" {
		t.Fatalf("ReadPreview: %q err=%v", preview, err)
	}
	if err := m.WriteText("docs/hello.txt", "güncel içerik"); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	preview2, _, err := m.ReadPreview("docs/hello.txt")
	if err != nil || preview2 != "güncel içerik" {
		t.Fatalf("ReadPreview after WriteText: %q err=%v", preview2, err)
	}
	if err := m.Rename("docs/hello.txt", "renamed.txt"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	// Renaming onto an existing name must fail instead of overwriting it.
	if _, err := m.SaveUpload("docs", "keep.txt", strings.NewReader("koru")); err != nil {
		t.Fatalf("SaveUpload keep.txt: %v", err)
	}
	if err := m.Rename("docs/renamed.txt", "keep.txt"); err == nil {
		t.Fatal("Rename onto existing file must fail")
	}
	if got, _, err := m.ReadPreview("docs/keep.txt"); err != nil || got != "koru" {
		t.Fatalf("existing file changed after rejected rename: %q err=%v", got, err)
	}
	if err := m.Delete("docs/renamed.txt"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := m.Delete(""); err == nil {
		t.Fatal("root delete must fail")
	}
}

func TestResolveAndWriteSafety(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(outside, "missing"), filepath.Join(root, "broken")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Resolve("broken"); err == nil {
		t.Fatal("dangling symlink must be rejected")
	}

	guard := filepath.Join(outside, "guard.txt")
	if err := os.WriteFile(guard, []byte("guard"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(guard, filepath.Join(root, "docs", "note.hctmp")); err != nil {
		t.Fatal(err)
	}
	if err := m.WriteText("docs/note", "new"); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if got, _ := os.ReadFile(guard); string(got) != "guard" {
		t.Fatalf("WriteText followed .hctmp symlink: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "docs", "note")); string(got) != "new" {
		t.Fatalf("WriteText content = %q", got)
	}

	if _, err := m.SaveUpload("docs", "keep.txt", strings.NewReader("old")); err != nil {
		t.Fatal(err)
	}
	brokenInput := io.MultiReader(strings.NewReader("new"), iotest.ErrReader(errors.New("boom")))
	if _, err := m.SaveUpload("docs", "keep.txt", brokenInput); err == nil {
		t.Fatal("SaveUpload must report a read error")
	}
	if got, _ := os.ReadFile(filepath.Join(root, "docs", "keep.txt")); string(got) != "old" {
		t.Fatalf("failed upload damaged target: %q", got)
	}
	entries, err := os.ReadDir(filepath.Join(root, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".hctmp") {
			t.Fatalf("temporary upload left behind: %s", entry.Name())
		}
	}
}
