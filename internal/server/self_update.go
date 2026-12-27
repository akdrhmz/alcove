package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/akdrhmz/alcove/internal/config"
	"github.com/akdrhmz/alcove/internal/store"
)

const (
	alcoveUnit      = "alcove.service"
	panelUpdateUnit = "alcove-panel-update.service"
	assetURLBase    = "https://github.com/akdrhmz/alcove/releases/download/"
	maxUpdateBytes  = 128 << 20
)

var patchRelease = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

// A panel update rolls back the executable, not the data. Restrict the
// automatic path to explicitly compatible stable patches of the same series.
func eligiblePatch(current, next string) bool {
	a, b := patchRelease.FindStringSubmatch(current), patchRelease.FindStringSubmatch(next)
	return a != nil && b != nil && a[1] == b[1] && a[2] == b[2] && isNewerVersion(next, current)
}

func updateAssetName(arch, arm string) string {
	switch arch {
	case "amd64", "arm64":
		return "alcove-linux-" + arch
	case "arm":
		if arm == "7" || strings.HasPrefix(arm, "7,") {
			return "alcove-linux-armv7"
		}
	}
	return ""
}

// panelBinaryCheck inspects the standard user install layout for the running
// executable. Paths that only need their group/other write bits removed are
// returned in fixDirs; other problems are not safe to repair automatically.
func panelBinaryCheck(home, exe string) (path string, fixDirs []string, detail string, ok bool) {
	if !filepath.IsAbs(home) || os.Geteuid() == 0 {
		return "", nil, "kullanıcı kurulumu algılanamadı", false
	}
	p := filepath.Join(home, ".local", "bin", "alcove")
	if exe != p {
		return "", nil, "standart kullanıcı ikilisi bulunamadı", false
	}
	for _, dir := range []string{home, filepath.Join(home, ".local"), filepath.Dir(p)} {
		d, err := os.Lstat(dir)
		if err != nil || !d.IsDir() || !sameOwner(d) {
			return "", nil, "kurulum dizini güvenli değil", false
		}
		if d.Mode().Perm()&0022 != 0 {
			fixDirs = append(fixDirs, dir)
		}
	}
	resolved, err := filepath.EvalSymlinks(p)
	st, statErr := os.Lstat(p)
	if err != nil || resolved != p || statErr != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0100 == 0 || !sameOwner(st) {
		return "", nil, "kurulum ikilisi güvenli değil", false
	}
	if st.Mode().Perm()&0022 != 0 {
		fixDirs = append(fixDirs, p)
	}
	return p, fixDirs, "", true
}

func panelBinary() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New("kullanıcı kurulumu algılanamadı")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", errors.New("standart kullanıcı ikilisi bulunamadı")
	}
	p, fixDirs, detail, ok := panelBinaryCheck(home, exe)
	if !ok {
		return "", errors.New(detail)
	}
	if len(fixDirs) > 0 {
		return "", errors.New("kurulum izinleri güvenli değil")
	}
	return p, nil
}

func sameOwner(st os.FileInfo) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && sys.Uid == uint32(os.Geteuid())
}

func updateOwnerOK(st os.FileInfo) bool {
	return sameOwner(st) && st.Mode().Perm()&0022 == 0
}

func localHealthURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	n, nerr := strconv.Atoi(port)
	if err != nil || nerr != nil || n < 1 || n > 65535 {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	if !ip.IsLoopback() {
		local, _ := net.InterfaceAddrs()
		found := false
		for _, a := range local {
			if addr, _, err := net.ParseCIDR(a.String()); err == nil && ip.Equal(addr) {
				found = true
				break
			}
		}
		if !found {
			return ""
		}
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz"
}

// panelUpdateStatus explains why the panel update path is usable or blocked.
// Fixable is true only when the sole blocker is group/other write bits on the
// user install layout.
type panelUpdateStatus struct {
	OK      bool
	Block   string
	Fixable bool
	Detail  string
	FixDirs []string
}

func (s *Server) panelUpdateState(next string) panelUpdateStatus {
	if s.cfg.DemoMode {
		return panelUpdateStatus{Block: "demo"}
	}
	if s.updateURL != "" && s.updateURL != defaultUpdateAPIURL {
		return panelUpdateStatus{Block: "source"}
	}
	if !eligiblePatch(config.Version, next) {
		return panelUpdateStatus{Block: "version"}
	}
	home, herr := os.UserHomeDir()
	exe, eerr := os.Executable()
	if herr != nil || eerr != nil {
		return panelUpdateStatus{Block: "binary", Detail: "kullanıcı kurulumu algılanamadı"}
	}
	p, fix, detail, ok := panelBinaryCheck(home, exe)
	if !ok {
		return panelUpdateStatus{Block: "binary", Detail: detail}
	}
	if len(fix) > 0 {
		shown := make([]string, 0, len(fix))
		for _, f := range fix {
			label := strings.TrimPrefix(f, home)
			switch {
			case label == "":
				label = "~"
			case strings.HasPrefix(label, "/"):
				label = "~" + label
			}
			if fi, err := os.Lstat(f); err == nil && !fi.IsDir() {
				label += " (dosya)"
			}
			shown = append(shown, label)
		}
		return panelUpdateStatus{
			Block:   "permissions",
			Fixable: true,
			Detail:  strings.Join(shown, ", "),
			FixDirs: fix,
		}
	}
	if s.store == nil || s.updateDirExposed(filepath.Dir(p)) {
		return panelUpdateStatus{Block: "exposed"}
	}
	cg, err := os.ReadFile("/proc/self/cgroup")
	if err != nil || !strings.Contains(string(cg), "/user.slice/") || !strings.HasSuffix(strings.TrimSpace(string(cg)), "/"+alcoveUnit) {
		return panelUpdateStatus{Block: "service"}
	}
	if localHealthURL(s.cfg.Listen) == "" {
		return panelUpdateStatus{Block: "health"}
	}
	return panelUpdateStatus{OK: true}
}

func (s *Server) panelUpdateAvailable(next string) bool {
	return s.panelUpdateState(next).OK
}

// fixPanelPermissions removes group/other write bits from the user install
// layout paths reported as fixable by panelUpdateState.
func (s *Server) fixPanelPermissions(next string) ([]string, panelUpdateStatus, error) {
	st := s.panelUpdateState(next)
	if !st.Fixable {
		return nil, st, errors.New("otomatik düzeltilebilecek izin sorunu yok")
	}
	fixed := make([]string, 0, len(st.FixDirs))
	for _, p := range st.FixDirs {
		fi, err := os.Lstat(p)
		if err != nil || (!fi.Mode().IsRegular() && !fi.IsDir()) || !sameOwner(fi) {
			return fixed, s.panelUpdateState(next), errors.New("izin düzeltilecek yol güvenli değil")
		}
		if err := os.Chmod(p, fi.Mode().Perm()&^0o022); err != nil {
			return fixed, s.panelUpdateState(next), err
		}
		fixed = append(fixed, p)
	}
	return fixed, s.panelUpdateState(next), nil
}

func (s *Server) handleAlcoveUpdatePermissions(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		Version string `json:"version"`
	}
	if err := decodeJSON(w, r, &body, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "izin isteği okunamadı")
		return
	}
	if !eligiblePatch(config.Version, body.Version) {
		writeErr(w, http.StatusBadRequest, "geçersiz sürüm")
		return
	}
	st := s.panelUpdateState(body.Version)
	if !st.Fixable {
		writeErr(w, http.StatusConflict, "otomatik düzeltilebilecek bir izin sorunu yok")
		return
	}
	fixed, after, err := s.fixPanelPermissions(body.Version)
	if err != nil {
		writeErr(w, http.StatusConflict, "izinler düzeltilemedi: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                   true,
		"fixed":                fixed,
		"panel_update":         after.OK,
		"panel_update_block":   after.Block,
		"panel_update_detail":  after.Detail,
		"panel_update_fixable": after.Fixable,
	})
}

