package files

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func searchTestManager(t *testing.T) *Manager {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Aile/Ömer/foto.jpg", "x")
	write("Aile/Pelin/foto-2.jpg", "x")
	write("Müzik/foto-listesi.txt", "x")
	write(".gizli/foto-gizli.txt", "x")
	write("node_modules/pkg/foto-paket.txt", "x")
	write("Aile/Ömer/derin/1/2/3/4/5/6/foto-derin.jpg", "x")
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func hitPaths(hits []SearchHit) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.Path)
	}
	sort.Strings(out)
	return out
}

func TestSearchFindsNestedAndSkipsNoise(t *testing.T) {
	m := searchTestManager(t)
	got := hitPaths(m.Search([]string{"."}, "FOTO", 50))
	want := []string{"Aile/Pelin/foto-2.jpg", "Aile/Ömer/foto.jpg", "Müzik/foto-listesi.txt"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("search hits = %v, want %v", got, want)
	}
	if hits := m.Search([]string{"."}, "f", 50); len(hits) != 0 {
		t.Fatalf("one-letter query should return nothing, got %v", hitPaths(hits))
	}
	if hits := m.Search([]string{"."}, "foto", 1); len(hits) != 1 {
		t.Fatalf("max limit ignored: %v", hitPaths(hits))
	}
}

func TestSearchHonoursStartFolders(t *testing.T) {
	m := searchTestManager(t)
	got := hitPaths(m.Search([]string{"Aile/Pelin"}, "foto", 50))
	if len(got) != 1 || got[0] != "Aile/Pelin/foto-2.jpg" {
		t.Fatalf("start folder filter failed: %v", got)
	}
	// Alt klasör adı da eşleşir (dizin sonucu).
	hits := m.Search([]string{"."}, "ömer", 50)
	if len(hits) != 1 || !hits[0].IsDir || hits[0].Path != "Aile/Ömer" {
		t.Fatalf("directory hit failed: %+v", hits)
	}
}

func TestSearchSkipPrunesDirsAndDoesNotConsumeMax(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Put many matching files in an alphabetically earlier excluded directory so
	// a post-filter would have exhausted max=2 before reaching allowed files.
	write("A-Gizli/doc-1.txt")
	write("A-Gizli/doc-2.txt")
	write("A-Gizli/doc-3.txt")
	write("A-Gizli/sub/doc-4.txt")
	write("Z-Acik/doc-ok-1.txt")
	write("Z-Acik/doc-ok-2.txt")

	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	visitedInsideExcluded := false
	hits := m.SearchSkip([]string{"."}, "doc", 2, func(rel string) bool {
		if strings.HasPrefix(rel, "A-Gizli/") {
			visitedInsideExcluded = true
		}
		return rel == "A-Gizli" || strings.HasPrefix(rel, "A-Gizli/")
	})
	if visitedInsideExcluded {
		t.Fatal("SearchSkip descended into excluded directory instead of returning filepath.SkipDir")
	}
	got := hitPaths(hits)
	want := []string{"Z-Acik/doc-ok-1.txt", "Z-Acik/doc-ok-2.txt"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("SearchSkip hits = %v, want %v", got, want)
	}
}
