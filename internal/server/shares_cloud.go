package server

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/cloud"
	"github.com/akdrhmz/alcove/internal/store"
)

const cloudShareTimeout = 60 * time.Second

type cloudShareWalkEntry struct {
	RelPath string
	Size    int64
	ModTime int64
}

func (s *Server) shareSourceAvailable(sh store.FileShare) bool {
	if sh.Source == "cloud" {
		return s.cloud != nil
	}
	return s.files != nil
}

func (s *Server) shareSummary(sh store.FileShare) (string, int) {
	if sh.Source == "cloud" {
		if s.cloud == nil {
			return "", 0
		}
		if sh.IsDir && sh.PassHash != "" {
			return "", 0
		}
		ctx, cancel := context.WithTimeout(context.Background(), cloudShareTimeout)
		defer cancel()
		if sh.IsDir {
			if _, tf, ts, err := s.walkCloudShare(ctx, sh.Remote, sh.Path, 0); err == nil {
				return formatShareBytes(ts), tf
			}
			return "", 0
		}
		if e, err := s.cloud.Stat(ctx, sh.Remote, sh.Path); err == nil {
			return formatShareBytes(e.Size), 0
		}
		return "", 0
	}
	if s.files == nil {
		return "", 0
	}
	if sh.IsDir {
		if _, tf, ts, err := s.files.WalkShareEntriesSkip(sh.Path, 0, s.shareSkip(sh)); err == nil {
			return formatShareBytes(ts), tf
		}
		return "", 0
	}
	if f, fi, err := s.files.OpenFile(sh.Path); err == nil {
		_ = f.Close()
		return formatShareBytes(fi.Size()), 0
	}
	return "", 0
}

func (s *Server) handleCreateCloudShare(w http.ResponseWriter, r *http.Request, sess store.Session, rawPath, rawRemote string, ttlHours, maxDownloads int, password, alias string) {
	if !s.isAdminSession(sess) {
		writeErr(w, http.StatusForbidden, "bulut paylaşımları yalnız yönetici içindir")
		return
	}
	if s.cloud == nil {
		writeErr(w, http.StatusServiceUnavailable, "bulut yöneticisi başlatılamadı")
		return
	}
	remote := strings.TrimSpace(rawRemote)
	if !cloud.ValidRemoteName(remote) {
		writeErr(w, http.StatusBadRequest, "geçersiz bulut uzak depolama adı")
		return
	}
	cleaned, err := cloud.CleanPath(rawPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if cleaned == "" {
		writeErr(w, http.StatusBadRequest, "bulut kök dizini paylaşılamaz")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cloudShareTimeout)
	defer cancel()
	entry, err := s.cloud.Stat(ctx, remote, cleaned)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bulut öğesi bulunamadı veya erişilemiyor")
		return
	}
	var ttl time.Duration
	if ttlHours > 0 {
		ttl = time.Duration(ttlHours) * time.Hour
	}
	info, err := s.store.CreateCloudShareItemFor(remote, cleaned, entry.Name, entry.IsDir, ttl, maxDownloads, password, alias, "")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, info)
}

func (s *Server) handlePublicCloudShareGet(w http.ResponseWriter, r *http.Request, tok string, sh store.FileShare) {
	if s.cloud == nil || sh.Remote == "" {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım bulunamadı", "Bu bağlantı artık kullanılamıyor.")
		return
	}
	if sh.IsDir {
		s.handlePublicCloudDirGet(w, r, tok, sh)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cloudShareTimeout)
	defer cancel()
	entry, err := s.cloud.Stat(ctx, sh.Remote, sh.Path)
	if err != nil || entry.IsDir {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "Paylaşılan dosya artık bulutta mevcut değil.")
		return
	}
	if sh.PassHash != "" {
		s.renderSharePage(w, http.StatusOK, sharePageData{
			Title:       sh.Name,
			Token:       tok,
			FileName:    sh.Name,
			FileSize:    formatShareBytes(entry.Size),
			ExpiryText:  formatShareExpiry(sh.ExpiresAt),
			LimitText:   formatShareLimit(sh.Downloads, sh.MaxDownloads),
			HasPassword: true,
		})
		return
	}
	if r.Method == http.MethodGet && r.URL.Query().Get("dl") == "1" {
		s.serveConsumedCloudFile(w, r, tok)
		return
	}
	s.renderSharePage(w, http.StatusOK, sharePageData{
		Title:      sh.Name,
		Token:      tok,
		FileName:   sh.Name,
		FileSize:   formatShareBytes(entry.Size),
		ExpiryText: formatShareExpiry(sh.ExpiresAt),
		LimitText:  formatShareLimit(sh.Downloads, sh.MaxDownloads),
	})
}

