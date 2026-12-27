package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/akdrhmz/alcove/internal/cloud"
	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/store"
)

const maxBulkFileItems = 200

func joinCloudPath(dir, name string) (string, error) {
	cleanDir, err := cloud.CleanPath(dir)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, `/\`+"\x00") || name == "." || name == ".." {
		return "", fmt.Errorf("geçersiz ad")
	}
	if cleanDir == "" {
		return name, nil
	}
	return cleanDir + "/" + name, nil
}

func parentCloudPath(cleanPath string) string {
	if idx := strings.LastIndex(cleanPath, "/"); idx > 0 {
		return cleanPath[:idx]
	}
	return ""
}

func (s *Server) handleFilesPlaces(w http.ResponseWriter, _ *http.Request, sess store.Session) {
	if !s.isAdminSession(sess) {
		access, ok := s.accessFor(sess)
		if !ok || len(access.Folders) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"places":     []files.Place{},
				"disks":      []any{},
				"files_root": "",
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"places":     s.memberPlaces(access.Folders),
			"disks":      []any{},
			"files_root": "",
		})
		return
	}
	var places []files.Place
	if s.files != nil {
		places = s.files.QuickPlaces()
	} else {
		places = []files.Place{}
	}
	snap := s.sys.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"places":     places,
		"disks":      snap.Disks,
		"files_root": s.cfg.FilesRoot,
	})
}

func (s *Server) handleFilesCopy(w http.ResponseWriter, r *http.Request, sess store.Session) {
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
		writeErr(w, http.StatusBadRequest, "kopyalamak için en az bir öğe seçin")
		return
	}
	if len(body.Paths) > maxBulkFileItems {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("tek seferde en fazla %d öğe kopyalanabilir", maxBulkFileItems))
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
	srcFM, ok := s.resolveFilesManager(w, srcMount)
	if !ok {
		return
	}
	dstFM, ok := s.resolveWritableFilesManager(w, r, sess, dstMount)
	if !ok {
		return
	}
	for _, p := range body.Paths {
		if !s.requireFilePath(w, sess, srcMount, p) {
			return
		}
		if !s.requireFileTree(w, sess, p) {
			return
		}
		dstPath := joinFilePath(body.Dest, path.Base(strings.ReplaceAll(p, "\\", "/")))
		if !s.requireFilePath(w, sess, dstMount, dstPath) {
			return
		}
		if !systemPathsWritable(w, dstFM, dstPath) {
			return
		}
	}
	sameMount := srcFM.Root() == dstFM.Root()
	jobID := s.jobs.Start("file-copy", fmt.Sprintf("%d öğe kopyalanıyor", len(body.Paths)), body.Dest)
	copied := make([]files.Entry, 0, len(body.Paths))
	for _, p := range body.Paths {
		var entry files.Entry
		var err error
		if sameMount {
			entry, err = srcFM.Copy(p, body.Dest)
		} else {
			entry, err = srcFM.CopyTo(p, dstFM, body.Dest)
		}
		if err != nil {
			s.jobs.Finish(jobID, "", err)
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		copied = append(copied, entry)
	}
	s.jobs.Finish(jobID, fmt.Sprintf("%d öğe kopyalandı", len(copied)), nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": copied})
}

func (s *Server) handleFilesMove(w http.ResponseWriter, r *http.Request, sess store.Session) {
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
		writeErr(w, http.StatusBadRequest, "taşımak için en az bir öğe seçin")
		return
	}
	if len(body.Paths) > maxBulkFileItems {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("tek seferde en fazla %d öğe taşınabilir", maxBulkFileItems))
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
	srcFM, ok := s.resolveWritableFilesManager(w, r, sess, srcMount)
	if !ok {
		return
	}
	dstFM, ok := s.resolveWritableFilesManager(w, r, sess, dstMount)
	if !ok {
		return
	}
	for _, p := range body.Paths {
		if !s.requireFilePath(w, sess, srcMount, p) {
			return
		}
		if !s.requireFileTree(w, sess, p) {
			return
		}
		dstPath := joinFilePath(body.Dest, path.Base(strings.ReplaceAll(p, "\\", "/")))
		if !s.requireFilePath(w, sess, dstMount, dstPath) {
			return
		}
	}
	if !systemPathsWritable(w, srcFM, body.Paths...) {
		return
	}
	for _, p := range body.Paths {
		if !systemPathsWritable(w, dstFM, joinFilePath(body.Dest, path.Base(strings.ReplaceAll(p, "\\", "/")))) {
			return
		}
	}
	sameMount := srcFM.Root() == dstFM.Root()
	jobID := s.jobs.Start("file-move", fmt.Sprintf("%d öğe taşınıyor", len(body.Paths)), body.Dest)
	moved := make([]files.Entry, 0, len(body.Paths))
	for _, p := range body.Paths {
		var entry files.Entry
		var err error
		if sameMount {
			entry, err = srcFM.Move(p, body.Dest)
		} else {
			entry, err = srcFM.MoveTo(p, dstFM, body.Dest)
		}
		if err != nil {
			s.jobs.Finish(jobID, "", err)
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		moved = append(moved, entry)
	}
	s.jobs.Finish(jobID, fmt.Sprintf("%d öğe taşındı", len(moved)), nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": moved})
}

func (s *Server) handleFilesExtract(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body struct {
		Path  string `json:"path"`
		Dest  string `json:"dest"`
		Mount string `json:"mount"`
	}
	if err := decodeJSON(w, r, &body, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fm, ok := s.resolveWritableFilesManager(w, r, sess, body.Mount)
	if !ok {
		return
	}
	if strings.TrimSpace(body.Path) == "" {
		writeErr(w, http.StatusBadRequest, "arşiv yolu zorunlu")
		return
	}
	if !s.requireFilePaths(w, sess, body.Mount, body.Path, body.Dest) {
		return
	}
	if !s.requireFileTree(w, sess, body.Dest) {
		return
	}
	if !systemPathsWritable(w, fm, body.Dest) {
		return
	}
	jobID := s.jobs.Start("file-extract", path.Base(body.Path)+" çıkarılıyor", body.Dest)
	count, err := fm.ExtractZip(body.Path, body.Dest)
	if err != nil {
		s.jobs.Finish(jobID, "", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.jobs.Finish(jobID, fmt.Sprintf("%d dosya çıkarıldı", count), nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "extracted": count})
}

// ---- FUSE-less rclone Cloud Storage Endpoints ----

func (s *Server) handleCloudStatus(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, s.cloud.Status())
}

func (s *Server) handleCloudInstallRclone(w http.ResponseWriter, r *http.Request, _ store.Session) {
	jobID := s.jobs.Start("cloud-install", "rclone kuruluyor", "rclone")
	st, err := s.cloud.InstallRclone(r.Context())
	if err != nil {
		s.jobs.Finish(jobID, "", err)
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.jobs.Finish(jobID, st.Version, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": st,
	})
}

func (s *Server) handleCloudOAuthStart(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		Provider     string `json:"provider"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.cloud.StartOAuthWithClient(r.Context(), body.Provider, body.ClientID, body.ClientSecret)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCloudOAuthComplete(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		SessionID   string `json:"session_id"`
		RedirectURL string `json:"redirect_url"`
		Name        string `json:"name"`
	}
	if err := decodeJSON(w, r, &body, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	remote, err := s.cloud.CompleteOAuth(r.Context(), body.SessionID, body.RedirectURL, body.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"remote": remote,
	})
}

