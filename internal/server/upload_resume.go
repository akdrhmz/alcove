package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/cloud"
	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/store"
)

// Parçalı (devam ettirilebilir) yükleme: istemci telefon ağı kopsa da, ekran
// kapansa da dosyayı 4 MB'lık parçalarla gönderir; sunucu parçaları veri
// dizinindeki geçici bir alanda birleştirir ve tamamlanınca hedefe taşır.
const (
	uploadKindFiles    = "files"
	uploadKindCloud    = "cloud"
	uploadChunkMax     = 4 << 20   // tek parça isteğinin üst sınırı
	uploadMaxFileSize  = 256 << 20 // eski multipart sınırıyla aynı
	uploadStaleAfter   = 24 * time.Hour
	uploadCloudTimeout = 30 * time.Minute
)

type resumableMeta struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"` // files | cloud
	User    string    `json:"user"`
	Mount   string    `json:"mount,omitempty"`
	Remote  string    `json:"remote,omitempty"`
	Dir     string    `json:"dir"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created_at"`
}

var uploadIDRe = regexp.MustCompile(`^[a-f0-9]{32}$`)

func validUploadID(id string) bool { return uploadIDRe.MatchString(id) }

func (s *Server) uploadRoot() string {
	return filepath.Join(s.cfg.DataDir, "uploads")
}

func (s *Server) uploadEntryDir(id string) string {
	return filepath.Join(s.uploadRoot(), id)
}

func (s *Server) uploadMetaPath(id string) string {
	return filepath.Join(s.uploadEntryDir(id), "meta.json")
}

func (s *Server) uploadPartPath(id string) string {
	return filepath.Join(s.uploadEntryDir(id), "data.part")
}

func (s *Server) newUploadID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (s *Server) loadUploadMeta(id string) (*resumableMeta, error) {
	raw, err := os.ReadFile(s.uploadMetaPath(id))
	if err != nil {
		return nil, err
	}
	var m resumableMeta
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Server) uploadOffset(id string) int64 {
	fi, err := os.Stat(s.uploadPartPath(id))
	if err != nil || !fi.Mode().IsRegular() {
		return 0
	}
	return fi.Size()
}

func sanitizeUploadName(raw string) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"))
	if base == "" || base == "." || base == ".." || base == "/" || base == string(os.PathSeparator) {
		return ""
	}
	return base
}

// uploadTargetValid hedef yolun yazılabilir ve oturum için izinli olduğunu doğrular.
func (s *Server) uploadTargetValid(w http.ResponseWriter, r *http.Request, sess store.Session, t *resumableMeta) (*files.Manager, bool) {
	switch t.Kind {
	case uploadKindFiles:
		fm, ok := s.resolveWritableFilesManager(w, r, sess, t.Mount)
		if !ok {
			return nil, false
		}
		if !s.requireFilePath(w, sess, t.Mount, t.Dir) {
			return nil, false
		}
		if !s.requireFilePath(w, sess, t.Mount, joinFilePath(t.Dir, t.Name)) {
			return nil, false
		}
		if !systemPathsWritable(w, fm, joinFilePath(t.Dir, t.Name)) {
			return nil, false
		}
		return fm, true
	case uploadKindCloud:
		if !cloud.ValidRemoteName(t.Remote) {
			writeErr(w, http.StatusBadRequest, "geçersiz uzak depolama adı")
			return nil, false
		}
		clean, err := cloud.CleanPath(t.Dir)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return nil, false
		}
		t.Dir = clean
		if _, err := joinCloudPath(clean, t.Name); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return nil, false
		}
		if s.cloud == nil {
			writeErr(w, http.StatusServiceUnavailable, "bulut bağlantısı hazır değil")
			return nil, false
		}
		return nil, true
	}
	writeErr(w, http.StatusBadRequest, "geçersiz yükleme türü")
	return nil, false
}

func (s *Server) authorizedUpload(w http.ResponseWriter, id, kind string, sess store.Session) (*resumableMeta, bool) {
	m, err := s.loadUploadMeta(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "yükleme oturumu bulunamadı")
		return nil, false
	}
	if m.Kind != kind || m.User != sess.Username {
		writeErr(w, http.StatusForbidden, "bu yükleme oturumuna erişilemez")
		return nil, false
	}
	if m.ID != id {
		writeErr(w, http.StatusNotFound, "yükleme oturumu bulunamadı")
		return nil, false
	}
	return m, true
}

