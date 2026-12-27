package server

import (
	"errors"
	"fmt"
	"html/template"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/store"
)

var shareTokenRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{2,63}$`)

func isValidShareToken(tok string) bool {
	return shareTokenRe.MatchString(tok)
}

// shareOwnerDeny returns a predicate reporting whether a path relative to the
// files root is denied to the share's owner. Member-owned shares follow the
// owner's folder rules (including exclusions); admin-owned shares return nil.
func (s *Server) shareOwnerDeny(sh store.FileShare) func(rel string) bool {
	if sh.Owner == "" || s.store.IsAdminUsername(sh.Owner) {
		return nil
	}
	access, ok := s.store.UserAccessFor(sh.Owner)
	if !ok || access.Disabled {
		return func(string) bool { return true }
	}
	folders := access.Folders
	return func(rel string) bool {
		return !s.memberPathPolicyAllows(folders, rel) || !s.memberRealPathAllowed(folders, rel)
	}
}

// sharePathAllowed reports whether a public share may expose rel (relative to
// the files root) under the owner's folder rules.
func (s *Server) sharePathAllowed(sh store.FileShare, rel string) bool {
	deny := s.shareOwnerDeny(sh)
	if deny == nil {
		return true
	}
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(rel, "\\", "/")), "/")
	if clean == "." {
		clean = ""
	}
	return !deny(clean)
}

// shareSkip turns a member share's folder rules into the absolute-path filter
// used by the listing and archive walkers.
func (s *Server) shareSkip(sh store.FileShare) func(full string) bool {
	deny := s.shareOwnerDeny(sh)
	if deny == nil || s.files == nil {
		return nil
	}
	root := filepath.Clean(s.files.Root())
	return func(full string) bool {
		rel, err := filepath.Rel(root, filepath.Clean(full))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return true
		}
		if rel == "." {
			rel = ""
		}
		return deny(filepath.ToSlash(rel))
	}
}

func (s *Server) handleListShares(w http.ResponseWriter, _ *http.Request, sess store.Session) {
	admin := s.isAdminSession(sess)
	writeJSON(w, http.StatusOK, map[string]any{"items": s.store.ListSharesFor(sess.Username, admin)})
}

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if s.files == nil {
		writeErr(w, http.StatusServiceUnavailable, "dosya yöneticisi başlatılamadı")
		return
	}
	var body struct {
		Path         string `json:"path"`
		Source       string `json:"source"`
		Remote       string `json:"remote"`
		TTLHours     int    `json:"ttl_hours"`
		MaxDownloads int    `json:"max_downloads"`
		Password     string `json:"password"`
		Alias        string `json:"alias"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.TTLHours < 0 || body.TTLHours > 720 {
		writeErr(w, http.StatusBadRequest, "geçerlilik süresi 0 (süresiz) veya 1–720 saat arasında olmalı")
		return
	}
	if body.MaxDownloads < 0 || body.MaxDownloads > 10000 {
		writeErr(w, http.StatusBadRequest, "indirme limiti 0–10000 arasında olmalı")
		return
	}
	if len(body.Password) > 256 {
		writeErr(w, http.StatusBadRequest, "parola en fazla 256 karakter olabilir")
		return
	}
	if strings.EqualFold(strings.TrimSpace(body.Source), "cloud") {
		s.handleCreateCloudShare(w, r, sess, body.Path, body.Remote, body.TTLHours, body.MaxDownloads, body.Password, body.Alias)
		return
	}
	if hasTraversalSegment(body.Path) {
		writeErr(w, http.StatusBadRequest, "geçersiz dosya yolu")
		return
	}
	if !s.requireFilePath(w, sess, "", body.Path) {
		return
	}
	if !s.requireFileTree(w, sess, body.Path) {
		return
	}
	fullPath, normPath, err := s.files.Resolve(body.Path)
	if err != nil || normPath == "" {
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
		} else {
			writeErr(w, http.StatusBadRequest, "kök dizin paylaşılamaz")
		}
		return
	}
	linfo, err := os.Lstat(fullPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		writeErr(w, http.StatusBadRequest, "sembolik bağlantılar paylaşılamaz")
		return
	}
	fi, err := os.Stat(fullPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	isDir := fi.IsDir()
	if !isDir && !fi.Mode().IsRegular() {
		writeErr(w, http.StatusBadRequest, "yalnızca normal dosya veya klasör paylaşılabilir")
		return
	}

	var ttl time.Duration
	if body.TTLHours > 0 {
		ttl = time.Duration(body.TTLHours) * time.Hour
	}
	owner := ""
	if !s.isAdminSession(sess) {
		owner = sess.Username
	}
	info, err := s.store.CreateShareItemFor(normPath, fi.Name(), isDir, ttl, body.MaxDownloads, body.Password, body.Alias, owner)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, info)
}

