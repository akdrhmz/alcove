package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/store"
	"github.com/akdrhmz/alcove/internal/system"
	"syscall"
)

const (
	secReportLimit      = 32 << 20
	secTrivyOutputLimit = 256 << 20
	secTrivyImageLimit  = 6 * time.Minute
	secImageFindings    = 25
	secHistoryLimit     = 30
)

// securityCenterReport is the persisted result of one system-wide scan.
type securityCenterReport struct {
	ScannedAt  string                    `json:"scanned_at"`
	DurationMs int64                     `json:"duration_ms"`
	RiskScore  int                       `json:"risk_score"`
	RiskBand   string                    `json:"risk_band"`
	Summary    securitySummary           `json:"summary"`
	Host       system.HostSecurityStatus `json:"host"`
	HostTotal  int                       `json:"host_total"`
	HostCounts map[string]int            `json:"host_counts"`
	Images     []securityImageReport     `json:"images"`
	Ports      []securityPort            `json:"ports"`
	Config     []securityFinding         `json:"config"`
	Account    []securityFinding         `json:"account"`
	Findings   []securityVuln            `json:"findings"`
	History    []securityHistoryPoint    `json:"history"`
	Trivy      securityTrivyInfo         `json:"trivy"`
	Notes      []string                  `json:"notes"`
}

type securitySummary struct {
	Critical     int `json:"critical"`
	High         int `json:"high"`
	Medium       int `json:"medium"`
	Low          int `json:"low"`
	Unknown      int `json:"unknown"`
	Total        int `json:"total"`
	Fixable      int `json:"fixable"`
	HostTotal    int `json:"host_total"`
	ImagesCount  int `json:"images_count"`
	PortsTotal   int `json:"ports_total"`
	PortsExposed int `json:"ports_exposed"`
	ConfigIssues int `json:"config_issues"`
}

type securityVuln struct {
	ID          string   `json:"id"`
	Severity    string   `json:"severity"`
	Source      string   `json:"source"`
	Target      string   `json:"target"`
	Package     string   `json:"package,omitempty"`
	Packages    []string `json:"packages,omitempty"`
	Installed   string   `json:"installed,omitempty"`
	Fixed       string   `json:"fixed,omitempty"`
	Fixable     bool     `json:"fixable,omitempty"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	CVSS        float64  `json:"cvss,omitempty"`
	URL         string   `json:"url,omitempty"`
}

type securityImageReport struct {
	Image      string         `json:"image"`
	Containers []string       `json:"containers,omitempty"`
	Total      int            `json:"total"`
	Counts     map[string]int `json:"counts"`
	Fixable    int            `json:"fixable"`
	ScanMs     int64          `json:"scan_ms,omitempty"`
	Error      string         `json:"error,omitempty"`
}

type securityPort struct {
	Protocol      string `json:"protocol"`
	Address       string `json:"address"`
	Port          int    `json:"port"`
	Exposure      string `json:"exposure"`
	ExposureLabel string `json:"exposure_label"`
	Process       string `json:"process,omitempty"`
	Container     string `json:"container,omitempty"`
}

type securityHistoryPoint struct {
	At       string `json:"at"`
	Score    int    `json:"score"`
	Critical int    `json:"critical"`
	High     int    `json:"high"`
	Medium   int    `json:"medium"`
	Low      int    `json:"low"`
}

type securityTrivyInfo struct {
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	Path      string `json:"path,omitempty"`
	Error     string `json:"error,omitempty"`
}

type securityCenterResponse struct {
	Scanning  bool                  `json:"scanning"`
	Stage     string                `json:"stage,omitempty"`
	Progress  int                   `json:"progress"`
	Detail    string                `json:"detail,omitempty"`
	ScanError string                `json:"scan_error,omitempty"`
	Report    *securityCenterReport `json:"report"`
}

type secTrivyDoc struct {
	SchemaVersion int    `json:"SchemaVersion"`
	CreatedAt     string `json:"CreatedAt"`
	ArtifactName  string `json:"ArtifactName"`
	Results       []struct {
		Target          string `json:"Target"`
		Type            string `json:"Type"`
		Vulnerabilities []struct {
			VulnerabilityID  string `json:"VulnerabilityID"`
			PkgName          string `json:"PkgName"`
			InstalledVersion string `json:"InstalledVersion"`
			FixedVersion     string `json:"FixedVersion"`
			Severity         string `json:"Severity"`
			Title            string `json:"Title"`
			Description      string `json:"Description"`
			PrimaryURL       string `json:"PrimaryURL"`
			Status           string `json:"Status"`
			CVSS             map[string]struct {
				V3Score float64 `json:"V3Score"`
				V2Score float64 `json:"V2Score"`
			} `json:"CVSS"`
		} `json:"Vulnerabilities"`
	} `json:"Results"`
}

var (
	secUserRe       = regexp.MustCompile(`\("([^"]+)"`)
	secTrivyVerRe   = regexp.MustCompile(`(?im)^Version:\s*(\S+)`)
	secWhitespaceRe = regexp.MustCompile(`\s+`)
)