func (s *Server) cleanupStaleUploads() {
	entries, err := os.ReadDir(s.uploadRoot())
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-uploadStaleAfter)
	for _, e := range entries {
		if !e.IsDir() || !validUploadID(e.Name()) {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		stamp := info.ModTime()
		if m, merr := s.loadUploadMeta(e.Name()); merr == nil && m.Created.After(stamp) {
			stamp = m.Created
		}
		if pi, perr := os.Stat(s.uploadPartPath(e.Name())); perr == nil && pi.ModTime().After(stamp) {
			stamp = pi.ModTime()
		}
		if stamp.Before(cutoff) {
			_ = os.RemoveAll(s.uploadEntryDir(e.Name()))
		}
	}
}

// handleUploadInit yeni bir parçalı yükleme başlatır; istemci aynı dosya için
// id gönderirse kaldığı ofseti döndürür.
func (s *Server) handleUploadInit(kind string, w http.ResponseWriter, r *http.Request, sess store.Session) {
	q := r.URL.Query()
	name := sanitizeUploadName(q.Get("name"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "geçersiz dosya adı")
		return
	}
	size, err := strconv.ParseInt(strings.TrimSpace(q.Get("size")), 10, 64)
	if err != nil || size < 0 {
		writeErr(w, http.StatusBadRequest, "geçersiz dosya boyutu")
		return
	}
	if size > uploadMaxFileSize {
		writeErr(w, http.StatusRequestEntityTooLarge, "dosya 256 MB sınırını aşıyor")
		return
	}
	m := resumableMeta{Kind: kind, User: sess.Username, Name: name, Size: size}
	if kind == uploadKindFiles {
		m.Mount = q.Get("mount")
		m.Dir = normalizeRelPath(q.Get("path"))
	} else {
		m.Remote = strings.TrimSpace(q.Get("remote"))
		m.Dir = q.Get("path")
	}
	if _, ok := s.uploadTargetValid(w, r, sess, &m); !ok {
		return
	}
	s.cleanupStaleUploads()

	if rid := strings.TrimSpace(q.Get("id")); rid != "" {
		if !validUploadID(rid) {
			writeErr(w, http.StatusBadRequest, "geçersiz yükleme kimliği")
			return
		}
		old, err := s.loadUploadMeta(rid)
		if err != nil {
			writeErr(w, http.StatusNotFound, "yükleme oturumu bulunamadı")
			return
		}
		if old.User != sess.Username || old.Kind != kind {
			writeErr(w, http.StatusForbidden, "bu yükleme oturumuna erişilemez")
			return
		}
		if old.Name != name || old.Dir != m.Dir || old.Size != size || old.Mount != m.Mount || old.Remote != m.Remote {
			writeErr(w, http.StatusConflict, "yükleme oturumu bu dosyayla eşleşmiyor")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": rid, "offset": s.uploadOffset(rid), "size": old.Size, "chunk_size": uploadChunkMax,
		})
		return
	}

	id, err := s.newUploadID()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "yükleme kimliği üretilemedi")
		return
	}
	m.ID = id
	m.Created = time.Now().UTC()
	if err := os.MkdirAll(s.uploadEntryDir(id), 0o700); err != nil {
		writeErr(w, http.StatusInternalServerError, "yükleme alanı oluşturulamadı")
		return
	}
	raw, err := json.Marshal(m)
	if err != nil {
		_ = os.RemoveAll(s.uploadEntryDir(id))
		writeErr(w, http.StatusInternalServerError, "yükleme bilgisi yazılamadı")
		return
	}
	if err := os.WriteFile(s.uploadMetaPath(id), raw, 0o600); err != nil {
		_ = os.RemoveAll(s.uploadEntryDir(id))
		writeErr(w, http.StatusInternalServerError, "yükleme bilgisi yazılamadı")
		return
	}
	if err := os.WriteFile(s.uploadPartPath(id), nil, 0o600); err != nil {
		_ = os.RemoveAll(s.uploadEntryDir(id))
		writeErr(w, http.StatusInternalServerError, "yükleme dosyası oluşturulamadı")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "offset": 0, "size": size, "chunk_size": uploadChunkMax,
	})
}

