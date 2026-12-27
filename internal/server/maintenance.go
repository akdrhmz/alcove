package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/netguard"
	"github.com/akdrhmz/alcove/internal/store"
	"github.com/akdrhmz/alcove/internal/system"
	"github.com/akdrhmz/alcove/internal/updater"
)

const (
	backrestTimeout      = 30 * time.Second
	backupFreshLimit     = 48 * time.Hour
	trivyStaleLimit      = 14 * 24 * time.Hour
	maxTrivyReportBytes  = 24 << 20
	maintenanceFilePerms = 0o600
)

type backrestRepo struct {
	ID       string `json:"id"`
	URI      string `json:"uri"`
	Password string `json:"password"`
}

type backrestPlan struct {
	ID       string   `json:"id"`
	Repo     string   `json:"repo"`
	Paths    []string `json:"paths"`
	Schedule struct {
		Cron string `json:"cron"`
	} `json:"schedule"`
}

type backrestConfig struct {
	Repos []backrestRepo `json:"repos"`
	Plans []backrestPlan `json:"plans"`
}

type backrestSnapshot struct {
	ID         string   `json:"id"`
	UnixTimeMs string   `json:"unixTimeMs"`
	Hostname   string   `json:"hostname"`
	Paths      []string `json:"paths"`
	time       time.Time
}

type backrestRepoSummary struct {
	ID            string `json:"id"`
	SourceID      string `json:"source_id,omitempty"`
	SourceType    string `json:"source_type,omitempty"`
	SourceName    string `json:"source_name,omitempty"`
	LatestAt      string `json:"latest_at,omitempty"`
	SnapshotCount int    `json:"snapshot_count"`
	Error         string `json:"error,omitempty"`
}

type backupMount struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Covered     bool   `json:"covered"`
	Excluded    bool   `json:"excluded,omitempty"`
	PlanID      string `json:"plan_id,omitempty"`
	RepoID      string `json:"repo_id,omitempty"`
	SnapshotID  string `json:"snapshot_id,omitempty"`
	LastBackup  string `json:"last_backup_at,omitempty"`
	SourceID    string `json:"source_id,omitempty"`
	SourceType  string `json:"source_type,omitempty"`
	SourceName  string `json:"source_name,omitempty"`
	Note        string `json:"note,omitempty"`
}

type backupApp struct {
	Name           string        `json:"name"`
	AppID          string        `json:"app_id,omitempty"`
	Services       []string      `json:"services"`
	Images         []string      `json:"images"`
	Database       string        `json:"database,omitempty"`
	DatabaseNote   string        `json:"database_note,omitempty"`
	ComposePath    string        `json:"compose_path,omitempty"`
	ComposeCovered bool          `json:"compose_covered"`
	Mounts         []backupMount `json:"mounts"`
	Covered        bool          `json:"covered"`
	Missing        []string      `json:"missing"`
	RecoveryKey    string        `json:"recovery_key"`
	RecoveryNote   string        `json:"recovery_note"`
}

type restoreRecord struct {
	At         string `json:"at"`
	Status     string `json:"status"`
	RepoID     string `json:"repo_id"`
	SnapshotID string `json:"snapshot_id"`
	Include    string `json:"include"`
	Target     string `json:"target"`
	SourceID   string `json:"source_id,omitempty"`
	SourceType string `json:"source_type,omitempty"`
	SourceName string `json:"source_name,omitempty"`
	Error      string `json:"error,omitempty"`
}

type backupOverview struct {
	Configured       bool                  `json:"configured"`
	Error            string                `json:"error,omitempty"`
	Warnings         []string              `json:"warnings,omitempty"`
	Sources          []backupSourceSummary `json:"sources"`
	Repos            []backrestRepoSummary `json:"repos"`
	LastRestore      *restoreRecord        `json:"last_restore,omitempty"`
	Apps             []backupApp           `json:"apps"`
	MissingCount     int                   `json:"missing_count"`
	CheckedAt        string                `json:"checked_at"`
	CompletenessNote string                `json:"completeness_note"`
}

type updateImage struct {
	Service      string `json:"service"`
	Image        string `json:"image"`
	LocalDigest  string `json:"local_digest,omitempty"`
	RemoteDigest string `json:"remote_digest,omitempty"`
	ImageChanged bool   `json:"image_changed"`
	Error        string `json:"error,omitempty"`
}

type updateItem struct {
	Stack          string        `json:"stack"`
	Name           string        `json:"name"`
	Installed      string        `json:"installed,omitempty"`
	Recommended    string        `json:"recommended,omitempty"`
	Affected       []string      `json:"affected_services"`
	Images         []updateImage `json:"images"`
	ReleaseNotes   string        `json:"release_notes"`
	Policy         string        `json:"policy"`
	AutoUpdate     bool          `json:"auto_update"`
	BackupOK       bool          `json:"backup_ok"`
	BackupNote     string        `json:"backup_note"`
	LastBackupAt   string        `json:"last_backup_at,omitempty"`
	DataWarning    string        `json:"data_warning,omitempty"`
	CatalogChanged bool          `json:"catalog_changed"`
	DigestChanged  bool          `json:"digest_changed"`
}

type updatesOverview struct {
	CheckedAt string       `json:"checked_at"`
	Items     []updateItem `json:"items"`
	Images    struct {
		CheckedAt string `json:"checked_at"`
		Updates   int    `json:"updates"`
		Error     string `json:"error,omitempty"`
	} `json:"images"`
}

type trivyFinding struct {
	ID         string `json:"id"`
	Package    string `json:"package"`
	Installed  string `json:"installed_version,omitempty"`
	Fixed      string `json:"fixed_version,omitempty"`
	Severity   string `json:"severity"`
	Title      string `json:"title,omitempty"`
	PrimaryURL string `json:"url,omitempty"`
}

type trivyReportSummary struct {
	Artifact  string         `json:"artifact"`
	ImageID   string         `json:"image_id,omitempty"`
	CreatedAt string         `json:"created_at,omitempty"`
	File      string         `json:"file"`
	Stale     bool           `json:"stale"`
	Counts    map[string]int `json:"counts"`
	Total     int            `json:"total"`
	Findings  []trivyFinding `json:"findings"`
}

type securityImageStatus struct {
	Name       string         `json:"name"`
	Image      string         `json:"image"`
	State      string         `json:"state"`
	Report     bool           `json:"report"`
	Stale      bool           `json:"stale"`
	CreatedAt  string         `json:"created_at,omitempty"`
	ReportFile string         `json:"report_file,omitempty"`
	Total      int            `json:"total"`
	Counts     map[string]int `json:"counts,omitempty"`
}

