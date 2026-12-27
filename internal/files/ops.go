package files

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	// MaxCopyFiles limits the number of files copied in a single Copy operation.
	MaxCopyFiles = 2000
	// MaxCopyBytes limits the total bytes copied in a single Copy operation (1 GiB).
	MaxCopyBytes int64 = 1 << 30
	// MaxExtractFiles limits the number of files extracted from a zip archive.
	MaxExtractFiles = 2000
	// MaxExtractBytes limits the total uncompressed bytes extracted from a zip archive (512 MiB).
	MaxExtractBytes int64 = 512 << 20
	// MaxExtractDirs limits the number of directory entries created or implied
	// by a zip archive, so dir-only archives cannot exhaust inodes.
	MaxExtractDirs = 5000
)

// Place represents an existing standard user folder detected inside FilesRoot.
type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Icon string `json:"icon"`
}

type copyStats struct {
	files int
	bytes int64
}

func splitCopyStemExt(name string) (stem, ext string) {
	ext = filepath.Ext(name)
	if ext == name {
		// Dotfile without secondary extension (e.g. ".gitignore").
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

func uniqueCopyName(dirFull, base string, isDir bool) string {
	cand := base
	if _, err := os.Lstat(filepath.Join(dirFull, cand)); errors.Is(err, os.ErrNotExist) {
		return cand
	}
	stem, ext := base, ""
	if !isDir {
		stem, ext = splitCopyStemExt(base)
	}
	cand = stem + " (kopya)" + ext
	if _, err := os.Lstat(filepath.Join(dirFull, cand)); errors.Is(err, os.ErrNotExist) {
		return cand
	}
	for i := 2; ; i++ {
		cand = fmt.Sprintf("%s (kopya %d)%s", stem, i, ext)
		if _, err := os.Lstat(filepath.Join(dirFull, cand)); errors.Is(err, os.ErrNotExist) {
			return cand
		}
	}
}

func parentRelOf(norm string) string {
	if idx := strings.LastIndex(norm, "/"); idx > 0 {
		return norm[:idx]
	}
	return ""
}

func isWithinOrEqual(dirNorm, targetNorm string) bool {
	return dirNorm == targetNorm || strings.HasPrefix(dirNorm, targetNorm+"/")
}

func entryFromInfo(name, norm string, fi os.FileInfo) Entry {
	isDir := fi.IsDir()
	ext := ""
	if !isDir {
		ext = strings.ToLower(filepath.Ext(name))
	}
	return Entry{
		Name:    name,
		Path:    norm,
		IsDir:   isDir,
		Size:    fi.Size(),
		ModTime: fi.ModTime().Unix(),
		Ext:     ext,
		Kind:    classify(isDir, ext),
	}
}

func (m *Manager) resolveExistingItem(rawRel string) (full, norm string, linfo os.FileInfo, err error) {
	if hasDotDotSegment(rawRel) {
		return "", "", nil, errors.New("geçersiz dosya yolu: üst dizin referansı yasak")
	}
	full, norm, err = m.Resolve(rawRel)
	if err != nil {
		return "", "", nil, err
	}
	if norm == "" {
		return "", "", nil, errors.New("kök dizin üzerinde bu işlem yapılamaz")
	}
	linfo, err = os.Lstat(full)
	if err != nil {
		return "", "", nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", "", nil, errors.New("sembolik bağlantılar üzerinde bu işlem yapılamaz")
	}
	if !linfo.IsDir() && !linfo.Mode().IsRegular() {
		return "", "", nil, errors.New("yalnızca normal dosya veya klasörler işlenebilir")
	}
	return full, norm, linfo, nil
}

func (m *Manager) resolveExistingDir(rawRel string) (full, norm string, err error) {
	if hasDotDotSegment(rawRel) {
		return "", "", errors.New("geçersiz hedef klasör yolu: üst dizin referansı yasak")
	}
	full, norm, err = m.Resolve(rawRel)
	if err != nil {
		return "", "", err
	}
	linfo, err := os.Lstat(full)
	if err != nil {
		return "", "", err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", "", errors.New("hedef klasör sembolik bağlantı olamaz")
	}
	if !linfo.IsDir() {
		return "", "", errors.New("hedef yol bir klasör değil")
	}
	return full, norm, nil
}

// Copy duplicates a file or directory from srcRel into dstDirRel.
// It blocks symlinks, self-copying into a descendant, and enforces file/byte safety limits.
// Name collisions in the destination produce unique names like "dosya (kopya).ext".
func (m *Manager) Copy(srcRel, dstDirRel string) (Entry, error) {
	srcFull, srcNorm, srcInfo, err := m.resolveExistingItem(srcRel)
	if err != nil {
		return Entry{}, err
	}
	dstDirFull, dstDirNorm, err := m.resolveExistingDir(dstDirRel)
	if err != nil {
		return Entry{}, err
	}
	if srcInfo.IsDir() && isWithinOrEqual(dstDirNorm, srcNorm) {
		return Entry{}, errors.New("klasör kendi içine kopyalanamaz")
	}

	base := path.Base(srcNorm)
	targetName := uniqueCopyName(dstDirFull, base, srcInfo.IsDir())
	targetRel := targetName
	if dstDirNorm != "" {
		targetRel = dstDirNorm + "/" + targetName
	}
	dstFull, dstNorm, err := m.Resolve(targetRel)
	if err != nil {
		return Entry{}, err
	}

	stats := &copyStats{}
	if err := copyPathTo(srcFull, dstFull, srcInfo, 0, stats, false); err != nil {
		_ = os.RemoveAll(dstFull)
		return Entry{}, err
	}
	fi, err := os.Stat(dstFull)
	if err != nil {
		ext := ""
		if !srcInfo.IsDir() {
			ext = strings.ToLower(filepath.Ext(targetName))
		}
		return Entry{
			Name:    targetName,
			Path:    dstNorm,
			IsDir:   srcInfo.IsDir(),
			Size:    stats.bytes,
			ModTime: time.Now().Unix(),
			Ext:     ext,
			Kind:    classify(srcInfo.IsDir(), ext),
		}, nil
	}
	return entryFromInfo(targetName, dstNorm, fi), nil
}

func copyPathTo(srcFull, dstFull string, srcInfo os.FileInfo, depth int, stats *copyStats, strict bool) error {
	if depth > MaxZipDepth {
		return fmt.Errorf("klasör derinlik sınırı (%d) aşıldı", MaxZipDepth)
	}
	if srcInfo.IsDir() {
		perm := srcInfo.Mode().Perm()
		if perm == 0 {
			perm = 0o755
		}
		// Keep the destination writable while children are created; restore
		// read-only/source permissions only after the tree is complete.
		if err := os.Mkdir(dstFull, perm|0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(srcFull)
		if err != nil {
			return err
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})
		for _, de := range entries {
			childSrc := filepath.Join(srcFull, de.Name())
			ci, err := os.Lstat(childSrc)
			if err != nil {
				return err
			}
			if ci.Mode()&os.ModeSymlink != 0 {
				if strict {
					return fmt.Errorf("taşınamayan sembolik bağlantı: %s", childSrc)
				}
				continue
			}
			if !ci.IsDir() && !ci.Mode().IsRegular() {
				if strict {
					return fmt.Errorf("taşınamayan özel öğe: %s", childSrc)
				}
				continue
			}
			childDst := filepath.Join(dstFull, de.Name())
			if err := copyPathTo(childSrc, childDst, ci, depth+1, stats, strict); err != nil {
				return err
			}
		}
		return os.Chmod(dstFull, perm)
	}
	return copyRegularFile(srcFull, dstFull, srcInfo, stats)
}

func copyRegularFile(srcFull, dstFull string, srcInfo os.FileInfo, stats *copyStats) error {
	stats.files++
	if stats.files > MaxCopyFiles {
		return fmt.Errorf("kopyalama dosya sayısı sınırı (%d) aşıldı", MaxCopyFiles)
	}
	remaining := MaxCopyBytes - stats.bytes
	if remaining < 0 || srcInfo.Size() > remaining {
		return errors.New("kopyalama boyut sınırı (1 GiB) aşıldı")
	}

	in, err := os.Open(srcFull)
	if err != nil {
		return err
	}
	defer in.Close()

	perm := srcInfo.Mode().Perm()
	if perm == 0 {
		perm = 0o644
	}
	out, err := os.OpenFile(dstFull, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	n, cpErr := io.Copy(out, io.LimitReader(in, remaining+1))
	closeErr := out.Close()
	if cpErr != nil {
		_ = os.Remove(dstFull)
		return cpErr
	}
	if closeErr != nil {
		_ = os.Remove(dstFull)
		return closeErr
	}
	if n > remaining {
		_ = os.Remove(dstFull)
		return errors.New("kopyalama boyut sınırı (1 GiB) aşıldı")
	}
	stats.bytes += n
	return nil
}

// Move moves a file or directory from srcRel into dstDirRel.
// It rejects moving a directory into itself, moving into the same parent, or name collisions.
// Falls back to Copy + RemoveAll when crossing filesystems (EXDEV).
func (m *Manager) Move(srcRel, dstDirRel string) (Entry, error) {
	srcFull, srcNorm, srcInfo, err := m.resolveExistingItem(srcRel)
	if err != nil {
		return Entry{}, err
	}
	_, dstDirNorm, err := m.resolveExistingDir(dstDirRel)
	if err != nil {
		return Entry{}, err
	}
	if srcInfo.IsDir() && isWithinOrEqual(dstDirNorm, srcNorm) {
		return Entry{}, errors.New("klasör kendi içine taşınamaz")
	}
	if parentRelOf(srcNorm) == dstDirNorm {
		return Entry{}, errors.New("öğe zaten hedef klasörde")
	}

	base := path.Base(srcNorm)
	targetRel := base
	if dstDirNorm != "" {
		targetRel = dstDirNorm + "/" + base
	}
	dstFull, dstNorm, err := m.Resolve(targetRel)
	if err != nil {
		return Entry{}, err
	}
	if _, err := os.Lstat(dstFull); err == nil {
		return Entry{}, errors.New("hedefte aynı isimde öğe var")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Entry{}, err
	}

	if err := os.Rename(srcFull, dstFull); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			return Entry{}, err
		}
		stats := &copyStats{}
		if cpErr := copyPathTo(srcFull, dstFull, srcInfo, 0, stats, true); cpErr != nil {
			_ = os.RemoveAll(dstFull)
			return Entry{}, cpErr
		}
		if rmErr := os.RemoveAll(srcFull); rmErr != nil {
			return Entry{}, rmErr
		}
	}

	fi, err := os.Stat(dstFull)
	if err != nil {
		return entryFromInfo(base, dstNorm, srcInfo), nil
	}
	return entryFromInfo(base, dstNorm, fi), nil
}

func isAbsWithinOrEqual(dirAbs, targetAbs string) bool {
	rel, err := filepath.Rel(targetAbs, dirAbs)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// CopyTo duplicates a file or directory from m into a directory managed by dst.
// Both paths are validated against their respective roots with symlink and traversal checks.
func (m *Manager) CopyTo(srcRel string, dst *Manager, dstDirRel string) (Entry, error) {
	if dst == nil {
		return Entry{}, errors.New("hedef dosya yöneticisi başlatılamadı")
	}
	srcFull, srcNorm, srcInfo, err := m.resolveExistingItem(srcRel)
	if err != nil {
		return Entry{}, err
	}
	dstDirFull, dstDirNorm, err := dst.resolveExistingDir(dstDirRel)
	if err != nil {
		return Entry{}, err
	}
	if srcInfo.IsDir() && isAbsWithinOrEqual(dstDirFull, srcFull) {
		return Entry{}, errors.New("klasör kendi içine kopyalanamaz")
	}

	base := path.Base(srcNorm)
	targetName := uniqueCopyName(dstDirFull, base, srcInfo.IsDir())
	targetRel := targetName
	if dstDirNorm != "" {
		targetRel = dstDirNorm + "/" + targetName
	}
	dstFull, dstNorm, err := dst.Resolve(targetRel)
	if err != nil {
		return Entry{}, err
	}

	stats := &copyStats{}
	if err := copyPathTo(srcFull, dstFull, srcInfo, 0, stats, false); err != nil {
		_ = os.RemoveAll(dstFull)
		return Entry{}, err
	}
	fi, err := os.Stat(dstFull)
	if err != nil {
		ext := ""
		if !srcInfo.IsDir() {
			ext = strings.ToLower(filepath.Ext(targetName))
		}
		return Entry{
			Name:    targetName,
			Path:    dstNorm,
			IsDir:   srcInfo.IsDir(),
			Size:    stats.bytes,
			ModTime: time.Now().Unix(),
			Ext:     ext,
			Kind:    classify(srcInfo.IsDir(), ext),
		}, nil
	}
	return entryFromInfo(targetName, dstNorm, fi), nil
}

// MoveTo moves a file or directory from m into a directory managed by dst.
// Both paths are validated against their respective roots; falls back to copy+remove across filesystems.
func (m *Manager) MoveTo(srcRel string, dst *Manager, dstDirRel string) (Entry, error) {
	if dst == nil {
		return Entry{}, errors.New("hedef dosya yöneticisi başlatılamadı")
	}
	srcFull, srcNorm, srcInfo, err := m.resolveExistingItem(srcRel)
	if err != nil {
		return Entry{}, err
	}
	dstDirFull, dstDirNorm, err := dst.resolveExistingDir(dstDirRel)
	if err != nil {
		return Entry{}, err
	}
	if srcInfo.IsDir() && isAbsWithinOrEqual(dstDirFull, srcFull) {
		return Entry{}, errors.New("klasör kendi içine taşınamaz")
	}
	if filepath.Clean(filepath.Dir(srcFull)) == filepath.Clean(dstDirFull) {
		return Entry{}, errors.New("öğe zaten hedef klasörde")
	}

	base := path.Base(srcNorm)
	targetRel := base
	if dstDirNorm != "" {
		targetRel = dstDirNorm + "/" + base
	}
	dstFull, dstNorm, err := dst.Resolve(targetRel)
	if err != nil {
		return Entry{}, err
	}
	if _, err := os.Lstat(dstFull); err == nil {
		return Entry{}, errors.New("hedefte aynı isimde öğe var")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Entry{}, err
	}

	if err := os.Rename(srcFull, dstFull); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			return Entry{}, err
		}
		stats := &copyStats{}
		if cpErr := copyPathTo(srcFull, dstFull, srcInfo, 0, stats, true); cpErr != nil {
			_ = os.RemoveAll(dstFull)
			return Entry{}, cpErr
		}
		if rmErr := os.RemoveAll(srcFull); rmErr != nil {
			return Entry{}, rmErr
		}
	}

	fi, err := os.Stat(dstFull)
	if err != nil {
		return entryFromInfo(base, dstNorm, srcInfo), nil
	}
	return entryFromInfo(base, dstNorm, fi), nil
}