func (s *Server) serveConsumedCloudFile(w http.ResponseWriter, r *http.Request, tok string) {
	sh, ok := s.store.GetShare(tok)
	if !ok || s.cloud == nil {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cloudShareTimeout)
	defer cancel()
	entry, err := s.cloud.Stat(ctx, sh.Remote, sh.Path)
	if err != nil || entry.IsDir {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "Paylaşılan dosya artık bulutta mevcut değil.")
		return
	}
	consumed, ok := s.store.ConsumeShareDownload(tok)
	if !ok {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
		return
	}
	setAttachmentHeaders(w, consumed.Name)
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := s.cloud.StreamFile(r.Context(), w, consumed.Remote, consumed.Path); err != nil {
		abortStream(w, err)
	}
}

func (s *Server) handlePublicCloudDirGet(w http.ResponseWriter, r *http.Request, tok string, sh store.FileShare) {
	ctx, cancel := context.WithTimeout(r.Context(), cloudShareTimeout)
	defer cancel()
	entry, err := s.cloud.Stat(ctx, sh.Remote, sh.Path)
	if err != nil || !entry.IsDir {
		s.renderShareError(w, http.StatusNotFound, "Klasör bulunamadı", "Paylaşılan klasör artık bulutta mevcut değil.")
		return
	}
	if sh.PassHash != "" {
		s.renderSharePage(w, http.StatusOK, sharePageData{
			Title:       sh.Name,
			Token:       tok,
			FileName:    sh.Name,
			IsDir:       true,
			ExpiryText:  formatShareExpiry(sh.ExpiresAt),
			LimitText:   formatShareLimit(sh.Downloads, sh.MaxDownloads),
			HasPassword: true,
		})
		return
	}
	if r.URL.Query().Get("dl") == "zip" {
		if r.Method == http.MethodHead {
			setZipDownloadHeaders(w, sanitizeZipDownloadName(sh.Name))
			w.WriteHeader(http.StatusOK)
			return
		}
		s.serveConsumedCloudDirZip(w, r, tok)
		return
	}
	if subrel := r.URL.Query().Get("file"); subrel != "" {
		s.serveSharedCloudSubFile(w, r, tok, sh, subrel)
		return
	}
	entries, totalFiles, totalSize, err := s.walkCloudShare(ctx, sh.Remote, sh.Path, 200)
	if err != nil {
		s.renderShareError(w, http.StatusNotFound, "Klasör bulunamadı", "Paylaşılan klasör artık bulutta mevcut değil.")
		return
	}
	dirFiles := make([]shareDirFile, 0, len(entries))
	for _, e := range entries {
		dirFiles = append(dirFiles, shareDirFile{
			RelPath:     e.RelPath,
			EncodedPath: url.QueryEscape(e.RelPath),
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

func (s *Server) serveSharedCloudSubFile(w http.ResponseWriter, r *http.Request, tok string, sh store.FileShare, subrel string) {
	rel, err := cloud.CleanPath(subrel)
	if err != nil || rel == "" {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "İstenen dosya bu paylaşılan klasörde bulunamadı.")
		return
	}
	clean := sh.Path + "/" + rel
	ctx, cancel := context.WithTimeout(r.Context(), cloudShareTimeout)
	defer cancel()
	entry, err := s.cloud.Stat(ctx, sh.Remote, clean)
	if err != nil || entry.IsDir {
		s.renderShareError(w, http.StatusNotFound, "Dosya bulunamadı", "İstenen dosya bu paylaşılan klasörde bulunamadı.")
		return
	}
	if r.Method == http.MethodGet {
		if _, ok := s.store.ConsumeShareDownload(tok); !ok {
			s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
			return
		}
	}
	setAttachmentHeaders(w, path.Base(clean))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := s.cloud.StreamFile(r.Context(), w, sh.Remote, clean); err != nil {
		abortStream(w, err)
	}
}

func (s *Server) serveConsumedCloudDirZip(w http.ResponseWriter, r *http.Request, tok string) {
	sh, ok := s.store.GetShare(tok)
	if !ok || s.cloud == nil {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	entry, err := s.cloud.Stat(ctx, sh.Remote, sh.Path)
	if err != nil || !entry.IsDir {
		s.renderShareError(w, http.StatusNotFound, "Klasör bulunamadı", "Paylaşılan klasör artık bulutta mevcut değil.")
		return
	}
	if r.Method == http.MethodHead {
		setZipDownloadHeaders(w, sanitizeZipDownloadName(sh.Name))
		w.WriteHeader(http.StatusOK)
		return
	}
	consumed, ok := s.store.ConsumeShareDownload(tok)
	if !ok {
		s.renderShareError(w, http.StatusNotFound, "Paylaşım kullanılamıyor", "Bu bağlantı süresi dolmuş veya indirme limitine ulaşmış.")
		return
	}
	setZipDownloadHeaders(w, sanitizeZipDownloadName(consumed.Name))
	zw := zip.NewWriter(w)
	stats := &cloudZipStats{}
	if err := s.addCloudDirToZip(ctx, zw, consumed.Remote, consumed.Path, "", 0, stats); err != nil {
		_ = zw.Close()
		abortStream(w, err)
		return
	}
	if err := zw.Close(); err != nil {
		abortStream(w, err)
	}
}

const (
	cloudZipMaxDepth = 16
	cloudZipMaxFiles = 2000
	cloudZipMaxBytes = int64(1 << 30)
)

type cloudZipStats struct {
	files int
	bytes int64
}

type cloudZipLimitWriter struct {
	w     io.Writer
	stats *cloudZipStats
	limit int64
}

func (lw *cloudZipLimitWriter) Write(p []byte) (int, error) {
	remaining := lw.limit - lw.stats.bytes
	if remaining <= 0 {
		return 0, errors.New("bulut arşivi boyut sınırı (1 GiB) aşıldı")
	}
	if int64(len(p)) > remaining {
		n, err := lw.w.Write(p[:remaining])
		lw.stats.bytes += int64(n)
		if err != nil {
			return n, err
		}
		return n, errors.New("bulut arşivi boyut sınırı (1 GiB) aşıldı")
	}
	n, err := lw.w.Write(p)
	lw.stats.bytes += int64(n)
	return n, err
}

func (s *Server) addCloudDirToZip(ctx context.Context, zw *zip.Writer, remote, dir, rel string, depth int, stats *cloudZipStats) error {
	if depth > cloudZipMaxDepth {
		return fmt.Errorf("bulut klasörü derinlik sınırı (%d) aşıldı", cloudZipMaxDepth)
	}
	entries, err := s.cloud.List(ctx, remote, dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if invalidCloudShareName(e.Name) {
			continue
		}
		child := joinCloudChild(dir, e.Name)
		childRel := e.Name
		if rel != "" {
			childRel = rel + "/" + e.Name
		}
		if e.IsDir {
			if err := s.addCloudDirToZip(ctx, zw, remote, child, childRel, depth+1, stats); err != nil {
				return err
			}
			continue
		}
		stats.files++
		if stats.files > cloudZipMaxFiles {
			return fmt.Errorf("bulut arşivi dosya sayısı sınırı (%d) aşıldı", cloudZipMaxFiles)
		}
		if e.Size > 0 && stats.bytes+e.Size > cloudZipMaxBytes {
			return errors.New("bulut arşivi boyut sınırı (1 GiB) aşıldı")
		}
		hdr := &zip.FileHeader{Name: childRel, Method: zip.Deflate}
		if e.ModTime > 0 {
			hdr.Modified = time.Unix(e.ModTime, 0)
		}
		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		lw := &cloudZipLimitWriter{w: fw, stats: stats, limit: cloudZipMaxBytes}
		if err := s.cloud.StreamFile(ctx, lw, remote, child); err != nil {
			return err
		}
	}
	return nil
}

const (
	cloudShareCacheTTL   = 45 * time.Second
	cloudShareCacheLimit = 64
	cloudShareMaxEntries = 5000
)

type cloudShareCacheEntry struct {
	entries    []cloudShareWalkEntry
	totalFiles int
	totalSize  int64
	at         time.Time
	ready      chan struct{}
}

func sliceCloudShareEntries(all []cloudShareWalkEntry, maxListed int) []cloudShareWalkEntry {
	if maxListed <= 0 || maxListed >= len(all) {
		return append([]cloudShareWalkEntry(nil), all...)
	}
	return append([]cloudShareWalkEntry(nil), all[:maxListed]...)
}

// walkCloudShare recursively lists a shared cloud folder. Public share links
// are unauthenticated, so results are cached briefly and concurrent requests
// share one walk instead of each triggering a full recursive rclone listing.
func (s *Server) walkCloudShare(ctx context.Context, remote, base string, maxListed int) ([]cloudShareWalkEntry, int, int64, error) {
	key := remote + "\x00" + base
	s.cloudShareMu.Lock()
	if s.cloudShareCache == nil {
		s.cloudShareCache = map[string]*cloudShareCacheEntry{}
	}
	for {
		e, ok := s.cloudShareCache[key]
		if !ok {
			break
		}
		if !e.at.IsZero() && time.Since(e.at) < cloudShareCacheTTL {
			entries, tf, ts := sliceCloudShareEntries(e.entries, maxListed), e.totalFiles, e.totalSize
			s.cloudShareMu.Unlock()
			return entries, tf, ts, nil
		}
		if e.at.IsZero() {
			ch := e.ready
			s.cloudShareMu.Unlock()
			select {
			case <-ch:
			case <-ctx.Done():
				return nil, 0, 0, ctx.Err()
			}
			s.cloudShareMu.Lock()
			continue
		}
		break
	}
	if len(s.cloudShareCache) >= cloudShareCacheLimit {
		for k, e := range s.cloudShareCache {
			if !e.at.IsZero() {
				delete(s.cloudShareCache, k)
			}
		}
		if len(s.cloudShareCache) >= cloudShareCacheLimit {
			s.cloudShareCache = map[string]*cloudShareCacheEntry{}
		}
	}
	entry := &cloudShareCacheEntry{ready: make(chan struct{})}
	s.cloudShareCache[key] = entry
	s.cloudShareMu.Unlock()

	out := make([]cloudShareWalkEntry, 0)
	totalFiles := 0
	totalSize := int64(0)
	visited := 0
	var walk func(dir, rel string, depth int) error
	walk = func(dir, rel string, depth int) error {
		if visited >= cloudShareMaxEntries || len(out) >= cloudShareMaxEntries {
			return nil
		}
		if depth > 16 {
			return errors.New("bulut klasörü çok derin")
		}
		entries, err := s.cloud.List(ctx, remote, dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if visited >= cloudShareMaxEntries || len(out) >= cloudShareMaxEntries {
				return nil
			}
			if invalidCloudShareName(e.Name) {
				continue
			}
			visited++
			child := joinCloudChild(dir, e.Name)
			childRel := e.Name
			if rel != "" {
				childRel = rel + "/" + e.Name
			}
			if e.IsDir {
				if err := walk(child, childRel, depth+1); err != nil {
					return err
				}
				continue
			}
			totalFiles++
			if e.Size > 0 {
				totalSize += e.Size
			}
			out = append(out, cloudShareWalkEntry{RelPath: childRel, Size: e.Size, ModTime: e.ModTime})
		}
		return nil
	}
	if err := walk(base, "", 0); err != nil {
		s.cloudShareMu.Lock()
		if s.cloudShareCache[key] == entry {
			delete(s.cloudShareCache, key)
		}
		close(entry.ready)
		s.cloudShareMu.Unlock()
		return nil, 0, 0, err
	}
	s.cloudShareMu.Lock()
	if s.cloudShareCache[key] == entry {
		entry.entries = out
		entry.totalFiles = totalFiles
		entry.totalSize = totalSize
		entry.at = time.Now()
	} else {
		// Evicted while walking (cache cleared); still return the result.
		entry.entries = out
		entry.totalFiles = totalFiles
		entry.totalSize = totalSize
		entry.at = time.Now()
	}
	close(entry.ready)
	s.cloudShareMu.Unlock()
	return sliceCloudShareEntries(out, maxListed), totalFiles, totalSize, nil
}

func invalidCloudShareName(name string) bool {
	return name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0)
}

func joinCloudChild(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}
