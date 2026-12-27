package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/akdrhmz/alcove/internal/store"
)

const backupSourcesFileName = "maintenance-sources.json"

type backupSourceConfig struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	URL        string `json:"url,omitempty"`
	Repository string `json:"repository,omitempty"`
	Password   string `json:"password,omitempty"`
}

type backupSourceView struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	URL         string `json:"url,omitempty"`
	Repository  string `json:"repository,omitempty"`
	HasPassword bool   `json:"has_password"`
}

type backupSourceSummary struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Enabled       bool   `json:"enabled"`
	OK            bool   `json:"ok"`
	Error         string `json:"error,omitempty"`
	RepoCount     int    `json:"repo_count"`
	SnapshotCount int    `json:"snapshot_count"`
	LatestAt      string `json:"latest_at,omitempty"`
}

type backupProviderSnapshot struct {
	ID         string
	RepoID     string
	PlanID     string
	SourceID   string
	SourceType string
	SourceName string
	Time       time.Time
	Paths      []string
	PlanPaths  []string
}

type backupProviderData struct {
	Summary   backupSourceSummary
	Repos     []backrestRepoSummary
	Snapshots []backupProviderSnapshot
}

type backupCoverage struct {
	Covered    bool
	PlanID     string
	RepoID     string
	SnapshotID string
	Last       string
	SourceID   string
	SourceType string
	SourceName string
}

type backupSourceInput struct {
	ID            string `json:"id"`
	Type          string `json:"type"`
	Name          string `json:"name"`
	Enabled       *bool  `json:"enabled"`
	URL           string `json:"url"`
	Repository    string `json:"repository"`
	Password      string `json:"password"`
	ClearPassword bool   `json:"clear_password"`
}

type resticSnapshotInfo struct {
	ID      string   `json:"id"`
	ShortID string   `json:"short_id"`
	Time    string   `json:"time"`
	Paths   []string `json:"paths"`
}

var repoCredentialRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/@\s]+@`)

func redactRepository(raw string) string {
	return repoCredentialRe.ReplaceAllString(strings.TrimSpace(raw), "${1}***@")
}

func sanitizeBackupError(message string, src backupSourceConfig) string {
	msg := strings.TrimSpace(message)
	if src.Repository != "" {
		msg = strings.ReplaceAll(msg, src.Repository, redactRepository(src.Repository))
	}
	if src.Password != "" {
		msg = strings.ReplaceAll(msg, src.Password, "***")
	}
	if src.URL != "" {
		msg = strings.ReplaceAll(msg, src.URL, redactRepository(src.URL))
	}
	msg = strings.ReplaceAll(msg, "\r", " ")
	msg = strings.ReplaceAll(msg, "\n", " · ")
	if len(msg) > 320 {
		msg = msg[:320] + "…"
	}
	return msg
}

func backupSourceViewOf(src backupSourceConfig) backupSourceView {
	return backupSourceView{
		ID:          src.ID,
		Type:        src.Type,
		Name:        src.Name,
		Enabled:     src.Enabled,
		URL:         redactRepository(src.URL),
		Repository:  redactRepository(src.Repository),
		HasPassword: src.Password != "",
	}
}

func (s *Server) backupSourcesPath() string {
	return filepath.Join(s.cfg.DataDir, backupSourcesFileName)
}

func (s *Server) loadBackupSources() ([]backupSourceConfig, error) {
	raw, err := os.ReadFile(s.backupSourcesPath())
	if errors.Is(err, os.ErrNotExist) {
		if u := strings.TrimRight(strings.TrimSpace(s.cfg.BackrestURL), "/"); u != "" {
			return []backupSourceConfig{{
				ID: "backrest-env", Type: "backrest", Name: "Backrest", Enabled: true, URL: u,
			}}, nil
		}
		return []backupSourceConfig{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("yedek kaynakları okunamadı: %w", err)
	}
	var doc struct {
		Version int                  `json:"version"`
		Sources []backupSourceConfig `json:"sources"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("yedek kaynakları dosyası geçersiz: %w", err)
	}
	if doc.Sources == nil {
		doc.Sources = []backupSourceConfig{}
	}
	return doc.Sources, nil
}

