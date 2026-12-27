package files

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SearchHit is one file or folder matched by quick search.
type SearchHit struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size,omitempty"`
}

const (
	searchMaxDepth = 6
	searchBudget   = 1500 * time.Millisecond
)

// searchSkipDirs keeps quick search fast in large dependency trees.
var searchSkipDirs = map[string]bool{
	"node_modules": true,
	"vendor":       true,
}

// Search walks the given start folders (relative to the manager root) and
// returns entries whose name contains query, case-insensitively. Hidden
// entries and dependency folders are skipped, symlinks are not followed, and
// the walk stops at searchMaxDepth, the time budget or max hits.
func (m *Manager) Search(starts []string, query string, max int) []SearchHit {
	return m.SearchSkip(starts, query, max, nil)
}

// SearchSkip is Search with a predicate reporting whether a root-relative
// forward-slash path should be excluded. Excluded directories are pruned
// immediately with filepath.SkipDir, and excluded files never count toward max.
func (m *Manager) SearchSkip(starts []string, query string, max int, skip func(rel string) bool) []SearchHit {
	q := strings.ToLower(strings.TrimSpace(query))
	if len([]rune(q)) < 2 || max <= 0 {
		return []SearchHit{}
	}
	out := []SearchHit{}
	deadline := time.Now().Add(searchBudget)
	for _, start := range starts {
		full, _, err := m.Resolve(start)
		if err != nil {
			continue
		}
		info, serr := os.Stat(full)
		if serr != nil || !info.IsDir() {
			continue
		}
		if skip != nil {
			if startRel, rerr := filepath.Rel(m.root, full); rerr == nil {
				if startRel == "." {
					startRel = ""
				}
				if skip(filepath.ToSlash(startRel)) {
					continue
				}
			}
		}
		_ = filepath.WalkDir(full, func(path string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if path != full && (time.Now().After(deadline) || len(out) >= max) {
				return fs.SkipAll
			}
			if path == full {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if strings.HasPrefix(name, ".") || searchSkipDirs[name] {
					return filepath.SkipDir
				}
				if pathDepth(full, path) > searchMaxDepth {
					return filepath.SkipDir
				}
			} else if strings.HasPrefix(name, ".") {
				return nil
			}
			rel, rerr := filepath.Rel(m.root, path)
			if rerr != nil {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			if skip != nil && skip(relSlash) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.Contains(strings.ToLower(name), q) {
				return nil
			}
			hit := SearchHit{Path: relSlash, Name: name, IsDir: d.IsDir()}
			if fi, ierr := d.Info(); ierr == nil {
				hit.Size = fi.Size()
			}
			out = append(out, hit)
			return nil
		})
		if len(out) >= max || time.Now().After(deadline) {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		li, lj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if li != lj {
			return li < lj
		}
		return out[i].Path < out[j].Path
	})
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func pathDepth(base, path string) int {
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." {
		return 0
	}
	return strings.Count(rel, string(os.PathSeparator))
}