type securityFinding struct {
	ID       string `json:"id"`
	Target   string `json:"target"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Source   string `json:"source"`
	Fix      string `json:"fix"`
	Verify   string `json:"verify"`
}

type securityOverview struct {
	CheckedAt string                    `json:"checked_at"`
	Host      system.HostSecurityStatus `json:"host"`
	Images    []securityImageStatus     `json:"images"`
	Reports   []trivyReportSummary      `json:"reports"`
	Unmatched []trivyReportSummary      `json:"unmatched_reports"`
	Config    []securityFinding         `json:"config"`
	Account   []securityFinding         `json:"account"`
	Notes     []string                  `json:"notes"`
}

var backrestHTTPClient = &http.Client{
	Transport: &http.Transport{
		DialContext:     netguard.NonLinkLocalDialContext,
		IdleConnTimeout: 30 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (s *Server) backrestCallURL(ctx context.Context, baseURL, method string, in any, out any) error {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return errors.New("Backrest bağlantısı tanımlı değil (ALCOVE_BACKREST_URL)")
	}
	ctx, cancel := context.WithTimeout(ctx, backrestTimeout)
	defer cancel()
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1.Backrest/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	resp, err := backrestHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Backrest %s HTTP %d: %s", method, resp.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 200)])))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("Backrest %s yanıtı okunamadı: %w", method, err)
		}
	}
	return nil
}

func (s *Server) loadBackrest(ctx context.Context) (backrestConfig, map[string][]backrestSnapshot, map[string]backrestSnapshot, map[string]string, error) {
	return s.loadBackrestAt(ctx, s.cfg.BackrestURL)
}

func (s *Server) loadBackrestAt(ctx context.Context, baseURL string) (backrestConfig, map[string][]backrestSnapshot, map[string]backrestSnapshot, map[string]string, error) {
	var cfg backrestConfig
	if err := s.backrestCallURL(ctx, baseURL, "GetConfig", struct{}{}, &cfg); err != nil {
		return cfg, nil, nil, nil, err
	}
	snaps := map[string][]backrestSnapshot{}
	latest := map[string]backrestSnapshot{}
	repoErrs := map[string]string{}
	type repoSnaps struct {
		id    string
		snaps []backrestSnapshot
		err   string
	}
	// Backrest ListSnapshots walks the remote repository; two repos can take
	// ~10 s each. Query them concurrently so the maintenance page is not
	// blocked for the sum of every repo's remote latency.
	ch := make(chan repoSnaps, len(cfg.Repos))
	var wg sync.WaitGroup
	for _, repo := range cfg.Repos {
		repo := repo
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res struct {
				Snapshots []backrestSnapshot `json:"snapshots"`
			}
			if err := s.backrestCallURL(ctx, baseURL, "ListSnapshots", map[string]string{"repoId": repo.ID}, &res); err != nil {
				// A single unavailable repo must not hide the other repo's real state,
				// but the failure must reach the overview instead of looking empty.
				ch <- repoSnaps{id: repo.ID, err: err.Error()}
				return
			}
			for i := range res.Snapshots {
				ms, _ := strconv.ParseInt(strings.TrimSpace(res.Snapshots[i].UnixTimeMs), 10, 64)
				if ms > 0 {
					res.Snapshots[i].time = time.UnixMilli(ms).UTC()
				}
			}
			sort.Slice(res.Snapshots, func(i, j int) bool { return res.Snapshots[i].time.After(res.Snapshots[j].time) })
			ch <- repoSnaps{id: repo.ID, snaps: res.Snapshots}
		}()
	}
	go func() {
		wg.Wait()
		close(ch)
	}()
	for result := range ch {
		if result.err != "" {
			repoErrs[result.id] = result.err
			continue
		}
		snaps[result.id] = result.snaps
		if len(result.snaps) > 0 {
			latest[result.id] = result.snaps[0]
		}
	}
	return cfg, snaps, latest, repoErrs, nil
}

func pathWithin(planPath, source string) bool {
	planPath = filepath.Clean(strings.TrimSpace(planPath))
	source = filepath.Clean(strings.TrimSpace(source))
	if planPath == "" || planPath == "." || source == "" || source == "." || !filepath.IsAbs(source) || !filepath.IsAbs(planPath) {
		return false
	}
	return source == planPath || strings.HasPrefix(source, planPath+string(filepath.Separator))
}

func pathsOverlap(a, b string) bool {
	a, b = filepath.Clean(strings.TrimSpace(a)), filepath.Clean(strings.TrimSpace(b))
	if a == "" || b == "" || a == "." || b == "." {
		return false
	}
	return a == b || strings.HasPrefix(a, b+string(filepath.Separator)) || strings.HasPrefix(b, a+string(filepath.Separator))
}

func coverageFor(source string, cfg backrestConfig, latest map[string]backrestSnapshot) (bool, string, string, string, string) {
	snaps := make(map[string][]backrestSnapshot, len(latest))
	for repoID, sn := range latest {
		snaps[repoID] = []backrestSnapshot{sn}
	}
	return coverageForSnapshots(source, cfg, snaps)
}

func coverageForSnapshots(source string, cfg backrestConfig, snaps map[string][]backrestSnapshot) (bool, string, string, string, string) {
	if source == "" {
		return false, "", "", "", ""
	}
	var (
		bestPlan string
		bestRepo string
		bestSnap backrestSnapshot
		found    bool
	)
	for _, plan := range cfg.Plans {
		planCovers := false
		for _, p := range plan.Paths {
			if pathWithin(p, source) {
				planCovers = true
				break
			}
		}
		if !planCovers {
			continue
		}
		for _, snap := range snaps[plan.Repo] {
			if snap.time.IsZero() {
				continue
			}
			// The plan path alone is not proof: a snapshot in the repo must
			// actually list a path covering the mount.
			actual := false
			for _, sp := range snap.Paths {
				if pathWithin(sp, source) {
					actual = true
					break
				}
			}
			if !actual {
				continue
			}
			if !found || snap.time.After(bestSnap.time) {
				found = true
				bestPlan = plan.ID
				bestRepo = plan.Repo
				bestSnap = snap
			}
			break // snaps[plan.Repo] is sorted newest-first
		}
	}
	if !found {
		return false, "", "", "", ""
	}
	return true, bestPlan, bestRepo, bestSnap.ID, bestSnap.time.Format(time.RFC3339)
}

var (
	composeImageRe  = regexp.MustCompile(`^\s+image:\s*["']?([^"'\s#]+)`)
	composeVolumeRe = regexp.MustCompile(`^\s*-\s*["']?([^:"'\s]+):([^:"'\s]+)(?::[^"'\s]+)?["']?\s*$`)
	dbImageRe       = regexp.MustCompile(`(?i)(postgres|mariadb|mysql|mongo|redis|valkey)`)
)

type composeSummary struct {
	Services []string
	Images   map[string]string
	Volumes  []struct{ source, target string }
	Database string
}

func summarizeCompose(raw string) composeSummary {
	out := composeSummary{Images: map[string]string{}}
	lines := strings.Split(raw, "\n")
	inServices := false
	serviceIndent := -1
	propIndent := -1
	inVolumes := false
	current := ""
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			inServices = trim == "services:"
			current = ""
			serviceIndent = -1
			propIndent = -1
			inVolumes = false
			continue
		}
		if !inServices {
			continue
		}
		if serviceIndent < 0 && strings.HasSuffix(trim, ":") {
			serviceIndent = indent
		}
		if serviceIndent >= 0 && indent == serviceIndent && strings.HasSuffix(trim, ":") && !strings.HasPrefix(trim, "-") {
			current = strings.TrimSuffix(trim, ":")
			out.Services = append(out.Services, current)
			propIndent = -1
			inVolumes = false
			continue
		}
		if current == "" || indent <= serviceIndent {
			continue
		}
		if !strings.HasPrefix(trim, "-") && strings.Contains(trim, ":") {
			if propIndent < 0 || indent <= propIndent {
				propIndent = indent
				key := strings.TrimSpace(strings.SplitN(trim, ":", 2)[0])
				inVolumes = key == "volumes"
			}
		}
		if m := composeImageRe.FindStringSubmatch(line); m != nil {
			out.Images[current] = strings.Trim(m[1], `"'`)
		}
		if inVolumes {
			if m := composeVolumeRe.FindStringSubmatch(line); m != nil {
				out.Volumes = append(out.Volumes, struct{ source, target string }{m[1], m[2]})
			}
		}
	}
	for _, img := range out.Images {
		if m := dbImageRe.FindStringSubmatch(img); m != nil {
			out.Database = databaseLabel(strings.ToLower(m[1]))
			break
		}
	}
	return out
}