func (s *Server) saveBackupSources(sources []backupSourceConfig) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("veri klasörü oluşturulamadı: %w", err)
	}
	raw, err := json.MarshalIndent(struct {
		Version int                  `json:"version"`
		Sources []backupSourceConfig `json:"sources"`
	}{Version: 1, Sources: sources}, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	path := s.backupSourcesPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, maintenanceFilePerms); err != nil {
		return fmt.Errorf("yedek kaynakları yazılamadı: %w", err)
	}
	if err := os.Chmod(tmp, maintenanceFilePerms); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("yedek kaynakları kaydedilemedi: %w", err)
	}
	return nil
}

func validateBackupSource(in backupSourceInput, existing *backupSourceConfig) (backupSourceConfig, error) {
	typ := strings.ToLower(strings.TrimSpace(in.Type))
	if typ != "backrest" && typ != "restic" {
		return backupSourceConfig{}, errors.New("kaynak türü backrest veya restic olmalı")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		if typ == "backrest" {
			name = "Backrest"
		} else {
			name = "Restic"
		}
	}
	if utf8.RuneCountInString(name) > 80 || strings.ContainsAny(name, "\r\n\x00") {
		return backupSourceConfig{}, errors.New("kaynak adı en fazla 80 karakter olmalı")
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	out := backupSourceConfig{ID: "", Type: typ, Name: name, Enabled: enabled}
	if existing != nil {
		out.ID = existing.ID
	}
	switch typ {
	case "backrest":
		rawURL := strings.TrimRight(strings.TrimSpace(in.URL), "/")
		if rawURL == "" || len(rawURL) > 512 || strings.ContainsAny(rawURL, "\r\n\x00") {
			return backupSourceConfig{}, errors.New("Backrest adresi gerekli (http:// veya https://)")
		}
		u, err := url.ParseRequestURI(rawURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return backupSourceConfig{}, errors.New("Backrest adresi http:// veya https:// ile geçerli bir adres olmalı")
		}
		if u.User != nil {
			return backupSourceConfig{}, errors.New("Backrest adresi kullanıcı/parola içermemeli")
		}
		out.URL = rawURL
	case "restic":
		repo := strings.TrimSpace(in.Repository)
		if existing != nil && repo == redactRepository(existing.Repository) {
			repo = existing.Repository
		}
		if repo == "" || len(repo) > 512 || strings.ContainsAny(repo, "\r\n\x00") {
			return backupSourceConfig{}, errors.New("Restic deposu gerekli (yerel yol veya rest: / sftp: adresi)")
		}
		if strings.HasPrefix(repo, "-") {
			return backupSourceConfig{}, errors.New("Restic deposu '-' ile başlayamaz")
		}
		if strings.Contains(repo, "***@") {
			return backupSourceConfig{}, errors.New("Restic deposundaki gizli değeri gerçek adresle yazın")
		}
		password := in.Password
		if in.ClearPassword {
			password = ""
		} else if password == "" && existing != nil {
			password = existing.Password
		}
		if len(password) > 1024 || strings.ContainsAny(password, "\r\n\x00") {
			return backupSourceConfig{}, errors.New("Restic parolası geçersiz")
		}
		out.Repository = repo
		out.Password = password
	}
	return out, nil
}

func newBackupSourceID(existing []backupSourceConfig) string {
	used := map[string]bool{}
	for _, src := range existing {
		used[src.ID] = true
	}
	for {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return fmt.Sprintf("src-%d", time.Now().UnixNano())
		}
		id := "src-" + hex.EncodeToString(b[:])
		if !used[id] {
			return id
		}
	}
}

