package server

import (
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/store"
)

var protectedSystemRoots = map[string]bool{
	"":      true,
	".":     true,
	"bin":   true,
	"boot":  true,
	"dev":   true,
	"etc":   true,
	"home":  true,
	"lib":   true,
	"lib64": true,
	"mnt":   true,
	"opt":   true,
	"proc":  true,
	"root":  true,
	"run":   true,
	"sbin":  true,
	"srv":   true,
	"sys":   true,
	"tmp":   true,
	"usr":   true,
	"var":   true,
}

func isProtectedSystemRootPath(raw string) bool {
	s := strings.ReplaceAll(raw, "\\", "/")
	clean := strings.Trim(path.Clean("/"+s), "/")
	if protectedSystemRoots[strings.SplitN(clean, "/", 2)[0]] {
		return true
	}
	// Check existing ancestors too, including aliases to protected directories.
	for candidate := "/" + clean; candidate != "/"; candidate = filepath.Dir(candidate) {
		if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
			return protectedSystemRoots[strings.SplitN(strings.TrimPrefix(resolved, "/"), "/", 2)[0]]
		}
	}
	return false
}

// ---- Built-in Web File Manager ----

func (s *Server) filesManagerForMount(mount string) (*files.Manager, error) {
	mount = strings.TrimSpace(mount)
	if mount == "" || (s.cfg.FilesRoot != "" && filepath.Clean(mount) == filepath.Clean(s.cfg.FilesRoot)) {
		if s.files == nil {
			return nil, errors.New("dosya yöneticisi başlatılamadı")
		}
		return s.files, nil
	}
	if s.sys != nil {
		for _, d := range s.sys.Snapshot().Disks {
			if d.Mount == mount {
				info, err := os.Stat(d.Mount)
				if err != nil || !info.IsDir() {
					return nil, errors.New("seçili disk bağlama noktası erişilebilir bir klasör değil")
				}
				return files.NewManager(d.Mount)
			}
		}
	}
	return nil, errors.New("geçersiz disk bağlama noktası")
}

func (s *Server) resolveFilesManager(w http.ResponseWriter, mount string) (*files.Manager, bool) {
	if strings.TrimSpace(mount) == "" && s.files == nil {
		writeErr(w, http.StatusServiceUnavailable, "dosya yöneticisi başlatılamadı")
		return nil, false
	}
	fm, err := s.filesManagerForMount(mount)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return fm, true
}

func (s *Server) isSysUnlocked(token string) (time.Time, bool) {
	if token == "" {
		return time.Time{}, false
	}
	s.sysUnlockMu.Lock()
	defer s.sysUnlockMu.Unlock()
	now := time.Now()
	until, ok := s.sysUnlocks[token]
	if !ok {
		return time.Time{}, false
	}
	if !now.Before(until) {
		delete(s.sysUnlocks, token)
		return time.Time{}, false
	}
	return until, true
}

func (s *Server) setSysUnlocked(token string, until time.Time) {
	if token == "" {
		return
	}
	s.sysUnlockMu.Lock()
	defer s.sysUnlockMu.Unlock()
	now := time.Now()
	if len(s.sysUnlocks) > 128 {
		for k, exp := range s.sysUnlocks {
			if !now.Before(exp) {
				delete(s.sysUnlocks, k)
			}
		}
	}
	s.sysUnlocks[token] = until
}

func (s *Server) clearSysUnlock(token string) {
	if token == "" {
		return
	}
	s.sysUnlockMu.Lock()
	defer s.sysUnlockMu.Unlock()
	delete(s.sysUnlocks, token)
}

func (s *Server) clearAllSysUnlocks() {
	s.sysUnlockMu.Lock()
	defer s.sysUnlockMu.Unlock()
	s.sysUnlocks = make(map[string]time.Time)
}

func (s *Server) handleFilesSysUnlock(w http.ResponseWriter, r *http.Request, sess store.Session) {
	ip := s.clientIP(r)
	if !s.confirmLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız parola denemesi — birkaç dakika bekleyin")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.store.VerifyAdminPassword(body.Password) {
		s.confirmLimit.recordFail(ip)
		writeErr(w, http.StatusUnauthorized, "yönetici parolası hatalı")
		return
	}
	s.confirmLimit.reset(ip)
	until := time.Now().Add(sysUnlockDuration)
	s.setSysUnlocked(sess.Token, until)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"unlocked_until": until.UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleFilesSysLock(w http.ResponseWriter, _ *http.Request, sess store.Session) {
	s.clearSysUnlock(sess.Token)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) resolveWritableFilesManager(w http.ResponseWriter, _ *http.Request, sess store.Session, mount string) (*files.Manager, bool) {
	fm, ok := s.resolveFilesManager(w, mount)
	if !ok {
		return nil, false
	}
	if fm.Root() == "/" {
		if _, ok := s.isSysUnlocked(sess.Token); !ok {
			writeErr(w, http.StatusForbidden, "Sistem (/) diski kilitli. Değişiklik için üstteki Kilidi Aç düğmesinden yönetici parolanızı girin.")
			return nil, false
		}
	}
	return fm, true
}