func databaseLabel(kind string) string {
	switch {
	case strings.Contains(kind, "postgres"):
		return "PostgreSQL"
	case strings.Contains(kind, "maria"):
		return "MariaDB"
	case strings.Contains(kind, "mysql"):
		return "MySQL"
	case strings.Contains(kind, "mongo"):
		return "MongoDB"
	case strings.Contains(kind, "redis"), strings.Contains(kind, "valkey"):
		return "Redis/Valkey"
	}
	return kind
}

func recoveryInfo(appID string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(appID)) {
	case "vaultwarden":
		return "manual", "Vaultwarden kurtarma anahtarı uygulama içindeki hesap ekranındadır; yedeğin bu anahtarı içerdiği doğrulanamaz."
	case "immich":
		return "manual", "Immich kullanıcı parolası ve yedekleme kodu uygulama içindedir; ayrıca saklandığını doğrula."
	default:
		return "not_applicable", "Bu uygulama için ayrı kurtarma anahtarı tanımlı değil; uygulama girişleri kendi hesabında yönetilir."
	}
}

func (s *Server) readRestoreLog() []restoreRecord {
	s.restoreLogMu.Lock()
	defer s.restoreLogMu.Unlock()
	return s.readRestoreLogFile()
}

func (s *Server) readRestoreLogFile() []restoreRecord {
	raw, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "maintenance-restores.json"))
	if err != nil {
		return nil
	}
	var out []restoreRecord
	if err := json.Unmarshal(raw, &out); err != nil {
		log.Printf("alcove: geri yükleme günlüğü okunamadı: %v", err)
		return nil
	}
	return out
}

func (s *Server) appendRestoreLog(rec restoreRecord) {
	s.restoreLogMu.Lock()
	defer s.restoreLogMu.Unlock()
	items := s.readRestoreLogFile()
	items = append(items, rec)
	if len(items) > 100 {
		items = items[len(items)-100:]
	}
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		log.Printf("alcove: geri yükleme günlüğü klasörü oluşturulamadı: %v", err)
		return
	}
	raw, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		log.Printf("alcove: geri yükleme günlüğü kodlanamadı: %v", err)
		return
	}
	path := filepath.Join(s.cfg.DataDir, "maintenance-restores.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, maintenanceFilePerms); err != nil {
		log.Printf("alcove: geri yükleme günlüğü yazılamadı: %v", err)
		return
	}
	if err := os.Chmod(tmp, maintenanceFilePerms); err != nil {
		_ = os.Remove(tmp)
		log.Printf("alcove: geri yükleme günlüğü izni ayarlanamadı: %v", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		log.Printf("alcove: geri yükleme günlüğü kaydedilemedi: %v", err)
		return
	}
	s.invalidateMaintenanceOverview()
}

func latestRestore(items []restoreRecord) *restoreRecord {
	var last *restoreRecord
	for i := range items {
		if items[i].Status == "success" {
			cp := items[i]
			last = &cp
		}
	}
	return last
}

