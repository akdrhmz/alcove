package files

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCopyFileAndDirectoryAndSafety(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	mustWriteFile(t, filepath.Join(outside, "secret.txt"), "secret")

	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(root, "report.txt"), "hello copy")
	mustWriteFile(t, filepath.Join(root, "proj/src/main.go"), "package main")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "proj/sym.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Copy file into same folder -> auto unique name "(kopya)" and "(kopya 2)"
	cp1, err := m.Copy("report.txt", "")
	if err != nil {
		t.Fatalf("Copy file 1: %v", err)
	}
	if cp1.Name != "report (kopya).txt" || cp1.Path != "report (kopya).txt" {
		t.Fatalf("unexpected copy name: %+v", cp1)
	}
	cp2, err := m.Copy("report.txt", "")
	if err != nil {
		t.Fatalf("Copy file 2: %v", err)
	}
	if cp2.Name != "report (kopya 2).txt" {
		t.Fatalf("unexpected copy 2 name: %+v", cp2)
	}

	// Copy directory into dest -> skips symlink inside directory
	dcp, err := m.Copy("proj", "dest")
	if err != nil {
		t.Fatalf("Copy dir: %v", err)
	}
	if !dcp.IsDir || dcp.Path != "dest/proj" {
		t.Fatalf("unexpected dir copy entry: %+v", dcp)
	}
	if got, err := os.ReadFile(filepath.Join(root, "dest/proj/src/main.go")); err != nil || string(got) != "package main" {
		t.Fatalf("copied file mismatch: %q err=%v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "dest/proj/sym.txt")); !os.IsNotExist(err) {
		t.Fatal("symlink inside copied directory must be skipped")
	}

	// Direct symlink copy must fail
	if _, err := m.Copy("proj/sym.txt", "dest"); err == nil {
		t.Fatal("expected symlink copy to fail")
	}

	// Self-copy into self or descendant must fail
	if _, err := m.Copy("proj", "proj"); err == nil {
		t.Fatal("expected copying folder into itself to fail")
	}
	if _, err := m.Copy("proj", "proj/src"); err == nil {
		t.Fatal("expected copying folder into descendant to fail")
	}
}

