package files

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const MaxPreviewBytes = 512 << 10 // 512 KB

type Entry struct {
	Name    string `json:"name"`
	Path    string `json:"path"` // relative to root, forward slashes
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
	Ext     string `json:"ext,omitempty"`
	Kind    string `json:"kind"` // dir | image | text | pdf | doc | sheet | video | audio | archive | file
}

type Listing struct {
	Root      string  `json:"root"`
	Path      string  `json:"path"`
	Parent    string  `json:"parent"`
	Entries   []Entry `json:"entries"`
	DiskTotal uint64  `json:"disk_total"`
	DiskFree  uint64  `json:"disk_free"`
}

type Manager struct {
	root string
}

func NewManager(root string) (*Manager, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = filepath.Clean(root)
	}
	return &Manager{root: realRoot}, nil
}

func (m *Manager) Root() string { return m.root }

// Resolve maps a user-supplied relative path safely inside m.root.
func (m *Manager) Resolve(rel string) (string, string, error) {
	cleaned := filepath.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))
	trimmed := strings.TrimPrefix(cleaned, "/")
	full := filepath.Join(m.root, filepath.FromSlash(trimmed))

	// Walk up to the nearest existing ancestor and require every symlink in
	// that prefix to resolve inside root. A dangling symlink fails closed.
	if err := m.checkExistingPrefix(full); err != nil {
		return "", "", err
	}
	relOut, err := filepath.Rel(m.root, full)
	if err != nil || relOut == ".." || strings.HasPrefix(relOut, ".."+string(os.PathSeparator)) {
		return "", "", errors.New("geçersiz dosya yolu")
	}
	if relOut == "." {
		relOut = ""
	}
	return full, filepath.ToSlash(relOut), nil
}

func (m *Manager) checkExistingPrefix(full string) error {
	probe := full
	for {
		_, lerr := os.Lstat(probe)
		if lerr == nil {
			resolved, err := filepath.EvalSymlinks(probe)
			if err != nil {
				return errors.New("çözülemeyen sembolik bağlantı veya dosya yolu")
			}
			rel, err := filepath.Rel(m.root, resolved)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return errors.New("izin verilen kök dizin dışına erişim engellendi")
			}
			return nil
		}
		if !errors.Is(lerr, os.ErrNotExist) {
			return errors.New("dosya yolu doğrulanamadı")
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return errors.New("dosya yolu doğrulanamadı")
		}
		probe = parent
	}
}

func (m *Manager) List(rel string) (Listing, error) {
	full, norm, err := m.Resolve(rel)
	if err != nil {
		return Listing{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return Listing{}, err
	}
	if !info.IsDir() {
		return Listing{}, errors.New("seçili yol bir klasör değil")
	}
	dirEntries, err := os.ReadDir(full)
	if err != nil {
		return Listing{}, err
	}
	items := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		fi, ferr := de.Info()
		if ferr != nil {
			continue
		}
		name := de.Name()
		childRel := name
		if norm != "" {
			childRel = norm + "/" + name
		}
		ext := strings.ToLower(filepath.Ext(name))
		items = append(items, Entry{
			Name:    name,
			Path:    childRel,
			IsDir:   de.IsDir(),
			Size:    fi.Size(),
			ModTime: fi.ModTime().Unix(),
			Ext:     ext,
			Kind:    classify(de.IsDir(), ext),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	parent := ""
	if norm != "" {
		if idx := strings.LastIndex(norm, "/"); idx > 0 {
			parent = norm[:idx]
		}
	}
	var diskTotal, diskFree uint64
	var st syscall.Statfs_t
	if err := syscall.Statfs(full, &st); err == nil {
		diskTotal = st.Blocks * uint64(st.Bsize)
		diskFree = st.Bavail * uint64(st.Bsize)
	}
	return Listing{
		Root:      m.root,
		Path:      norm,
		Parent:    parent,
		Entries:   items,
		DiskTotal: diskTotal,
		DiskFree:  diskFree,
	}, nil
}

func (m *Manager) Mkdir(parentRel, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return errors.New("geçersiz klasör adı")
	}
	rel := name
	if parentRel != "" {
		rel = parentRel + "/" + name
	}
	full, _, err := m.Resolve(rel)
	if err != nil {
		return err
	}
	return os.MkdirAll(full, 0o755)
}

func (m *Manager) Rename(oldRel, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" || strings.ContainsAny(newName, `/\`) || newName == "." || newName == ".." {
		return errors.New("geçersiz yeni ad")
	}
	oldFull, oldNorm, err := m.Resolve(oldRel)
	if err != nil || oldNorm == "" {
		return errors.New("kök dizin yeniden adlandırılamaz")
	}
	dir := filepath.Dir(oldFull)
	newFull := filepath.Join(dir, newName)
	relCheck, err := filepath.Rel(m.root, newFull)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
		return errors.New("geçersiz hedef ad")
	}
	if oldFull != newFull {
		if _, err := os.Lstat(newFull); err == nil {
			return errors.New("hedefte aynı isimde öğe var")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return os.Rename(oldFull, newFull)
}

func (m *Manager) Delete(rel string) error {
	full, norm, err := m.Resolve(rel)
	if err != nil {
		return err
	}
	if norm == "" {
		return errors.New("kök dizin silinemez")
	}
	return os.RemoveAll(full)
}

func (m *Manager) SaveUpload(dirRel, filename string, r io.Reader) (Entry, error) {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(filename), "\\", "/"))
	if base == "" || base == "." || base == ".." || base == "/" || base == string(os.PathSeparator) {
		return Entry{}, errors.New("geçersiz dosya adı")
	}
	targetRel := base
	if dirRel != "" {
		targetRel = dirRel + "/" + base
	}
	full, norm, err := m.Resolve(targetRel)
	if err != nil {
		return Entry{}, err
	}
	if norm == "" {
		return Entry{}, errors.New("geçersiz dosya adı")
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return Entry{}, err
	}
	f, err := os.CreateTemp(filepath.Dir(full), ".hctmp-upload-*")
	if err != nil {
		return Entry{}, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o644); err != nil {
		_ = f.Close()
		return Entry{}, err
	}
	n, cpErr := io.Copy(f, r)
	if cpErr == nil {
		cpErr = f.Sync()
	}
	closeErr := f.Close()
	if cpErr != nil {
		return Entry{}, cpErr
	}
	if closeErr != nil {
		return Entry{}, closeErr
	}
	if err := os.Rename(tmp, full); err != nil {
		return Entry{}, err
	}
	ext := strings.ToLower(filepath.Ext(base))
	return Entry{
		Name:    base,
		Path:    norm,
		IsDir:   false,
		Size:    n,
		ModTime: time.Now().Unix(),
		Ext:     ext,
		Kind:    classify(false, ext),
	}, nil
}