func (s *Server) buildBackupOverview(ctx context.Context) backupOverview {
	now := time.Now().UTC()
	res := backupOverview{
		CheckedAt:        now.Format(time.RFC3339),
		Sources:          []backupSourceSummary{},
		Repos:            []backrestRepoSummary{},
		Apps:             []backupApp{},
		LastRestore:      latestRestore(s.readRestoreLog()),
		CompletenessNote: "Yedek kapsamı yalnız yapılandırılmış Backrest/Restic snapshot yollarıyla eşleştirilir; eşleşmeyen uygulama verisi korunmuş sayılmaz. Veritabanı için tutarlı dışa aktarma veya kontrollü duraklatma gerekir.",
	}
	sources, providerRepos, providerSnaps, err := s.collectBackupProviders(ctx)
	if err != nil {
		res.Error = err.Error()
	} else {
		res.Sources = sources
		res.Repos = providerRepos
		enabled := 0
		for _, src := range sources {
			if src.Enabled {
				enabled++
			}
		}
		res.Configured = enabled > 0
		if enabled == 0 {
			res.Error = "Yedek kaynağı tanımlı değil; Kaynaklar sekmesinden ekleyin."
		}
		for _, r := range res.Repos {
			if r.Error != "" {
				label := r.SourceName
				if label != "" {
					label += " / "
				}
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s%s: %s", label, r.ID, r.Error))
			}
		}
	}
	stacks, stErr := s.compose.ListStacks(ctx)
	if stErr != nil {
		res.Warnings = append(res.Warnings, "Uygulama listesi okunamadı; kapsam eksik görünebilir: "+stErr.Error())
	}
	containers, ctErr := s.docker.Containers(ctx)
	if ctErr != nil {
		res.Warnings = append(res.Warnings, "Konteynerler okunamadı; veri bağlamaları eksik görünebilir: "+ctErr.Error())
	}
	containerByStack := map[string][]docker.Container{}
	for _, c := range containers {
		if c.ComposeProject != "" {
			containerByStack[c.ComposeProject] = append(containerByStack[c.ComposeProject], c)
		}
	}
	for _, st := range stacks {
		composePath := st.ComposePath
		if composePath == "" {
			composePath = st.ExternalComposePath
		}
		stackContainers := containerByStack[st.Name]
		if composePath == "" && len(stackContainers) == 0 {
			// Eski bağlantı kayıtları (silinmiş uygulamalar) yedek kapsamına dahil edilmez.
			continue
		}
		var active string
		if composePath != "" {
			if raw, rerr := docker.ReadComposeFile(composePath); rerr == nil {
				active = raw
			}
		}
		sum := summarizeCompose(active)
		app := backupApp{
			Name: st.Name, Services: append([]string{}, sum.Services...), Images: []string{},
			Database: sum.Database, ComposePath: composePath, RecoveryKey: "not_applicable",
			Mounts: []backupMount{}, Missing: []string{},
		}
		if st.Install != nil {
			app.AppID = st.Install.AppID
		}
		if app.AppID == "" {
			app.AppID = st.Name
		}
		app.RecoveryKey, app.RecoveryNote = recoveryInfo(app.AppID)
		seenImg := map[string]bool{}
		for _, img := range sum.Images {
			if img != "" && !seenImg[img] {
				seenImg[img] = true
				app.Images = append(app.Images, img)
			}
		}
		if app.Database != "" {
			app.DatabaseNote = "Veritabanı verisi için tutarlı dışa aktarma veya kontrollü duraklatma gerekir; yalnız dosya kopyası yeterli kanıt değildir."
		}
		if app.ComposePath != "" {
			app.ComposeCovered = coverageFromProviders(app.ComposePath, providerSnaps).Covered
		}
		seenMount := map[string]bool{}
		for _, c := range stackContainers {
			detail, ierr := s.docker.Inspect(ctx, c.ID)
			if ierr != nil {
				continue
			}
			for _, m := range detail.Mounts {
				key := m.Type + "|" + m.Source + "|" + m.Destination
				if m.Source == "" || seenMount[key] {
					continue
				}
				seenMount[key] = true
				if reason := backupNonDataReason(m.Source, m.Destination, s.cfg.FilesRoot); reason != "" {
					app.Mounts = append(app.Mounts, backupMount{
						Type: m.Type, Source: m.Source, Destination: m.Destination, Excluded: true, Note: reason,
					})
					continue
				}
				hit := coverageFromProviders(m.Source, providerSnaps)
				app.Mounts = append(app.Mounts, backupMount{
					Type: m.Type, Source: m.Source, Destination: m.Destination,
					Covered: hit.Covered, PlanID: hit.PlanID, RepoID: hit.RepoID, SnapshotID: hit.SnapshotID, LastBackup: hit.Last,
					SourceID: hit.SourceID, SourceType: hit.SourceType, SourceName: hit.SourceName,
					Note: coverageNote(hit.Covered, hit.Last),
				})
			}
		}
		if len(app.Mounts) == 0 {
			for _, v := range sum.Volumes {
				hit := coverageFromProviders(v.source, providerSnaps)
				note := "Çalışan konteyner bağlaması okunamadı; kapsam yalnız Compose kaynağından değerlendirildi."
				if hit.Covered {
					note = coverageNote(true, hit.Last)
				}
				app.Mounts = append(app.Mounts, backupMount{
					Type: "compose", Source: v.source, Destination: v.target,
					Covered: hit.Covered, PlanID: hit.PlanID, RepoID: hit.RepoID, SnapshotID: hit.SnapshotID, LastBackup: hit.Last,
					SourceID: hit.SourceID, SourceType: hit.SourceType, SourceName: hit.SourceName,
					Note: note,
				})
			}
		}
		app.Covered = app.ComposeCovered
		dataMounts, countedMounts := 0, 0
		for _, m := range app.Mounts {
			if m.Excluded {
				continue
			}
			countedMounts++
			if m.Covered {
				dataMounts++
			} else {
				app.Covered = false
				app.Missing = append(app.Missing, m.Destination)
			}
		}
		if !app.ComposeCovered {
			app.Missing = append(app.Missing, "Compose dosyası")
		}
		if countedMounts > 0 && dataMounts == 0 {
			app.Covered = false
		}
		// No data mounts can be proven if the stack has not been inspected yet.
		if len(app.Mounts) == 0 {
			app.Covered = false
		}
		if !app.Covered {
			res.MissingCount++
		}
		res.Apps = append(res.Apps, app)
	}
	return res
}

// backupNonDataReason marks mounts that are infrastructure/socket or a broad
// host view, not application data that must be included in a backup plan.
func backupNonDataReason(source, destination, filesRoot string) string {
	src := filepath.Clean(strings.TrimSpace(source))
	if src == "" || src == "." {
		return ""
	}
	if src == "/var/run/docker.sock" || strings.HasSuffix(src, ".sock") {
		return "Docker soketi; uygulama verisi değil, yedek kapsamına sayılmaz."
	}
	for _, root := range []string{"/dev", "/proc", "/sys"} {
		if src == root || strings.HasPrefix(src, root+string(filepath.Separator)) {
			return "Aygıt/sistem yolu; uygulama verisi değil, yedek kapsamına sayılmaz."
		}
	}
	if filesRoot != "" && src == filepath.Clean(filesRoot) {
		return "Ana makine dosya görünümü; uygulama verisi değil, yedek kapsamına sayılmaz."
	}
	return ""
}

func coverageNote(covered bool, last string) string {
	if covered {
		if last == "" {
			return "Snapshot yolu kapsıyor."
		}
		return "Son snapshot: " + last
	}
	return "Backrest plan yolları bu veriyi kapsamıyor."
}

const (
	maintenanceRefreshAge = 45 * time.Second
)

type maintenanceOverviewSnapshot struct {
	CheckedAt string           `json:"checked_at"`
	Backup    backupOverview   `json:"backup"`
	Updates   updatesOverview  `json:"updates"`
	Security  securityOverview `json:"security"`
}

func (s *Server) computeMaintenanceOverview(ctx context.Context) maintenanceOverviewSnapshot {
	// Bakım Merkezi artık yalnız yedek, Git Compose ve kaynakları gösterir;
	// güncelleme ve güvenlik kontrolleri kendi merkezlerinden çalışır.
	return maintenanceOverviewSnapshot{
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
		Backup:    s.buildBackupOverview(ctx),
	}
}

func (s *Server) invalidateMaintenanceOverview() {
	s.maintOvMu.Lock()
	s.maintOv = nil
	s.maintOvAt = time.Time{}
	s.maintOvMu.Unlock()
}

func (s *Server) storeMaintenanceOverview(snap maintenanceOverviewSnapshot) {
	s.maintOvMu.Lock()
	copySnap := snap
	s.maintOv = &copySnap
	s.maintOvAt = time.Now()
	s.maintOvRefreshing = false
	s.maintOvMu.Unlock()
}

func (s *Server) warmMaintenanceOverview() {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	s.storeMaintenanceOverview(s.computeMaintenanceOverview(ctx))
}

func (s *Server) refreshMaintenanceOverviewAsync() {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	s.storeMaintenanceOverview(s.computeMaintenanceOverview(ctx))
}