func (s *Server) handleDeleteShare(w http.ResponseWriter, r *http.Request, sess store.Session) {
	tok := strings.TrimSpace(r.PathValue("token"))
	if !isValidShareToken(tok) {
		writeErr(w, http.StatusBadRequest, "geçersiz paylaşım belirteci")
		return
	}
	if sh, ok := s.store.GetShare(tok); ok && !s.isAdminSession(sess) && sh.Owner != sess.Username {
		writeErr(w, http.StatusForbidden, "bu paylaşım size ait değil")
		return
	}
	if err := s.store.DeleteShare(tok); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFilesZipDownload(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body struct {
		Paths []string `json:"paths"`
		Name  string   `json:"name"`
		Mount string   `json:"mount"`
	}
	if err := decodeJSON(w, r, &body, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fm, ok := s.resolveFilesManager(w, body.Mount)
	if !ok {
		return
	}
	for _, p := range body.Paths {
		if !s.requireFilePath(w, sess, body.Mount, p) {
			return
		}
		if !s.requireFileTree(w, sess, p) {
			return
		}
	}
	if err := fm.ValidateZipPaths(body.Paths); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	zipName := sanitizeZipDownloadName(body.Name)
	setZipDownloadHeaders(w, zipName)
	if err := fm.StreamZip(w, body.Paths); err != nil {
		abortStream(w, err)
	}
}

func (s *Server) handleFilesZipCreate(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body struct {
		Dir   string   `json:"dir"`
		Name  string   `json:"name"`
		Paths []string `json:"paths"`
		Mount string   `json:"mount"`
	}
	if err := decodeJSON(w, r, &body, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fm, ok := s.resolveWritableFilesManager(w, r, sess, body.Mount)
	if !ok {
		return
	}
	if !s.requireFilePath(w, sess, body.Mount, body.Dir) {
		return
	}
	for _, p := range body.Paths {
		if !s.requireFilePath(w, sess, body.Mount, p) {
			return
		}
		if !s.requireFileTree(w, sess, p) {
			return
		}
	}
	displayName := strings.TrimSpace(body.Name)
	if displayName == "" {
		displayName = "alcove-arsiv.zip"
	}
	targetDir := strings.TrimSpace(body.Dir)
	if targetDir == "" {
		targetDir = "/"
	}
	if name, err := files.SanitizeZipFilename(displayName); err == nil {
		target := joinFilePath(body.Dir, name)
		if !s.requireFilePath(w, sess, body.Mount, target) {
			return
		}
		if !systemPathsWritable(w, fm, target) {
			return
		}
	}
	jobID := s.jobs.Start("archive", "Arşiv oluşturuluyor: "+displayName, targetDir)
	entry, err := fm.CreateZipArchive(body.Dir, displayName, body.Paths)
	if err != nil {
		s.jobs.Finish(jobID, "", err)
		if errors.Is(err, files.ErrArchiveExists) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.jobs.Finish(jobID, fmt.Sprintf("%s oluşturuldu (%d öğe)", entry.Name, len(body.Paths)), nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": entry})
}

func (s *Server) handlePublicShareGet(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	if !isValidShareToken(tok) {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı geçersiz, iptal edilmiş veya süresi dolmuş olabilir.")
		return
	}
	sh, ok := s.store.GetShare(tok)
	if !ok {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı iptal edilmiş, süresi dolmuş veya indirme limitine ulaşmış olabilir.")
		return
	}
	if sh.Source == "cloud" {
		s.handlePublicCloudShareGet(w, r, tok, sh)
		return
	}
	if s.files == nil {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı geçersiz, iptal edilmiş veya süresi dolmuş olabilir.")
		return
	}
	if !s.sharePathAllowed(sh, sh.Path) {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı geçersiz, iptal edilmiş veya süresi dolmuş olabilir.")
		return
	}

	if sh.IsDir {
		s.handlePublicDirShareGet(w, r, tok, sh)
		return
	}

	if sh.PassHash != "" {
		f, fi, err := s.files.OpenFile(sh.Path)
		if err != nil {
			s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "Paylaşılan dosya artık sunucuda mevcut değil.")
			return
		}
		_ = f.Close()
		s.renderSharePage(w, http.StatusOK, sharePageData{
			Title:       sh.Name,
			Token:       tok,
			FileName:    sh.Name,
			FileSize:    formatShareBytes(fi.Size()),
			ExpiryText:  formatShareExpiry(sh.ExpiresAt),
			LimitText:   formatShareLimit(sh.Downloads, sh.MaxDownloads),
			HasPassword: true,
		})
		return
	}

	if r.Method == http.MethodGet && r.URL.Query().Get("dl") == "1" {
		s.serveConsumedShare(w, r, tok)
		return
	}

	f, fi, err := s.files.OpenFile(sh.Path)
	if err != nil {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "Paylaşılan dosya artık sunucuda mevcut değil.")
		return
	}
	_ = f.Close()
	s.renderSharePage(w, http.StatusOK, sharePageData{
		Title:      sh.Name,
		Token:      tok,
		FileName:   sh.Name,
		FileSize:   formatShareBytes(fi.Size()),
		ExpiryText: formatShareExpiry(sh.ExpiresAt),
		LimitText:  formatShareLimit(sh.Downloads, sh.MaxDownloads),
	})
}

func (s *Server) handlePublicDirShareGet(w http.ResponseWriter, r *http.Request, tok string, sh store.FileShare) {
	const maxListedFiles = 200
	if sh.PassHash != "" {
		_, totalFiles, totalSize, err := s.files.WalkShareEntriesSkip(sh.Path, 0, s.shareSkip(sh))
		if err != nil {
			s.renderShareError(w, http.StatusNotFound, "Klasör bulunamadı", "Paylaşılan klasör artık sunucuda mevcut değil.")
			return
		}
		s.renderSharePage(w, http.StatusOK, sharePageData{
			Title:       sh.Name,
			Token:       tok,
			FileName:    sh.Name,
			FileSize:    formatShareBytes(totalSize),
			IsDir:       true,
			TotalFiles:  totalFiles,
			ExpiryText:  formatShareExpiry(sh.ExpiresAt),
			LimitText:   formatShareLimit(sh.Downloads, sh.MaxDownloads),
			HasPassword: true,
		})
		return
	}

	if r.URL.Query().Get("dl") == "zip" {
		if r.Method == http.MethodHead {
			if err := s.files.ValidateZipPaths([]string{sh.Path}); err != nil {
				s.renderShareError(w, http.StatusNotFound, "Klasör bulunamadı", "Paylaşılan klasör artık sunucuda mevcut değil.")
				return
			}
			setZipDownloadHeaders(w, sanitizeZipDownloadName(sh.Name))
			w.WriteHeader(http.StatusOK)
			return
		}
		s.serveConsumedDirZip(w, tok)
		return
	}

	if subrel := r.URL.Query().Get("file"); subrel != "" {
		s.serveSharedSubFile(w, r, tok, sh, subrel)
		return
	}

	entries, totalFiles, totalSize, err := s.files.WalkShareEntriesSkip(sh.Path, maxListedFiles, s.shareSkip(sh))
	if err != nil {
		s.renderShareError(w, http.StatusNotFound, "Klasör bulunamadı", "Paylaşılan klasör artık sunucuda mevcut değil.")
		return
	}
	dirFiles := make([]shareDirFile, 0, len(entries))
	for _, e := range entries {
		dirFiles = append(dirFiles, shareDirFile{
			RelPath:     e.Path,
			EncodedPath: url.QueryEscape(e.Path),
			SizeText:    formatShareBytes(e.Size),
		})
	}
	s.renderSharePage(w, http.StatusOK, sharePageData{
		Title:      sh.Name,
		Token:      tok,
		FileName:   sh.Name,
		FileSize:   formatShareBytes(totalSize),
		IsDir:      true,
		TotalFiles: totalFiles,
		Truncated:  totalFiles > len(dirFiles),
		DirFiles:   dirFiles,
		ExpiryText: formatShareExpiry(sh.ExpiresAt),
		LimitText:  formatShareLimit(sh.Downloads, sh.MaxDownloads),
	})
}

func (s *Server) serveSharedSubFile(w http.ResponseWriter, r *http.Request, tok string, sh store.FileShare, subrel string) {
	if !s.sharePathAllowed(sh, joinFilePath(sh.Path, subrel)) {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "İstenen dosya bu paylaşılan klasörde bulunamadı.")
		return
	}
	f, fi, err := s.files.OpenShareSubFile(sh.Path, subrel)
	if err != nil {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "İstenen dosya bu paylaşılan klasörde bulunamadı.")
		return
	}
	if r.Method == http.MethodGet {
		if _, ok := s.store.ConsumeShareDownload(tok); !ok {
			_ = f.Close()
			s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
			return
		}
	}
	defer f.Close()
	setAttachmentHeaders(w, fi.Name())
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

func (s *Server) serveConsumedDirZip(w http.ResponseWriter, tok string) {
	sh, ok := s.store.GetShare(tok)
	if !ok {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
		return
	}
	if sh.Source != "cloud" && !s.sharePathAllowed(sh, sh.Path) {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı geçersiz, iptal edilmiş veya süresi dolmuş olabilir.")
		return
	}
	if err := s.files.ValidateZipPaths([]string{sh.Path}); err != nil {
		s.renderShareError(w, http.StatusNotFound, "Klasör bulunamadı", "Paylaşılan klasör artık sunucuda mevcut değil.")
		return
	}
	consumed, ok := s.store.ConsumeShareDownload(tok)
	if !ok {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
		return
	}
	setZipDownloadHeaders(w, sanitizeZipDownloadName(consumed.Name))
	if err := s.files.StreamZipSkip(w, []string{consumed.Path}, s.shareSkip(consumed)); err != nil {
		abortStream(w, err)
	}
}

func (s *Server) handlePublicSharePost(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.shareLimit.allow(ip) {
		s.renderShareError(w, http.StatusTooManyRequests, "Çok fazla deneme", "Güvenlik nedeniyle birkaç dakika bekleyip tekrar deneyin.")
		return
	}
	tok := r.PathValue("token")
	if !isValidShareToken(tok) {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı geçersiz, iptal edilmiş veya süresi dolmuş olabilir.")
		return
	}
	sh, ok := s.store.GetShare(tok)
	if !ok {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı iptal edilmiş, süresi dolmuş veya indirme limitine ulaşmış olabilir.")
		return
	}
	if !s.shareSourceAvailable(sh) {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı geçersiz, iptal edilmiş veya süresi dolmuş olabilir.")
		return
	}
	if sh.Source != "cloud" && !s.sharePathAllowed(sh, sh.Path) {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı geçersiz, iptal edilmiş veya süresi dolmuş olabilir.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		s.renderShareError(w, http.StatusBadRequest, "Geçersiz istek", "Form verisi okunamadı.")
		return
	}
	if sh.PassHash != "" {
		pw := r.FormValue("password")
		if !s.store.VerifySharePassword(tok, pw) {
			s.shareLimit.recordFail(ip)
			sizeText, totalFiles := s.shareSummary(sh)
			s.renderSharePage(w, http.StatusUnauthorized, sharePageData{
				Title:       sh.Name,
				Token:       tok,
				FileName:    sh.Name,
				FileSize:    sizeText,
				IsDir:       sh.IsDir,
				TotalFiles:  totalFiles,
				ExpiryText:  formatShareExpiry(sh.ExpiresAt),
				LimitText:   formatShareLimit(sh.Downloads, sh.MaxDownloads),
				HasPassword: true,
				Error:       "Parola hatalı. Lütfen tekrar deneyin.",
			})
			return
		}
		s.shareLimit.reset(ip)
	}
	if sh.Source == "cloud" {
		if sh.IsDir {
			s.serveConsumedCloudDirZip(w, r, tok)
		} else {
			s.serveConsumedCloudFile(w, r, tok)
		}
		return
	}
	if sh.IsDir {
		s.serveConsumedDirZip(w, tok)
		return
	}
	s.serveConsumedShare(w, r, tok)
}

func (s *Server) serveConsumedShare(w http.ResponseWriter, r *http.Request, tok string) {
	sh, ok := s.store.GetShare(tok)
	if !ok {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
		return
	}
	if sh.Source != "cloud" && !s.sharePathAllowed(sh, sh.Path) {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı geçersiz, iptal edilmiş veya süresi dolmuş olabilir.")
		return
	}
	fullPath, _, err := s.files.Resolve(sh.Path)
	if err != nil {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "Paylaşılan dosya artık sunucuda mevcut değil.")
		return
	}
	linfo, err := os.Lstat(fullPath)
	if err != nil || linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "Paylaşılan dosya artık sunucuda mevcut değil.")
		return
	}
	consumed, ok := s.store.ConsumeShareDownload(tok)
	if !ok {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
		return
	}
	f, fi, err := s.files.OpenFile(consumed.Path)
	if err != nil {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "Paylaşılan dosya artık sunucuda mevcut değil.")
		return
	}
	defer f.Close()
	setAttachmentHeaders(w, fi.Name())
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

