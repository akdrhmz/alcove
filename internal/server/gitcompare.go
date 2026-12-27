package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/netguard"
	"github.com/akdrhmz/alcove/internal/store"
)

const (
	gitMaxFileBytes = 512 << 10
	gitFetchTimeout = 8 * time.Second
	gitHistoryMax   = 30
	gitDiffMaxLines = 120
)

type gitHistoryEntry struct {
	At         string `json:"at"`
	Action     string `json:"action"`
	Commit     string `json:"commit,omitempty"`
	Hash       string `json:"hash,omitempty"`
	PrevCommit string `json:"prev_commit,omitempty"`
	PrevHash   string `json:"prev_hash,omitempty"`
	Backup     string `json:"backup,omitempty"`
	Note       string `json:"note,omitempty"`
}

type gitLink struct {
	Stack         string            `json:"stack"`
	Provider      string            `json:"provider"`
	URL           string            `json:"url"`
	Branch        string            `json:"branch"`
	Subdir        string            `json:"subdir,omitempty"`
	File          string            `json:"file"`
	AppliedCommit string            `json:"applied_commit,omitempty"`
	AppliedHash   string            `json:"applied_hash,omitempty"`
	LastChecked   string            `json:"last_checked_at,omitempty"`
	History       []gitHistoryEntry `json:"history,omitempty"`
}

type gitCompare struct {
	Stack         string   `json:"stack"`
	Link          *gitLink `json:"link,omitempty"`
	LocalHash     string   `json:"local_hash,omitempty"`
	RemoteHash    string   `json:"remote_hash,omitempty"`
	AppliedHash   string   `json:"applied_hash,omitempty"`
	RemoteCommit  string   `json:"remote_commit,omitempty"`
	Status        string   `json:"status"`
	StatusLabel   string   `json:"status_label"`
	LocalChanged  bool     `json:"local_changed"`
	RemoteChanged bool     `json:"remote_changed"`
	CanApply      bool     `json:"can_apply"`
	Diff          []string `json:"diff"`
	RemoteError   string   `json:"remote_error,omitempty"`
	LocalError    string   `json:"local_error,omitempty"`
	CheckedAt     string   `json:"checked_at"`
	SecretNote    string   `json:"secret_note"`
}

var gitBranchRe = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,120}$`)
var gitFileRe = regexp.MustCompile(`^(?:[A-Za-z0-9._-]+/)*[A-Za-z0-9._-]+\.(?:ya?ml)$`)
var gitSubdirRe = regexp.MustCompile(`^[A-Za-z0-9._/-]*$`)
var secretLineRe = regexp.MustCompile(`(?i)^(\s*-?\s*["']?[A-Z0-9_]*(?:PASS|PASSWORD|SECRET|TOKEN|KEY|AUTH|CREDENTIAL|PRIVATE)[A-Z0-9_]*["']?\s*[:=]\s*)(.*)$`)

func gitStorePath(dataDir string) string {
	return filepath.Join(dataDir, "maintenance-git.json")
}

func (s *Server) loadGitLinks() (map[string]gitLink, error) {
	raw, err := os.ReadFile(gitStorePath(s.cfg.DataDir))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]gitLink{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]gitLink{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("Git bağlantı kaydı okunamadı")
	}
	return out, nil
}

func (s *Server) saveGitLinks(links map[string]gitLink) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(links, "", "  ")
	if err != nil {
		return err
	}
	tmp := gitStorePath(s.cfg.DataDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, maintenanceFilePerms); err != nil {
		return err
	}
	return os.Rename(tmp, gitStorePath(s.cfg.DataDir))
}

func hasDotOrEmptySegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

