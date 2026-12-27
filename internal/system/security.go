package system

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// HostSecurityStatus reports only facts the operating system exposes locally.
// Unsupported or unreadable signals stay unknown instead of being estimated.
type HostSecurityStatus struct {
	CheckedAt       string          `json:"checked_at"`
	OSName          string          `json:"os_name,omitempty"`
	OSVersion       string          `json:"os_version,omitempty"`
	OSCodename      string          `json:"os_codename,omitempty"`
	PackageManager  string          `json:"package_manager,omitempty"`
	SecurityUpdates []PackageUpdate `json:"security_updates"`
	SecurityCount   int             `json:"security_count"`
	SecurityRepo    bool            `json:"security_repo_present"`
	SupportStatus   string          `json:"support_status"`
	SupportDetail   string          `json:"support_detail"`
	RebootRequired  bool            `json:"reboot_required"`
	RebootPackages  []string        `json:"reboot_packages"`
	Error           string          `json:"error,omitempty"`
}

var aptSimInstLine = regexp.MustCompile(`^Inst\s+(\S+)(?:\s+\[([^\]]+)\])?\s+\(([^\s]+)\s+(.+?)\s+\[[^\]]+\]\)`)

// parseAptSimulatedSecurity extracts package lines offered by a security
// archive from `apt-get -s upgrade` output. Package names alone are not proof
// of a security update when the archive name carries no security marker.
func parseAptSimulatedSecurity(out string) []PackageUpdate {
	var res []PackageUpdate
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		m := aptSimInstLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		repo := strings.TrimSpace(m[4])
		if !strings.Contains(strings.ToLower(repo), "security") {
			continue
		}
		name := m[1]
		if seen[name] {
			continue
		}
		seen[name] = true
		res = append(res, PackageUpdate{Name: name, OldVersion: m[2], NewVersion: m[3], Repo: repo})
	}
	return res
}

func parseOSRelease(raw string) (name, version, codename string) {
	vals := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		vals[k] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	name = vals["PRETTY_NAME"]
	if name == "" {
		name = strings.TrimSpace(vals["NAME"] + " " + vals["VERSION_ID"])
	}
	return name, vals["VERSION_ID"], vals["VERSION_CODENAME"]
}

func securityRepoPresent(manager string) bool {
	if manager != "apt" {
		return manager == "dnf" || manager == "yum"
	}
	lists := "/var/lib/apt/lists"
	entries, err := os.ReadDir(lists)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Name()), "security") {
			return true
		}
	}
	return false
}

// CheckHostSecurity reads os-release, package security candidates, support
// state and reboot markers without changing the host.
func CheckHostSecurity(ctx context.Context) HostSecurityStatus {
	res := HostSecurityStatus{
		CheckedAt:       time.Now().UTC().Format(time.RFC3339),
		SecurityUpdates: []PackageUpdate{},
		RebootPackages:  []string{},
		SupportStatus:   "unknown",
		SupportDetail:   "İşletim sistemi yerel destek sonu tarihini bildirmiyor; destek durumu doğrulanamadı.",
	}
	osRaw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		res.Error = "işletim sistemi bilgisi okunamadı"
	} else {
		res.OSName, res.OSVersion, res.OSCodename = parseOSRelease(string(osRaw))
	}
	if _, err := os.Stat("/var/run/reboot-required"); err == nil {
		res.RebootRequired = true
		if raw, err := os.ReadFile("/var/run/reboot-required.pkgs"); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				if p := strings.TrimSpace(line); p != "" {
					res.RebootPackages = append(res.RebootPackages, p)
				}
			}
		}
	}
	manager := detectPackageManagerIn(string(osRaw), execLookPath)
	res.PackageManager = manager
	if manager == "" {
		if res.Error == "" {
			res.Error = "desteklenen paket yöneticisi bulunamadı; güvenlik güncellemeleri okunamadı"
		}
		res.SupportDetail = "Paket yöneticisi bulunamadığı için işletim sistemi destek durumu doğrulanamadı."
		return res
	}
	res.SecurityRepo = securityRepoPresent(manager)
	if manager == "apt" {
		out, err := runPkgCmd(ctx, false, "apt-get", "-s", "upgrade")
		if err != nil {
			if res.Error == "" {
				res.Error = "güvenlik güncellemeleri okunamadı: " + err.Error()
			}
		} else {
			res.SecurityUpdates = parseAptSimulatedSecurity(out)
		}
	} else {
		res.SupportDetail = "Bu paket yöneticisi için güvenlik güncellemesi kaynak ayrımı yerel olarak okunamıyor; tüm güncellemeler Güncelleme Merkezi'nde listelenir."
	}
	res.SecurityCount = len(res.SecurityUpdates)
	if _, err := execLookPath("debsecan"); err == nil {
		res.SupportStatus = "tool-available"
		res.SupportDetail = "Yerel debsecan aracı mevcut; destek durumu bu merkezde otomatik değerlendirilmedi."
	}
	return res
}

// execLookPath is a variable so tests can keep host-dependent checks isolated.
var execLookPath = func(file string) (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		p := filepath.Join(dir, file)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}