func (s *Server) handleMaintenanceOverview(w http.ResponseWriter, r *http.Request, _ store.Session) {
	// Manual/explicit refresh waits for fresh data. Normal page loads and the
	// 60 s poll always get the cached overview immediately, even when stale:
	// Backrest ListSnapshots can take ~10 s per repo, so blocking on refresh
	// left the maintenance screen stuck on "yükleniyor". A stale cache serves
	// stale-while-revalidate; only a cold process with no snapshot waits.
	if r.URL.Query().Get("refresh") == "1" {
		snap := s.computeMaintenanceOverview(r.Context())
		s.storeMaintenanceOverview(snap)
		writeJSON(w, http.StatusOK, snap)
		return
	}
	s.maintOvMu.Lock()
	cached := s.maintOv
	age := time.Since(s.maintOvAt)
	if cached != nil {
		needRefresh := age >= maintenanceRefreshAge && !s.maintOvRefreshing
		if needRefresh {
			s.maintOvRefreshing = true
		}
		snap := *cached
		s.maintOvMu.Unlock()
		if needRefresh {
			go s.refreshMaintenanceOverviewAsync()
		}
		writeJSON(w, http.StatusOK, snap)
		return
	}
	s.maintOvMu.Unlock()
	snap := s.computeMaintenanceOverview(r.Context())
	s.storeMaintenanceOverview(snap)
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleMaintenanceBackup(w http.ResponseWriter, r *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, s.buildBackupOverview(r.Context()))
}

func (s *Server) handleMaintenanceUpdates(w http.ResponseWriter, r *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, s.buildUpdatesOverview(r.Context()))
}

func (s *Server) handleMaintenanceSecurity(w http.ResponseWriter, r *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, s.buildSecurityOverview(r.Context()))
}

func (s *Server) buildUpdatesOverview(ctx context.Context) updatesOverview {
	return s.buildUpdatesOverviewWithBackup(ctx, nil)
}

type updatesOverviewPrep struct {
	stacks []docker.Stack
	err    error
	img    updater.Result
}

func (s *Server) prepareUpdatesOverview(ctx context.Context) updatesOverviewPrep {
	prep := updatesOverviewPrep{}
	prep.stacks, prep.err = s.compose.ListStacks(ctx)
	if prep.err != nil {
		return prep
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		s.annotateCatalogUpdates(ctx, prep.stacks)
	}()
	go func() {
		defer wg.Done()
		prep.img = s.refreshImageUpdates(ctx, false)
	}()
	wg.Wait()
	return prep
}

func (s *Server) buildUpdatesOverviewWithBackup(ctx context.Context, backup *backupOverview) updatesOverview {
	return s.buildUpdatesOverviewFromPrep(ctx, backup, s.prepareUpdatesOverview(ctx))
}

func (s *Server) buildUpdatesOverviewFromPrep(ctx context.Context, backup *backupOverview, prep updatesOverviewPrep) updatesOverview {
	res := updatesOverview{CheckedAt: time.Now().UTC().Format(time.RFC3339), Items: []updateItem{}}
	if prep.err != nil {
		return res
	}
	stacks := prep.stacks
	img := prep.img
	res.Images.CheckedAt = img.CheckedAt
	res.Images.Updates = img.Updates
	res.Images.Error = img.Error
	if backup == nil {
		ov := s.buildBackupOverview(ctx)
		backup = &ov
	}
	backupByStack := map[string]backupApp{}
	for _, a := range backup.Apps {
		backupByStack[a.Name] = a
	}
	imgByRef := map[string]updater.ImageCheck{}
	for _, it := range img.Items {
		imgByRef[normalizeImageRef(it.Image)] = it
	}
	for _, st := range stacks {
		composePath := st.ComposePath
		if composePath == "" {
			composePath = st.ExternalComposePath
		}
		var active string
		if composePath != "" {
			if raw, rerr := docker.ReadComposeFile(composePath); rerr == nil {
				active = raw
			}
		}
		cs := summarizeCompose(active)
		item := updateItem{
			Stack: st.Name, Name: st.Name, Installed: st.CurrentVersion, Recommended: st.CatalogVersion,
			Images: []updateImage{}, Affected: []string{}, Policy: "notify", AutoUpdate: false,
			CatalogChanged: st.UpdateAvailable, ReleaseNotes: "Sürüm notu bu katalog kaydında yayınlanmadı; sağlayıcının sürüm notunu ayrıca kontrol et.",
		}
		if st.Install != nil && st.Install.AppID != "" {
			item.Name = st.Install.AppID
		}
		b, hasBackup := backupByStack[st.Name]
		if hasBackup {
			item.BackupOK = b.Covered
			if b.Covered {
				item.BackupNote = "Backrest kapsamı doğrulandı"
				for _, m := range b.Mounts {
					if m.LastBackup != "" {
						item.LastBackupAt = m.LastBackup
						break
					}
				}
			} else {
				item.BackupNote = "Yedek kapsamı eksik: " + strings.Join(b.Missing, ", ")
			}
			if b.Database != "" {
				item.DataWarning = b.Database + " verisi var. Veri biçimi değiştiyse eski imajı seçmek tek başına yetmez; önce yedek ve veri uyumluluğunu doğrula."
			}
		} else {
			item.BackupNote = "Yedek durumu okunamadı"
		}
		seenServices := map[string]bool{}
		for svc, ref := range cs.Images {
			it, ok := imgByRef[normalizeImageRef(ref)]
			if ok && it.UpdateAvailable {
				changed := updateImage{Service: svc, Image: ref, LocalDigest: it.LocalDigest, RemoteDigest: it.RemoteDigest, ImageChanged: true, Error: it.Error}
				item.Images = append(item.Images, changed)
				if !seenServices[svc] {
					seenServices[svc] = true
					item.Affected = append(item.Affected, svc)
				}
				item.DigestChanged = true
				if item.Recommended == "" {
					item.Recommended = "registry digest güncel"
				}
			}
		}
		if st.UpdateAvailable && len(item.Affected) == 0 {
			for _, svc := range cs.Services {
				if !seenServices[svc] {
					seenServices[svc] = true
					item.Affected = append(item.Affected, svc)
				}
			}
		}
		if item.CatalogChanged || item.DigestChanged {
			res.Items = append(res.Items, item)
		}
	}
	sort.Slice(res.Items, func(i, j int) bool { return res.Items[i].Stack < res.Items[j].Stack })
	return res
}

// normalizeImageRef makes image references comparable without changing the
// original reference shown in the UI.
func normalizeImageRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if i := strings.Index(ref, "@"); i >= 0 {
		ref = ref[:i]
	}
	for _, prefix := range []string{"docker.io/", "index.docker.io/", "registry-1.docker.io/"} {
		if strings.HasPrefix(ref, prefix) {
			ref = strings.TrimPrefix(ref, prefix)
			break
		}
	}
	ref = strings.TrimPrefix(ref, "library/")
	lastSlash := strings.LastIndex(ref, "/")
	if strings.LastIndex(ref, ":") <= lastSlash {
		ref += ":latest"
	}
	return ref
}

