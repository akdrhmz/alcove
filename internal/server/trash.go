package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/store"
)

type trashMeta struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	OriginalPath string    `json:"original_path"`
	Mount        string    `json:"mount"`
	IsDir        bool      `json:"is_dir"`
	DeletedAt    time.Time `json:"deleted_at"`
}

func newTrashID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func validTrashID(id string) bool {
	if len(id) != 24 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func normalizeTrashRelPath(raw string) (string, bool) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	s = strings.TrimPrefix(path.Clean("/"+s), "/")
	if s == "" || s == "." || s == ".." || strings.HasPrefix(s, "../") {
		return "", false
	}
	return s, true
}

func (s *Server) trashDir(id string) string {
	return filepath.Join(s.trash.Root(), id)
}

func (s *Server) readTrashMeta(id string) (trashMeta, error) {
	var meta trashMeta
	if !validTrashID(id) {
		return meta, fmt.Errorf("geçersiz geri dönüşüm kimliği")
	}
	raw, err := os.ReadFile(filepath.Join(s.trashDir(id), "meta.json"))
	if err != nil {
		return meta, err
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return meta, err
	}
	if meta.ID != id || meta.Name == "" || meta.Name == "." || meta.Name == ".." || path.Base(meta.Name) != meta.Name {
		return meta, fmt.Errorf("geçersiz geri dönüşüm kaydı")
	}
	norm, ok := normalizeTrashRelPath(meta.OriginalPath)
	if !ok {
		return meta, fmt.Errorf("geçersiz özgün yol")
	}
	meta.OriginalPath = norm
	return meta, nil
}

func (s *Server) moveToTrash(fm *files.Manager, mount, relPath string) (string, error) {
	if s.trash == nil {
		return "", fmt.Errorf("geri dönüşüm kutusu kullanılamıyor")
	}
	norm, ok := normalizeTrashRelPath(relPath)
	if !ok {
		return "", fmt.Errorf("silinecek öğe yolu geçersiz")
	}
	full, _, err := fm.Resolve(norm)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(full)
	if err != nil {
		return "", err
	}
	id, err := newTrashID()
	if err != nil {
		return "", err
	}
	base := path.Base(norm)
	itemDir := filepath.Join(s.trash.Root(), id)
	if err := os.MkdirAll(filepath.Join(itemDir, "item"), 0o700); err != nil {
		return "", err
	}
	meta := trashMeta{
		ID: id, Name: base, OriginalPath: norm, Mount: mount,
		IsDir: info.IsDir(), DeletedAt: time.Now().UTC(),
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(itemDir, "meta.json"), raw, 0o600)
	}
	if err != nil {
		_ = os.RemoveAll(itemDir)
		return "", err
	}
	if _, err := fm.MoveTo(norm, s.trash, id+"/item"); err != nil {
		_ = os.RemoveAll(itemDir)
		return "", err
	}
	return id, nil
}

func (s *Server) handleFilesTrashList(w http.ResponseWriter, _ *http.Request, sess store.Session) {
	if s.trash == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []trashMeta{}})
		return
	}
	admin := s.isAdminSession(sess)
	var folders []string
	if !admin {
		access, ok := s.accessFor(sess)
		if ok {
			folders = access.Folders
		}
	}
	entries, err := os.ReadDir(s.trash.Root())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]trashMeta, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !validTrashID(entry.Name()) {
			continue
		}
		meta, err := s.readTrashMeta(entry.Name())
		if err != nil {
			continue
		}
		if !admin {
			if !s.memberMountAllowed(meta.Mount) || !store.MemberPathAllowed(folders, meta.OriginalPath) {
				continue
			}
		}
		items = append(items, meta)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].DeletedAt.After(items[j].DeletedAt) })
	if len(items) > 200 {
		items = items[:200]
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleFilesTrashRestore(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if s.trash == nil {
		writeErr(w, http.StatusServiceUnavailable, "geri dönüşüm kutusu kullanılamıyor")
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	meta, err := s.readTrashMeta(body.ID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "geri dönüşüm kaydı bulunamadı")
		return
	}
	fm, ok := s.resolveWritableFilesManager(w, r, sess, meta.Mount)
	if !ok {
		return
	}
	if !s.requireFilePath(w, sess, meta.Mount, meta.OriginalPath) {
		return
	}
	if !s.requireFileTree(w, sess, meta.OriginalPath) {
		return
	}
	if !systemPathsWritable(w, fm, meta.OriginalPath) {
		return
	}
	destDir := path.Dir(meta.OriginalPath)
	if destDir == "." {
		destDir = ""
	}
	src := meta.ID + "/item/" + meta.Name
	if _, err := s.trash.MoveTo(src, fm, destDir); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = os.RemoveAll(s.trashDir(meta.ID))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": meta.OriginalPath})
}

func (s *Server) handleFilesTrashDelete(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if s.trash == nil {
		writeErr(w, http.StatusServiceUnavailable, "geri dönüşüm kutusu kullanılamıyor")
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !validTrashID(id) {
		writeErr(w, http.StatusBadRequest, "geçersiz geri dönüşüm kimliği")
		return
	}
	meta, err := s.readTrashMeta(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "geri dönüşüm kaydı bulunamadı")
		return
	}
	if !s.requireFilePath(w, sess, meta.Mount, meta.OriginalPath) {
		return
	}
	if !s.requireFileTree(w, sess, meta.OriginalPath) {
		return
	}
	if err := os.RemoveAll(s.trashDir(id)); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
