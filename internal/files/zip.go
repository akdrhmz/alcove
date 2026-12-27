package files

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// MaxZipFiles limits the number of files included in a single zip archive/stream.
	MaxZipFiles = 2000
	// MaxZipBytes limits the total uncompressed bytes written into a single zip archive/stream (1 GiB).
	MaxZipBytes int64 = 1 << 30
	// MaxZipDepth limits directory recursion depth during zip creation and folder share listing.
	MaxZipDepth = 16
)

// ErrArchiveExists is returned by CreateZipArchive when the target archive file already exists.
var ErrArchiveExists = errors.New("bu isimde bir dosya zaten var")

type zipStats struct {
	files int
	dirs  int
	bytes int64
}

func hasDotDotSegment(raw string) bool {
	if strings.ContainsRune(raw, 0) {
		return true
	}
	norm := strings.ReplaceAll(raw, "\\", "/")
	for _, part := range strings.Split(norm, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

func cleanZipEntryName(raw string, isDir bool) (string, bool) {
	s := strings.ReplaceAll(raw, "\\", "/")
	s = strings.TrimLeft(s, "/")
	if s == "" {
		return "", false
	}
	c := path.Clean(s)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") || strings.HasPrefix(c, "/") {
		return "", false
	}
	if isDir {
		return c + "/", true
	}
	return c, true
}

func uniqueZipName(used map[string]bool, name string, isDir bool) string {
	if !used[name] {
		used[name] = true
		return name
	}
	if isDir {
		base := strings.TrimSuffix(name, "/")
		for i := 2; ; i++ {
			cand := fmt.Sprintf("%s (%d)/", base, i)
			if !used[cand] {
				used[cand] = true
				return cand
			}
		}
	}
	dir := path.Dir(name)
	base := path.Base(name)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 2; ; i++ {
		candBase := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		cand := candBase
		if dir != "." {
			cand = dir + "/" + candBase
		}
		if !used[cand] {
			used[cand] = true
			return cand
		}
	}
}

func shouldStoreUncompressed(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".zip", ".gz", ".xz", ".zst", ".bz2", ".7z", ".rar",
		".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif",
		".mp4", ".mkv", ".webm", ".mov", ".mp3", ".m4a", ".ogg", ".flac":
		return true
	default:
		return false
	}
}

func (m *Manager) resolveZipRootItem(rawRel string) (full, norm string, linfo os.FileInfo, err error) {
	trimmed := strings.TrimSpace(rawRel)
	if trimmed == "" {
		return "", "", nil, errors.New("geçersiz dosya yolu")
	}
	if hasDotDotSegment(trimmed) {
		return "", "", nil, errors.New("geçersiz dosya yolu: üst dizin referansı yasak")
	}
	full, norm, err = m.Resolve(trimmed)
	if err != nil {
		return "", "", nil, err
	}
	if norm == "" {
		return "", "", nil, errors.New("kök dizin doğrudan arşivlenemez")
	}
	linfo, err = os.Lstat(full)
	if err != nil {
		return "", "", nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", "", nil, errors.New("sembolik bağlantılar arşivlenemez")
	}
	if !linfo.IsDir() && !linfo.Mode().IsRegular() {
		return "", "", nil, errors.New("yalnızca normal dosya veya klasörler arşivlenebilir")
	}
	return full, norm, linfo, nil
}

// ValidateZipPaths checks that all requested relative paths are safe, exist inside root,
// and are not symlinks or root itself. Call this before writing HTTP zip response headers.
func (m *Manager) ValidateZipPaths(relPaths []string) error {
	if len(relPaths) == 0 {
		return errors.New("arşivlemek için en az bir dosya veya klasör seçin")
	}
	if len(relPaths) > MaxZipFiles {
		return fmt.Errorf("arşiv dosya sayısı sınırı (%d) aşıldı", MaxZipFiles)
	}
	for _, raw := range relPaths {
		if _, _, _, err := m.resolveZipRootItem(raw); err != nil {
			return err
		}
	}
	return nil
}

// StreamZip streams one or more relative files/directories directly to w as a ZIP archive
// without creating any temporary files on disk. Symlinks are strictly skipped.
func (m *Manager) StreamZip(w io.Writer, relPaths []string) error {
	return m.streamZipTo(w, relPaths, nil)
}

// StreamZipSkip is StreamZip with a filter: any entry whose absolute path
// makes skip return true is left out of the archive.
func (m *Manager) StreamZipSkip(w io.Writer, relPaths []string, skip func(full string) bool) error {
	return m.streamZipTo(w, relPaths, skip)
}