type trivyDocument struct {
	SchemaVersion int    `json:"SchemaVersion"`
	CreatedAt     string `json:"CreatedAt"`
	ArtifactName  string `json:"ArtifactName"`
	ArtifactType  string `json:"ArtifactType"`
	Metadata      struct {
		ImageID  string   `json:"ImageID"`
		RepoTags []string `json:"RepoTags"`
	} `json:"Metadata"`
	Results []struct {
		Target          string `json:"Target"`
		Type            string `json:"Type"`
		Vulnerabilities []struct {
			VulnerabilityID  string `json:"VulnerabilityID"`
			PkgName          string `json:"PkgName"`
			InstalledVersion string `json:"InstalledVersion"`
			FixedVersion     string `json:"FixedVersion"`
			Severity         string `json:"Severity"`
			Title            string `json:"Title"`
			PrimaryURL       string `json:"PrimaryURL"`
		} `json:"Vulnerabilities"`
	} `json:"Results"`
}

var severityOrder = map[string]int{"CRITICAL": 5, "HIGH": 4, "MEDIUM": 3, "LOW": 2, "UNKNOWN": 1}

func (s *Server) readTrivyReports(now time.Time) ([]trivyReportSummary, error) {
	dir := strings.TrimSpace(s.cfg.TrivyDir)
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []trivyReportSummary
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Size() > maxTrivyReportBytes {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var doc trivyDocument
		if json.Unmarshal(raw, &doc) != nil || (doc.ArtifactName == "" && len(doc.Metadata.RepoTags) == 0) {
			continue
		}
		rep := trivyReportSummary{
			Artifact: doc.ArtifactName, ImageID: doc.Metadata.ImageID, File: e.Name(),
			Counts: map[string]int{}, Findings: []trivyFinding{},
		}
		created := info.ModTime()
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(doc.CreatedAt)); err == nil {
			created = ts
			rep.CreatedAt = ts.UTC().Format(time.RFC3339)
		} else {
			rep.CreatedAt = info.ModTime().UTC().Format(time.RFC3339)
		}
		rep.Stale = now.Sub(created) > trivyStaleLimit
		for _, r := range doc.Results {
			for _, v := range r.Vulnerabilities {
				sev := strings.ToUpper(strings.TrimSpace(v.Severity))
				if sev == "" {
					sev = "UNKNOWN"
				}
				rep.Counts[sev]++
				rep.Total++
				rep.Findings = append(rep.Findings, trivyFinding{
					ID: v.VulnerabilityID, Package: v.PkgName, Installed: v.InstalledVersion,
					Fixed: v.FixedVersion, Severity: sev, Title: v.Title, PrimaryURL: v.PrimaryURL,
				})
			}
		}
		sort.SliceStable(rep.Findings, func(i, j int) bool {
			si, sj := severityOrder[rep.Findings[i].Severity], severityOrder[rep.Findings[j].Severity]
			if si != sj {
				return si > sj
			}
			return rep.Findings[i].ID < rep.Findings[j].ID
		})
		if len(rep.Findings) > 25 {
			rep.Findings = rep.Findings[:25]
		}
		out = append(out, rep)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}

func imageMatchReport(ref string, rep trivyReportSummary) bool {
	if ref == "" {
		return false
	}
	if rep.Artifact == ref || rep.ImageID == ref {
		return true
	}
	return normalizeImageRef(rep.Artifact) == normalizeImageRef(ref)
}

func (s *Server) buildSecurityOverview(ctx context.Context) securityOverview {
	now := time.Now().UTC()
	res := securityOverview{
		CheckedAt: now.Format(time.RFC3339),
		Host:      system.CheckHostSecurity(ctx), Images: []securityImageStatus{},
		Reports: []trivyReportSummary{}, Unmatched: []trivyReportSummary{},
		Config: []securityFinding{}, Account: []securityFinding{}, Notes: []string{},
	}
	reports, rerr := s.readTrivyReports(now)
	if rerr != nil {
		res.Notes = append(res.Notes, "Trivy rapor dizini okunamadı: "+rerr.Error())
	}
	res.Reports = reports
	containers, _ := s.docker.Containers(ctx)
	usedReports := map[int]bool{}
	for _, c := range containers {
		status := securityImageStatus{Name: c.Name, Image: c.Image, State: c.State, Counts: map[string]int{}}
		best := -1
		bestTime := ""
		for i, rep := range reports {
			if !imageMatchReport(c.Image, rep) {
				continue
			}
			if best < 0 || rep.CreatedAt > bestTime {
				best, bestTime = i, rep.CreatedAt
			}
		}
		if best >= 0 {
			rep := reports[best]
			usedReports[best] = true
			status.Report, status.Stale, status.CreatedAt = true, rep.Stale, rep.CreatedAt
			status.ReportFile, status.Total = rep.File, rep.Total
			status.Counts = rep.Counts
		}
		res.Images = append(res.Images, status)
	}
	for i, rep := range reports {
		if !usedReports[i] {
			res.Unmatched = append(res.Unmatched, rep)
		}
	}
	if len(reports) == 0 {
		res.Notes = append(res.Notes, "Yerel Trivy raporu bulunamadı; imajlar Taranmadı.")
	} else {
		res.Notes = append(res.Notes, "Trivy raporları yalnız rapor üretim tarihindeki imaj için geçerlidir; 14 günden eski raporlar güncel sayılmaz.")
	}
	res.Config = append(res.Config, securityConfigFindings(s)...)
	res.Account = append(res.Account, s.securityAccountFindings()...)
	res.Notes = append(res.Notes, "Hiçbir güvenlik bulgusu kendiliğinden güncelleme veya yeniden başlatma başlatmaz.")
	return res
}