func (s *Server) handleListBackupSources(w http.ResponseWriter, r *http.Request, _ store.Session) {
	sources, err := s.loadBackupSources()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]backupSourceView, 0, len(sources))
	for _, src := range sources {
		items = append(items, backupSourceViewOf(src))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleSaveBackupSource(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var in backupSourceInput
	if err := decodeJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.backupSourcesMu.Lock()
	defer s.backupSourcesMu.Unlock()
	sources, err := s.loadBackupSources()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	idx := -1
	id := strings.TrimSpace(in.ID)
	if id != "" {
		for i := range sources {
			if sources[i].ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			writeErr(w, http.StatusNotFound, "yedek kaynağı bulunamadı")
			return
		}
	}
	var existing *backupSourceConfig
	if idx >= 0 {
		existing = &sources[idx]
	}
	src, err := validateBackupSource(in, existing)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if idx >= 0 {
		src.ID = sources[idx].ID
		sources[idx] = src
	} else {
		if len(sources) >= 8 {
			writeErr(w, http.StatusBadRequest, "en fazla 8 yedek kaynağı eklenebilir")
			return
		}
		src.ID = newBackupSourceID(sources)
		sources = append(sources, src)
	}
	if err := s.saveBackupSources(sources); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateMaintenanceOverview()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "source": backupSourceViewOf(src)})
}

func (s *Server) handleDeleteBackupSource(w http.ResponseWriter, r *http.Request, _ store.Session) {
	id := strings.TrimSpace(r.PathValue("id"))
	s.backupSourcesMu.Lock()
	defer s.backupSourcesMu.Unlock()
	sources, err := s.loadBackupSources()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := sources[:0]
	found := false
	for _, src := range sources {
		if src.ID == id {
			found = true
			continue
		}
		out = append(out, src)
	}
	if !found {
		writeErr(w, http.StatusNotFound, "yedek kaynağı bulunamadı")
		return
	}
	if err := s.saveBackupSources(out); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateMaintenanceOverview()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestBackupSource(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var in backupSourceInput
	if err := decodeJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var existing *backupSourceConfig
	if id := strings.TrimSpace(in.ID); id != "" {
		sources, err := s.loadBackupSources()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		for i := range sources {
			if sources[i].ID == id {
				existing = &sources[i]
				break
			}
		}
		if existing == nil {
			writeErr(w, http.StatusNotFound, "yedek kaynağı bulunamadı")
			return
		}
	}
	src, err := validateBackupSource(in, existing)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if src.ID == "" {
		src.ID = "test"
	}
	data := s.loadBackupProvider(r.Context(), src)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      data.Summary.OK,
		"summary": data.Summary,
		"error":   data.Summary.Error,
	})
}