func validateZipSlipName(raw string) (string, error) {
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("güvenlik: arşiv girdi adında geçersiz karakter var")
	}
	norm := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		return "", errors.New("güvenlik: arşivde mutlak yol tespit edildi")
	}
	// Reject Windows drive-prefixed paths like "C:/foo".
	if len(norm) >= 2 && norm[1] == ':' && ((norm[0] >= 'a' && norm[0] <= 'z') || (norm[0] >= 'A' && norm[0] <= 'Z')) {
		return "", errors.New("güvenlik: arşivde mutlak yol tespit edildi")
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", errors.New("güvenlik: arşivde üst dizin referansı (zip-slip) tespit edildi")
		}
	}
	clean := filepath.Clean(filepath.FromSlash(norm))
	if clean == "." || clean == "" {
		return "", nil
	}
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("güvenlik: arşivde geçersiz hedef yol tespit edildi")
	}
	return clean, nil
}

func ensureInsideDir(rootDir, target string) error {
	rel, err := filepath.Rel(rootDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return errors.New("güvenlik: arşiv hedef dizin dışına çıkmaya çalıştı")
	}
	return nil
}

func ensureNoSymlinkEscape(realRoot, target string) error {
	if err := ensureInsideDir(realRoot, target); err != nil {
		return err
	}
	check := target
	for {
		if resolved, err := filepath.EvalSymlinks(check); err == nil {
			return ensureInsideDir(realRoot, resolved)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(check)
		if parent == check {
			return errors.New("güvenlik: hedef dizin doğrulanamadı")
		}
		check = parent
	}
}

// ExtractZip extracts a .zip archive inside FilesRoot into dstDirRel using Go stdlib archive/zip.
// Enforces strict Zip-Slip protection, skips symlinks, and caps total files (2000) and size (512 MiB).
func (m *Manager) ExtractZip(zipRel, dstDirRel string) (int, error) {
	zipFull, _, zipInfo, err := m.resolveExistingItem(zipRel)
	if err != nil {
		return 0, err
	}
	if zipInfo.IsDir() || !zipInfo.Mode().IsRegular() {
		return 0, errors.New("seçili öğe çıkarılabilir bir arşiv dosyası değil")
	}
	if hasDotDotSegment(dstDirRel) {
		return 0, errors.New("geçersiz hedef klasör yolu: üst dizin referansı yasak")
	}
	dstDirFull, _, err := m.Resolve(dstDirRel)
	if err != nil {
		return 0, err
	}
	if li, lerr := os.Lstat(dstDirFull); lerr == nil {
		if li.Mode()&os.ModeSymlink != 0 {
			return 0, errors.New("hedef klasör sembolik bağlantı olamaz")
		}
		if !li.IsDir() {
			return 0, errors.New("hedef yol bir klasör değil")
		}
	} else if errors.Is(lerr, os.ErrNotExist) {
		if err := os.MkdirAll(dstDirFull, 0o755); err != nil {
			return 0, err
		}
	} else {
		return 0, lerr
	}
	realDstDir, err := filepath.EvalSymlinks(dstDirFull)
	if err != nil {
		return 0, err
	}
	if err := ensureInsideDir(m.root, realDstDir); err != nil {
		return 0, err
	}

	zr, err := zip.OpenReader(zipFull)
	if err != nil {
		return 0, fmt.Errorf("zip arşivi açılamadı: %w", err)
	}
	defer zr.Close()

	var (
		extracted  int
		dirCount   int
		totalBytes int64
	)
	// countNewDirs returns how many directories MkdirAll(dir) would create.
	countNewDirs := func(dir string) int {
		n := 0
		for p := dir; p != "" && p != string(os.PathSeparator) && p != realDstDir; p = filepath.Dir(p) {
			if _, err := os.Lstat(p); err == nil {
				break
			}
			n++
			if filepath.Dir(p) == p {
				break
			}
		}
		return n
	}
	for _, f := range zr.File {
		// Strictly skip symlinks.
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		cleanRel, err := validateZipSlipName(f.Name)
		if err != nil {
			return extracted, err
		}
		if cleanRel == "" {
			continue
		}
		target := filepath.Join(realDstDir, cleanRel)
		if err := ensureNoSymlinkEscape(realDstDir, target); err != nil {
			return extracted, err
		}
		if f.FileInfo().IsDir() {
			newDirs := countNewDirs(target)
			if newDirs == 0 {
				newDirs = 1
			}
			if dirCount+newDirs > MaxExtractDirs {
				return extracted, fmt.Errorf("arşiv klasörü sayısı sınırı (%d) aşıldı", MaxExtractDirs)
			}
			if err := os.MkdirAll(target, 0o755); err != nil {
				return extracted, err
			}
			dirCount += newDirs
			continue
		}
		// Skip non-regular entries (FIFOs, devices, sockets).
		mode := f.Mode()
		if mode&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice|fs.ModeIrregular) != 0 {
			continue
		}
		if extracted >= MaxExtractFiles {
			return extracted, fmt.Errorf("arşiv dosya sayısı sınırı (%d) aşıldı", MaxExtractFiles)
		}
		remaining := MaxExtractBytes - totalBytes
		if remaining < 0 {
			return extracted, errors.New("arşiv açılmış boyut sınırı (512 MiB) aşıldı")
		}

		parentDir := filepath.Dir(target)
		if newDirs := countNewDirs(parentDir); newDirs > 0 {
			if dirCount+newDirs > MaxExtractDirs {
				return extracted, fmt.Errorf("arşiv klasörü sayısı sınırı (%d) aşıldı", MaxExtractDirs)
			}
			if err := os.MkdirAll(parentDir, 0o755); err != nil {
				return extracted, err
			}
			dirCount += newDirs
		}
		if err := ensureNoSymlinkEscape(realDstDir, target); err != nil {
			return extracted, err
		}
		if _, lerr := os.Lstat(target); lerr == nil {
			// Never overwrite existing files or follow symlinks during extract.
			continue
		}

		rc, err := f.Open()
		if err != nil {
			return extracted, err
		}
		perm := mode.Perm() & 0o755
		if perm == 0 {
			perm = 0o644
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
		if err != nil {
			_ = rc.Close()
			return extracted, err
		}
		n, cpErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		closeOutErr := out.Close()
		_ = rc.Close()
		if cpErr != nil {
			_ = os.Remove(target)
			return extracted, cpErr
		}
		if closeOutErr != nil {
			_ = os.Remove(target)
			return extracted, closeOutErr
		}
		if n > remaining {
			_ = os.Remove(target)
			return extracted, errors.New("arşiv açılmış boyut sınırı (512 MiB) aşıldı")
		}
		totalBytes += n
		extracted++
	}
	return extracted, nil
}

var quickPlaceCandidates = []struct {
	name string
	icon string
}{
	{"Masaüstü", "monitor"},
	{"Desktop", "monitor"},
	{"Belgeler", "file"},
	{"Documents", "file"},
	{"İndirilenler", "download"},
	{"Downloads", "download"},
	{"Resimler", "image"},
	{"Pictures", "image"},
	{"Videolar", "play"},
	{"Videos", "play"},
	{"Müzik", "music"},
	{"Music", "music"},
	{"Projeler", "folder"},
	{"Projects", "folder"},
}

// QuickPlaces returns standard user directories that actually exist directly inside FilesRoot.
func (m *Manager) QuickPlaces() []Place {
	places := []Place{}
	for _, cand := range quickPlaceCandidates {
		full := filepath.Join(m.root, cand.name)
		li, err := os.Lstat(full)
		if err != nil || li.Mode()&os.ModeSymlink != 0 || !li.IsDir() {
			continue
		}
		places = append(places, Place{
			Name: cand.name,
			Path: cand.name,
			Icon: cand.icon,
		})
	}
	return places
}