// handleUploadChunk gövdedeki ham parçayı offset konumuna ekler. offset
// sunucudaki güncel uzunlukla uyuşmazsa 409 + doğru offset döner.
func (s *Server) handleUploadChunk(kind string, w http.ResponseWriter, r *http.Request, sess store.Session) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !validUploadID(id) {
		writeErr(w, http.StatusBadRequest, "geçersiz yükleme kimliği")
		return
	}
	m, ok := s.authorizedUpload(w, id, kind, sess)
	if !ok {
		return
	}
	if _, ok := s.uploadTargetValid(w, r, sess, m); !ok {
		return
	}
	offset, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("offset")), 10, 64)
	if err != nil || offset < 0 {
		writeErr(w, http.StatusBadRequest, "geçersiz parça konumu")
		return
	}
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	cur := s.uploadOffset(id)
	if offset != cur {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "parça sırası uyuşmuyor", "offset": cur})
		return
	}
	if cur >= m.Size {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "dosya zaten tamamlandı", "offset": cur})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, uploadChunkMax)
	f, err := os.OpenFile(s.uploadPartPath(id), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	defer f.Close()
	if _, err := f.Seek(cur, io.SeekStart); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, cpErr := io.Copy(f, r.Body)
	if cpErr != nil {
		_ = f.Truncate(cur)
		var mbe *http.MaxBytesError
		if errors.As(cpErr, &mbe) {
			writeErr(w, http.StatusRequestEntityTooLarge, "parça çok büyük")
			return
		}
		writeErr(w, http.StatusBadRequest, "parça alınamadı: bağlantı kesildi")
		return
	}
	if cur+n > m.Size {
		_ = f.Truncate(cur)
		writeErr(w, http.StatusBadRequest, "dosya boyutu bildirilen boyutu aşıyor")
		return
	}
	if err := f.Sync(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "offset": cur + n, "size": m.Size})
}

func (s *Server) handleUploadStatus(kind string, w http.ResponseWriter, r *http.Request, sess store.Session) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !validUploadID(id) {
		writeErr(w, http.StatusBadRequest, "geçersiz yükleme kimliği")
		return
	}
	m, ok := s.authorizedUpload(w, id, kind, sess)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "offset": s.uploadOffset(id), "size": m.Size, "name": m.Name,
	})
}

func (s *Server) handleUploadAbort(kind string, w http.ResponseWriter, r *http.Request, sess store.Session) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !validUploadID(id) {
		writeErr(w, http.StatusBadRequest, "geçersiz yükleme kimliği")
		return
	}
	if _, ok := s.authorizedUpload(w, id, kind, sess); !ok {
		return
	}
	_ = os.RemoveAll(s.uploadEntryDir(id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleFilesUploadComplete(w http.ResponseWriter, r *http.Request, sess store.Session) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !validUploadID(id) {
		writeErr(w, http.StatusBadRequest, "geçersiz yükleme kimliği")
		return
	}
	m, ok := s.authorizedUpload(w, id, uploadKindFiles, sess)
	if !ok {
		return
	}
	mode, err := uploadConflictMode(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fm, ok := s.uploadTargetValid(w, r, sess, m)
	if !ok {
		return
	}
	s.uploadMu.Lock()
	cur := s.uploadOffset(id)
	if cur != m.Size {
		s.uploadMu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{"error": "dosya henüz tamamlanmadı", "offset": cur})
		return
	}
	base := m.Name
	full, _, rerr := fm.Resolve(joinFilePath(m.Dir, base))
	if rerr != nil {
		s.uploadMu.Unlock()
		writeErr(w, http.StatusBadRequest, rerr.Error())
		return
	}
	_, statErr := os.Lstat(full)
	exists := statErr == nil
	switch mode {
	case "":
		if exists {
			s.uploadMu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":     fmt.Sprintf("İsim çakışması: %s zaten var", base),
				"conflicts": []string{base},
			})
			return
		}
	case "skip":
		if exists {
			s.uploadMu.Unlock()
			_ = os.RemoveAll(s.uploadEntryDir(id))
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []files.Entry{}, "skipped": []string{base}})
			return
		}
	case "rename":
		if exists {
			renamed, nerr := uniqueUploadName(fm, m.Dir, base, map[string]bool{})
			if nerr != nil {
				s.uploadMu.Unlock()
				writeErr(w, http.StatusBadRequest, nerr.Error())
				return
			}
			base = renamed
		}
	}
	part, err := os.Open(s.uploadPartPath(id))
	if err != nil {
		s.uploadMu.Unlock()
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	entry, serr := fm.SaveUpload(m.Dir, base, part)
	_ = part.Close()
	s.uploadMu.Unlock()
	if serr != nil {
		writeErr(w, http.StatusBadRequest, serr.Error())
		return
	}
	_ = os.RemoveAll(s.uploadEntryDir(id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []files.Entry{entry}, "skipped": []string{}})
}