func securityConfigFindings(s *Server) []securityFinding {
	var out []securityFinding
	add := func(id, sev, title, detail, fix, verify string) {
		out = append(out, securityFinding{ID: id, Target: "system", Severity: sev, Title: title, Detail: detail, Source: "yerel yapılandırma", Fix: fix, Verify: verify})
	}
	if s.cfg.EnableTerminal {
		add("terminal", "warn", "Web terminali etkin", "Alcove üzerinden PTY kabuğu açılabiliyor (ALCOVE_ENABLE_TERMINAL=true).", "Gerekmiyorsa ALCOVE_ENABLE_TERMINAL=false yapıp servisi yeniden başlat.", "GET /api/terminal/status kapalı dönmeli; arayüzde Terminal açılmamalı.")
	} else {
		add("terminal", "ok", "Web terminali kapalı", "ALCOVE_ENABLE_TERMINAL=false; PTY ve exec uçları sunucuda kapalı.", "Değişiklik gerekmiyor.", "GET /api/terminal/status kapalı dönmeli.")
	}
	if s.cfg.ForwardAuth {
		add("forward-auth", "ok", "Forward-auth kapısı açık", "GET /api/auth/forward-auth HTTP Basic doğrulaması sunuyor; oturum oluşturmaz. Dış katman NPM/Authelia yerine geçmez.", "NPM auth_request rotalarında kapıyı ayrıca yapılandır.", "Anonim istek 401, doğru hesapla 200 dönmeli.")
	} else {
		add("forward-auth", "info", "Forward-auth kapısı kapalı", "ALCOVE_FORWARD_AUTH kapalı; /api/auth/forward-auth ucu yayınlanmıyor.", "NPM auth_request kullanacaksan ALCOVE_FORWARD_AUTH=1 yap.", "Anonim istekte 404/401; kapı yalnız yapılandırılmış rotalarda çalışır.")
	}
	root := filepath.Clean(s.cfg.FilesRoot)
	homeDir, _ := os.UserHomeDir()
	if homeDir != "" {
		homeDir = filepath.Clean(homeDir)
	}
	if root == "/" || root == "/home" || (homeDir != "" && root == homeDir) {
		sev := "info"
		if root == "/" {
			sev = "high"
		}
		add("files-root", sev, "Dosya erişimi geniş", "ALCOVE_FILES_ROOT="+root+"; dosya yöneticisi bu kökün altına erişebilir.", "Yalnız gereken klasörü ALCOVE_FILES_ROOT olarak ver ve aile üyelerine klasör izni ata.", "Dosyalar uygulamasında kök dışındaki bir yolun 403 döndüğünü doğrula.")
	} else {
		add("files-root", "ok", "Dosya erişimi sınırlı", "ALCOVE_FILES_ROOT="+root+" olarak sınırlandırılmış.", "Değişiklik gerekmiyor.", "Dosyalar uygulamasında yalnız bu kök görünmeli.")
	}
	if st, err := os.Stat(s.cfg.DockerSocket); err == nil {
		perm := st.Mode().Perm()
		sev := "info"
		detail := "Docker soketi " + s.cfg.DockerSocket + " (" + perm.String() + "); sokete erişen istemci motoru yönetebilir."
		if perm&0o002 != 0 {
			sev = "high"
			detail += " Dünya-yazılabilir izin tespit edildi."
		}
		add("docker-socket", sev, "Docker soketi erişimi", detail, "Soketi yalnız yönetici ve docker grubuna aç; dünya-yazılabilir izin verme.", "stat -c '%a %U:%G' "+s.cfg.DockerSocket+" izinleri kısıtlı göstermeli.")
	} else {
		add("docker-socket", "info", "Docker soketi okunamadı", "Soket bulunamadı ya da erişilemiyor: "+s.cfg.DockerSocket, "Motor soketini ve ALCOVE_DOCKER_SOCKET değerini doğrula.", "GET /api/containers motor bilgisi döndürmeli.")
	}
	if os.Geteuid() == 0 {
		add("process-user", "high", "Alcove root olarak çalışıyor", "Süreç UID 0 ile çalışıyor; bir kaçış tüm ana makineyi etkiler.", "Servisi ayrıcalıksız kullanıcı ve sınırlı grup üyeliğiyle çalıştır.", "systemctl --user status ile kullanıcı UID'sini doğrula.")
	} else {
		add("process-user", "ok", "Alcove ayrıcalıksız kullanıcı", "Süreç UID "+strconv.Itoa(os.Geteuid())+" ile çalışıyor.", "Değişiklik gerekmiyor.", "Servis süreç sahibi yönetici hesabından farklı olmalı.")
	}
	listen := strings.TrimSpace(s.cfg.Listen)
	host, _, splitErr := net.SplitHostPort(listen)
	if splitErr != nil {
		host = strings.Trim(listen, "[]")
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "*" {
		add("listen", "warn", "Alcove tüm arayüzlerde dinliyor", "ALCOVE_LISTEN="+s.cfg.Listen+"; dinleme tüm ağ arayüzlerini kapsıyor. Port yayımlamak tek başına internete açıklık kanıtı değildir.", "Dış erişimi NPM/Tailscale ve güvenlik duvarıyla sınırla; yalnız gerekli arayüzde dinletmeyi değerlendir.", "ss -ltnp ile dinleyen adres/port ve güvenlik duvarı kuralını doğrula.")
	} else {
		add("listen", "ok", "Alcove sınırlı arayüzde dinliyor", "ALCOVE_LISTEN="+s.cfg.Listen+".", "Değişiklik gerekmiyor.", "ss -ltnp ile aynı adres görülmeli.")
	}
	return out
}

func (s *Server) securityAccountFindings() []securityFinding {
	var out []securityFinding
	add := func(id, sev, title, detail, fix, verify string) {
		out = append(out, securityFinding{ID: id, Target: "account", Severity: sev, Title: title, Detail: detail, Source: "Alcove hesabı", Fix: fix, Verify: verify})
	}
	n := s.store.RecoveryCodeCount()
	switch {
	case n == 0:
		add("recovery-codes", "warn", "Kurtarma kodu yok", "Yönetici hesabı için etkin tek kullanımlık kurtarma kodu bulunmuyor.", "Ayarlar → Güvenlik & Sistem → Kodları yenile ile yeni kodlar üret ve güvenli sakla.", "Aynı ekranda etkin kod sayısı 8 olmalı.")
	case n < 4:
		add("recovery-codes", "warn", "Az kurtarma kodu kaldı", "Etkin kurtarma kodu: "+strconv.Itoa(n)+".", "Ayarlar → Güvenlik & Sistem → Kodları yenile.", "Aynı ekranda etkin kod sayısı 8 olmalı.")
	default:
		add("recovery-codes", "ok", "Kurtarma kodları etkin", "Etkin tek kullanımlık kurtarma kodu: "+strconv.Itoa(n)+".", "Kodları hesap dışında güvenli bir yerde sakla.", "Ayarlar → Güvenlik & Sistem etkin kod sayısını göstermeli.")
	}
	add("reauth", "info", "Hassas işlemlerde yeniden doğrulama", "Sistem paket güncelleme/reboot ve yedekten geri yükleme yönetici parolası ister; normal gezinme oturumla kalır.", "Hassas işlemlerden sonra oturumu kilitle veya tüm cihazlardan çıkış yap.", "İlgili işlemi parola olmadan 400/403 ile reddettiğini doğrula.")
	add("external-layer", "info", "Dış katman koruması ayrıdır", "Alcove hesabı yerel kullanıcı doğrulamasıdır. NPM/Authelia veya başka dış katman koruması varsa bu hesabın özelliği sayılmaz.", "Dış rotaların girişini NPM forward-auth veya uygulama girişiyle ayrıca doğrula.", "Rota anonim istekte 401/302, doğru hesapla 200 dönmeli.")
	return out
}

func (s *Server) resticRestore(ctx context.Context, repoURI, password, snapshot, include, target string) (string, error) {
	if s.resticRestoreFn != nil {
		return s.resticRestoreFn(ctx, repoURI, password, snapshot, include, target)
	}
	bin := strings.TrimSpace(s.cfg.ResticBin)
	if bin == "" {
		bin = "restic"
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-r", repoURI, "restore", snapshot, "--target", target, "--include", include, "--verify")
	cmd.Env = resticEnv(password)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if len(text) > 4000 {
		text = text[len(text)-4000:]
	}
	if err != nil {
		return text, errors.New("restic geri yükleme başarısız: " + err.Error())
	}
	return text, nil
}

func cleanAbsolutePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p || p == "/" {
		return "", errors.New("mutlak ve normalleştirilmiş bir yol gerekli")
	}
	if strings.ContainsAny(p, "\x00\r\n") {
		return "", errors.New("yolda denetim karakteri olamaz")
	}
	return p, nil
}

// resolvePathAllowMissing resolves symlinks on the deepest existing ancestor
// of p and rejoins the remaining non-existent suffix.
func resolvePathAllowMissing(p string) (string, error) {
	clean := filepath.Clean(strings.TrimSpace(p))
	if clean == "" || !filepath.IsAbs(clean) {
		return clean, errors.New("mutlak yol gerekli")
	}
	cur := clean
	var missing []string
	for {
		_, err := os.Lstat(cur)
		if err == nil {
			real, rerr := filepath.EvalSymlinks(cur)
			if rerr != nil {
				return "", rerr
			}
			for i := len(missing) - 1; i >= 0; i-- {
				real = filepath.Join(real, missing[i])
			}
			return filepath.Clean(real), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean, nil
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
	}
}

func resolveOrClean(p string) string {
	p = filepath.Clean(strings.TrimSpace(p))
	if p == "" || p == "." || !filepath.IsAbs(p) {
		return p
	}
	if r, err := resolvePathAllowMissing(p); err == nil {
		return r
	}
	return p
}

func isTopLevelPath(p string) bool {
	trimmed := strings.Trim(filepath.Clean(p), "/")
	if trimmed == "" {
		return true
	}
	return len(strings.Split(trimmed, "/")) < 2
}

func targetIsEmpty(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, errors.New("hedef sembolik bağlantı olamaz")
	}
	if !info.IsDir() {
		return false, errors.New("hedef mevcut bir dosya; boş bir dizin seç")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, err
	}
	return len(entries) == 0, nil
}

func (s *Server) handleMaintenanceRestore(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		Password   string `json:"password"`
		SourceID   string `json:"source_id"`
		RepoID     string `json:"repo_id"`
		SnapshotID string `json:"snapshot_id"`
		Include    string `json:"include"`
		Target     string `json:"target"`
	}
	if err := decodeJSON(w, r, &body, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ip := s.clientIP(r)
	if !s.confirmLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız parola denemesi — birkaç dakika bekleyin")
		return
	}
	if !s.store.VerifyAdminPassword(body.Password) {
		s.confirmLimit.recordFail(ip)
		writeErr(w, http.StatusForbidden, "yönetici parolası doğrulanamadı")
		return
	}
	s.confirmLimit.reset(ip)
	repoID := strings.TrimSpace(body.RepoID)
	snapshotID := strings.TrimSpace(body.SnapshotID)
	include, err := cleanAbsolutePath(body.Include)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "geri yüklenecek yol geçersiz: "+err.Error())
		return
	}
	target, err := cleanAbsolutePath(body.Target)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "hedef klasör geçersiz: "+err.Error())
		return
	}
	if isTopLevelPath(target) {
		writeErr(w, http.StatusBadRequest, "hedef ayrı ve boş bir klasör olmalı")
		return
	}
	if li, lerr := os.Lstat(target); lerr == nil && li.Mode()&os.ModeSymlink != 0 {
		writeErr(w, http.StatusBadRequest, "hedef sembolik bağlantı olamaz")
		return
	} else if lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		writeErr(w, http.StatusBadRequest, "hedef klasör doğrulanamadı: "+lerr.Error())
		return
	}
	resolvedTarget, err := resolvePathAllowMissing(target)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "hedef klasör çözümlenemedi: "+err.Error())
		return
	}
	if isTopLevelPath(resolvedTarget) {
		writeErr(w, http.StatusBadRequest, "hedef ayrı ve boş bir klasör olmalı")
		return
	}
	if repoID == "" || snapshotID == "" {
		writeErr(w, http.StatusBadRequest, "repo_id ve snapshot_id gerekli")
		return
	}
	info, status, rerr := s.resolveRestoreSource(r.Context(), body.SourceID, repoID, snapshotID, include)
	if rerr != nil {
		if status == 0 {
			status = http.StatusBadRequest
		}
		writeErr(w, status, rerr.Error())
		return
	}
	empty, err := targetIsEmpty(target)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !empty {
		writeErr(w, http.StatusConflict, "hedef klasör boş değil; etkin verinin üzerine yazmak ayrı bir karar — ayrı ve boş bir hedef seç")
		return
	}
	active, _ := s.compose.ListStacks(r.Context())
	for _, st := range active {
		if st.ComposePath != "" && pathsOverlap(resolvedTarget, resolveOrClean(filepath.Dir(st.ComposePath))) {
			writeErr(w, http.StatusConflict, "hedef etkin bir Compose diziniyle çakışıyor")
			return
		}
		if st.ExternalComposePath != "" && pathsOverlap(resolvedTarget, resolveOrClean(filepath.Dir(st.ExternalComposePath))) {
			writeErr(w, http.StatusConflict, "hedef etkin bir Compose diziniyle çakışıyor")
			return
		}
	}
	if pathsOverlap(resolvedTarget, resolveOrClean(s.cfg.StacksDir)) || pathsOverlap(resolvedTarget, resolveOrClean(s.cfg.DataDir)) {
		writeErr(w, http.StatusConflict, "hedef etkin yığın veya veri diziniyle çakışıyor")
		return
	}
	for _, p := range info.PlanPaths {
		if pathsOverlap(resolvedTarget, resolveOrClean(p)) {
			writeErr(w, http.StatusConflict, "hedef bir yedek planı yoluyla çakışıyor; etkin veriyi ezmeyen ayrı bir hedef seç")
			return
		}
	}
	if info.RepoPath != "" && pathsOverlap(resolvedTarget, resolveOrClean(info.RepoPath)) {
		writeErr(w, http.StatusConflict, "hedef yedek deposuyla çakışıyor; ayrı bir hedef seç")
		return
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		writeErr(w, http.StatusBadRequest, "hedef klasör oluşturulamadı: "+err.Error())
		return
	}
	rec := restoreRecord{
		At: time.Now().UTC().Format(time.RFC3339), RepoID: repoID, SnapshotID: snapshotID,
		Include: include, Target: target, SourceID: info.SourceID, SourceType: info.SourceType, SourceName: info.SourceName,
	}
	jobID := s.jobs.Start("backup-restore", "Yedek geri yükleniyor: "+snapshotID, target)
	restoreCtx, restoreCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Minute)
	defer restoreCancel()
	out, rerr := s.resticRestore(restoreCtx, info.RepoURI, info.Password, snapshotID, include, target)
	s.jobs.Finish(jobID, out, rerr)
	if rerr != nil {
		rec.Status = "failed"
		rec.Error = rerr.Error()
		s.appendRestoreLog(rec)
		writeErr(w, http.StatusBadGateway, "geri yükleme başarısız: "+rerr.Error())
		return
	}
	rec.Status = "success"
	s.appendRestoreLog(rec)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restore": rec, "output": out})
}