func (m *Manager) streamZipTo(w io.Writer, relPaths []string, skip func(full string) bool) error {
	if len(relPaths) == 0 {
		return errors.New("arşivlemek için en az bir dosya veya klasör seçin")
	}
	type resolvedItem struct {
		full  string
		norm  string
		linfo os.FileInfo
	}
	items := make([]resolvedItem, 0, len(relPaths))
	for _, raw := range relPaths {
		full, norm, linfo, err := m.resolveZipRootItem(raw)
		if err != nil {
			return err
		}
		items = append(items, resolvedItem{full: full, norm: norm, linfo: linfo})
	}

	zw := zip.NewWriter(w)
	used := make(map[string]bool)
	stats := &zipStats{}
	singleDir := len(items) == 1 && items[0].linfo.IsDir()

	for _, it := range items {
		if skip != nil && skip(it.full) {
			continue
		}
		if it.linfo.IsDir() {
			prefix := ""
			if !singleDir {
				stats.dirs++
				if stats.dirs > MaxExtractDirs {
					_ = zw.Close()
					return fmt.Errorf("arşiv klasörü sayısı sınırı (%d) aşıldı", MaxExtractDirs)
				}
				prefix = uniqueZipName(used, path.Base(it.norm)+"/", true)
				hdr := &zip.FileHeader{
					Name:     prefix,
					Method:   zip.Store,
					Modified: it.linfo.ModTime(),
				}
				if _, err := zw.CreateHeader(hdr); err != nil {
					_ = zw.Close()
					return err
				}
			}
			if err := m.walkAddZip(zw, it.full, strings.TrimSuffix(prefix, "/"), 0, used, stats, skip); err != nil {
				_ = zw.Close()
				return err
			}
		} else {
			baseName, ok := cleanZipEntryName(path.Base(it.norm), false)
			if !ok {
				continue
			}
			entryName := uniqueZipName(used, baseName, false)
			if err := addRegularFileToZip(zw, it.full, entryName, it.linfo, stats); err != nil {
				_ = zw.Close()
				return err
			}
		}
	}

	return zw.Close()
}

func (m *Manager) walkAddZip(zw *zip.Writer, dirFull, zipPrefix string, depth int, used map[string]bool, stats *zipStats, skip func(full string) bool) error {
	if depth > MaxZipDepth {
		return fmt.Errorf("klasör derinlik sınırı (%d) aşıldı", MaxZipDepth)
	}
	dirEntries, err := os.ReadDir(dirFull)
	if err != nil {
		return err
	}
	sort.Slice(dirEntries, func(i, j int) bool {
		return dirEntries[i].Name() < dirEntries[j].Name()
	})
	for _, de := range dirEntries {
		childName := de.Name()
		childFull := filepath.Join(dirFull, childName)
		if skip != nil && skip(childFull) {
			continue
		}
		linfo, err := os.Lstat(childFull)
		if err != nil {
			continue
		}
		// Never follow or archive symlinks.
		if linfo.Mode()&os.ModeSymlink != 0 {
			continue
		}
		relEntry := childName
		if zipPrefix != "" {
			relEntry = zipPrefix + "/" + childName
		}
		if linfo.IsDir() {
			if depth+1 > MaxZipDepth {
				return fmt.Errorf("klasör derinlik sınırı (%d) aşıldı", MaxZipDepth)
			}
			stats.dirs++
			if stats.dirs > MaxExtractDirs {
				return fmt.Errorf("arşiv klasörü sayısı sınırı (%d) aşıldı", MaxExtractDirs)
			}
			cleanDir, ok := cleanZipEntryName(relEntry, true)
			if !ok {
				continue
			}
			uniqueDir := uniqueZipName(used, cleanDir, true)
			hdr := &zip.FileHeader{
				Name:     uniqueDir,
				Method:   zip.Store,
				Modified: linfo.ModTime(),
			}
			if _, err := zw.CreateHeader(hdr); err != nil {
				return err
			}
			if err := m.walkAddZip(zw, childFull, strings.TrimSuffix(uniqueDir, "/"), depth+1, used, stats, skip); err != nil {
				return err
			}
			continue
		}
		if !linfo.Mode().IsRegular() {
			continue
		}
		cleanFile, ok := cleanZipEntryName(relEntry, false)
		if !ok {
			continue
		}
		entryName := uniqueZipName(used, cleanFile, false)
		if err := addRegularFileToZip(zw, childFull, entryName, linfo, stats); err != nil {
			return err
		}
	}
	return nil
}