func (s *Server) updateDirExposed(dir string) bool {
	root, err := filepath.EvalSymlinks(s.cfg.FilesRoot)
	if err != nil {
		return true
	}
	within := func(parent, child string) bool {
		rel, err := filepath.Rel(parent, child)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
	}
	for _, u := range s.store.ListUsers() {
		if u.Role == "admin" || u.Disabled {
			continue
		}
		for _, f := range u.Folders {
			if strings.HasPrefix(f, "!") {
				continue
			}
			p, err := filepath.EvalSymlinks(filepath.Join(root, f))
			if err == nil && (within(p, dir) || within(dir, p)) {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleAlcoveUpdate(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		Version  string `json:"version"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "güncelleme isteği okunamadı")
		return
	}
	if !s.panelUpdateAvailable(body.Version) {
		writeErr(w, http.StatusConflict, "bu kurulum veya sürüm panelden güncellenemez")
		return
	}
	ip := s.clientIP(r)
	if !s.confirmLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız parola denemesi")
		return
	}
	if !s.store.VerifyAdminPassword(body.Password) {
		s.confirmLimit.recordFail(ip)
		writeErr(w, http.StatusUnauthorized, "Alcove yönetici parolası yanlış")
		return
	}
	s.confirmLimit.release(ip)
	p, err := panelBinary()
	if err != nil {
		writeErr(w, http.StatusConflict, "güncelleme önkoşulları değişti")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 8*time.Second)
	defer cancel()
	// The fixed transient unit serializes starts and survives the Alcove restart.
	if err := exec.CommandContext(ctx, "/usr/bin/systemd-run", "--user", "--collect", "--unit="+panelUpdateUnit,
		"--property=Type=exec", "--property=RuntimeMaxSec=180s", "--", p, "panel-update-worker", body.Version, s.cfg.Listen).Run(); err != nil {
		writeErr(w, http.StatusConflict, "güncelleme başlatılamadı veya zaten çalışıyor")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"version": body.Version})
}

type panelAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
	State  string `json:"state"`
}

func panelHTTPClient() *http.Client {
	return &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 || via[0].URL.Host != "github.com" || req.URL.Scheme != "https" || req.URL.User != nil {
			return errors.New("beklenmeyen sürüm yönlendirmesi")
		}
		switch req.URL.Host {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return nil
		default:
			return errors.New("beklenmeyen sürüm varlığı sunucusu")
		}
	}}
}

func panelReleaseMarked(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "<!-- alcove-panel-update: patch-compatible -->" {
			return true
		}
	}
	return false
}

func selectPanelAsset(r io.Reader, version, name string) (panelAsset, error) {
	var rel struct {
		Tag        string       `json:"tag_name"`
		Draft      bool         `json:"draft"`
		Prerelease bool         `json:"prerelease"`
		Body       string       `json:"body"`
		Assets     []panelAsset `json:"assets"`
	}
	if name == "" || json.NewDecoder(io.LimitReader(r, 512<<10)).Decode(&rel) != nil || rel.Tag != "v"+version || rel.Draft || rel.Prerelease {
		return panelAsset{}, errors.New("istenen kararlı GitHub sürümü yayımlanmış değil")
	}
	// Release maintainers must opt in only after checking previous configurations.
	if !panelReleaseMarked(rel.Body) {
		return panelAsset{}, errors.New("bu sürüm elle güncelleme gerektiriyor")
	}
	var found panelAsset
	for _, a := range rel.Assets {
		if a.Name != name {
			continue
		}
		d, err := hex.DecodeString(strings.TrimPrefix(a.Digest, "sha256:"))
		if found.Name != "" || a.State != "uploaded" || a.URL != assetURLBase+rel.Tag+"/"+name || a.Size < 1 || a.Size > maxUpdateBytes || !strings.HasPrefix(a.Digest, "sha256:") || err != nil || len(d) != 32 {
			return panelAsset{}, errors.New("sürüm varlığı kimliği veya özeti geçersiz")
		}
		found = a
	}
	if found.Name == "" {
		return panelAsset{}, errors.New("bu mimari için sürüm varlığı yayımlanmamış")
	}
	return found, nil
}

func updateGET(ctx context.Context, client *http.Client, addr string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Alcove/"+config.Version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("GitHub sürüm sunucusuna ulaşılamadı")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub sürüm isteği: HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func copyVerifiedAsset(out io.Writer, in io.Reader, asset panelAsset) error {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(in, asset.Size+1))
	if err != nil || n != asset.Size || !strings.EqualFold("sha256:"+hex.EncodeToString(h.Sum(nil)), asset.Digest) {
		return errors.New("indirilen ikili boyut veya SHA-256 denetiminden geçmedi")
	}
	return nil
}

func swapAndCheck(target, candidate, backup, current, next string, restart func(string) error) error {
	if err := os.Link(target, backup); err != nil {
		return err
	}
	if err := os.Rename(candidate, target); err != nil {
		return err
	}
	if err := restart(next); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return fmt.Errorf("geri dönüş başarısız; yedek: %s: %w", backup, restoreErr)
		}
		if restoreErr := restart(current); restoreErr != nil {
			return fmt.Errorf("eski ikili geri yüklendi ancak servis doğrulanamadı: %w", restoreErr)
		}
		return fmt.Errorf("yeni sürüm açılmadı; eski sürüm geri yüklendi: %w", err)
	}
	return nil
}

func unitHasBinary(ctx context.Context, target string) bool {
	out, err := exec.CommandContext(ctx, "/usr/bin/systemctl", "--user", "show", "--property=MainPID", "--value", alcoveUnit).Output()
	pid, perr := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || perr != nil || pid < 2 {
		return false
	}
	a, ea := os.Stat(target)
	b, eb := os.Stat(fmt.Sprintf("/proc/%d/exe", pid))
	return ea == nil && eb == nil && os.SameFile(a, b)
}

func restartPanelUnit(target, url, want string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	// A prior start-limit failure must not prevent restoring the old binary.
	_ = exec.CommandContext(ctx, "/usr/bin/systemctl", "--user", "reset-failed", alcoveUnit).Run()
	if err := exec.CommandContext(ctx, "/usr/bin/systemctl", "--user", "restart", alcoveUnit).Run(); err != nil {
		return err
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	consecutive := 0
	for {
		if unitHasBinary(ctx, target) {
			resp, err := updateGET(ctx, client, url)
			if err == nil {
				var h struct {
					OK      bool   `json:"ok"`
					Version string `json:"version"`
				}
				err = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&h)
				resp.Body.Close()
				if err == nil && h.OK && h.Version == want {
					consecutive++
					if consecutive >= 2 {
						return nil
					}
				} else {
					consecutive = 0
				}
			} else {
				consecutive = 0
			}
		} else {
			consecutive = 0
		}
		select {
		case <-ctx.Done():
			return errors.New("sunucu sağlık kontrolü başarısız")
		case <-tick.C:
		}
	}
}

// RunPanelUpdateWorker is invoked only for standard user-systemd installs.
func RunPanelUpdateWorker(version, listen string) error {
	if !eligiblePatch(config.Version, version) {
		return errors.New("desteklenmeyen sürüm geçişi")
	}
	p, err := panelBinary()
	if err != nil {
		return err
	}
	health := localHealthURL(listen)
	if health == "" {
		return errors.New("yerel sağlık adresi bulunamadı")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 95*time.Second)
	defer cancel()
	if !unitHasBinary(ctx, p) {
		return errors.New("çalışan Alcove birimi eşleşmiyor")
	}
	c := panelHTTPClient()
	r, err := updateGET(ctx, c, defaultUpdateAPIURL)
	if err != nil {
		return err
	}
	var arm string
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "GOARM" {
				arm = setting.Value
				break
			}
		}
	}
	a, err := selectPanelAsset(r.Body, version, updateAssetName(runtime.GOARCH, arm))
	r.Body.Close()
	if err != nil {
		return err
	}

	dir, err := os.MkdirTemp(filepath.Dir(p), ".alcove-update-")
	if err != nil {
		return err
	}
	candidate, backup := filepath.Join(dir, "candidate"), filepath.Join(dir, "previous")
	// Never discard the sole backup if an atomic rollback failed.
	defer func() { _ = os.Remove(candidate); _ = os.Remove(dir) }()
	f, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return err
	}
	r, err = updateGET(ctx, c, a.URL)
	if err == nil {
		err = copyVerifiedAsset(f, r.Body, a)
		r.Body.Close()
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, candidate, "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "alcove "+version {
		return errors.New("indirilen ikili beklenen sürüm değil")
	}
	if !unitHasBinary(ctx, p) {
		return errors.New("çalışan Alcove birimi güncelleme sırasında değişti")
	}
	if err := swapAndCheck(p, candidate, backup, config.Version, version, func(v string) error { return restartPanelUnit(p, health, v) }); err != nil {
		return err
	}
	_ = os.Remove(backup)
	return nil
}