func (s *Server) loadBackupProvider(ctx context.Context, src backupSourceConfig) backupProviderData {
	out := backupProviderData{
		Summary:   backupSourceSummary{ID: src.ID, Name: src.Name, Type: src.Type, Enabled: src.Enabled},
		Repos:     []backrestRepoSummary{},
		Snapshots: []backupProviderSnapshot{},
	}
	if !src.Enabled {
		return out
	}
	switch src.Type {
	case "backrest":
		cfg, snaps, latest, repoErrs, err := s.loadBackrestAt(ctx, src.URL)
		if err != nil {
			out.Summary.Error = sanitizeBackupError(err.Error(), src)
			return out
		}
		out.Summary.OK = true
		out.Summary.RepoCount = len(cfg.Repos)
		var latestTime time.Time
		for _, repo := range cfg.Repos {
			sum := backrestRepoSummary{
				ID: repo.ID, SourceID: src.ID, SourceType: src.Type, SourceName: src.Name,
				SnapshotCount: len(snaps[repo.ID]),
			}
			if rerr := repoErrs[repo.ID]; rerr != "" {
				sum.Error = sanitizeBackupError(rerr, src)
			}
			out.Summary.SnapshotCount += len(snaps[repo.ID])
			if snap, ok := latest[repo.ID]; ok && !snap.time.IsZero() {
				sum.LatestAt = snap.time.UTC().Format(time.RFC3339)
				if latestTime.IsZero() || snap.time.After(latestTime) {
					latestTime = snap.time
				}
			}
			out.Repos = append(out.Repos, sum)
		}
		if !latestTime.IsZero() {
			out.Summary.LatestAt = latestTime.UTC().Format(time.RFC3339)
		}
		for _, plan := range cfg.Plans {
			repoSnaps := snaps[plan.Repo]
			if len(repoSnaps) == 0 || len(plan.Paths) == 0 {
				continue
			}
			// A repo can be shared by multiple plans; search newest-first for
			// the latest snapshot(s) whose Paths actually cover this plan's
			// paths instead of attaching only snaps[plan.Repo][0].
			remaining := make([]bool, len(plan.Paths))
			remCount := len(plan.Paths)
			for i := range remaining {
				remaining[i] = true
			}
			for _, snap := range repoSnaps {
				if snap.time.IsZero() || len(snap.Paths) == 0 {
					continue
				}
				matched := false
				for i, pp := range plan.Paths {
					if !remaining[i] {
						continue
					}
					for _, sp := range snap.Paths {
						if pathWithin(sp, pp) || pathWithin(pp, sp) {
							remaining[i] = false
							remCount--
							matched = true
							break
						}
					}
				}
				if matched {
					out.Snapshots = append(out.Snapshots, backupProviderSnapshot{
						ID: snap.ID, RepoID: plan.Repo, PlanID: plan.ID,
						SourceID: src.ID, SourceType: src.Type, SourceName: src.Name,
						Time: snap.time, Paths: append([]string{}, snap.Paths...), PlanPaths: append([]string{}, plan.Paths...),
					})
					if remCount == 0 {
						break
					}
				}
			}
		}
	case "restic":
		snaps, err := s.listResticSnapshots(ctx, src.Repository, src.Password)
		if err != nil {
			out.Summary.Error = sanitizeBackupError(err.Error(), src)
			return out
		}
		out.Summary.OK = true
		out.Summary.RepoCount = 1
		out.Summary.SnapshotCount = len(snaps)
		sum := backrestRepoSummary{ID: src.ID, SourceID: src.ID, SourceType: src.Type, SourceName: src.Name, SnapshotCount: len(snaps)}
		for _, sn := range snaps {
			t, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(sn.Time))
			if t.IsZero() {
				// Fallback for parsers that omit the fractional part.
				t, _ = time.Parse(time.RFC3339, strings.TrimSpace(sn.Time))
			}
			if t.IsZero() {
				continue
			}
			if sum.LatestAt == "" || t.UTC().Format(time.RFC3339) > sum.LatestAt {
				sum.LatestAt = t.UTC().Format(time.RFC3339)
			}
			id := strings.TrimSpace(sn.ID)
			if id == "" {
				id = strings.TrimSpace(sn.ShortID)
			}
			out.Snapshots = append(out.Snapshots, backupProviderSnapshot{
				ID: id, RepoID: src.ID, SourceID: src.ID, SourceType: src.Type, SourceName: src.Name,
				Time: t, Paths: append([]string{}, sn.Paths...),
			})
		}
		out.Summary.LatestAt = sum.LatestAt
		out.Repos = append(out.Repos, sum)
	default:
		out.Summary.Error = "bilinmeyen yedek kaynağı türü"
	}
	return out
}

func (s *Server) collectBackupProviders(ctx context.Context) ([]backupSourceSummary, []backrestRepoSummary, []backupProviderSnapshot, error) {
	sources, err := s.loadBackupSources()
	if err != nil {
		return nil, nil, nil, err
	}
	summaries := make([]backupSourceSummary, 0, len(sources))
	repos := []backrestRepoSummary{}
	snaps := []backupProviderSnapshot{}
	for _, src := range sources {
		data := s.loadBackupProvider(ctx, src)
		summaries = append(summaries, data.Summary)
		repos = append(repos, data.Repos...)
		snaps = append(snaps, data.Snapshots...)
	}
	sort.SliceStable(snaps, func(i, j int) bool {
		if snaps[i].Time.Equal(snaps[j].Time) {
			return snaps[i].SourceID < snaps[j].SourceID
		}
		return snaps[i].Time.After(snaps[j].Time)
	})
	return summaries, repos, snaps, nil
}