func (s *Server) securityDir() string {
	return filepath.Join(s.cfg.DataDir, "security")
}

func (s *Server) securityReportPath() string {
	return filepath.Join(s.securityDir(), "report.json")
}

func (s *Server) securityTrivyCacheDir() string {
	return filepath.Join(s.securityDir(), "trivy-cache")
}

// securityTrivyBinary resolves the trivy executable. Paths inside the files
// root are rejected: family members can write there (zip extraction keeps the
// exec bit), so a binary picked up from the files root would be chosen by
// them. Only ALCOVE_TRIVY_BIN, a PATH entry or a root-owned system path is
// accepted, and the candidate must not be a symlink or group/other-writable.
func (s *Server) securityTrivyBinary() string {
	cands := []string{}
	if bin := strings.TrimSpace(s.cfg.TrivyBin); bin != "" {
		cands = append(cands, bin)
	}
	if bin, err := exec.LookPath("trivy"); err == nil {
		cands = append(cands, bin)
	}
	for _, p := range []string{"/usr/bin/trivy", "/usr/local/bin/trivy"} {
		if _, err := os.Stat(p); err == nil {
			cands = append(cands, p)
		}
	}
	for _, c := range cands {
		if s.safeTrivyCandidate(c) {
			return c
		}
	}
	return ""
}

func (s *Server) safeTrivyCandidate(candidate string) bool {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" || strings.ContainsAny(candidate, "\x00\r\n") {
		return false
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return false
	}
	// Resolve symlinks and verify the final target, then require the path and
	// its parent directory to be non-symlink, non-writable by group/others.
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	if real != abs {
		li, lerr := os.Lstat(abs)
		if lerr != nil || li.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
		return false
	}
	if st.Mode()&0o022 != 0 {
		return false
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		if int(sys.Uid) != 0 && int(sys.Uid) != os.Geteuid() {
			return false
		}
	}
	if pst, perr := os.Stat(filepath.Dir(real)); perr == nil {
		if pst.Mode()&0o022 != 0 {
			return false
		}
	}
	// Never execute a binary from inside the files root.
	if root := strings.TrimSpace(s.cfg.FilesRoot); root != "" {
		rootReal, rerr := filepath.EvalSymlinks(root)
		if rerr != nil {
			rootReal = root
		}
		if rel, rerr := filepath.Rel(rootReal, real); rerr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return false
		}
	}
	return true
}

func (s *Server) securityTrivyVersion(ctx context.Context, bin string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, bin, "--version").CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", shortenText(msg, 160))
	}
	if m := secTrivyVerRe.FindStringSubmatch(string(out)); len(m) == 2 {
		return strings.TrimSpace(m[1]), nil
	}
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return shortenText(line, 60), nil
		}
	}
	return "", nil
}

func (s *Server) loadSecurityReportFile() (*securityCenterReport, error) {
	path := s.securityReportPath()
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > secReportLimit {
		return nil, fmt.Errorf("kayıtlı güvenlik raporu çok büyük (%d bayt)", st.Size())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rep securityCenterReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, err
	}
	if rep.ScannedAt == "" {
		return nil, errors.New("kayıtlı raporda tarama zamanı yok")
	}
	return &rep, nil
}