func (s *Server) handleCloudOAuthCancel(w http.ResponseWriter, r *http.Request, _ store.Session) {
	id := strings.TrimSpace(r.PathValue("id"))
	s.cloud.CancelOAuth(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCloudListRemotes(w http.ResponseWriter, r *http.Request, _ store.Session) {
	items, err := s.cloud.ListRemotes(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": s.cloud.Status(),
		"items":  items,
	})
}

func (s *Server) handleCloudAddRemote(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var req cloud.AddRemoteRequest
	if err := decodeJSON(w, r, &req, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	remote, err := s.cloud.AddRemote(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, remote)
}

func (s *Server) handleCloudGetRemote(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := strings.TrimSpace(r.PathValue("name"))
	detail, err := s.cloud.GetRemote(r.Context(), name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleCloudUpdateRemote(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := strings.TrimSpace(r.PathValue("name"))
	var req cloud.AddRemoteRequest
	if err := decodeJSON(w, r, &req, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	renamed := false
	if strings.TrimSpace(req.RenameTo) != "" {
		remote, err := s.cloud.RenameRemote(r.Context(), name, req.RenameTo)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		name = remote.Name
		renamed = true
		req.RenameTo = ""
	}
	hasFields := req.Type != "" || req.URL != "" || req.Vendor != "" || req.Host != "" || req.Port != "" || req.User != "" || req.Pass != "" || req.AccessKey != "" || req.SecretKey != "" || req.Endpoint != "" || req.Region != "" || req.Token != "" || req.ClientID != "" || req.ClientSecret != ""
	if !hasFields && renamed {
		writeJSON(w, http.StatusOK, cloud.Remote{Name: name, Source: "alcove"})
		return
	}
	remote, err := s.cloud.UpdateRemote(r.Context(), name, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, remote)
}

func (s *Server) handleCloudDeleteRemote(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := strings.TrimSpace(r.PathValue("name"))
	if err := s.cloud.DeleteRemote(r.Context(), name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCloudList(w http.ResponseWriter, r *http.Request, _ store.Session) {
	remote := strings.TrimSpace(r.URL.Query().Get("remote"))
	if !cloud.ValidRemoteName(remote) {
		writeErr(w, http.StatusBadRequest, "geçersiz uzak depolama adı")
		return
	}
	cleanPath, err := cloud.CleanPath(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	entries, err := s.cloud.List(r.Context(), remote, cleanPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"remote":  remote,
		"path":    cleanPath,
		"parent":  parentCloudPath(cleanPath),
		"entries": entries,
	})
}

func isSafeInlineExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif",
		".mp4", ".webm", ".mov", ".m4v", ".ogv",
		".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac", ".opus",
		".pdf":
		return true
	}
	return false
}

func (s *Server) handleCloudDownload(w http.ResponseWriter, r *http.Request, _ store.Session) {
	remote := strings.TrimSpace(r.URL.Query().Get("remote"))
	if !cloud.ValidRemoteName(remote) {
		writeErr(w, http.StatusBadRequest, "geçersiz uzak depolama adı")
		return
	}
	cleanPath, err := cloud.CleanPath(r.URL.Query().Get("path"))
	if err != nil || cleanPath == "" {
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
		} else {
			writeErr(w, http.StatusBadRequest, "dosya yolu zorunlu")
		}
		return
	}
	entry, err := s.cloud.Stat(r.Context(), remote, cleanPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if entry.IsDir {
		writeErr(w, http.StatusBadRequest, "klasör doğrudan indirilemez")
		return
	}
	base := path.Base(cleanPath)
	ext := strings.ToLower(filepath.Ext(base))
	if ct := mime.TypeByExtension(ext); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if r.URL.Query().Get("inline") != "1" || !isSafeInlineExt(ext) {
		w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(base))
	}
	w.Header().Set("Cache-Control", "no-store")
	// Preview requests may cap how much is streamed (max= bytes, <= 4 MiB) so
	// a huge remote text file cannot be buffered in a browser or here.
	if mv := strings.TrimSpace(r.URL.Query().Get("max")); mv != "" {
		limit, perr := strconv.ParseInt(mv, 10, 64)
		if perr != nil || limit <= 0 || limit > 4<<20 {
			writeErr(w, http.StatusBadRequest, "geçersiz önizleme sınırı")
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		lw := &cloudLimitWriter{w: w, remaining: limit, onLimit: cancel}
		if err := s.cloud.StreamFile(ctx, lw, remote, cleanPath); err != nil && !errors.Is(err, errCloudPreviewLimit) {
			// The request may have been cancelled by the limit; only abort on
			// real failures that happened before any limit was hit.
			if r.Context().Err() == nil && ctx.Err() == nil {
				abortStream(w, err)
			}
		}
		return
	}
	if err := s.cloud.StreamFile(r.Context(), w, remote, cleanPath); err != nil {
		abortStream(w, err)
	}
}

var errCloudPreviewLimit = errors.New("önizleme sınırına ulaşıldı")

type cloudLimitWriter struct {
	w         io.Writer
	remaining int64
	onLimit   func()
}

func (l *cloudLimitWriter) Write(p []byte) (int, error) {
	if l.remaining <= 0 {
		l.onLimit()
		return 0, errCloudPreviewLimit
	}
	if int64(len(p)) > l.remaining {
		n, err := l.w.Write(p[:l.remaining])
		l.remaining -= int64(n)
		l.onLimit()
		if err != nil {
			return n, err
		}
		return n, errCloudPreviewLimit
	}
	n, err := l.w.Write(p)
	l.remaining -= int64(n)
	return n, err
}

func (s *Server) handleCloudUpload(w http.ResponseWriter, r *http.Request, _ store.Session) {
	remote := strings.TrimSpace(r.URL.Query().Get("remote"))
	if !cloud.ValidRemoteName(remote) {
		writeErr(w, http.StatusBadRequest, "geçersiz uzak depolama adı")
		return
	}
	cleanDir, err := cloud.CleanPath(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<20)
	mode, modeErr := uploadConflictMode(r)
	if modeErr != nil {
		writeErr(w, http.StatusBadRequest, modeErr.Error())
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "dosya yükleme ayrıştırılamadı")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	// Check all names before uploading anything so a conflict never leaves a partial upload.
	var names []string
	counts := map[string]int{}
	for _, fhs := range r.MultipartForm.File {
		for _, fh := range fhs {
			base := path.Base(strings.ReplaceAll(strings.TrimSpace(fh.Filename), "\\", "/"))
			if base == "" || base == "." || base == ".." {
				continue
			}
			if counts[base] == 0 {
				names = append(names, base)
			}
			counts[base]++
		}
	}
	if mode == "" {
		conflicts := []string{}
		for _, base := range names {
			if counts[base] > 1 {
				conflicts = append(conflicts, base)
				continue
			}
			target, jerr := joinCloudPath(cleanDir, base)
			if jerr != nil {
				writeErr(w, http.StatusBadRequest, jerr.Error())
				return
			}
			exists, xerr := s.cloud.Exists(r.Context(), remote, target)
			if xerr != nil {
				writeErr(w, http.StatusBadRequest, xerr.Error())
				return
			}
			if exists {
				conflicts = append(conflicts, base)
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
	uploaded := []string{}
	skipped := []string{}
	used := map[string]bool{}
	for _, fhs := range r.MultipartForm.File {
		for _, fh := range fhs {
			base := path.Base(strings.ReplaceAll(strings.TrimSpace(fh.Filename), "\\", "/"))
			if base == "" || base == "." || base == ".." {
				continue
			}
			if mode != "overwrite" {
				target, jerr := joinCloudPath(cleanDir, base)
				if jerr != nil {
					writeErr(w, http.StatusBadRequest, jerr.Error())
					return
				}
				exists := counts[base] > 1 || used[base]
				if !exists {
					var xerr error
					exists, xerr = s.cloud.Exists(r.Context(), remote, target)
					if xerr != nil {
						writeErr(w, http.StatusBadRequest, xerr.Error())
						return
					}
				}
				if exists {
					if mode == "skip" {
						if !containsString(skipped, base) {
							skipped = append(skipped, base)
						}
						continue
					}
					if mode == "rename" {
						ext := path.Ext(base)
						stem := strings.TrimSuffix(base, ext)
						found := ""
						for i := 1; i < 1000; i++ {
							cand := fmt.Sprintf("%s (%d)%s", stem, i, ext)
							if used[cand] {
								continue
							}
							candTarget, cerr := joinCloudPath(cleanDir, cand)
							if cerr != nil {
								writeErr(w, http.StatusBadRequest, cerr.Error())
								return
							}
							candExists, cerr := s.cloud.Exists(r.Context(), remote, candTarget)
							if cerr != nil {
								writeErr(w, http.StatusBadRequest, cerr.Error())
								return
							}
							if !candExists {
								found = cand
								break
							}
						}
						if found == "" {
							writeErr(w, http.StatusBadRequest, "uygun dosya adı bulunamadı")
							return
						}
						base = found
					}
				}
			}
			used[base] = true
			part, err := fh.Open()
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			err = s.cloud.UploadFile(r.Context(), remote, cleanDir, base, part)
			_ = part.Close()
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			uploaded = append(uploaded, base)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": uploaded, "skipped": skipped})
}

func (s *Server) handleCloudMkdir(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		Remote string `json:"remote"`
		Path   string `json:"path"`
		Name   string `json:"name"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	target, err := joinCloudPath(body.Path, body.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cloud.Mkdir(r.Context(), strings.TrimSpace(body.Remote), target); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": target})
}

func (s *Server) handleCloudDeleteItem(w http.ResponseWriter, r *http.Request, _ store.Session) {
	remote := strings.TrimSpace(r.URL.Query().Get("remote"))
	if !cloud.ValidRemoteName(remote) {
		writeErr(w, http.StatusBadRequest, "geçersiz uzak depolama adı")
		return
	}
	isDir := r.URL.Query().Get("is_dir") == "1" || r.URL.Query().Get("is_dir") == "true"
	if err := s.cloud.Delete(r.Context(), remote, r.URL.Query().Get("path"), isDir); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCloudTransfer(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body struct {
		Mode      string   `json:"mode"`
		SrcType   string   `json:"src_type"`
		SrcRemote string   `json:"src_remote"`
		SrcMount  string   `json:"src_mount"`
		SrcPaths  []string `json:"src_paths"`
		DstType   string   `json:"dst_type"`
		DstRemote string   `json:"dst_remote"`
		DstMount  string   `json:"dst_mount"`
		DstPath   string   `json:"dst_path"`
	}
	if err := decodeJSON(w, r, &body, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	if mode != "copy" && mode != "move" {
		writeErr(w, http.StatusBadRequest, "mod copy veya move olmalı")
		return
	}
	srcType := strings.ToLower(strings.TrimSpace(body.SrcType))
	dstType := strings.ToLower(strings.TrimSpace(body.DstType))
	if (srcType != "local" && srcType != "cloud") || (dstType != "local" && dstType != "cloud") {
		writeErr(w, http.StatusBadRequest, "kaynak ve hedef türü local veya cloud olmalı")
		return
	}
	if len(body.SrcPaths) == 0 {
		writeErr(w, http.StatusBadRequest, "aktarım için en az bir kaynak seçin")
		return
	}
	if len(body.SrcPaths) > maxBulkFileItems {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("tek seferde en fazla %d öğe aktarılabilir", maxBulkFileItems))
		return
	}

	var srcFM, dstFM *files.Manager
	if srcType == "local" {
		var ok bool
		if mode == "move" {
			srcFM, ok = s.resolveWritableFilesManager(w, r, sess, body.SrcMount)
		} else {
			srcFM, ok = s.resolveFilesManager(w, body.SrcMount)
		}
		if !ok {
			return
		}
	}
	if dstType == "local" {
		var ok bool
		dstFM, ok = s.resolveWritableFilesManager(w, r, sess, body.DstMount)
		if !ok {
			return
		}
	}
	if srcType == "cloud" && !cloud.ValidRemoteName(strings.TrimSpace(body.SrcRemote)) {
		writeErr(w, http.StatusBadRequest, "geçersiz kaynak uzak depolama adı")
		return
	}
	if dstType == "cloud" && !cloud.ValidRemoteName(strings.TrimSpace(body.DstRemote)) {
		writeErr(w, http.StatusBadRequest, "geçersiz hedef uzak depolama adı")
		return
	}

	var dstLocalFull, dstCloudClean string
	var err error
	if dstType == "local" {
		if hasTraversalSegment(body.DstPath) {
			writeErr(w, http.StatusBadRequest, "geçersiz yerel hedef yolu")
			return
		}
		if !systemPathsWritable(w, dstFM, body.DstPath) {
			return
		}
		dstLocalFull, _, err = dstFM.Resolve(body.DstPath)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		dstCloudClean, err = cloud.CleanPath(body.DstPath)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	type transferPair struct {
		src  string
		dst  string
		name string
	}
	pairs := make([]transferPair, 0, len(body.SrcPaths))
	srcRemote := strings.TrimSpace(body.SrcRemote)
	dstRemote := strings.TrimSpace(body.DstRemote)

	for _, raw := range body.SrcPaths {
		var srcSpec, baseName string
		var isDir bool
		if srcType == "local" {
			if hasTraversalSegment(raw) {
				writeErr(w, http.StatusBadRequest, "geçersiz yerel kaynak yolu")
				return
			}
			full, norm, rerr := srcFM.Resolve(raw)
			if rerr != nil {
				writeErr(w, http.StatusBadRequest, rerr.Error())
				return
			}
			if mode == "move" && !systemPathsWritable(w, srcFM, raw) {
				return
			}
			if norm == "" && mode == "move" {
				writeErr(w, http.StatusBadRequest, "kök dizin taşınamaz")
				return
			}
			li, serr := os.Lstat(full)
			if serr != nil {
				writeErr(w, http.StatusBadRequest, serr.Error())
				return
			}
			if li.Mode()&os.ModeSymlink != 0 {
				writeErr(w, http.StatusBadRequest, "sembolik bağlantılar aktarılamaz")
				return
			}
			isDir = li.IsDir()
			baseName = path.Base(norm)
			srcSpec = full
		} else {
			cleanSrc, cerr := cloud.CleanPath(raw)
			if cerr != nil || cleanSrc == "" {
				if cerr != nil {
					writeErr(w, http.StatusBadRequest, cerr.Error())
				} else {
					writeErr(w, http.StatusBadRequest, "kaynak bulut yolu zorunlu")
				}
				return
			}
			baseName = path.Base(cleanSrc)
			entry, serr := s.cloud.Stat(r.Context(), srcRemote, cleanSrc)
			if serr != nil {
				writeErr(w, http.StatusBadRequest, serr.Error())
				return
			}
			isDir = entry.IsDir
			srcSpec = srcRemote + ":" + cleanSrc
		}

		if baseName == "" || baseName == "." || baseName == ".." {
			writeErr(w, http.StatusBadRequest, "kaynak öğe adı zorunlu")
			return
		}
		var dstSpec string
		if dstType == "local" {
			target := dstLocalFull
			if isDir {
				target = filepath.Join(dstLocalFull, baseName)
			}
			dstSpec = target
		} else {
			targetCloud := dstCloudClean
			if isDir {
				targetCloud = path.Join(targetCloud, baseName)
			}
			dstSpec = dstRemote + ":" + targetCloud
		}
		pairs = append(pairs, transferPair{src: srcSpec, dst: dstSpec, name: baseName})
	}

	// Validate every destination after resolving the sources and before writing.
	usedNames := map[string]bool{}
	if dstType == "cloud" {
		entries, err := s.cloud.List(r.Context(), dstRemote, dstCloudClean)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		for _, entry := range entries {
			usedNames[strings.ToLower(entry.Name)] = true
		}
	} else if st, err := os.Stat(dstLocalFull); err != nil || !st.IsDir() {
		writeErr(w, http.StatusBadRequest, "yerel hedef dizin okunamadı")
		return
	}
	for _, pair := range pairs {
		key := strings.ToLower(pair.name)
		exists := usedNames[key]
		if dstType == "local" && !exists {
			_, err := os.Lstat(filepath.Join(dstLocalFull, pair.name))
			if err != nil && !os.IsNotExist(err) {
				writeErr(w, http.StatusBadRequest, "yerel hedef dosya sorgulanamadı")
				return
			}
			exists = err == nil
		}
		if exists {
			writeErr(w, http.StatusConflict, fmt.Sprintf("İsim çakışması: %s zaten var", pair.name))
			return
		}
		usedNames[key] = true
	}

	title := fmt.Sprintf("Bulut aktarımı (%s, %d öğe)", mode, len(pairs))
	jobID := s.jobs.Start("cloud-transfer", title, dstRemote)
	var outBuf strings.Builder
	for _, pair := range pairs {
		out, terr := s.cloud.Transfer(r.Context(), mode, pair.src, pair.dst)
		if out != "" {
			if outBuf.Len() > 0 {
				outBuf.WriteByte('\n')
			}
			outBuf.WriteString(out)
		}
		if terr != nil {
			s.jobs.Finish(jobID, outBuf.String(), terr)
			writeErr(w, http.StatusBadRequest, terr.Error())
			return
		}
	}
	s.jobs.Finish(jobID, outBuf.String(), nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"count":  len(pairs),
		"output": outBuf.String(),
	})
}