// Check each actual write target on the system mount before starting the operation.
func systemPathsWritable(w http.ResponseWriter, fm *files.Manager, paths ...string) bool {
	if fm.Root() == "/" {
		for _, p := range paths {
			if isProtectedSystemRootPath(p) {
				writeErr(w, http.StatusForbidden, "çekirdek sistem klasörleri değiştirilemez")
				return false
			}
		}
	}
	return true
}

func joinFilePath(dir, name string) string {
	return strings.ReplaceAll(dir, "\\", "/") + "/" + strings.ReplaceAll(name, "\\", "/")
}

func normalizeRelPath(raw string) string {
	return strings.Trim(path.Clean("/"+strings.ReplaceAll(raw, "\\", "/")), "/")
}

func (s *Server) handleFilesList(w http.ResponseWriter, r *http.Request, sess store.Session) {
	mount := r.URL.Query().Get("mount")
	rel := r.URL.Query().Get("path")
	isAdmin := s.isAdminSession(sess)
	if !isAdmin && !s.memberMountAllowed(mount) {
		writeErr(w, http.StatusForbidden, "bu disk yalnız yöneticiye açık")
		return
	}
	fm, ok := s.resolveFilesManager(w, mount)
	if !ok {
		return
	}
	if !isAdmin {
		access, aok := s.accessFor(sess)
		if !aok || len(access.Folders) == 0 {
			writeErr(w, http.StatusForbidden, "hesabınıza atanmış klasör yok — yöneticiden izin isteyin")
			return
		}
		// A member's root is a virtual folder containing only assigned roots.
		if strings.TrimSpace(rel) == "" && !store.MemberPathAllowed(access.Folders, "") {
			writeJSON(w, http.StatusOK, s.memberRootListing(fm, access.Folders))
			return
		}
		if !s.requireFilePath(w, sess, mount, rel) {
			return
		}
		listing, err := fm.List(rel)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		listing.Root = ""
		listing.Parent = memberParent(access.Folders, listing.Path)
		kept := listing.Entries[:0]
		for _, entry := range listing.Entries {
			if store.MemberPathAllowed(access.Folders, entry.Path) {
				kept = append(kept, entry)
			}
		}
		listing.Entries = kept
		writeJSON(w, http.StatusOK, listing)
		return
	}
	listing, err := fm.List(rel)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listing)
}

// handleFilesFind is the quick-search (Ctrl+K) name lookup. Members search
// only their assigned folders; the administrator searches the whole files root.
func (s *Server) handleFilesFind(w http.ResponseWriter, r *http.Request, sess store.Session) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < 2 {
		writeJSON(w, http.StatusOK, map[string]any{"items": []files.SearchHit{}})
		return
	}
	mount := r.URL.Query().Get("mount")
	isAdmin := s.isAdminSession(sess)
	if !isAdmin && !s.memberMountAllowed(mount) {
		writeErr(w, http.StatusForbidden, "bu disk yalnız yöneticiye açık")
		return
	}
	fm, ok := s.resolveFilesManager(w, mount)
	if !ok {
		return
	}
	starts := []string{"."}
	var access store.UserAccess
	if !isAdmin {
		var aok bool
		access, aok = s.accessFor(sess)
		if !aok || len(access.Folders) == 0 {
			writeErr(w, http.StatusForbidden, "hesabınıza atanmış klasör yok — yöneticiden izin isteyin")
			return
		}
		starts = memberIncludedFolders(access.Folders)
	}
	var skip func(rel string) bool
	if !isAdmin {
		folders := access.Folders
		skip = func(rel string) bool {
			return !s.memberPathPolicyAllows(folders, rel) || !s.memberRealPathAllowed(folders, rel)
		}
	}
	hits := fm.SearchSkip(starts, q, 30, skip)
	writeJSON(w, http.StatusOK, map[string]any{"items": hits})
}