func (s *Server) securityResponseLocked() securityCenterResponse {
	resp := securityCenterResponse{
		Scanning:  s.secScanning,
		Stage:     s.secScanStage,
		Progress:  s.secScanProgress,
		Detail:    s.secScanDetail,
		ScanError: s.secScanErr,
		Report:    s.secReport,
	}
	if resp.Report != nil {
		resp.ScanError = "" // the saved report itself is usable even if a later scan failed
		if s.secScanErr != "" && !s.secScanning {
			resp.ScanError = s.secScanErr
		}
	}
	return resp
}

func (s *Server) handleSecurityReport(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	s.secMu.Lock()
	if !s.secLoaded {
		s.secLoaded = true
		if rep, err := s.loadSecurityReportFile(); err == nil {
			s.secReport = rep
		} else if !errors.Is(err, os.ErrNotExist) && s.secScanErr == "" {
			s.secScanErr = "Kayıtlı güvenlik raporu okunamadı: " + shortenText(err.Error(), 120)
		}
	}
	resp := s.securityResponseLocked()
	s.secMu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSecurityScan(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	if s.cfg.DemoMode {
		writeErr(w, http.StatusBadRequest, "demo modunda güvenlik taraması yapılmaz")
		return
	}
	started := s.startSecurityScan()
	status := http.StatusOK
	if started {
		status = http.StatusAccepted
	}
	writeJSON(w, status, map[string]any{"started": started, "scanning": true})
}

func (s *Server) startSecurityScan() bool {
	s.secMu.Lock()
	defer s.secMu.Unlock()
	if s.secScanning {
		return false
	}
	if !s.secLoaded {
		s.secLoaded = true
		if rep, err := s.loadSecurityReportFile(); err == nil {
			s.secReport = rep
		}
	}
	s.secScanning = true
	s.secScanStage = "Hazırlanıyor"
	s.secScanProgress = 2
	s.secScanDetail = "Tarama başlatılıyor…"
	s.secScanErr = ""
	go s.runSecurityScan()
	return true
}

func (s *Server) setSecurityScanProgress(stage string, progress int, detail string) {
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}
	s.secMu.Lock()
	s.secScanStage = stage
	s.secScanProgress = progress
	s.secScanDetail = detail
	s.secMu.Unlock()
}

func (s *Server) failSecurityScan(msg string) {
	s.secMu.Lock()
	s.secScanning = false
	s.secScanStage = "Hata"
	s.secScanErr = msg
	s.secMu.Unlock()
}