func addRegularFileToZip(zw *zip.Writer, fullPath, entryName string, info os.FileInfo, stats *zipStats) error {
	stats.files++
	if stats.files > MaxZipFiles {
		return fmt.Errorf("arşiv dosya sayısı sınırı (%d) aşıldı", MaxZipFiles)
	}
	remaining := MaxZipBytes - stats.bytes
	if remaining < 0 || info.Size() > remaining {
		return errors.New("arşiv boyut sınırı (1 GiB) aşıldı")
	}

	f, err := os.Open(fullPath)
	if err != nil {
		return err
	}
	defer f.Close()

	method := zip.Deflate
	if shouldStoreUncompressed(entryName) {
		method = zip.Store
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = entryName
	hdr.Method = method
	hdr.Modified = info.ModTime()

	dst, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	n, err := io.Copy(dst, io.LimitReader(f, remaining+1))
	if err != nil {
		return err
	}
	if n > remaining {
		return errors.New("arşiv boyut sınırı (1 GiB) aşıldı")
	}
	stats.bytes += n
	return nil
}

// SanitizeZipFilename validates a user-supplied archive filename and ensures it ends with .zip.
func SanitizeZipFilename(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("arşiv adı zorunlu")
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) || name == "." || name == ".." || strings.Contains(name, "..") {
		return "", errors.New("geçersiz arşiv adı")
	}
	if !strings.HasSuffix(strings.ToLower(name), ".zip") {
		name += ".zip"
	}
	if strings.EqualFold(name, ".zip") {
		return "", errors.New("geçersiz arşiv adı")
	}
	return name, nil
}

// CreateZipArchive creates a .zip archive atomically inside destDirRel from relPaths.
// It writes to a temporary file first and renames it into place on success.
func (m *Manager) CreateZipArchive(destDirRel, archiveName string, relPaths []string) (Entry, error) {
	if hasDotDotSegment(destDirRel) {
		return Entry{}, errors.New("geçersiz hedef klasör yolu")
	}
	cleanName, err := SanitizeZipFilename(archiveName)
	if err != nil {
		return Entry{}, err
	}
	destFull, destNorm, err := m.Resolve(destDirRel)
	if err != nil {
		return Entry{}, err
	}
	destInfo, err := os.Stat(destFull)
	if err != nil {
		return Entry{}, err
	}
	if !destInfo.IsDir() {
		return Entry{}, errors.New("hedef yol bir klasör değil")
	}
	if err := m.ValidateZipPaths(relPaths); err != nil {
		return Entry{}, err
	}

	targetRel := cleanName
	if destNorm != "" {
		targetRel = destNorm + "/" + cleanName
	}
	targetFull, targetNorm, err := m.Resolve(targetRel)
	if err != nil {
		return Entry{}, err
	}
	if _, err := os.Lstat(targetFull); err == nil {
		return Entry{}, ErrArchiveExists
	}

	tmpFile, err := os.CreateTemp(destFull, ".alcove-zip-*.tmp")
	if err != nil {
		return Entry{}, err
	}
	tmpPath := tmpFile.Name()
	cleanup := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}

	if err := m.streamZipTo(tmpFile, relPaths, func(full string) bool {
		return filepath.Clean(full) == filepath.Clean(tmpPath)
	}); err != nil {
		cleanup()
		return Entry{}, err
	}
	if err := tmpFile.Sync(); err != nil {
		cleanup()
		return Entry{}, err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return Entry{}, err
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		_ = os.Remove(tmpPath)
		return Entry{}, err
	}
	if _, err := os.Lstat(targetFull); err == nil {
		_ = os.Remove(tmpPath)
		return Entry{}, ErrArchiveExists
	}
	if err := os.Rename(tmpPath, targetFull); err != nil {
		_ = os.Remove(tmpPath)
		return Entry{}, err
	}
	fi, err := os.Stat(targetFull)
	if err != nil {
		return Entry{
			Name:    cleanName,
			Path:    targetNorm,
			IsDir:   false,
			ModTime: time.Now().Unix(),
			Ext:     ".zip",
			Kind:    "archive",
		}, nil
	}
	return Entry{
		Name:    cleanName,
		Path:    targetNorm,
		IsDir:   false,
		Size:    fi.Size(),
		ModTime: fi.ModTime().Unix(),
		Ext:     ".zip",
		Kind:    "archive",
	}, nil
}

// WalkShareEntries collects regular files inside a shared folder (skipping symlinks).
// It returns up to maxItems display entries along with total file count and total size.
func (m *Manager) WalkShareEntries(folderRel string, maxItems int) ([]Entry, int, int64, error) {
	return m.WalkShareEntriesSkip(folderRel, maxItems, nil)
}