func (m *Manager) ReadPreview(rel string) (string, string, error) {
	full, _, err := m.Resolve(rel)
	if err != nil {
		return "", "", err
	}
	fi, err := os.Stat(full)
	if err != nil {
		return "", "", err
	}
	if fi.IsDir() {
		return "", "", errors.New("klasör önizlenemez")
	}
	f, err := os.Open(full)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, MaxPreviewBytes))
	if err != nil {
		return "", "", err
	}
	ct := mime.TypeByExtension(filepath.Ext(full))
	if ct == "" {
		ct = "text/plain; charset=utf-8"
	}
	return string(buf), ct, nil
}

// WriteText saves edited UTF-8 text content back to an existing or new file inside root.
func (m *Manager) WriteText(rel, content string) error {
	if len(content) > MaxPreviewBytes {
		return errors.New("dosya boyutu düzenleme sınırını (512 KB) aşıyor")
	}
	full, norm, err := m.Resolve(rel)
	if err != nil || norm == "" {
		return errors.New("geçersiz dosya yolu")
	}
	perm := os.FileMode(0o644)
	if fi, err := os.Lstat(full); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return errors.New("sembolik bağlantı hedefi düzenlenemez")
		}
		if fi.IsDir() {
			return errors.New("klasör metin olarak kaydedilemez")
		}
		perm = fi.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(full), ".hctmp-write-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, full); err != nil {
		return err
	}
	return nil
}

func (m *Manager) OpenFile(rel string) (*os.File, os.FileInfo, error) {
	full, _, err := m.Resolve(rel)
	if err != nil {
		return nil, nil, err
	}
	fi, err := os.Stat(full)
	if err != nil {
		return nil, nil, err
	}
	if fi.IsDir() {
		return nil, nil, fmt.Errorf("klasör doğrudan indirilemez")
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, nil, err
	}
	return f, fi, nil
}

func classify(isDir bool, ext string) string {
	if isDir {
		return "dir"
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".avif":
		return "image"
	case ".pdf":
		return "pdf"
	case ".docx", ".doc", ".odt", ".rtf":
		return "doc"
	case ".xlsx", ".xls", ".ods":
		return "sheet"
	case ".txt", ".md", ".yml", ".yaml", ".json", ".toml", ".ini", ".conf", ".env", ".sh", ".go", ".py", ".js", ".ts", ".css", ".html", ".xml", ".log", ".csv", ".sql":
		return "text"
	case ".mp4", ".mkv", ".webm", ".avi", ".mov":
		return "video"
	case ".mp3", ".flac", ".wav", ".ogg", ".m4a":
		return "audio"
	case ".zip", ".tar", ".gz", ".xz", ".7z", ".rar", ".zst":
		return "archive"
	default:
		return "file"
	}
}