func (s *Server) finishSecurityScan(rep *securityCenterReport) error {
	if err := os.MkdirAll(s.securityDir(), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	tmp := s.securityReportPath() + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.securityReportPath()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	s.secMu.Lock()
	s.secReport = rep
	s.secLoaded = true
	s.secScanning = false
	s.secScanStage = "Tamamlandı"
	s.secScanProgress = 100
	s.secScanDetail = ""
	s.secScanErr = ""
	s.secMu.Unlock()
	return nil
}

func (s *Server) runSecurityScan() {
	started := time.Now().UTC()
	if err := os.MkdirAll(s.securityDir(), 0o700); err != nil {
		s.setSecurityScanProgress("Rapor dizini hazırlanamadı", 100, "")
		s.failSecurityScan("güvenlik dizini oluşturulamadı: " + err.Error())
		return
	}
	completed := false
	defer func() {
		if !completed {
			s.failSecurityScan("tarama beklenmedik biçimde yarıda kaldı")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	bin := s.securityTrivyBinary()
	trivyInfo := securityTrivyInfo{Path: bin}
	if bin == "" {
		trivyInfo.Error = "trivy bulunamadı (ALCOVE_TRIVY_BIN ayarlayın veya sistem geneline kurun; dosya kökündeki ikililer güvenlik nedeniyle kabul edilmez)"
	} else if version, verr := s.securityTrivyVersion(ctx, bin); verr != nil {
		trivyInfo.Error = verr.Error()
	} else {
		trivyInfo.Available = true
		trivyInfo.Version = version
	}
	notes := []string{
		"Bulgu sayıları benzersiz CVE kimliklerine göre özetlenir; bir CVE birden çok paketi etkileyebilir.",
		"İmaj taraması işletim sistemi paketlerini kapsar; uygulama kütüphaneleri (npm/pip vb.) bu taramaya dahil değildir.",
		"Açık port listesi yerel dinleme adreslerinden alınır; güvenlik duvarı veya yönlendirme kurallarını tek başına kanıtlamaz.",
		"Hiçbir bulgu kendiliğinden güncelleme veya yeniden başlatma başlatmaz.",
	}
	if !trivyInfo.Available {
		notes = append(notes, "Trivy çalıştırılamadı; CVE taraması atlandı. "+shortenText(trivyInfo.Error, 160))
	}

	// Host package scan.
	hostFindings := []securityVuln{}
	if trivyInfo.Available {
		s.setSecurityScanProgress("Ana makine paketleri taranıyor", 8, "dpkg durumu · Trivy kök dosya sistemi")
		hf, err := s.scanHostPackages(ctx, bin)
		if err != nil {
			notes = append(notes, "Ana makine CVE taraması yapılamadı: "+shortenText(err.Error(), 160))
		} else {
			hostFindings = hf
		}
	}
	hostCounts := map[string]int{}
	for _, f := range hostFindings {
		hostCounts[strings.ToLower(f.Severity)]++
	}

	// Containers and images.
	containers := []docker.Container{}
	if s.docker != nil {
		if cs, err := s.docker.Containers(ctx); err == nil {
			containers = cs
		} else {
			notes = append(notes, "Konteyner listesi okunamadı: "+shortenText(err.Error(), 120))
		}
	}
	imageContainers := map[string][]string{}
	for _, c := range containers {
		ref := strings.TrimSpace(c.Image)
		if ref == "" {
			continue
		}
		imageContainers[ref] = appendUniqueString(imageContainers[ref], c.Name)
	}
	imageRefs := make([]string, 0, len(imageContainers))
	for ref := range imageContainers {
		imageRefs = append(imageRefs, ref)
	}
	sort.Strings(imageRefs)

	global := map[string]securityVuln{}
	addGlobal := func(rows []securityVuln) {
		for _, v := range rows {
			if old, ok := global[v.ID]; ok {
				if severityOrder[v.Severity] > severityOrder[old.Severity] {
					old.Severity = v.Severity
				}
				old.Fixable = old.Fixable || v.Fixable
				global[v.ID] = old
			} else {
				global[v.ID] = v
			}
		}
	}
	addGlobal(hostFindings)

	images := make([]securityImageReport, 0, len(imageRefs))
	imageFindings := []securityVuln{}
	for i, ref := range imageRefs {
		progress := 15
		if len(imageRefs) > 0 {
			progress = 15 + int(float64(i)*65/float64(len(imageRefs)))
		}
		s.setSecurityScanProgress("Konteyner imajları taranıyor", progress, fmt.Sprintf("%s (%d/%d)", ref, i+1, len(imageRefs)))
		img := securityImageReport{Image: ref, Containers: imageContainers[ref], Counts: map[string]int{}}
		if !trivyInfo.Available {
			img.Error = "Trivy yok"
			images = append(images, img)
			continue
		}
		t0 := time.Now()
		all, err := s.scanImagePackages(ctx, bin, ref)
		img.ScanMs = time.Since(t0).Milliseconds()
		if err != nil {
			img.Error = shortenText(err.Error(), 180)
			images = append(images, img)
			continue
		}
		img.Total = len(all)
		for _, v := range all {
			img.Counts[strings.ToLower(v.Severity)]++
			if v.Fixable {
				img.Fixable++
			}
		}
		addGlobal(all)
		if len(all) > secImageFindings {
			all = all[:secImageFindings]
		}
		imageFindings = append(imageFindings, all...)
		images = append(images, img)
	}
	s.setSecurityScanProgress("Açık portlar ve yapılandırma denetleniyor", 84, "ss · güvenlik başlıkları")
	ports := collectSecurityPorts(ctx, containers)
	hostSec := system.CheckHostSecurity(ctx)
	configFindings := securityConfigFindings(s)
	accountFindings := s.securityAccountFindings()

	allFindings := make([]securityVuln, 0, len(hostFindings)+len(imageFindings))
	allFindings = append(allFindings, hostFindings...)
	allFindings = append(allFindings, imageFindings...)
	sort.SliceStable(allFindings, func(i, j int) bool {
		return vulnLess(allFindings[i], allFindings[j])
	})

	summary := securitySummary{
		HostTotal:   len(hostFindings),
		ImagesCount: len(images),
		PortsTotal:  len(ports),
	}
	for _, v := range global {
		switch v.Severity {
		case "CRITICAL":
			summary.Critical++
		case "HIGH":
			summary.High++
		case "MEDIUM":
			summary.Medium++
		case "LOW":
			summary.Low++
		default:
			summary.Unknown++
		}
		if v.Fixable {
			summary.Fixable++
		}
	}
	summary.Total = len(global)
	for _, p := range ports {
		if p.Exposure == "all" || p.Exposure == "public" {
			summary.PortsExposed++
		}
	}
	for _, f := range append(append([]securityFinding{}, configFindings...), accountFindings...) {
		if f.Severity == "high" || f.Severity == "warn" {
			summary.ConfigIssues++
		}
	}
	riskScore, riskBand := securityRiskScore(summary, configFindings, accountFindings)

	history := []securityHistoryPoint{}
	if prev, err := s.loadSecurityReportFile(); err == nil && prev != nil {
		history = append(history, prev.History...)
		if len(prev.History) == 0 {
			history = append(history, securityHistoryPoint{
				At: prev.ScannedAt, Score: prev.RiskScore,
				Critical: prev.Summary.Critical, High: prev.Summary.High,
				Medium: prev.Summary.Medium, Low: prev.Summary.Low,
			})
		}
	}
	history = append(history, securityHistoryPoint{
		At: started.UTC().Format(time.RFC3339), Score: riskScore,
		Critical: summary.Critical, High: summary.High, Medium: summary.Medium, Low: summary.Low,
	})
	if len(history) > secHistoryLimit {
		history = history[len(history)-secHistoryLimit:]
	}

	rep := &securityCenterReport{
		ScannedAt:  started.UTC().Format(time.RFC3339),
		DurationMs: time.Since(started).Milliseconds(),
		RiskScore:  riskScore,
		RiskBand:   riskBand,
		Summary:    summary,
		Host:       hostSec,
		HostTotal:  len(hostFindings),
		HostCounts: hostCounts,
		Images:     images,
		Ports:      ports,
		Config:     configFindings,
		Account:    accountFindings,
		Findings:   allFindings,
		History:    history,
		Trivy:      trivyInfo,
		Notes:      notes,
	}
	s.setSecurityScanProgress("Rapor kaydediliyor", 97, "")
	if err := s.finishSecurityScan(rep); err != nil {
		completed = true
		s.failSecurityScan("güvenlik raporu kaydedilemedi: " + err.Error())
		return
	}
	completed = true
}

func (s *Server) scanHostPackages(ctx context.Context, bin string) ([]securityVuln, error) {
	if _, err := os.Stat("/var/lib/dpkg/status"); err != nil {
		return nil, errors.New("dpkg durum dosyası bulunamadı; ana makine paket taraması yalnız Debian/Ubuntu destekler")
	}
	if err := os.MkdirAll(s.securityDir(), 0o700); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp(s.securityDir(), "hostroot-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	if err := prepareHostScanRoot(root); err != nil {
		return nil, err
	}
	outFile, err := os.CreateTemp(s.securityDir(), "hostscan-*.json")
	if err != nil {
		return nil, err
	}
	outPath := outFile.Name()
	_ = outFile.Close()
	defer os.Remove(outPath)
	if err := os.MkdirAll(s.securityTrivyCacheDir(), 0o700); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, "rootfs",
		"--scanners", "vuln", "--pkg-types", "os", "--format", "json", "--quiet",
		"--cache-dir", s.securityTrivyCacheDir(), "--timeout", "5m", root)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := os.OpenFile(outPath, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	cmd.Stdout = out
	runErr := cmd.Run()
	_ = out.Close()
	if runErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("%s", shortenText(msg, 180))
	}
	return parseTrivyFile(outPath, "host", "Ana makine")
}

func prepareHostScanRoot(root string) error {
	copyInto := func(src, rel string, required bool) error {
		raw, err := os.ReadFile(src)
		if err != nil {
			if !required && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		dst := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, raw, 0o644)
	}
	if err := copyInto("/etc/os-release", "etc/os-release", false); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "etc/os-release")); errors.Is(err, os.ErrNotExist) {
		if err := copyInto("/usr/lib/os-release", "etc/os-release", false); err != nil {
			return err
		}
	}
	if err := copyInto("/usr/lib/os-release", "usr/lib/os-release", false); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "etc/os-release")); err != nil {
		return errors.New("/etc/os-release bulunamadı; işletim sistemi sürümü belirlenemedi")
	}
	if _, err := os.Stat(filepath.Join(root, "usr/lib/os-release")); errors.Is(err, os.ErrNotExist) {
		_ = copyInto(filepath.Join(root, "etc/os-release"), "usr/lib/os-release", false)
	}
	_ = copyInto("/etc/debian_version", "etc/debian_version", false)
	return copyInto("/var/lib/dpkg/status", "var/lib/dpkg/status", true)
}