// handleCloudUploadComplete, birleşmiş dosyayı rclone'a arka plan işiyle
// gönderir; istemci bağlantısı kopsa bile yükleme sunucuda sürer.
func (s *Server) handleCloudUploadComplete(w http.ResponseWriter, r *http.Request, sess store.Session) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !validUploadID(id) {
		writeErr(w, http.StatusBadRequest, "geçersiz yükleme kimliği")
		return
	}
	m, ok := s.authorizedUpload(w, id, uploadKindCloud, sess)
	if !ok {
		return
	}
	mode, err := uploadConflictMode(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, ok := s.uploadTargetValid(w, r, sess, m); !ok {
		return
	}
	cleanDir, err := cloud.CleanPath(m.Dir)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.uploadMu.Lock()
	cur := s.uploadOffset(id)
	s.uploadMu.Unlock()
	if cur != m.Size {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "dosya henüz tamamlanmadı", "offset": cur})
		return
	}
	base := m.Name
	var entries []cloud.Entry
	if mode != "overwrite" {
		listCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
		var lerr error
		entries, lerr = s.cloud.List(listCtx, m.Remote, cleanDir)
		cancel()
		if lerr != nil {
			writeErr(w, http.StatusBadRequest, lerr.Error())
			return
		}
	}
	nameExists := func(n string) bool {
		for _, e := range entries {
			if e.Name == n {
				return true
			}
		}
		return false
	}
	exists := nameExists(base)
	switch mode {
	case "":
		if exists {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":     fmt.Sprintf("İsim çakışması: %s zaten var", base),
				"conflicts": []string{base},
			})
			return
		}
	case "skip":
		if exists {
			_ = os.RemoveAll(s.uploadEntryDir(id))
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []string{}, "skipped": []string{base}})
			return
		}
	case "rename":
		if exists {
			ext := path.Ext(base)
			stem := strings.TrimSuffix(base, ext)
			found := ""
			for i := 1; i < 1000; i++ {
				cand := fmt.Sprintf("%s (%d)%s", stem, i, ext)
				if nameExists(cand) {
					continue
				}
				if _, cerr := joinCloudPath(cleanDir, cand); cerr != nil {
					continue
				}
				found = cand
				break
			}
			if found == "" {
				writeErr(w, http.StatusBadRequest, "uygun dosya adı bulunamadı")
				return
			}
			base = found
		}
	}
	partPath := s.uploadPartPath(id)
	sending := filepath.Join(s.uploadEntryDir(id), "data.sending")
	if err := os.Rename(partPath, sending); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = os.Remove(s.uploadMetaPath(id))
	jobID := s.jobs.Start("cloud-upload", fmt.Sprintf("%s: %s", m.Remote, base), m.Remote)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), uploadCloudTimeout)
		defer cancel()
		defer os.RemoveAll(s.uploadEntryDir(id))
		f, err := os.Open(sending)
		if err != nil {
			s.jobs.Finish(jobID, "", err)
			return
		}
		err = s.cloud.UploadFile(ctx, m.Remote, cleanDir, base, f)
		_ = f.Close()
		if err != nil {
			s.jobs.Finish(jobID, "", err)
			return
		}
		s.jobs.Finish(jobID, "yüklendi: "+base, nil)
	}()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "uploading": true, "job_id": jobID, "items": []string{base}, "skipped": []string{},
	})
}

// ---- route adapters ----

func (s *Server) handleFilesUploadInit(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleUploadInit(uploadKindFiles, w, r, sess)
}

func (s *Server) handleFilesUploadChunk(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleUploadChunk(uploadKindFiles, w, r, sess)
}

func (s *Server) handleFilesUploadStatus(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleUploadStatus(uploadKindFiles, w, r, sess)
}

func (s *Server) handleFilesUploadAbort(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleUploadAbort(uploadKindFiles, w, r, sess)
}

func (s *Server) handleCloudUploadInit(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleUploadInit(uploadKindCloud, w, r, sess)
}

func (s *Server) handleCloudUploadChunk(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleUploadChunk(uploadKindCloud, w, r, sess)
}

func (s *Server) handleCloudUploadStatus(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleUploadStatus(uploadKindCloud, w, r, sess)
}

func (s *Server) handleCloudUploadAbort(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleUploadAbort(uploadKindCloud, w, r, sess)
}