func (s *Server) handleFilesDownload(w http.ResponseWriter, r *http.Request, sess store.Session) {
	mount := r.URL.Query().Get("mount")
	rel := r.URL.Query().Get("path")
	if !s.requireFilePath(w, sess, mount, rel) {
		return
	}
	fm, ok := s.resolveFilesManager(w, mount)
	if !ok {
		return
	}
	f, fi, err := fm.OpenFile(rel)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	defer f.Close()
	ext := strings.ToLower(filepath.Ext(fi.Name()))
	if r.URL.Query().Get("inline") != "1" || !isSafeInlineExt(ext) {
		w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(fi.Name()))
	}
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

func (s *Server) handleFilesPreview(w http.ResponseWriter, r *http.Request, sess store.Session) {
	mount := r.URL.Query().Get("mount")
	rel := r.URL.Query().Get("path")
	if !s.requireFilePath(w, sess, mount, rel) {
		return
	}
	fm, ok := s.resolveFilesManager(w, mount)
	if !ok {
		return
	}
	text, ct, err := fm.ReadPreview(rel)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"content": text, "content_type": ct})
}

func (s *Server) handleFilesDocPreview(w http.ResponseWriter, r *http.Request, sess store.Session) {
	mount := r.URL.Query().Get("mount")
	rel := r.URL.Query().Get("path")
	if !s.requireFilePath(w, sess, mount, rel) {
		return
	}
	fm, ok := s.resolveFilesManager(w, mount)
	if !ok {
		return
	}
	const maxChars = files.DefaultDocPreviewChars
	text, err := fm.ExtractDocumentPreview(rel, maxChars+1)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	truncated := false
	runes := []rune(text)
	if len(runes) > maxChars {
		text = string(runes[:maxChars])
		truncated = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":      path.Base(strings.ReplaceAll(rel, "\\", "/")),
		"text":      text,
		"truncated": truncated,
	})
}