func coverageFromProviders(source string, snaps []backupProviderSnapshot) backupCoverage {
	if source == "" {
		return backupCoverage{}
	}
	for _, sn := range snaps {
		if len(sn.PlanPaths) > 0 {
			allowed := false
			for _, p := range sn.PlanPaths {
				if pathWithin(p, source) {
					allowed = true
					break
				}
			}
			if !allowed {
				continue
			}
		}
		actual := false
		for _, p := range sn.Paths {
			if pathWithin(p, source) {
				actual = true
				break
			}
		}
		if !actual {
			continue
		}
		return backupCoverage{
			Covered: true, PlanID: sn.PlanID, RepoID: sn.RepoID, SnapshotID: sn.ID,
			Last: sn.Time.UTC().Format(time.RFC3339), SourceID: sn.SourceID, SourceType: sn.SourceType, SourceName: sn.SourceName,
		}
	}
	return backupCoverage{}
}

// resticEnv returns a clean environment for restic: inherited RESTIC_PASSWORD*
// overrides are dropped so the configured source password is authoritative.
func resticEnv(password string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "RESTIC_PASSWORD=") || strings.HasPrefix(kv, "RESTIC_PASSWORD_FILE=") || strings.HasPrefix(kv, "RESTIC_PASSWORD_COMMAND=") {
			continue
		}
		env = append(env, kv)
	}
	if password != "" {
		env = append(env, "RESTIC_PASSWORD="+password)
	}
	return env
}

func (s *Server) listResticSnapshots(ctx context.Context, repository, password string) ([]resticSnapshotInfo, error) {
	bin := strings.TrimSpace(s.cfg.ResticBin)
	if bin == "" {
		bin = "restic"
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-r", repository, "snapshots", "--json", "--no-lock", "--no-cache")
	cmd.Env = resticEnv(password)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%s bulunamadı", bin)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	var items []resticSnapshotInfo
	if err := json.Unmarshal(stdout.Bytes(), &items); err != nil {
		return nil, fmt.Errorf("restic snapshot listesi okunamadı: %w", err)
	}
	sort.SliceStable(items, func(i, j int) bool {
		ti, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(items[i].Time))
		tj, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(items[j].Time))
		return ti.After(tj)
	})
	return items, nil
}

type restoreSourceInfo struct {
	RepoURI    string
	Password   string
	PlanPaths  []string
	RepoPath   string
	SourceID   string
	SourceType string
	SourceName string
}

func (s *Server) resolveRestoreSource(ctx context.Context, sourceID, repoID, snapshotID, include string) (restoreSourceInfo, int, error) {
	sourceID = strings.TrimSpace(sourceID)
	repoID = strings.TrimSpace(repoID)
	snapshotID = strings.TrimSpace(snapshotID)
	if sourceID == "" {
		cfg, _, _, _, err := s.loadBackrest(ctx)
		if err != nil {
			return restoreSourceInfo{}, http.StatusBadRequest, err
		}
		info, status, err := resolveBackrestRestore(ctx, s, s.cfg.BackrestURL, cfg, repoID, snapshotID, include)
		return info, status, err
	}
	sources, err := s.loadBackupSources()
	if err != nil {
		return restoreSourceInfo{}, http.StatusInternalServerError, err
	}
	var src *backupSourceConfig
	for i := range sources {
		if sources[i].ID == sourceID {
			src = &sources[i]
			break
		}
	}
	if src == nil {
		return restoreSourceInfo{}, http.StatusNotFound, errors.New("yedek kaynağı bulunamadı")
	}
	if !src.Enabled {
		return restoreSourceInfo{}, http.StatusBadRequest, errors.New("yedek kaynağı kapalı")
	}
	switch src.Type {
	case "backrest":
		cfg, _, _, _, err := s.loadBackrestAt(ctx, src.URL)
		if err != nil {
			return restoreSourceInfo{}, http.StatusBadRequest, err
		}
		info, status, err := resolveBackrestRestore(ctx, s, src.URL, cfg, repoID, snapshotID, include)
		if err != nil {
			return info, status, err
		}
		info.SourceID, info.SourceType, info.SourceName = src.ID, src.Type, src.Name
		return info, 0, nil
	case "restic":
		snaps, err := s.listResticSnapshots(ctx, src.Repository, src.Password)
		if err != nil {
			return restoreSourceInfo{}, http.StatusBadRequest, err
		}
		var found *resticSnapshotInfo
		for i := range snaps {
			id := strings.TrimSpace(snaps[i].ID)
			if id == "" {
				id = strings.TrimSpace(snaps[i].ShortID)
			}
			if id == snapshotID || strings.TrimSpace(snaps[i].ShortID) == snapshotID {
				found = &snaps[i]
				break
			}
		}
		if found == nil {
			return restoreSourceInfo{}, http.StatusNotFound, errors.New("snapshot bu Restic deposunda bulunamadı")
		}
		allowed := false
		for _, p := range found.Paths {
			if pathWithin(p, include) {
				allowed = true
				break
			}
		}
		if !allowed {
			return restoreSourceInfo{}, http.StatusBadRequest, errors.New("geri yüklenecek yol bu snapshot'ta yok")
		}
		return restoreSourceInfo{
			RepoURI: src.Repository, Password: src.Password,
			PlanPaths: append([]string{}, found.Paths...),
			RepoPath:  localRepoPath(src.Repository),
			SourceID:  src.ID, SourceType: src.Type, SourceName: src.Name,
		}, 0, nil
	default:
		return restoreSourceInfo{}, http.StatusBadRequest, errors.New("bu kaynak türü geri yüklemeyi desteklemiyor")
	}
}

