package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readZipEntries(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	out := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			out[f.Name] = "<DIR>"
			continue
		}
		if strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, "..") {
			t.Fatalf("unsafe zip entry name: %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open entry %q: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read entry %q: %v", f.Name, err)
		}
		out[f.Name] = string(b)
	}
	return out
}

func TestStreamZipSingleDirMultiAndSymlinkSkip(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secretFile := filepath.Join(outside, "gizli.txt")
	if err := os.WriteFile(secretFile, []byte("OUTSIDE-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}

	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, "proje", "alt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "proje", "README.md"), []byte("merhaba"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "proje", "alt", "not.txt"), []byte("ic-icerik"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tek.txt"), []byte("tek-dosya"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Place symlink to outside file and outside dir inside proje/
	_ = os.Symlink(secretFile, filepath.Join(root, "proje", "kacak.txt"))
	_ = os.Symlink(outside, filepath.Join(root, "proje", "kacak-dir"))

	// 1. Single folder zip -> relative subpaths, symlinks strictly skipped
	var buf bytes.Buffer
	if err := m.StreamZip(&buf, []string{"proje"}); err != nil {
		t.Fatalf("StreamZip single dir: %v", err)
	}
	entries := readZipEntries(t, buf.Bytes())
	if entries["README.md"] != "merhaba" || entries["alt/not.txt"] != "ic-icerik" {
		t.Fatalf("unexpected single-dir zip entries: %+v", entries)
	}
	for k := range entries {
		if strings.Contains(k, "kacak") {
			t.Fatalf("symlink entry leaked into zip: %q", k)
		}
	}

	// 2. Multi-selection (file + folder) -> each packed under its own base name
	buf.Reset()
	if err := m.StreamZip(&buf, []string{"tek.txt", "proje"}); err != nil {
		t.Fatalf("StreamZip multi: %v", err)
	}
	multi := readZipEntries(t, buf.Bytes())
	if multi["tek.txt"] != "tek-dosya" || multi["proje/README.md"] != "merhaba" || multi["proje/alt/not.txt"] != "ic-icerik" {
		t.Fatalf("unexpected multi zip entries: %+v", multi)
	}
	for k := range multi {
		if strings.Contains(k, "kacak") {
			t.Fatalf("symlink leaked into multi zip: %q", k)
		}
	}

	// 3. Name collision deduplication
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "ayn.txt"), []byte("bir"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b", "ayn.txt"), []byte("iki"), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := m.StreamZip(&buf, []string{"a/ayn.txt", "b/ayn.txt"}); err != nil {
		t.Fatalf("StreamZip dup names: %v", err)
	}
	dup := readZipEntries(t, buf.Bytes())
	if dup["ayn.txt"] != "bir" || dup["ayn (2).txt"] != "iki" {
		t.Fatalf("expected deduplicated names, got %+v", dup)
	}

	// 4. Traversal & symlink direct requests rejected
	for _, bad := range [][]string{
		{},
		{""},
		{"../secret.txt"},
		{"proje/../tek.txt"},
		{"proje/kacak.txt"},
		{"proje/kacak-dir"},
	} {
		var tmp bytes.Buffer
		if err := m.StreamZip(&tmp, bad); err == nil {
			t.Errorf("expected error for StreamZip(%v), got nil", bad)
		}
	}
}

func TestCreateZipArchiveAtomicAndConflicts(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "belgeler"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "belgeler", "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "belgeler", "b.txt"), []byte("beta"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Auto-appends .zip extension and creates atomically
	ent, err := m.CreateZipArchive("", "yedek-arsiv", []string{"belgeler"})
	if err != nil {
		t.Fatalf("CreateZipArchive: %v", err)
	}
	if ent.Name != "yedek-arsiv.zip" || ent.Path != "yedek-arsiv.zip" || ent.Kind != "archive" || ent.Size <= 0 {
		t.Fatalf("unexpected created entry: %+v", ent)
	}

	// No leftover .tmp files
	dirEntries, _ := os.ReadDir(root)
	for _, de := range dirEntries {
		if strings.HasSuffix(de.Name(), ".tmp") {
			t.Fatalf("leftover tmp file found: %s", de.Name())
		}
	}

	// Archive content valid
	raw, err := os.ReadFile(filepath.Join(root, "yedek-arsiv.zip"))
	if err != nil {
		t.Fatal(err)
	}
	got := readZipEntries(t, raw)
	if got["a.txt"] != "alpha" || got["b.txt"] != "beta" {
		t.Fatalf("unexpected archive contents: %+v", got)
	}

	// Duplicate returns ErrArchiveExists
	if _, err := m.CreateZipArchive("", "yedek-arsiv.zip", []string{"belgeler"}); !errors.Is(err, ErrArchiveExists) {
		t.Fatalf("expected ErrArchiveExists, got %v", err)
	}

	// Bad archive names rejected
	for _, badName := range []string{"", ".", "..", "a/b.zip", "a\\b.zip", "../x.zip", ".zip"} {
		if _, err := m.CreateZipArchive("", badName, []string{"belgeler"}); err == nil {
			t.Errorf("expected error for archive name %q", badName)
		}
	}
}

func TestWalkAndOpenShareSubFile(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	_ = os.WriteFile(secret, []byte("NO"), 0o600)

	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(root, "paylas", "ic"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "paylas", "ic", "dosya.txt"), []byte("EVET"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "disari.txt"), []byte("DIS"), 0o644)
	_ = os.Symlink(secret, filepath.Join(root, "paylas", "link.txt"))

	list, total, size, err := m.WalkShareEntries("paylas", 50)
	if err != nil {
		t.Fatalf("WalkShareEntries: %v", err)
	}
	if total != 1 || len(list) != 1 || list[0].Path != "ic/dosya.txt" || size != 4 {
		t.Fatalf("unexpected share listing: list=%+v total=%d size=%d", list, total, size)
	}

	f, fi, err := m.OpenShareSubFile("paylas", "ic/dosya.txt")
	if err != nil {
		t.Fatalf("OpenShareSubFile valid: %v", err)
	}
	b, _ := io.ReadAll(f)
	_ = f.Close()
	if string(b) != "EVET" || fi.Name() != "dosya.txt" {
		t.Fatalf("unexpected subfile content: %q name=%q", string(b), fi.Name())
	}

	for _, bad := range []string{"../disari.txt", "/disari.txt", "ic/../../disari.txt", "link.txt", "ic"} {
		if f, _, err := m.OpenShareSubFile("paylas", bad); err == nil {
			_ = f.Close()
			t.Errorf("expected OpenShareSubFile(%q) to fail", bad)
		}
	}
}