// WalkShareEntriesSkip is WalkShareEntries with a filter: an entry whose
// absolute path makes skip return true is omitted from the listing and totals.
func (m *Manager) WalkShareEntriesSkip(folderRel string, maxItems int, skip func(full string) bool) ([]Entry, int, int64, error) {
	if hasDotDotSegment(folderRel) {
		return nil, 0, 0, errors.New("geçersiz klasör yolu")
	}
	full, norm, err := m.Resolve(folderRel)
	if err != nil || norm == "" {
		return nil, 0, 0, errors.New("geçersiz klasör yolu")
	}
	linfo, err := os.Lstat(full)
	if err != nil {
		return nil, 0, 0, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.IsDir() {
		return nil, 0, 0, errors.New("paylaşılan yol bir klasör değil")
	}

	var (
		entries    []Entry
		totalFiles int
		totalSize  int64
	)
	var walk func(dirFull, relPrefix string, depth int) error
	walk = func(dirFull, relPrefix string, depth int) error {
		if depth > MaxZipDepth {
			return nil
		}
		dirEntries, err := os.ReadDir(dirFull)
		if err != nil {
			return nil
		}
		sort.Slice(dirEntries, func(i, j int) bool {
			if dirEntries[i].IsDir() != dirEntries[j].IsDir() {
				return dirEntries[i].IsDir()
			}
			return strings.ToLower(dirEntries[i].Name()) < strings.ToLower(dirEntries[j].Name())
		})
		for _, de := range dirEntries {
			if totalFiles >= MaxZipFiles {
				return nil
			}
			childFull := filepath.Join(dirFull, de.Name())
			if skip != nil && skip(childFull) {
				continue
			}
			ci, err := os.Lstat(childFull)
			if err != nil || ci.Mode()&os.ModeSymlink != 0 {
				continue
			}
			rel := de.Name()
			if relPrefix != "" {
				rel = relPrefix + "/" + de.Name()
			}
			if ci.IsDir() {
				_ = walk(childFull, rel, depth+1)
				continue
			}
			if !ci.Mode().IsRegular() {
				continue
			}
			totalFiles++
			totalSize += ci.Size()
			if maxItems > 0 && len(entries) < maxItems {
				ext := strings.ToLower(filepath.Ext(de.Name()))
				entries = append(entries, Entry{
					Name:    rel,
					Path:    rel,
					IsDir:   false,
					Size:    ci.Size(),
					ModTime: ci.ModTime().Unix(),
					Ext:     ext,
					Kind:    classify(false, ext),
				})
			}
		}
		return nil
	}
	_ = walk(full, "", 0)
	return entries, totalFiles, totalSize, nil
}

// OpenShareSubFile safely opens a single regular file located strictly inside folderRel.
// It blocks traversal, symlinks, and files outside folderRel.
func (m *Manager) OpenShareSubFile(folderRel, subRel string) (*os.File, os.FileInfo, error) {
	if hasDotDotSegment(folderRel) || hasDotDotSegment(subRel) {
		return nil, nil, errors.New("geçersiz dosya yolu")
	}
	if strings.Contains(subRel, "\\") || strings.HasPrefix(subRel, "/") {
		return nil, nil, errors.New("geçersiz dosya yolu")
	}
	cleanSub, ok := cleanZipEntryName(subRel, false)
	if !ok {
		return nil, nil, errors.New("geçersiz dosya yolu")
	}
	_, folderNorm, err := m.Resolve(folderRel)
	if err != nil || folderNorm == "" {
		return nil, nil, errors.New("geçersiz klasör yolu")
	}
	targetFull, targetNorm, err := m.Resolve(folderNorm + "/" + cleanSub)
	if err != nil {
		return nil, nil, err
	}
	if !strings.HasPrefix(targetNorm, folderNorm+"/") {
		return nil, nil, errors.New("paylaşılan klasör dışına erişim engellendi")
	}
	// Resolve symlinks in the folder and the target and require the final
	// real target to stay inside the real shared folder: an intermediate
	// directory symlink inside the share must not escape it.
	folderFull, _, err := m.Resolve(folderNorm)
	if err != nil {
		return nil, nil, errors.New("geçersiz klasör yolu")
	}
	realFolder, err := filepath.EvalSymlinks(folderFull)
	if err != nil {
		return nil, nil, err
	}
	realTarget, err := filepath.EvalSymlinks(targetFull)
	if err != nil {
		return nil, nil, err
	}
	if relReal, rerr := filepath.Rel(realFolder, realTarget); rerr != nil ||
		relReal == ".." || strings.HasPrefix(relReal, ".."+string(os.PathSeparator)) {
		return nil, nil, errors.New("paylaşılan klasör dışına erişim engellendi")
	}
	linfo, err := os.Lstat(targetFull)
	if err != nil {
		return nil, nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, nil, errors.New("bu dosya indirilemez")
	}
	f, err := os.Open(targetFull)
	if err != nil {
		return nil, nil, err
	}
	return f, linfo, nil
}