func hasTraversalSegment(raw string) bool {
	if strings.ContainsRune(raw, 0) {
		return true
	}
	for _, part := range strings.Split(strings.ReplaceAll(raw, "\\", "/"), "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

func sanitizeZipDownloadName(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.Trim(name, " .")
	if name == "" || name == "." || name == ".." || name == "/" {
		name = "alcove-arsiv.zip"
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	if !strings.HasSuffix(strings.ToLower(name), ".zip") {
		name += ".zip"
	}
	if strings.EqualFold(name, ".zip") {
		return "alcove-arsiv.zip"
	}
	return name
}

func setAttachmentHeaders(w http.ResponseWriter, filename string) {
	cd := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if cd == "" {
		cd = "attachment; filename=" + strconv.Quote(filename)
	}
	w.Header().Set("Content-Disposition", cd)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
}

func setZipDownloadHeaders(w http.ResponseWriter, zipFilename string) {
	w.Header().Set("Content-Type", "application/zip")
	setAttachmentHeaders(w, zipFilename)
}

type shareDirFile struct {
	RelPath     string
	EncodedPath string
	SizeText    string
}

type sharePageData struct {
	Title        string
	Token        string
	FileName     string
	FileSize     string
	IsDir        bool
	TotalFiles   int
	Truncated    bool
	DirFiles     []shareDirFile
	ExpiryText   string
	LimitText    string
	HasPassword  bool
	Error        string
	IsErrorPage  bool
	ErrorTitle   string
	ErrorMsg     string
	Theme        string
	Accent       string
	Wallpaper    string
	CustomBGURL  string
	GlassBlurPx  int
	GlassAlpha   string
	WallpaperDim string
}

var sharePageTmpl = template.Must(template.New("share").Parse(`<!doctype html>
<html lang="tr" data-theme="{{.Theme}}" data-accent="{{.Accent}}" data-wallpaper="{{.Wallpaper}}">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <meta name="robots" content="noindex, nofollow" />
  <title>{{.Title}} — Alcove {{if .IsDir}}Klasör{{else}}Dosya{{end}} Paylaşımı</title>
  <style>
    :root {
      --glass-blur: {{.GlassBlurPx}}px;
      --glass-alpha: {{.GlassAlpha}};
      --wallpaper-dim: {{.WallpaperDim}};
      --accent: #38bdf8;
      --accent-solid: #0284c7;
      --accent-soft: rgba(56, 189, 248, 0.18);
      --accent-fg: #ffffff;
      --card-bg: rgba(13, 20, 34, clamp(0.68, calc(var(--glass-alpha) + 0.18), 0.92));
      --panel-bg: rgba(255, 255, 255, 0.055);
      --list-bg: rgba(7, 11, 19, 0.44);
      --list-head-bg: rgba(12, 19, 32, 0.9);
      --input-bg: rgba(7, 11, 19, 0.65);
      --border: rgba(255, 255, 255, 0.16);
      --border-soft: rgba(255, 255, 255, 0.09);
      --specular: inset 0 1px 0 rgba(255, 255, 255, 0.16);
      --shadow: 0 24px 64px rgba(0, 0, 0, 0.48);
      --fg: #f8fafc;
      --fg-2: rgba(226, 232, 240, 0.82);
      --fg-3: rgba(148, 163, 184, 0.88);
      --hover: rgba(255, 255, 255, 0.055);
      --badge-bg: rgba(255, 255, 255, 0.08);
      --alert-bg: rgba(239, 68, 68, 0.18);
      --alert-border: rgba(239, 68, 68, 0.38);
      --alert-fg: #fecaca;
    }
    :root[data-theme="light"] {
      --card-bg: rgba(252, 253, 255, clamp(0.76, calc(var(--glass-alpha) + 0.22), 0.94));
      --panel-bg: rgba(15, 23, 42, 0.045);
      --list-bg: rgba(255, 255, 255, 0.56);
      --list-head-bg: rgba(248, 250, 252, 0.92);
      --input-bg: rgba(15, 23, 42, 0.06);
      --border: rgba(15, 23, 42, 0.14);
      --border-soft: rgba(15, 23, 42, 0.09);
      --specular: inset 0 1px 0 rgba(255, 255, 255, 0.9);
      --shadow: 0 24px 64px rgba(15, 23, 42, 0.22);
      --fg: #0f172a;
      --fg-2: #475569;
      --fg-3: #64748b;
      --hover: rgba(15, 23, 42, 0.05);
      --badge-bg: rgba(15, 23, 42, 0.06);
      --alert-bg: rgba(239, 68, 68, 0.12);
      --alert-border: rgba(220, 38, 38, 0.32);
      --alert-fg: #b91c1c;
    }
    @media (prefers-color-scheme: light) {
      :root[data-theme="system"] {
        --card-bg: rgba(252, 253, 255, clamp(0.76, calc(var(--glass-alpha) + 0.22), 0.94));
        --panel-bg: rgba(15, 23, 42, 0.045);
        --list-bg: rgba(255, 255, 255, 0.56);
        --list-head-bg: rgba(248, 250, 252, 0.92);
        --input-bg: rgba(15, 23, 42, 0.06);
        --border: rgba(15, 23, 42, 0.14);
        --border-soft: rgba(15, 23, 42, 0.09);
        --specular: inset 0 1px 0 rgba(255, 255, 255, 0.9);
        --shadow: 0 24px 64px rgba(15, 23, 42, 0.22);
        --fg: #0f172a;
        --fg-2: #475569;
        --fg-3: #64748b;
        --hover: rgba(15, 23, 42, 0.05);
        --badge-bg: rgba(15, 23, 42, 0.06);
        --alert-bg: rgba(239, 68, 68, 0.12);
        --alert-border: rgba(220, 38, 38, 0.32);
        --alert-fg: #b91c1c;
      }
    }
    :root[data-accent="sky"]     { --accent: #38bdf8; --accent-solid: #0284c7; --accent-soft: rgba(56, 189, 248, 0.18); --accent-fg: #ffffff; }
    :root[data-accent="emerald"] { --accent: #34d399; --accent-solid: #059669; --accent-soft: rgba(52, 211, 153, 0.18); --accent-fg: #ffffff; }
    :root[data-accent="teal"]    { --accent: #2dd4bf; --accent-solid: #0d9488; --accent-soft: rgba(45, 212, 191, 0.18); --accent-fg: #042f2e; }
    :root[data-accent="indigo"]  { --accent: #818cf8; --accent-solid: #4f46e5; --accent-soft: rgba(129, 140, 248, 0.18); --accent-fg: #ffffff; }
    :root[data-accent="violet"]  { --accent: #a78bfa; --accent-solid: #7c3aed; --accent-soft: rgba(167, 139, 250, 0.18); --accent-fg: #ffffff; }
    :root[data-accent="amber"]   { --accent: #fbbf24; --accent-solid: #d97706; --accent-soft: rgba(251, 191, 36, 0.18); --accent-fg: #0b0f17; }
    :root[data-accent="coral"]   { --accent: #fb923c; --accent-solid: #ea580c; --accent-soft: rgba(251, 146, 60, 0.18); --accent-fg: #1c0a05; }
    :root[data-accent="rose"]    { --accent: #fb7185; --accent-solid: #e11d48; --accent-soft: rgba(251, 113, 133, 0.18); --accent-fg: #ffffff; }
    :root[data-accent="cyan"]    { --accent: #22d3ee; --accent-solid: #0891b2; --accent-soft: rgba(34, 211, 238, 0.18); --accent-fg: #062a33; }
    :root[data-accent="blue"]    { --accent: #60a5fa; --accent-solid: #2563eb; --accent-soft: rgba(96, 165, 250, 0.18); --accent-fg: #ffffff; }
    :root[data-accent="fuchsia"] { --accent: #e879f9; --accent-solid: #c026d3; --accent-soft: rgba(232, 121, 249, 0.18); --accent-fg: #2a052e; }
    :root[data-accent="red"]     { --accent: #f87171; --accent-solid: #dc2626; --accent-soft: rgba(248, 113, 113, 0.18); --accent-fg: #2a0505; }
    :root[data-accent="yellow"]  { --accent: #fde047; --accent-solid: #ca8a04; --accent-soft: rgba(253, 224, 71, 0.18); --accent-fg: #1c1400; }
    :root[data-accent="lime"]    { --accent: #a3e635; --accent-solid: #65a30d; --accent-soft: rgba(163, 230, 53, 0.18); --accent-fg: #142104; }
    :root[data-accent="green"]   { --accent: #4ade80; --accent-solid: #16a34a; --accent-soft: rgba(74, 222, 128, 0.18); --accent-fg: #052e16; }
    :root[data-accent="slate"]   { --accent: #94a3b8; --accent-solid: #475569; --accent-soft: rgba(148, 163, 184, 0.18); --accent-fg: #0f172a; }
    :root[data-theme="light"][data-accent="cyan"]    { --accent: #0e7490; --accent-solid: #0e7490; --accent-soft: rgba(14, 116, 144, 0.14); --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="blue"]    { --accent: #1d4ed8; --accent-solid: #1d4ed8; --accent-soft: rgba(29, 78, 216, 0.14); --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="fuchsia"] { --accent: #a21caf; --accent-solid: #a21caf; --accent-soft: rgba(162, 28, 175, 0.14); --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="red"]     { --accent: #b91c1c; --accent-solid: #b91c1c; --accent-soft: rgba(185, 28, 28, 0.14); --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="yellow"]  { --accent: #854d0e; --accent-solid: #854d0e; --accent-soft: rgba(133, 77, 14, 0.14); --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="lime"]    { --accent: #4d7c0f; --accent-solid: #4d7c0f; --accent-soft: rgba(77, 124, 15, 0.14); --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="green"]   { --accent: #15803d; --accent-solid: #15803d; --accent-soft: rgba(21, 128, 61, 0.14); --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="slate"]   { --accent: #475569; --accent-solid: #475569; --accent-soft: rgba(71, 85, 105, 0.14); --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="sky"]     { --accent: #0284c7; }
    :root[data-theme="light"][data-accent="emerald"] { --accent: #059669; }
    :root[data-theme="light"][data-accent="teal"]    { --accent: #0f766e; --accent-solid: #0f766e; --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="indigo"]  { --accent: #4338ca; --accent-solid: #4338ca; --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="violet"]  { --accent: #7c3aed; }
    :root[data-theme="light"][data-accent="amber"]   { --accent: #d97706; --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="coral"]   { --accent: #c2410c; --accent-solid: #c2410c; --accent-fg: #ffffff; }
    :root[data-theme="light"][data-accent="rose"]    { --accent: #e11d48; }
    *, *::before, *::after { box-sizing: border-box; }
    html { min-height: 100%; background: #070b14; }
    .bg-layer, .bg-dim {
      position: fixed; inset: 0; pointer-events: none; z-index: 0;
    }
    .bg-layer { background-size: cover; background-position: center; }
    .bg-dim { background: rgba(5, 9, 18, var(--wallpaper-dim)); }
    :root[data-wallpaper="aurora"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 20% 15%, rgba(56, 189, 248, 0.42), transparent 60%),
        radial-gradient(ellipse 70% 55% at 80% 25%, rgba(139, 92, 246, 0.38), transparent 62%),
        radial-gradient(ellipse 90% 60% at 50% 95%, rgba(16, 185, 129, 0.28), transparent 65%),
        linear-gradient(160deg, #07111e 0%, #0e172a 48%, #0a1420 100%);
    }
    :root[data-wallpaper="midnight"] .bg-layer {
      background:
        radial-gradient(ellipse 75% 50% at 75% 15%, rgba(59, 130, 246, 0.34), transparent 58%),
        radial-gradient(ellipse 65% 50% at 15% 85%, rgba(99, 102, 241, 0.30), transparent 60%),
        linear-gradient(145deg, #04070f 0%, #0c1324 55%, #070c18 100%);
    }
    :root[data-wallpaper="nordic"] .bg-layer {
      background:
        radial-gradient(ellipse 85% 60% at 30% 20%, rgba(148, 163, 184, 0.38), transparent 62%),
        radial-gradient(ellipse 70% 55% at 75% 75%, rgba(56, 189, 248, 0.26), transparent 60%),
        linear-gradient(165deg, #1e293b 0%, #334155 50%, #1e293b 100%);
    }
    :root[data-wallpaper="sunset"] .bg-layer {
      background:
        radial-gradient(ellipse 75% 55% at 25% 20%, rgba(251, 146, 60, 0.44), transparent 60%),
        radial-gradient(ellipse 70% 55% at 80% 35%, rgba(244, 63, 94, 0.38), transparent 60%),
        radial-gradient(ellipse 80% 55% at 50% 95%, rgba(139, 92, 246, 0.36), transparent 65%),
        linear-gradient(160deg, #1a1026 0%, #2b1429 52%, #130f24 100%);
    }
    :root[data-wallpaper="forest"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 20% 20%, rgba(16, 185, 129, 0.38), transparent 60%),
        radial-gradient(ellipse 75% 55% at 82% 80%, rgba(20, 184, 166, 0.30), transparent 62%),
        linear-gradient(155deg, #051614 0%, #0c2622 50%, #071919 100%);
    }
    :root[data-wallpaper="ocean"] .bg-layer {
      background:
        radial-gradient(ellipse 85% 55% at 50% 10%, rgba(14, 165, 233, 0.44), transparent 58%),
        radial-gradient(ellipse 75% 60% at 15% 85%, rgba(6, 182, 212, 0.34), transparent 62%),
        linear-gradient(165deg, #061529 0%, #0c2744 50%, #06182c 100%);
    }
    :root[data-wallpaper="violet"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 25% 18%, rgba(168, 85, 247, 0.44), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(236, 72, 153, 0.32), transparent 60%),
        linear-gradient(155deg, #0d081c 0%, #1c1038 52%, #0b0718 100%);
    }
    :root[data-wallpaper="sand"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 25% 20%, rgba(251, 191, 36, 0.36), transparent 60%),
        radial-gradient(ellipse 75% 55% at 78% 78%, rgba(234, 88, 12, 0.30), transparent 60%),
        linear-gradient(160deg, #1c1917 0%, #292524 52%, #171412 100%);
    }
    :root[data-wallpaper="meadow"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 22% 18%, rgba(52, 211, 153, 0.34), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(16, 185, 129, 0.26), transparent 62%),
        linear-gradient(155deg, #ecfdf5 0%, #c7f9e5 48%, #9ff0d0 100%);
    }
    :root[data-wallpaper="peach"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 24% 20%, rgba(251, 146, 60, 0.32), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(244, 114, 182, 0.26), transparent 62%),
        linear-gradient(155deg, #fff7ed 0%, #ffe4e6 50%, #fed7aa 100%);
    }
    :root[data-wallpaper="lavender"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 22% 18%, rgba(167, 139, 250, 0.36), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(196, 181, 253, 0.30), transparent 62%),
        linear-gradient(155deg, #f5f3ff 0%, #ede9fe 50%, #ddd6fe 100%);
    }
    :root[data-wallpaper="dune"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 24% 20%, rgba(245, 158, 11, 0.32), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(251, 146, 60, 0.24), transparent 62%),
        linear-gradient(160deg, #fefce8 0%, #fde68a 52%, #fbbf24 100%);
    }
    :root[data-wallpaper="lagoon"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 24% 20%, rgba(34, 211, 238, 0.32), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(45, 212, 191, 0.24), transparent 62%),
        linear-gradient(160deg, #ecfeff 0%, #a5f3fc 52%, #67e8f9 100%);
    }
    :root[data-wallpaper="ember"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 24% 20%, rgba(249, 115, 22, 0.42), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(239, 68, 68, 0.32), transparent 62%),
        linear-gradient(155deg, #1c0a05 0%, #431407 50%, #7c2d12 100%);
    }
    :root[data-wallpaper="plum"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 24% 20%, rgba(217, 70, 239, 0.38), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(236, 72, 153, 0.30), transparent 62%),
        linear-gradient(155deg, #1f0a1c 0%, #3b0d33 50%, #581c53 100%);
    }
    :root[data-wallpaper="pine"] .bg-layer {
      background:
        radial-gradient(ellipse 80% 55% at 24% 20%, rgba(20, 184, 166, 0.36), transparent 60%),
        radial-gradient(ellipse 75% 55% at 80% 80%, rgba(16, 185, 129, 0.22), transparent 62%),
        linear-gradient(155deg, #04120f 0%, #072a25 50%, #0b3b34 100%);
    }
    .bg-custom-img {
      position: fixed; inset: 0; width: 100%; height: 100%;
      object-fit: cover; pointer-events: none; z-index: 0;
    }
    body {
      margin: 0;
      width: 100%;
      min-height: 100dvh;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, system-ui, sans-serif;
      color: var(--fg);
      display: flex;
      flex-direction: column;
      align-items: center;
      justify-content: center;
      padding: clamp(16px, 4vw, 40px);
    }
    .card {
      position: relative; z-index: 1;
      width: 100%;
      max-width: 460px;
      padding: 32px 28px;
      border-radius: 24px;
      background: var(--card-bg);
      backdrop-filter: blur(calc(var(--glass-blur) + 6px)) saturate(1.65);
      -webkit-backdrop-filter: blur(calc(var(--glass-blur) + 6px)) saturate(1.65);
      border: 1px solid var(--border);
      box-shadow: var(--specular), var(--shadow);
      text-align: center;
    }
    .card.wide {
      max-width: 720px;
      text-align: left;
      padding: 28px 30px;
    }
    .brand-bar {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      margin-bottom: 22px;
    }
    .card:not(.wide) .brand-bar { justify-content: center; }
    .brand {
      display: inline-flex; align-items: center; gap: 8px;
      font-size: 13px; font-weight: 600; color: var(--fg-2);
      letter-spacing: 0.01em;
    }
    .brand svg { color: var(--accent); }
    .badge-kind {
      display: inline-flex; align-items: center; gap: 6px;
      padding: 4px 10px; border-radius: 99px;
      font-size: 12px; font-weight: 600;
      background: var(--badge-bg);
      border: 1px solid var(--border-soft);
      color: var(--fg-2);
    }
    .dir-hero {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 18px;
      flex-wrap: wrap;
      margin-bottom: 18px;
    }
    .dir-hero-left {
      display: flex;
      align-items: center;
      gap: 16px;
      min-width: 0;
      flex: 1;
    }
    .icon-box {
      width: 60px; height: 60px; margin: 0 auto 16px;
      border-radius: 16px;
      flex-shrink: 0;
      display: grid; place-items: center;
      background: var(--accent-soft);
      border: 1px solid color-mix(in srgb, var(--accent) 40%, transparent);
      color: var(--accent);
    }
    .card.wide .icon-box { margin: 0; width: 54px; height: 54px; }
    .icon-box.dir {
      background: linear-gradient(145deg, rgba(251, 191, 36, 0.24), rgba(217, 119, 6, 0.14));
      border-color: rgba(217, 119, 6, 0.36);
      color: #d97706;
    }
    :root[data-theme="dark"] .icon-box.dir { color: #fbbf24; }
    .icon-box.err {
      background: rgba(239, 68, 68, 0.18);
      border-color: rgba(239, 68, 68, 0.35);
      color: #ef4444;
    }
    h1 {
      margin: 0 0 6px;
      font-size: 20px; font-weight: 700;
      word-break: break-word; line-height: 1.3;
    }
    .sub { margin: 0 0 18px; font-size: 14px; color: var(--fg-2); line-height: 1.5; }
    .card.wide .sub { margin: 0; }
    .meta {
      display: grid; gap: 8px;
      margin: 18px 0 22px; padding: 14px 16px;
      border-radius: 14px;
      background: var(--panel-bg);
      border: 1px solid var(--border-soft);
      font-size: 13px; text-align: left;
    }
    .card.wide .meta {
      grid-template-columns: repeat(4, minmax(0, 1fr));
      gap: 12px;
      margin: 0 0 18px;
      padding: 12px 16px;
    }
    .meta-row { display: flex; justify-content: space-between; gap: 12px; }
    .card.wide .meta-row { flex-direction: column; gap: 3px; }
    .meta-k { color: var(--fg-3); font-size: 12px; }
    .meta-v { font-weight: 600; color: var(--fg); font-variant-numeric: tabular-nums; }
    .field { margin-bottom: 14px; text-align: left; }
    .field label { display: block; font-size: 12px; font-weight: 600; color: var(--fg-2); margin-bottom: 6px; }
    .input {
      width: 100%; padding: 12px 14px; border-radius: 12px;
      background: var(--input-bg);
      border: 1px solid var(--border);
      color: var(--fg); font-size: 14px; outline: none;
    }
    .input:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .btn {
      display: inline-flex; align-items: center; justify-content: center; gap: 8px;
      width: 100%; min-height: 44px; padding: 11px 18px; border-radius: 12px;
      border: none; cursor: pointer; text-decoration: none;
      font-size: 14px; font-weight: 600; color: var(--accent-fg);
      background: var(--accent-solid);
      box-shadow: 0 8px 22px color-mix(in srgb, var(--accent-solid) 38%, transparent);
      transition: transform 0.12s ease, filter 0.12s ease;
      white-space: nowrap;
    }
    .card.wide .dir-hero .btn { width: auto; padding: 11px 20px; }
    .btn:hover { filter: brightness(1.08); transform: translateY(-1px); }
    .btn:active { transform: translateY(0); }
    .file-list {
      text-align: left;
      max-height: 420px; overflow-y: auto;
      border-radius: 14px;
      background: var(--list-bg);
      border: 1px solid var(--border-soft);
    }
    .file-list-head {
      position: sticky; top: 0; z-index: 1;
      padding: 10px 16px; font-size: 12px; font-weight: 600;
      color: var(--fg-3);
      background: var(--list-head-bg);
      backdrop-filter: blur(10px);
      border-bottom: 1px solid var(--border-soft);
      display: flex; justify-content: space-between;
    }
    .file-row {
      display: flex; align-items: center; justify-content: space-between; gap: 12px;
      padding: 10px 16px;
      border-bottom: 1px solid var(--border-soft);
      font-size: 13.5px;
      transition: background 0.12s ease;
    }
    .file-row:hover { background: var(--hover); }
    .file-row:last-child { border-bottom: none; }
    .file-row-ic { color: var(--fg-3); flex-shrink: 0; display: grid; place-items: center; }
    .file-row-name {
      flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
      color: var(--fg); font-weight: 500;
    }
    .file-row-size {
      font-size: 12px; color: var(--fg-3);
      font-variant-numeric: tabular-nums; white-space: nowrap;
    }
    .file-row-dl {
      display: inline-flex; align-items: center; gap: 5px;
      min-height: 32px; padding: 5px 12px; border-radius: 8px;
      background: var(--accent-soft);
      border: 1px solid color-mix(in srgb, var(--accent) 34%, transparent);
      color: var(--accent); font-size: 12px; font-weight: 600;
      text-decoration: none; white-space: nowrap;
      transition: background 0.12s ease, color 0.12s ease;
    }
    .file-row-dl:hover { background: var(--accent-solid); color: var(--accent-fg); border-color: transparent; }
    .note-trunc {
      padding: 10px 16px; font-size: 12px; color: var(--fg-3);
      border-top: 1px solid var(--border-soft); text-align: center;
    }
    .alert {
      margin: 0 0 14px; padding: 10px 12px; border-radius: 10px;
      background: var(--alert-bg);
      border: 1px solid var(--alert-border);
      color: var(--alert-fg); font-size: 13px; text-align: left;
    }
    .foot {
      margin-top: 18px; font-size: 12px; color: var(--fg-3);
      text-align: center;
    }
    @media (max-width: 620px) {
      .card, .card.wide { padding: 22px 18px; border-radius: 20px; }
      .card.wide .meta { grid-template-columns: repeat(2, minmax(0, 1fr)); }
      .card.wide .dir-hero { flex-direction: column; align-items: stretch; }
      .card.wide .dir-hero .btn { width: 100%; }
      .file-row { padding: 10px 12px; gap: 8px; }
      .file-row-dl { min-height: 36px; padding: 6px 12px; }
    }
  </style>
</head>
<body>
  <div class="bg-layer" aria-hidden="true"></div>
  {{if .CustomBGURL}}<img class="bg-custom-img" src="{{.CustomBGURL}}" alt="" aria-hidden="true" />{{end}}
  <div class="bg-dim" aria-hidden="true"></div>
  <main class="card{{if and .IsDir (not .HasPassword) (not .IsErrorPage)}} wide{{end}}">
    <div class="brand-bar">
      <div class="brand">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="3" width="18" height="18" rx="5"/><circle cx="12" cy="12" r="3" fill="currentColor" stroke="none"/></svg>
        <span>Alcove</span>
      </div>
      {{if and .IsDir (not .HasPassword) (not .IsErrorPage)}}
        <span class="badge-kind">Klasör Paylaşımı</span>
      {{end}}
    </div>
    {{if .IsErrorPage}}
      <div class="icon-box err">
        <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/></svg>
      </div>
      <h1>{{.ErrorTitle}}</h1>
      <p class="sub">{{.ErrorMsg}}</p>
      <div class="foot">Güvenli doğrudan paylaşım · Alcove</div>
    {{else if and .IsDir (not .HasPassword)}}
      <div class="dir-hero">
        <div class="dir-hero-left">
          <div class="icon-box dir">
            <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/></svg>
          </div>
          <div style="min-width:0">
            <h1>{{.FileName}}</h1>
            <p class="sub">Tümünü .zip olarak veya aşağıdaki dosyaları tek tek indirebilirsiniz.</p>
          </div>
        </div>
        <a class="btn" href="/s/{{.Token}}?dl=zip">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" x2="12" y1="15" y2="3"/></svg>
          <span>Tümünü .zip Olarak İndir</span>
        </a>
      </div>
      <div class="meta">
        <div class="meta-row"><span class="meta-k">Dosya Sayısı</span><span class="meta-v">{{.TotalFiles}}</span></div>
        {{if .FileSize}}<div class="meta-row"><span class="meta-k">Toplam Boyut</span><span class="meta-v">{{.FileSize}}</span></div>{{end}}
        <div class="meta-row"><span class="meta-k">Geçerlilik</span><span class="meta-v">{{.ExpiryText}}</span></div>
        <div class="meta-row"><span class="meta-k">İndirme</span><span class="meta-v">{{.LimitText}}</span></div>
      </div>
      {{if .Error}}<div class="alert" role="alert">{{.Error}}</div>{{end}}
      {{if .DirFiles}}
        <div class="file-list">
          <div class="file-list-head"><span>Klasör İçeriği</span><span>{{len .DirFiles}} / {{.TotalFiles}} dosya</span></div>
          {{range .DirFiles}}
            <div class="file-row">
              <span class="file-row-ic" aria-hidden="true"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/></svg></span>
              <span class="file-row-name" title="{{.RelPath}}">{{.RelPath}}</span>
              <span class="file-row-size">{{.SizeText}}</span>
              <a class="file-row-dl" href="/s/{{$.Token}}?file={{.EncodedPath}}">İndir</a>
            </div>
          {{end}}
          {{if .Truncated}}<div class="note-trunc">İlk {{len .DirFiles}} / {{.TotalFiles}} dosya listeleniyor — tamamı .zip arşivindedir.</div>{{end}}
        </div>
      {{else}}
        <div class="foot">Bu klasörde henüz dosya bulunmuyor.</div>
      {{end}}
      <div class="foot">Güvenli doğrudan paylaşım · Alcove</div>
    {{else}}
      <div class="icon-box{{if and .IsDir (not .HasPassword)}} dir{{end}}">
        {{if .HasPassword}}
          <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect width="18" height="11" x="3" y="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg>
        {{else}}
          <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/></svg>
        {{end}}
      </div>
      <h1>{{.FileName}}</h1>
      <p class="sub">
        {{if .HasPassword}}
          Bu {{if .IsDir}}klasör{{else}}dosya{{end}} parola ile korunuyor. İndirmek için parolayı girin.
        {{else}}
          Doğrudan indirmeye hazır dosya paylaşımı.
        {{end}}
      </p>
      <div class="meta">
        {{if and .IsDir (or (not .HasPassword) (gt .TotalFiles 0))}}<div class="meta-row"><span class="meta-k">Dosya Sayısı</span><span class="meta-v">{{.TotalFiles}}</span></div>{{end}}
        {{if .FileSize}}<div class="meta-row"><span class="meta-k">{{if .IsDir}}Toplam Boyut{{else}}Boyut{{end}}</span><span class="meta-v">{{.FileSize}}</span></div>{{end}}
        <div class="meta-row"><span class="meta-k">Geçerlilik</span><span class="meta-v">{{.ExpiryText}}</span></div>
        <div class="meta-row"><span class="meta-k">İndirme</span><span class="meta-v">{{.LimitText}}</span></div>
      </div>
      {{if .Error}}<div class="alert" role="alert">{{.Error}}</div>{{end}}
      {{if .HasPassword}}
        <form method="POST" action="/s/{{.Token}}" autocomplete="off">
          <div class="field">
            <label for="share-password">Paylaşım Parolası</label>
            <input class="input" id="share-password" name="password" type="password" placeholder="Parolayı girin..." required autofocus />
          </div>
          <button class="btn" type="submit">Doğrula ve {{if .IsDir}}.zip Olarak İndir{{else}}İndir{{end}}</button>
        </form>
      {{else}}
        <a class="btn" href="/s/{{.Token}}?dl=1">Dosyayı İndir</a>
      {{end}}
      <div class="foot">Güvenli doğrudan paylaşım · Alcove</div>
    {{end}}
  </main>
</body>
</html>`))

func (s *Server) handlePublicShareBG(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	if !isValidShareToken(tok) {
		http.NotFound(w, r)
		return
	}
	if _, ok := s.store.GetShare(tok); !ok {
		http.NotFound(w, r)
		return
	}
	s.serveShareWallpaper(w, r)
}

// handlePublicShareWallpaper serves the active custom wallpaper to public
// share pages, including share-not-found cards, so every share state keeps
// the configured background without requiring a valid share token.
func (s *Server) handlePublicShareWallpaper(w http.ResponseWriter, r *http.Request) {
	s.serveShareWallpaper(w, r)
}

func (s *Server) serveShareWallpaper(w http.ResponseWriter, r *http.Request) {
	prefs := s.store.GetPrefs()
	if prefs.Wallpaper != "custom" {
		http.NotFound(w, r)
		return
	}
	p := s.wallpaperPath()
	if p == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, p)
}

func (s *Server) renderSharePage(w http.ResponseWriter, status int, data sharePageData) {
	prefs := s.store.GetPrefs()
	data.Theme = prefs.Theme
	if data.Theme == "" {
		data.Theme = "dark"
	}
	data.Accent = prefs.Accent
	if data.Accent == "" {
		data.Accent = "sky"
	}
	data.Wallpaper = prefs.Wallpaper
	if data.Wallpaper == "" {
		data.Wallpaper = "aurora"
	}
	data.GlassBlurPx = prefs.GlassBlur
	if data.GlassBlurPx < 6 || data.GlassBlurPx > 32 {
		data.GlassBlurPx = 18
	}
	alpha := float64(prefs.GlassOpacity) / 100.0
	if alpha < 0.35 || alpha > 0.92 {
		alpha = 0.62
	}
	data.GlassAlpha = fmt.Sprintf("%.2f", alpha)
	dim := float64(prefs.WallpaperDim) / 100.0
	if dim < 0 || dim > 0.80 {
		dim = 0.32
	}
	data.WallpaperDim = fmt.Sprintf("%.2f", dim)
	if prefs.Wallpaper == "custom" {
		if strings.HasPrefix(prefs.WallpaperURL, "/api/wallpaper") && s.wallpaperPath() != "" {
			if data.Token != "" && !data.IsErrorPage {
				data.CustomBGURL = "/s/" + data.Token + "/bg"
			} else {
				data.CustomBGURL = "/s/bg"
			}
		} else if strings.HasPrefix(prefs.WallpaperURL, "https://") {
			data.CustomBGURL = prefs.WallpaperURL
		} else {
			data.Wallpaper = "aurora"
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = sharePageTmpl.Execute(w, data)
}

func (s *Server) renderShareError(w http.ResponseWriter, status int, title, msg string) {
	s.renderSharePage(w, status, sharePageData{
		Title:       title,
		IsErrorPage: true,
		ErrorTitle:  title,
		ErrorMsg:    msg,
	})
}

func formatShareBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	val := float64(n)
	i := 0
	for val >= 1024 && i < len(units)-1 {
		val /= 1024
		i++
	}
	if i == 0 || val >= 10 {
		return fmt.Sprintf("%.0f %s", val, units[i])
	}
	return fmt.Sprintf("%.1f %s", val, units[i])
}

func formatShareExpiry(exp time.Time) string {
	if exp.IsZero() {
		return "Süresiz"
	}
	rem := time.Until(exp)
	if rem <= 0 {
		return "Süresi doldu"
	}
	if rem < time.Hour {
		m := int(rem.Minutes())
		if m < 1 {
			m = 1
		}
		return fmt.Sprintf("%d dk kaldı", m)
	}
	if rem < 24*time.Hour {
		return fmt.Sprintf("%d saat kaldı", int(rem.Hours()))
	}
	d := int(rem.Hours() / 24)
	return fmt.Sprintf("%d gün kaldı", d)
}

func formatShareLimit(downloads, maxDownloads int) string {
	if maxDownloads <= 0 {
		return fmt.Sprintf("%d / Sınırsız", downloads)
	}
	rem := maxDownloads - downloads
	if rem < 0 {
		rem = 0
	}
	return fmt.Sprintf("%d / %d (%d kaldı)", downloads, maxDownloads, rem)
}