func (s *Server) handleFilesSheetPreview(w http.ResponseWriter, r *http.Request, sess store.Session) {
	mount := r.URL.Query().Get("mount")
	rel := r.URL.Query().Get("path")
	if !s.requireFilePath(w, sess, mount, rel) {
		return
	}
	fm, ok := s.resolveFilesManager(w, mount)
	if !ok {
		return
	}
	preview, err := fm.ExtractSheetPreview(rel, 0, 0)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleFilesWriteText(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Mount   string `json:"mount"`
	}
	if err := decodeJSON(w, r, &body, files.MaxPreviewBytes+8192); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fm, ok := s.resolveWritableFilesManager(w, r, sess, body.Mount)
	if !ok {
		return
	}
	if !s.requireFilePath(w, sess, body.Mount, body.Path) {
		return
	}
	if !systemPathsWritable(w, fm, body.Path) {
		return
	}
	if err := fm.WriteText(body.Path, body.Content); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFilesMkdir(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body struct {
		Path  string `json:"path"`
		Name  string `json:"name"`
		Mount string `json:"mount"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fm, ok := s.resolveWritableFilesManager(w, r, sess, body.Mount)
	if !ok {
		return
	}
	if !s.requireFilePath(w, sess, body.Mount, joinFilePath(body.Path, strings.TrimSpace(body.Name))) {
		return
	}
	if !systemPathsWritable(w, fm, joinFilePath(body.Path, strings.TrimSpace(body.Name))) {
		return
	}
	if err := fm.Mkdir(body.Path, body.Name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFilesRename(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body struct {
		Path    string `json:"path"`
		NewName string `json:"new_name"`
		Mount   string `json:"mount"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fm, ok := s.resolveWritableFilesManager(w, r, sess, body.Mount)
	if !ok {
		return
	}
	if hasTraversalSegment(body.Path) {
		writeErr(w, http.StatusBadRequest, "geçersiz dosya yolu")
		return
	}
	normPath := normalizeRelPath(body.Path)
	parentDir := path.Dir(normPath)
	if parentDir == "." {
		parentDir = ""
	}
	newPath := joinFilePath(parentDir, strings.TrimSpace(body.NewName))
	if !s.requireFilePaths(w, sess, body.Mount, normPath, newPath) {
		return
	}
	if !s.requireFileTree(w, sess, normPath) {
		return
	}
	if !systemPathsWritable(w, fm, normPath, newPath) {
		return
	}
	if err := fm.Rename(normPath, body.NewName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFilesCopy(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleFilesCopyOrMove(w, r, sess, false)
}

func (s *Server) handleFilesMove(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.handleFilesCopyOrMove(w, r, sess, true)
}

func (s *Server) handleFilesCopyOrMove(w http.ResponseWriter, r *http.Request, sess store.Session, move bool) {
	var body struct {
		Paths    []string `json:"paths"`
		Dest     string   `json:"dest"`
		Mount    string   `json:"mount"`
		SrcMount string   `json:"src_mount"`
		DstMount string   `json:"dst_mount"`
	}
	if err := decodeJSON(w, r, &body, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(body.Paths) == 0 {
		if move {
			writeErr(w, http.StatusBadRequest, "taşımak için en az bir öğe seçin")
		} else {
			writeErr(w, http.StatusBadRequest, "kopyalamak için en az bir öğe seçin")
		}
		return
	}
	if len(body.Paths) > maxBulkFileItems {
		if move {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("tek seferde en fazla %d öğe taşınabilir", maxBulkFileItems))
		} else {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("tek seferde en fazla %d öğe kopyalanabilir", maxBulkFileItems))
		}
		return
	}
	if hasTraversalSegment(body.Dest) {
		writeErr(w, http.StatusBadRequest, "geçersiz hedef klasör yolu")
		return
	}
	srcMount := strings.TrimSpace(body.SrcMount)
	if srcMount == "" {
		srcMount = strings.TrimSpace(body.Mount)
	}
	dstMount := strings.TrimSpace(body.DstMount)
	if dstMount == "" {
		dstMount = strings.TrimSpace(body.Mount)
	}
	var srcFM *files.Manager
	var ok bool
	if move {
		srcFM, ok = s.resolveWritableFilesManager(w, r, sess, srcMount)
	} else {
		srcFM, ok = s.resolveFilesManager(w, srcMount)
	}
	if !ok {
		return
	}
	dstFM, ok := s.resolveWritableFilesManager(w, r, sess, dstMount)
	if !ok {
		return
	}
	normDest := normalizeRelPath(body.Dest)
	normPaths := make([]string, 0, len(body.Paths))
	for _, raw := range body.Paths {
		if hasTraversalSegment(raw) {
			writeErr(w, http.StatusBadRequest, "geçersiz dosya yolu")
			return
		}
		norm := normalizeRelPath(raw)
		if !s.requireFilePath(w, sess, srcMount, norm) {
			return
		}
		if !s.requireFileTree(w, sess, norm) {
			return
		}
		dstPath := joinFilePath(normDest, path.Base(norm))
		if !s.requireFilePath(w, sess, dstMount, dstPath) {
			return
		}
		if move && !systemPathsWritable(w, srcFM, norm) {
			return
		}
		if !systemPathsWritable(w, dstFM, dstPath) {
			return
		}
		normPaths = append(normPaths, norm)
	}
	sameMount := srcFM.Root() == dstFM.Root()
	jobKind, jobStart, jobDone := "file-copy", fmt.Sprintf("%d öğe kopyalanıyor", len(normPaths)), "%d öğe kopyalandı"
	if move {
		jobKind, jobStart, jobDone = "file-move", fmt.Sprintf("%d öğe taşınıyor", len(normPaths)), "%d öğe taşındı"
	}
	jobID := s.jobs.Start(jobKind, jobStart, normDest)
	items := make([]files.Entry, 0, len(normPaths))
	for _, p := range normPaths {
		var entry files.Entry
		var err error
		if move {
			if sameMount {
				entry, err = srcFM.Move(p, normDest)
			} else {
				entry, err = srcFM.MoveTo(p, dstFM, normDest)
			}
		} else {
			if sameMount {
				entry, err = srcFM.Copy(p, normDest)
			} else {
				entry, err = srcFM.CopyTo(p, dstFM, normDest)
			}
		}
		if err != nil {
			s.jobs.Finish(jobID, "", err)
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		items = append(items, entry)
	}
	s.jobs.Finish(jobID, fmt.Sprintf(jobDone, len(items)), nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}

type uploadPart struct {
	fh   *multipart.FileHeader
	base string
}

func uniqueUploadName(fm *files.Manager, dir, base string, reserved map[string]bool) (string, error) {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 1000; i++ {
		cand := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if reserved[cand] {
			continue
		}
		full, _, err := fm.Resolve(joinFilePath(dir, cand))
		if err != nil {
			return "", err
		}
		if _, err := os.Lstat(full); os.IsNotExist(err) {
			return cand, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("uygun dosya adı bulunamadı: %s", base)
}

func uploadConflictMode(r *http.Request) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("conflict")))
	if mode == "" && r.URL.Query().Get("overwrite") == "1" {
		mode = "overwrite"
	}
	switch mode {
	case "", "overwrite", "skip", "rename":
		return mode, nil
	default:
		return "", fmt.Errorf("geçersiz çakışma çözümü")
	}
}

func (s *Server) handleFilesUpload(w http.ResponseWriter, r *http.Request, sess store.Session) {
	mount := r.URL.Query().Get("mount")
	fm, ok := s.resolveWritableFilesManager(w, r, sess, mount)
	if !ok {
		return
	}
	dir := r.URL.Query().Get("path")
	if !s.requireFilePath(w, sess, mount, dir) {
		return
	}
	mode, err := uploadConflictMode(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<20) // 256 MB max upload
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "dosya yükleme ayrıştırılamadı")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	parts := make([]uploadPart, 0)
	counts := map[string]int{}
	for _, fhs := range r.MultipartForm.File {
		for _, fh := range fhs {
			base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(fh.Filename), "\\", "/"))
			if base == "" || base == "." || base == ".." || base == "/" {
				continue
			}
			if !s.requireFilePath(w, sess, mount, joinFilePath(dir, base)) {
				return
			}
			if !systemPathsWritable(w, fm, joinFilePath(dir, base)) {
				return
			}
			counts[base]++
			parts = append(parts, uploadPart{fh: fh, base: base})
		}
	}
	if mode == "" {
		var conflicts []string
		seen := map[string]bool{}
		for _, part := range parts {
			if seen[part.base] {
				continue
			}
			seen[part.base] = true
			if counts[part.base] > 1 {
				conflicts = append(conflicts, part.base)
				continue
			}
			full, _, rerr := fm.Resolve(joinFilePath(dir, part.base))
			if rerr != nil {
				writeErr(w, http.StatusBadRequest, rerr.Error())
				return
			}
			if _, serr := os.Lstat(full); serr == nil {
				conflicts = append(conflicts, part.base)
			}
		}
		if len(conflicts) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":     fmt.Sprintf("İsim çakışması: %s zaten var", strings.Join(conflicts, ", ")),
				"conflicts": conflicts,
			})
			return
		}
	}
	uploaded := []files.Entry{}
	skipped := []string{}
	used := map[string]bool{}
	for _, part := range parts {
		base := part.base
		if mode != "overwrite" {
			full, _, rerr := fm.Resolve(joinFilePath(dir, base))
			if rerr != nil {
				writeErr(w, http.StatusBadRequest, rerr.Error())
				return
			}
			_, statErr := os.Lstat(full)
			exists := statErr == nil || used[base]
			if exists {
				if mode == "skip" {
					if !containsString(skipped, base) {
						skipped = append(skipped, base)
					}
					continue
				}
				if mode == "rename" {
					renamed, nerr := uniqueUploadName(fm, dir, base, used)
					if nerr != nil {
						writeErr(w, http.StatusBadRequest, nerr.Error())
						return
					}
					base = renamed
				}
			}
		}
		used[base] = true
		src, err := part.fh.Open()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		entry, err := fm.SaveUpload(dir, base, src)
		_ = src.Close()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		uploaded = append(uploaded, entry)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": uploaded, "skipped": skipped})
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func (s *Server) handleFilesDelete(w http.ResponseWriter, r *http.Request, sess store.Session) {
	mount := r.URL.Query().Get("mount")
	fm, ok := s.resolveWritableFilesManager(w, r, sess, mount)
	if !ok {
		return
	}
	relPath := r.URL.Query().Get("path")
	if !s.requireFilePath(w, sess, mount, relPath) {
		return
	}
	if !s.requireFileTree(w, sess, relPath) {
		return
	}
	if fm.Root() == "/" {
		if !systemPathsWritable(w, fm, relPath) {
			return
		}
		ip := s.clientIP(r)
		if !s.confirmLimit.allow(ip) {
			writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız parola denemesi — birkaç dakika bekleyin")
			return
		}
		pw := r.Header.Get("X-Confirm-Password")
		if strings.TrimSpace(pw) == "" {
			writeErr(w, http.StatusForbidden, "Sistem (/) üzerinde silme işlemi için yönetici parolası tekrarı gerekli")
			return
		}
		if !s.store.VerifyAdminPassword(pw) {
			s.confirmLimit.recordFail(ip)
			writeErr(w, http.StatusUnauthorized, "yönetici parolası hatalı")
			return
		}
		s.confirmLimit.reset(ip)
	}
	if r.URL.Query().Get("permanent") == "1" {
		if err := fm.Delete(relPath); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	id, err := s.moveToTrash(fm, mount, relPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "trashed": true, "id": id})
}