func (s *Server) scanImagePackages(ctx context.Context, bin, image string) ([]securityVuln, error) {
	if strings.TrimSpace(image) == "" {
		return nil, errors.New("boş imaj adı")
	}
	outFile, err := os.CreateTemp(s.securityDir(), "imagescan-*.json")
	if err != nil {
		return nil, err
	}
	outPath := outFile.Name()
	_ = outFile.Close()
	defer os.Remove(outPath)
	if err := os.MkdirAll(s.securityTrivyCacheDir(), 0o700); err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, secTrivyImageLimit)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "image", "--image-src", "docker",
		"--scanners", "vuln", "--pkg-types", "os", "--format", "json", "--quiet",
		"--cache-dir", s.securityTrivyCacheDir(), "--timeout", "5m", "--", image)
	sock := strings.TrimSpace(s.cfg.DockerSocket)
	if s.docker != nil && strings.TrimSpace(s.docker.SocketPath()) != "" {
		sock = strings.TrimSpace(s.docker.SocketPath())
	}
	if sock != "" {
		if absSock, aerr := filepath.Abs(sock); aerr == nil {
			cmd.Env = append(os.Environ(), "DOCKER_CONTEXT=", "DOCKER_HOST=unix://"+absSock, "CONTAINER_HOST=unix://"+absSock)
		}
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := os.OpenFile(outPath, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	cmd.Stdout = out
	runErr := cmd.Run()
	_ = out.Close()
	if runErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("%s", shortenText(msg, 180))
	}
	return parseTrivyFile(outPath, "image", image)
}