func validateGitLink(in gitLink) (gitLink, error) {
	in.Stack = strings.TrimSpace(in.Stack)
	in.URL = strings.TrimSpace(in.URL)
	in.Branch = strings.TrimSpace(in.Branch)
	in.Subdir = strings.Trim(strings.TrimSpace(in.Subdir), "/")
	in.File = strings.TrimSpace(in.File)
	if in.File == "" {
		in.File = "compose.yaml"
	}
	if in.Branch == "" {
		in.Branch = "main"
	}
	if !gitBranchRe.MatchString(in.Branch) || strings.Contains(in.Branch, "..") || hasDotOrEmptySegment(in.Branch) {
		return in, errors.New("Git dalı geçersiz")
	}
	if in.Subdir != "" && (!gitSubdirRe.MatchString(in.Subdir) || strings.Contains(in.Subdir, "..") || hasDotOrEmptySegment(in.Subdir)) {
		return in, errors.New("Git alt dizini göreli ve güvenli olmalı")
	}
	if !gitFileRe.MatchString(in.File) || strings.Contains(in.File, "..") || hasDotOrEmptySegment(in.File) {
		return in, errors.New("Compose dosyası .yml veya .yaml olmalı")
	}
	u, err := url.Parse(in.URL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return in, errors.New("Git deposu adresi kullanıcı bilgisi içermeyen http(s) adresi olmalı")
	}
	path := strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/")
	parts := strings.Split(path, "/")
	if len(parts) < 2 || hasDotOrEmptySegment(path) {
		return in, errors.New("Git deposu adresi sahip/depo içermeli (ör. https://github.com/owner/repo)")
	}
	provider := strings.ToLower(strings.TrimSpace(in.Provider))
	if provider == "" {
		switch {
		case strings.EqualFold(u.Host, "github.com"):
			provider = "github"
		case strings.EqualFold(u.Host, "gitlab.com"):
			provider = "gitlab"
		default:
			provider = "gitea"
		}
	}
	switch provider {
	case "github":
		if len(parts) != 2 {
			return in, errors.New("GitHub deposu yalnız sahip/depo yolu kabul eder")
		}
	case "gitlab":
		if len(parts) < 2 {
			return in, errors.New("GitLab deposu sahip/depo yolu içermeli")
		}
	case "gitea":
		if u.Host == "" {
			return in, errors.New("Gitea sunucusu gerekli")
		}
	default:
		return in, errors.New("Git sağlayıcısı github, gitlab veya gitea olmalı")
	}
	in.Provider = provider
	in.URL = u.Scheme + "://" + u.Host + "/" + strings.Join(parts, "/")
	return in, nil
}

func (l gitLink) repoPath() string {
	u, _ := url.Parse(l.URL)
	return strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/")
}

func (l gitLink) fullFilePath() string {
	p := strings.Trim(l.File, "/")
	if l.Subdir != "" {
		p = l.Subdir + "/" + p
	}
	return p
}

func (l gitLink) rawURL() string {
	u, _ := url.Parse(l.URL)
	switch l.Provider {
	case "github":
		return "https://raw.githubusercontent.com/" + l.repoPath() + "/" + l.Branch + "/" + l.fullFilePath()
	case "gitlab":
		return u.Scheme + "://" + u.Host + "/" + l.repoPath() + "/-/raw/" + l.Branch + "/" + l.fullFilePath()
	default:
		return u.Scheme + "://" + u.Host + "/" + l.repoPath() + "/raw/branch/" + l.Branch + "/" + l.fullFilePath()
	}
}

var gitHTTPClient = &http.Client{
	Transport: &http.Transport{
		DialContext:     netguard.NonLinkLocalDialContext,
		IdleConnTimeout: 30 * time.Second,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("çok fazla Git yönlendirmesi")
		}
		if (req.URL.Scheme != "https" && req.URL.Scheme != "http") || req.URL.User != nil {
			return errors.New("geçersiz Git yönlendirmesi")
		}
		if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return errors.New("HTTPS bağlantısı HTTP yönlendirmesine düşürülemez")
		}
		return nil
	},
}