func TestMoveFileAndDirectoryAndErrors(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(root, "a.txt"), "alpha")
	mustWriteFile(t, filepath.Join(root, "folder/sub/b.txt"), "beta")
	if err := os.MkdirAll(filepath.Join(root, "target"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Move file into target
	mv, err := m.Move("a.txt", "target")
	if err != nil {
		t.Fatalf("Move file: %v", err)
	}
	if mv.Path != "target/a.txt" {
		t.Fatalf("unexpected moved path: %+v", mv)
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("source file should no longer exist")
	}

	// Moving into same folder should fail
	if _, err := m.Move("target/a.txt", "target"); err == nil {
		t.Fatal("expected move to same directory to fail")
	}

	// Name collision must fail
	mustWriteFile(t, filepath.Join(root, "a.txt"), "duplicate")
	if _, err := m.Move("a.txt", "target"); err == nil || !strings.Contains(err.Error(), "hedefte aynı isimde öğe var") {
		t.Fatalf("expected collision error, got: %v", err)
	}

	// Moving directory into itself or descendant must fail
	if _, err := m.Move("folder", "folder"); err == nil {
		t.Fatal("expected self-move to fail")
	}
	if _, err := m.Move("folder", "folder/sub"); err == nil {
		t.Fatal("expected move into descendant to fail")
	}
}

func createTestZip(t *testing.T, zipPath string, build func(zw *zip.Writer)) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	build(zw)
	if err := zw.Close(); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExtractZipNormalSlipAndSymlink(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Normal archive + symlink entry (symlink must be skipped)
	normalZip := filepath.Join(root, "ok.zip")
	createTestZip(t, normalZip, func(zw *zip.Writer) {
		w, err := zw.Create("docs/readme.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("selam"))

		symHdr := &zip.FileHeader{Name: "docs/evil-link"}
		symHdr.SetMode(os.ModeSymlink | 0o777)
		sw, err := zw.CreateHeader(symHdr)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = sw.Write([]byte("/etc/passwd"))
	})

	count, err := m.ExtractZip("ok.zip", "out")
	if err != nil {
		t.Fatalf("ExtractZip normal: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 extracted file (symlink skipped), got %d", count)
	}
	got, err := os.ReadFile(filepath.Join(root, "out/docs/readme.txt"))
	if err != nil || string(got) != "selam" {
		t.Fatalf("extracted content mismatch: %q err=%v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "out/docs/evil-link")); !os.IsNotExist(err) {
		t.Fatal("symlink entry must be skipped during extraction")
	}
	// Second extract must not overwrite a file that already exists.
	if err := os.WriteFile(filepath.Join(root, "out/docs/readme.txt"), []byte("elle"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, err := m.ExtractZip("ok.zip", "out"); err != nil || again != 0 {
		t.Fatalf("second ExtractZip should skip existing files: count=%d err=%v", again, err)
	}
	if kept, err := os.ReadFile(filepath.Join(root, "out/docs/readme.txt")); err != nil || string(kept) != "elle" {
		t.Fatalf("existing file was overwritten by extract: %q err=%v", kept, err)
	}

	// 2. Zip-Slip entry "../evil.txt" must be rejected
	slipZip := filepath.Join(root, "slip.zip")
	createTestZip(t, slipZip, func(zw *zip.Writer) {
		w, err := zw.Create("../evil.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("pwn"))
	})
	if _, err := m.ExtractZip("slip.zip", "out"); err == nil {
		t.Fatal("expected zip-slip archive to be rejected")
	}
	if _, err := os.Stat(filepath.Join(root, "evil.txt")); !os.IsNotExist(err) {
		t.Fatal("zip-slip wrote outside target directory")
	}

	// 3. Absolute path entry must be rejected
	absZip := filepath.Join(root, "abs.zip")
	createTestZip(t, absZip, func(zw *zip.Writer) {
		w, err := zw.Create("/tmp/should-not-exist.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("pwn"))
	})
	if _, err := m.ExtractZip("abs.zip", "out"); err == nil {
		t.Fatal("expected absolute path zip entry to be rejected")
	}
}

func TestQuickPlaces(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, "Belgeler"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "Downloads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "RandomDir"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Symlink matching a standard name must be ignored
	if err := os.Symlink(outside, filepath.Join(root, "Desktop")); err != nil {
		t.Fatal(err)
	}

	places := m.QuickPlaces()
	if len(places) != 2 {
		t.Fatalf("expected 2 quick places, got %d: %+v", len(places), places)
	}
	if places[0].Name != "Belgeler" || places[0].Path != "Belgeler" || places[0].Icon != "file" {
		t.Fatalf("unexpected first place: %+v", places[0])
	}
	if places[1].Name != "Downloads" || places[1].Path != "Downloads" || places[1].Icon != "download" {
		t.Fatalf("unexpected second place: %+v", places[1])
	}
}

func TestCopyReadOnlyDirectoryAndStrictMoveCopy(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	ro := filepath.Join(root, "readonly")
	mustWriteFile(t, filepath.Join(ro, "file.txt"), "readonly content")
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(ro, 0o755)
	if _, err := m.Copy("readonly", "dest"); err != nil {
		t.Fatalf("copy read-only directory: %v", err)
	}
	dstDir := filepath.Join(root, "dest", "readonly")
	defer os.Chmod(dstDir, 0o755)
	fi, err := os.Stat(dstDir)
	if err != nil || fi.Mode().Perm() != 0o555 {
		t.Fatalf("copied directory mode = %v err=%v, want 0555", fi, err)
	}
	if got, err := os.ReadFile(filepath.Join(dstDir, "file.txt")); err != nil || string(got) != "readonly content" {
		t.Fatalf("copied read-only file = %q err=%v", got, err)
	}

	src := filepath.Join(root, "src")
	mustWriteFile(t, filepath.Join(src, "keep.txt"), "keep")
	if err := os.Symlink(filepath.Join(ro, "file.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatal(err)
	}
	srcInfo, err := os.Lstat(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := copyPathTo(src, filepath.Join(root, "strict-dst"), srcInfo, 0, &copyStats{}, true); err == nil || !strings.Contains(err.Error(), "sembolik") {
		t.Fatalf("strict move copy accepted symlink: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(src, "keep.txt")); err != nil {
		t.Fatal("source changed after rejected strict copy")
	}
}

func TestExtractZipDuplicateEntryDoesNotOverwriteOExcl(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	dupZip := filepath.Join(root, "dup.zip")
	createTestZip(t, dupZip, func(zw *zip.Writer) {
		w1, err := zw.Create("same.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w1.Write([]byte("first"))
		w2, err := zw.Create("same.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w2.Write([]byte("second"))
	})
	count, err := m.ExtractZip("dup.zip", "out")
	if err != nil || count != 1 {
		t.Fatalf("ExtractZip dup: count=%d err=%v, want count=1 nil", count, err)
	}
	got, err := os.ReadFile(filepath.Join(root, "out", "same.txt"))
	if err != nil || string(got) != "first" {
		t.Fatalf("O_EXCL should keep first entry, got %q err=%v", got, err)
	}
}