func localRepoPath(uri string) string {
	uri = strings.TrimSpace(uri)
	if filepath.IsAbs(uri) {
		return filepath.Clean(uri)
	}
	if strings.HasPrefix(uri, "local:") {
		if p := strings.TrimPrefix(uri, "local:"); filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
	}
	return ""
}

func resolveBackrestRestore(ctx context.Context, s *Server, baseURL string, cfg backrestConfig, repoID, snapshotID, include string) (restoreSourceInfo, int, error) {
	var repo *backrestRepo
	for i := range cfg.Repos {
		if cfg.Repos[i].ID == repoID {
			repo = &cfg.Repos[i]
			break
		}
	}
	if repo == nil {
		return restoreSourceInfo{}, http.StatusNotFound, errors.New("Backrest deposu bulunamadı")
	}
	allowed := false
	planPaths := []string{}
	for _, plan := range cfg.Plans {
		if plan.Repo != repoID {
			continue
		}
		planPaths = append(planPaths, plan.Paths...)
		for _, p := range plan.Paths {
			if pathWithin(p, include) {
				allowed = true
			}
		}
	}
	if !allowed {
		return restoreSourceInfo{}, http.StatusBadRequest, errors.New("geri yüklenecek yol bu depodaki bir Backrest planında yok")
	}
	var snaps struct {
		Snapshots []backrestSnapshot `json:"snapshots"`
	}
	if err := s.backrestCallURL(ctx, baseURL, "ListSnapshots", map[string]string{"repoId": repoID}, &snaps); err != nil {
		return restoreSourceInfo{}, http.StatusBadRequest, err
	}
	var selected *backrestSnapshot
	for i := range snaps.Snapshots {
		if snaps.Snapshots[i].ID == snapshotID {
			selected = &snaps.Snapshots[i]
			break
		}
	}
	if selected == nil {
		return restoreSourceInfo{}, http.StatusNotFound, errors.New("snapshot bu depoda bulunamadı")
	}
	inSnap := false
	for _, sp := range selected.Paths {
		if pathWithin(sp, include) {
			inSnap = true
			break
		}
	}
	if !inSnap {
		return restoreSourceInfo{}, http.StatusBadRequest, errors.New("geri yüklenecek yol bu snapshot'ta yok")
	}
	return restoreSourceInfo{
		RepoURI:   repo.URI,
		Password:  repo.Password,
		PlanPaths: planPaths,
		RepoPath:  localRepoPath(repo.URI),
	}, 0, nil
}