func (s *Server) gitHTTPGet(ctx context.Context, rawURL, accept string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, gitFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", "Alcove-GitCompare/1")
	resp, err := gitHTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, gitMaxFileBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(raw) > gitMaxFileBytes {
		return nil, resp.StatusCode, errors.New("dosya 512 KB sınırından büyük")
	}
	if resp.StatusCode != http.StatusOK {
		return raw, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return raw, resp.StatusCode, nil
}

func (s *Server) gitRemoteCommit(ctx context.Context, l gitLink) string {
	full := l.fullFilePath()
	u, _ := url.Parse(l.URL)
	var api string
	switch l.Provider {
	case "github":
		api = "https://api.github.com/repos/" + l.repoPath() + "/commits?path=" + url.QueryEscape(full) + "&sha=" + url.QueryEscape(l.Branch) + "&per_page=1"
	case "gitlab":
		api = u.Scheme + "://" + u.Host + "/api/v4/projects/" + url.PathEscape(l.repoPath()) + "/repository/commits?ref_name=" + url.QueryEscape(l.Branch) + "&path=" + url.QueryEscape(full) + "&per_page=1"
	default:
		api = u.Scheme + "://" + u.Host + "/api/v1/repos/" + l.repoPath() + "/commits?sha=" + url.QueryEscape(l.Branch) + "&path=" + url.QueryEscape(full) + "&limit=1"
	}
	raw, _, err := s.gitHTTPGet(ctx, api, "application/json")
	if err != nil {
		return ""
	}
	var rows []struct {
		SHA string `json:"sha"`
	}
	if json.Unmarshal(raw, &rows) == nil && len(rows) > 0 && len(rows[0].SHA) >= 7 && len(rows[0].SHA) <= 64 {
		return rows[0].SHA
	}
	// Older Gitea returns a single commit object for some endpoints.
	var one struct {
		SHA string `json:"sha"`
	}
	if json.Unmarshal(raw, &one) == nil && len(one.SHA) >= 7 && len(one.SHA) <= 64 {
		return one.SHA
	}
	return ""
}

func (s *Server) fetchGitRemote(ctx context.Context, l gitLink) (content, commit, hash string, err error) {
	raw, _, err := s.gitHTTPGet(ctx, l.rawURL(), "text/plain")
	if err != nil {
		return "", "", "", err
	}
	if len(strings.TrimSpace(string(raw))) == 0 || !strings.Contains(string(raw), "services:") {
		return "", "", "", errors.New("uzak dosya geçerli bir Compose tanımı içermiyor")
	}
	sum := sha256.Sum256(raw)
	hash = hex.EncodeToString(sum[:])
	commit = s.gitRemoteCommit(ctx, l)
	return string(raw), commit, hash, nil
}

func hashCompose(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func maskSecretLine(line string) string {
	if m := secretLineRe.FindStringSubmatch(line); m != nil {
		return m[1] + "***"
	}
	return line
}

func maskedDiff(local, remote string) []string {
	ll := strings.Split(strings.ReplaceAll(local, "\r\n", "\n"), "\n")
	rl := strings.Split(strings.ReplaceAll(remote, "\r\n", "\n"), "\n")
	if len(ll) > 2000 || len(rl) > 2000 {
		return []string{"Dosyalar çok büyük; fark satır satır gösterilmedi."}
	}
	n, m := len(ll), len(rl)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if ll[i] == rl[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && ll[i] == rl[j]:
			i++
			j++
		case j < m && (i >= n || lcs[i][j+1] >= lcs[i+1][j]):
			out = append(out, "+"+maskSecretLine(rl[j]))
			j++
		default:
			out = append(out, "-"+maskSecretLine(ll[i]))
			i++
		}
		if len(out) >= gitDiffMaxLines {
			out = append(out, "… fark kısaltıldı")
			return out
		}
	}
	return out
}

func (s *Server) compareStackGit(ctx context.Context, name string, link *gitLink) gitCompare {
	res := gitCompare{
		Stack: name, Link: link, Status: "unlinked", StatusLabel: "Git bağlantısı yok",
		Diff: []string{}, CheckedAt: time.Now().UTC().Format(time.RFC3339),
		SecretNote: "Gizli değerler farkta *** olarak maskelenir; fark yalnız Compose dosyasına aittir.",
	}
	active, _, _, lerr := s.compose.ReadComposeForManage(ctx, name)
	if lerr != nil {
		res.LocalError = "Yerel Compose okunamadı: " + lerr.Error()
		return res
	}
	res.LocalHash = hashCompose(active)
	if link == nil {
		if res.LocalHash != "" {
			res.Status = "unlinked"
		}
		return res
	}
	res.AppliedHash = link.AppliedHash
	remote, commit, rhash, err := s.fetchGitRemote(ctx, *link)
	if err != nil {
		res.RemoteError = "Git deposuna ulaşılamadı: " + err.Error()
		res.Status = "remote_error"
		res.StatusLabel = "Git erişilemedi; uygulama etkilenmedi"
		return res
	}
	res.RemoteHash, res.RemoteCommit = rhash, commit
	res.RemoteChanged = link.AppliedHash == "" || rhash != link.AppliedHash
	res.LocalChanged = link.AppliedHash != "" && res.LocalHash != link.AppliedHash
	switch {
	case link.AppliedHash == "" && res.LocalHash == rhash:
		res.Status, res.StatusLabel = "match", "Yerel dosya depodaki sürümle aynı; henüz Git'ten uygulanmadı"
	case link.AppliedHash == "":
		res.Status, res.StatusLabel = "no_baseline", "Yerel dosya depodaki sürümden farklı; ilk karşılaştırma"
		res.RemoteChanged = true
		res.CanApply = true
	case !res.RemoteChanged && !res.LocalChanged:
		res.Status, res.StatusLabel = "up_to_date", "Yerel dosya, depo ve son uygulanan kayıt aynı"
	case res.RemoteChanged && res.LocalChanged:
		res.Status, res.StatusLabel = "both_changed", "Depo ve yerel dosya ikisi de değişmiş; durduruldu"
	case res.RemoteChanged:
		res.Status, res.StatusLabel = "remote_changed", "Depoda yeni sürüm var; yerel değişiklik yok"
		res.CanApply = true
	default:
		res.Status, res.StatusLabel = "local_changed", "Yerelde değişiklik var; depo sürümü ezmeyecek"
	}
	res.Diff = maskedDiff(active, remote)
	return res
}

func (s *Server) handleStackGitGet(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	if !validMaintenanceStackName(name) {
		writeErr(w, http.StatusBadRequest, "geçersiz yığın adı")
		return
	}
	links, err := s.loadGitLinks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var link *gitLink
	if l, ok := links[name]; ok {
		cp := l
		link = &cp
	}
	writeJSON(w, http.StatusOK, s.compareStackGit(r.Context(), name, link))
}

func validMaintenanceStackName(name string) bool {
	return docker.ValidStackName(name)
}

func (s *Server) handleStackGitPut(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	if !validMaintenanceStackName(name) {
		writeErr(w, http.StatusBadRequest, "geçersiz yığın adı")
		return
	}
	var body gitLink
	if err := decodeJSON(w, r, &body, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.Stack = name
	link, err := validateGitLink(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	links, err := s.loadGitLinks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if prev, ok := links[name]; ok {
		link.AppliedCommit = prev.AppliedCommit
		link.AppliedHash = prev.AppliedHash
		link.History = prev.History
	}
	link.LastChecked = time.Now().UTC().Format(time.RFC3339)
	links[name] = link
	if err := s.saveGitLinks(links); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.compareStackGit(r.Context(), name, &link))
}

func (s *Server) handleStackGitDelete(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	if !validMaintenanceStackName(name) {
		writeErr(w, http.StatusBadRequest, "geçersiz yığın adı")
		return
	}
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	links, err := s.loadGitLinks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	delete(links, name)
	if err := s.saveGitLinks(links); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) gitBackupPath(name string, at time.Time) string {
	dir := filepath.Join(s.cfg.DataDir, "maintenance", "git-backups")
	return filepath.Join(dir, name+"-"+at.UTC().Format("20060102T150405.000Z")+".yml")
}

func (s *Server) writeGitHistory(links map[string]gitLink, name string, entry gitHistoryEntry) {
	l := links[name]
	l.History = append(l.History, entry)
	if len(l.History) > gitHistoryMax {
		l.History = l.History[len(l.History)-gitHistoryMax:]
	}
	links[name] = l
}

func (s *Server) handleStackGitApply(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	if !validMaintenanceStackName(name) {
		writeErr(w, http.StatusBadRequest, "geçersiz yığın adı")
		return
	}
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	links, err := s.loadGitLinks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	link, ok := links[name]
	if !ok {
		writeErr(w, http.StatusNotFound, "Bu yığın için Git bağlantısı yok")
		return
	}
	active, _, _, lerr := s.compose.ReadComposeForManage(r.Context(), name)
	if lerr != nil {
		writeErr(w, http.StatusBadRequest, "Yerel Compose okunamadı: "+lerr.Error())
		return
	}
	remote, commit, rhash, err := s.fetchGitRemote(r.Context(), link)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Git deposuna ulaşılamadı: "+err.Error())
		return
	}
	now := time.Now().UTC()
	if link.AppliedHash != "" && rhash == link.AppliedHash && hashCompose(active) == link.AppliedHash {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "already_applied": true, "compare": s.compareStackGit(r.Context(), name, &link)})
		return
	}
	if link.AppliedHash != "" && hashCompose(active) != link.AppliedHash {
		writeErr(w, http.StatusConflict, "Yerelde değişiklik var; Git sürümü yerel dosyanın üzerine yazılmayacak")
		return
	}
	if link.AppliedHash != "" && rhash == link.AppliedHash {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "already_applied": true, "compare": s.compareStackGit(r.Context(), name, &link)})
		return
	}
	backup := s.gitBackupPath(name, now)
	if err := os.MkdirAll(filepath.Dir(backup), 0o700); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(backup, []byte(active), maintenanceFilePerms); err != nil {
		writeErr(w, http.StatusInternalServerError, "yerel Compose yedeği yazılamadı: "+err.Error())
		return
	}
	_, out, serr := s.compose.SaveComposeForManage(r.Context(), name, remote, true)
	if serr != nil {
		s.writeGitHistory(links, name, gitHistoryEntry{At: now.Format(time.RFC3339), Action: "apply_failed", Commit: commit, Hash: rhash, PrevCommit: link.AppliedCommit, PrevHash: link.AppliedHash, Backup: backup, Note: "dağıtım başarısız; eski dosya geri yüklendi"})
		_ = s.saveGitLinks(links)
		writeErr(w, http.StatusBadRequest, "Git sürümü uygulanamadı: "+serr.Error())
		return
	}
	entry := gitHistoryEntry{
		At: now.Format(time.RFC3339), Action: "apply", Commit: commit, Hash: rhash,
		PrevCommit: link.AppliedCommit, PrevHash: link.AppliedHash, Backup: backup,
		Note: "Compose doğrulaması ve dağıtım tamamlandı",
	}
	link.AppliedCommit, link.AppliedHash, link.LastChecked = commit, rhash, now.Format(time.RFC3339)
	links[name] = link
	s.writeGitHistory(links, name, entry)
	if err := s.saveGitLinks(links); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "output": out, "compare": s.compareStackGit(r.Context(), name, &link),
		"verification": s.verifyUpdatedStack(r.Context(), name),
	})
}