func parseTrivyFile(path, source, target string) ([]securityVuln, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var doc secTrivyDoc
	dec := json.NewDecoder(io.LimitReader(f, secTrivyOutputLimit))
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("Trivy çıktısı okunamadı: %w", err)
	}
	return aggregateTrivyDoc(&doc, source, target), nil
}

func aggregateTrivyDoc(doc *secTrivyDoc, source, target string) []securityVuln {
	type accum struct {
		v         securityVuln
		pkgs      map[string]bool
		fixed     map[string]bool
		installed map[string]bool
	}
	acc := map[string]*accum{}
	for _, r := range doc.Results {
		for _, x := range r.Vulnerabilities {
			id := strings.TrimSpace(x.VulnerabilityID)
			if id == "" {
				continue
			}
			sev := normalizeSeverity(x.Severity)
			a := acc[id]
			if a == nil {
				cv := 0.0
				for _, s := range x.CVSS {
					if s.V3Score > cv {
						cv = s.V3Score
					} else if s.V2Score > cv {
						cv = s.V2Score
					}
				}
				a = &accum{
					v: securityVuln{
						ID: id, Severity: sev, Source: source, Target: target,
						Title:       shortenText(cleanText(x.Title), 180),
						Description: shortenText(cleanText(x.Description), 320),
						CVSS:        cleanFloat(cv), URL: securityVulnURL(id, x.PrimaryURL),
					},
					pkgs: map[string]bool{}, fixed: map[string]bool{}, installed: map[string]bool{},
				}
				acc[id] = a
			} else if severityOrder[sev] > severityOrder[a.v.Severity] {
				a.v.Severity = sev
			}
			if x.Title != "" && a.v.Title == "" {
				a.v.Title = shortenText(cleanText(x.Title), 180)
			}
			if x.Description != "" && a.v.Description == "" {
				a.v.Description = shortenText(cleanText(x.Description), 320)
			}
			if x.PrimaryURL != "" && a.v.URL == "" {
				a.v.URL = x.PrimaryURL
			}
			if x.PkgName != "" {
				a.pkgs[strings.TrimSpace(x.PkgName)] = true
			}
			if v := strings.TrimSpace(x.InstalledVersion); v != "" {
				a.installed[v] = true
			}
			for _, fv := range splitFixedVersions(x.FixedVersion) {
				a.fixed[fv] = true
			}
		}
	}
	out := make([]securityVuln, 0, len(acc))
	for _, a := range acc {
		a.v.Packages = sortedKeys(a.pkgs)
		if len(a.v.Packages) == 1 {
			a.v.Package = a.v.Packages[0]
		} else if len(a.v.Packages) > 1 {
			a.v.Package = a.v.Packages[0] + fmt.Sprintf(" +%d", len(a.v.Packages)-1)
		}
		if len(a.installed) == 1 {
			a.v.Installed = sortedKeys(a.installed)[0]
		}
		if fv := sortedKeys(a.fixed); len(fv) > 0 {
			a.v.Fixable = true
			if len(fv) > 2 {
				a.v.Fixed = strings.Join(fv[:2], ", ") + "…"
			} else {
				a.v.Fixed = strings.Join(fv, ", ")
			}
		}
		out = append(out, a.v)
	}
	sort.SliceStable(out, func(i, j int) bool { return vulnLess(out[i], out[j]) })
	return out
}

func splitFixedVersions(raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func normalizeSeverity(raw string) string {
	sev := strings.ToUpper(strings.TrimSpace(raw))
	if _, ok := severityOrder[sev]; !ok {
		return "UNKNOWN"
	}
	return sev
}

func securityVulnURL(id, primary string) string {
	if p := strings.TrimSpace(primary); p != "" {
		return p
	}
	if strings.HasPrefix(id, "CVE-") {
		return "https://nvd.nist.gov/vuln/detail/" + id
	}
	if strings.HasPrefix(id, "GHSA-") {
		return "https://github.com/advisories/" + id
	}
	return "https://avd.aquasec.com/" + strings.ToLower(id)
}

func cleanText(s string) string {
	return strings.TrimSpace(secWhitespaceRe.ReplaceAllString(strings.ToValidUTF8(s, ""), " "))
}

func shortenText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max == 1 {
		return string(r[:1])
	}
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

func cleanFloat(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return math.Round(v*10) / 10
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if strings.TrimSpace(k) != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func appendUniqueString(list []string, val string) []string {
	val = strings.TrimSpace(val)
	if val == "" {
		return list
	}
	for _, x := range list {
		if x == val {
			return list
		}
	}
	return append(list, val)
}

func vulnLess(a, b securityVuln) bool {
	if severityOrder[a.Severity] != severityOrder[b.Severity] {
		return severityOrder[a.Severity] > severityOrder[b.Severity]
	}
	if a.CVSS != b.CVSS {
		return a.CVSS > b.CVSS
	}
	if a.ID != b.ID {
		return a.ID < b.ID
	}
	return a.Target < b.Target
}

func securityRiskScore(sum securitySummary, config, account []securityFinding) (int, string) {
	weighted := float64(sum.Critical)*100 + float64(sum.High)*25 + float64(sum.Medium)*5 + float64(sum.Low)*1 + float64(sum.Unknown)*0.2
	for _, f := range append(append([]securityFinding{}, config...), account...) {
		switch f.Severity {
		case "high":
			weighted += 100
		case "warn":
			weighted += 20
		}
	}
	if weighted <= 0 {
		return 0, "none"
	}
	score := int(math.Round(20 * math.Log10(1+weighted)))
	if score < 1 {
		score = 1
	}
	if score > 100 {
		score = 100
	}
	band := "low"
	switch {
	case score >= 85:
		band = "critical"
	case score >= 65:
		band = "high"
	case score >= 35:
		band = "medium"
	}
	return score, band
}

func collectSecurityPorts(ctx context.Context, containers []docker.Container) []securityPort {
	out := make([]securityPort, 0)
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "ss", "-H", "-ltnup")
	raw, err := cmd.Output()
	if err != nil {
		return out
	}
	byPort := map[string]string{}
	for _, c := range containers {
		for _, p := range c.Ports {
			if p.PublicPort <= 0 {
				continue
			}
			key := fmt.Sprintf("%s/%d", p.Type, p.PublicPort)
			if _, ok := byPort[key]; !ok {
				byPort[key] = c.Name
			}
		}
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		local := fields[4]
		host, port, ok := splitSSAddress(local)
		if !ok {
			continue
		}
		key := fmt.Sprintf("%s|%s|%d", proto, host, port)
		if seen[key] {
			continue
		}
		seen[key] = true
		proc := ""
		if len(fields) > 6 {
			if m := secUserRe.FindStringSubmatch(strings.Join(fields[6:], " ")); len(m) == 2 {
				proc = m[1]
			}
		}
		exposure, label := classifyPortExposure(host)
		p := securityPort{
			Protocol: proto, Address: host, Port: port,
			Exposure: exposure, ExposureLabel: label, Process: proc,
		}
		if cname, ok := byPort[proto+"/"+strconv.Itoa(port)]; ok {
			p.Container = cname
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := portExposureRank(out[i].Exposure), portExposureRank(out[j].Exposure)
		if ri != rj {
			return ri < rj
		}
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		if out[i].Protocol != out[j].Protocol {
			return out[i].Protocol < out[j].Protocol
		}
		return out[i].Address < out[j].Address
	})
	return out
}

func splitSSAddress(local string) (string, int, bool) {
	idx := strings.LastIndex(local, ":")
	if idx <= 0 || idx >= len(local)-1 {
		return "", 0, false
	}
	host := local[:idx]
	port, err := strconv.Atoi(local[idx+1:])
	if err != nil || port < 1 || port > 65535 {
		return "", 0, false
	}
	if z := strings.Index(host, "%"); z >= 0 {
		host = host[:z]
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	if host == "" {
		host = "*"
	}
	return host, port, true
}

func classifyPortExposure(host string) (string, string) {
	h := strings.TrimSpace(host)
	if h == "*" || h == "" {
		return "all", "Tüm arayüzler"
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return "public", "Bilinmeyen adres"
	}
	if ip.IsUnspecified() {
		return "all", "Tüm arayüzler"
	}
	if ip.IsLoopback() {
		return "loopback", "Yalnız yerel"
	}
	if isTailscaleIP(ip) {
		return "tailscale", "Tailscale"
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return "lan", "Özel ağ"
	}
	return "public", "Genel ağ"
}

func isTailscaleIP(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		return v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127
	}
	if len(ip) == net.IPv6len {
		return ip[0] == 0xfd && ip[1] == 0x7a && ip[2] == 0x11 && ip[3] == 0x5c && ip[4] == 0xa1 && ip[5] == 0xe0
	}
	return false
}

func portExposureRank(exposure string) int {
	switch exposure {
	case "all":
		return 0
	case "public":
		return 1
	case "lan":
		return 2
	case "tailscale":
		return 3
	case "loopback":
		return 4
	}
	return 5
}