// rollbackTargetEntry finds the apply record that produced the currently
// applied Git version, so repeated rollbacks walk back through history instead
// of reusing the newest stale apply entry.
func rollbackTargetEntry(link gitLink) *gitHistoryEntry {
	if link.AppliedHash == "" {
		return nil
	}
	for i := len(link.History) - 1; i >= 0; i-- {
		h := link.History[i]
		if h.Action == "apply" && h.Hash == link.AppliedHash && h.Backup != "" {
			cp := h
			return &cp
		}
	}
	return nil
}

func (s *Server) handleStackGitRollback(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	if !validMaintenanceStackName(name) {
		writeErr(w, http.StatusBadRequest, "geçersiz yığın adı")
		return
	}
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	links, err := s.loadGitLinks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	link, ok := links[name]
	if !ok {
		writeErr(w, http.StatusNotFound, "Bu yığın için Git bağlantısı yok")
		return
	}
	entry := rollbackTargetEntry(link)
	if entry == nil {
		writeErr(w, http.StatusNotFound, "Geri dönülebilecek önceki Git uygulaması yok")
		return
	}
	active, _, _, lerr := s.compose.ReadComposeForManage(r.Context(), name)
	if lerr != nil {
		writeErr(w, http.StatusBadRequest, "Yerel Compose okunamadı: "+lerr.Error())
		return
	}
	if hashCompose(active) != link.AppliedHash {
		writeErr(w, http.StatusConflict, "Yerelde değişiklik var; geri dönüş yerel dosyanın üzerine yazmayacak")
		return
	}
	raw, err := os.ReadFile(entry.Backup)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "önceki Compose yedeği okunamadı: "+err.Error())
		return
	}
	_, out, serr := s.compose.SaveComposeForManage(r.Context(), name, string(raw), true)
	now := time.Now().UTC()
	if serr != nil {
		s.writeGitHistory(links, name, gitHistoryEntry{At: now.Format(time.RFC3339), Action: "rollback_failed", Commit: entry.PrevCommit, Hash: entry.PrevHash, PrevCommit: link.AppliedCommit, PrevHash: link.AppliedHash, Note: serr.Error()})
		_ = s.saveGitLinks(links)
		writeErr(w, http.StatusBadRequest, "önceki sürüme dönülemedi: "+serr.Error())
		return
	}
	link.AppliedCommit, link.AppliedHash = entry.PrevCommit, entry.PrevHash
	link.LastChecked = now.Format(time.RFC3339)
	links[name] = link
	s.writeGitHistory(links, name, gitHistoryEntry{At: now.Format(time.RFC3339), Action: "rollback", Commit: entry.PrevCommit, Hash: entry.PrevHash, PrevCommit: entry.Commit, PrevHash: entry.Hash, Note: "önceki Compose yedeği uygulandı"})
	if err := s.saveGitLinks(links); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "output": out, "compare": s.compareStackGit(r.Context(), name, &link),
		"verification": s.verifyUpdatedStack(r.Context(), name),
	})
}
