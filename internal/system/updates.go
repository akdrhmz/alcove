package system

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// PackageUpdate describes one pending host package upgrade.
type PackageUpdate struct {
	Name       string `json:"name"`
	Repo       string `json:"repo,omitempty"`
	Arch       string `json:"arch,omitempty"`
	NewVersion string `json:"new_version,omitempty"`
	OldVersion string `json:"old_version,omitempty"`
}

// UpdateStatus is the host package-update snapshot shown in Alcove.
type UpdateStatus struct {
	CheckedAt      string          `json:"checked_at"`
	Manager        string          `json:"manager,omitempty"`
	Count          int             `json:"count"`
	Packages       []PackageUpdate `json:"packages"`
	RebootRequired bool            `json:"reboot_required"`
	ListsUpdatedAt string          `json:"lists_updated_at,omitempty"`
	Error          string          `json:"error,omitempty"`
}

// PackageManagerLabel is the human-readable name of a detected manager id.
func PackageManagerLabel(id string) string {
	switch id {
	case "apt":
		return "APT"
	case "dnf":
		return "DNF"
	case "yum":
		return "YUM"
	case "pacman":
		return "Pacman"
	case "zypper":
		return "Zypper"
	case "apk":
		return "APK"
	}
	return id
}

// osFamily maps os-release IDs to a package-manager family. ID_LIKE covers
// derivatives (Linux Mint, Rocky, Manjaro, ...).
var osFamily = map[string]string{
	"debian": "apt", "ubuntu": "apt", "linuxmint": "apt", "pop": "apt", "raspbian": "apt",
	"kali": "apt", "devuan": "apt", "elementary": "apt", "zorin": "apt", "neon": "apt",
	"fedora": "dnf", "rhel": "dnf", "centos": "dnf", "rocky": "dnf", "almalinux": "dnf",
	"ol": "dnf", "amzn": "dnf", "nobara": "dnf", "ultramarine": "dnf",
	"arch": "pacman", "manjaro": "pacman", "endeavouros": "pacman", "cachyos": "pacman",
	"garuda": "pacman", "artix": "pacman", "arcolinux": "pacman",
	"opensuse": "zypper", "opensuse-leap": "zypper", "opensuse-tumbleweed": "zypper",
	"suse": "zypper", "sles": "zypper", "sled": "zypper", "sle-micro": "zypper",
	"alpine": "apk",
}

// osFamilies returns package-manager families in priority order: ID first, then
// ID_LIKE tokens.
func osFamilies(raw string) []string {
	id, like := "", ""
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.ToLower(strings.Trim(strings.TrimSpace(value), `"'`))
		switch key {
		case "ID":
			id = value
		case "ID_LIKE":
			like = value
		}
	}
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		fam := osFamily[id]
		if fam == "" || seen[fam] {
			return
		}
		seen[fam] = true
		out = append(out, fam)
	}
	add(id)
	for _, part := range strings.Fields(like) {
		add(part)
	}
	return out
}

func resolveFamily(family string, lookPath func(string) (string, error)) string {
	var candidates []string
	switch family {
	case "dnf":
		candidates = []string{"dnf", "yum"}
	default:
		candidates = []string{family}
	}
	for _, bin := range candidates {
		if _, err := lookPath(bin); err == nil {
			return bin
		}
	}
	return ""
}

func detectPackageManagerIn(osRelease string, lookPath func(string) (string, error)) string {
	for _, family := range osFamilies(osRelease) {
		if id := resolveFamily(family, lookPath); id != "" {
			return id
		}
	}
	for _, bin := range []string{"apt", "dnf", "yum", "pacman", "zypper", "apk"} {
		if _, err := lookPath(bin); err == nil {
			return bin
		}
	}
	return ""
}

func detectPackageManager() string {
	raw, _ := os.ReadFile("/etc/os-release")
	return detectPackageManagerIn(string(raw), exec.LookPath)
}

func parseAptUpgradable(out string) []PackageUpdate {
	updates := make([]PackageUpdate, 0)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Listing...") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 || !strings.Contains(fields[0], "/") {
			continue
		}
		nameRepo := strings.SplitN(fields[0], "/", 2)
		p := PackageUpdate{
			Name:       nameRepo[0],
			Repo:       nameRepo[1],
			NewVersion: fields[1],
			Arch:       fields[2],
		}
		if i := strings.Index(line, "[upgradable from:"); i >= 0 {
			rest := line[i+len("[upgradable from:"):]
			if j := strings.Index(rest, "]"); j >= 0 {
				p.OldVersion = strings.TrimSpace(rest[:j])
			}
		}
		updates = append(updates, p)
	}
	return updates
}

var dnfArch = regexp.MustCompile(`^(x86_64|aarch64|armv7hl|armhfp|i686|ppc64le|s390x|riscv64|noarch)$`)

func parseDnfUpdates(out string) []PackageUpdate {
	updates := make([]PackageUpdate, 0)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Obsoleting") {
			break
		}
		if line == "" || strings.HasPrefix(line, "Last metadata") ||
			strings.HasPrefix(line, "Security:") ||
			strings.HasPrefix(line, "Updates Information") || strings.HasPrefix(line, "Available Upgrades") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 || !strings.ContainsAny(fields[1], "0123456789") {
			continue
		}
		i := strings.LastIndex(fields[0], ".")
		if i <= 0 || !dnfArch.MatchString(fields[0][i+1:]) {
			continue
		}
		updates = append(updates, PackageUpdate{
			Name:       fields[0][:i],
			Arch:       fields[0][i+1:],
			NewVersion: fields[1],
			Repo:       fields[2],
		})
	}
	return updates
}

var pacmanUpdateLine = regexp.MustCompile(`^(\S+)\s+(\S+)\s+->\s+(\S+)$`)

func parsePacmanUpdates(out string) []PackageUpdate {
	updates := make([]PackageUpdate, 0)
	for _, line := range strings.Split(out, "\n") {
		m := pacmanUpdateLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		updates = append(updates, PackageUpdate{Name: m[1], OldVersion: m[2], NewVersion: m[3]})
	}
	return updates
}

func parseZypperUpdates(out string) []PackageUpdate {
	updates := make([]PackageUpdate, 0)
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Split(line, "|")
		if len(parts) < 6 || strings.TrimSpace(parts[0]) != "v" {
			continue
		}
		name := strings.TrimSpace(parts[2])
		if name == "" || name == "Name" {
			continue
		}
		updates = append(updates, PackageUpdate{
			Repo:       strings.TrimSpace(parts[1]),
			Name:       name,
			OldVersion: strings.TrimSpace(parts[3]),
			NewVersion: strings.TrimSpace(parts[4]),
			Arch:       strings.TrimSpace(parts[5]),
		})
	}
	return updates
}

var apkUpgradableLine = regexp.MustCompile(`^(\S+)\s+(\S+)\s+\{[^}]*\}\s+\([^)]*\)\s+\[upgradable from:\s+([^\]]+)\]`)

func splitAlpinePkg(s string) (name, version string) {
	i := strings.LastIndex(s, "-")
	if i < 0 {
		return s, ""
	}
	j := strings.LastIndex(s[:i], "-")
	if j < 0 {
		return s[:i], s[i+1:]
	}
	return s[:j], s[j+1:]
}

func parseApkUpgradable(out string) []PackageUpdate {
	updates := make([]PackageUpdate, 0)
	for _, line := range strings.Split(out, "\n") {
		m := apkUpgradableLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		name, newVer := splitAlpinePkg(m[1])
		_, oldVer := splitAlpinePkg(m[3])
		updates = append(updates, PackageUpdate{
			Name: name, Arch: m[2], OldVersion: oldVer, NewVersion: newVer,
		})
	}
	return updates
}

func listsDirForManager(mgr string) string {
	switch mgr {
	case "apt":
		return "/var/lib/apt/lists"
	case "dnf":
		return "/var/cache/dnf"
	case "yum":
		return "/var/cache/yum"
	case "pacman":
		return "/var/lib/pacman/sync"
	case "zypper":
		return "/var/cache/zypp"
	case "apk":
		return "/var/cache/apk"
	}
	return ""
}

func listsUpdatedAt(mgr string) string {
	dir := listsDirForManager(mgr)
	if dir == "" {
		return ""
	}
	if fi, err := os.Stat(dir); err == nil && fi != nil {
		return fi.ModTime().UTC().Format(time.RFC3339)
	}
	return ""
}

func rebootRequired(ctx context.Context, mgr string) bool {
	for _, path := range []string{"/var/run/reboot-required", "/run/reboot-required"} {
		if fi, err := os.Stat(path); err == nil && fi != nil {
			return true
		}
	}
	if mgr == "dnf" || mgr == "yum" {
		if bin, err := exec.LookPath("needs-restarting"); err == nil {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			err := exec.CommandContext(cctx, bin, "-r").Run()
			var ee *exec.ExitError
			// 0 = no reboot, 1 = reboot required, 2 = error.
			if errors.As(err, &ee) && ee.ExitCode() == 1 {
				return true
			}
		}
	}
	return false
}

func runPkgCmd(ctx context.Context, allowExit100 bool, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		var ee *exec.ExitError
		if allowExit100 && errors.As(err, &ee) && ee.ExitCode() == 100 {
			return out.String(), nil
		}
		if msg := firstLine(strings.TrimSpace(errb.String())); msg != "" {
			return out.String(), fmt.Errorf("%s: %w", msg, err)
		}
		return out.String(), err
	}
	return out.String(), nil
}

func checkAptUpdates(ctx context.Context) ([]PackageUpdate, error) {
	out, err := runPkgCmd(ctx, false, "apt", "list", "--upgradable")
	if err != nil {
		return nil, err
	}
	return parseAptUpgradable(out), nil
}

func checkDnfUpdates(ctx context.Context, mgr string) ([]PackageUpdate, error) {
	var out string
	var err error
	if mgr == "yum" {
		out, err = runPkgCmd(ctx, true, "yum", "-q", "check-update", "-C")
	} else {
		out, err = runPkgCmd(ctx, true, "dnf", "-q", "check-update", "--cacheonly")
	}
	if err != nil {
		return nil, err
	}
	return parseDnfUpdates(out), nil
}

func checkPacmanUpdates(ctx context.Context) ([]PackageUpdate, error) {
	out, err := runPkgCmd(ctx, false, "pacman", "-Qu")
	if err != nil {
		// pacman -Qu exits 1 with empty output when there is nothing to upgrade.
		var ee *exec.ExitError
		if strings.TrimSpace(out) == "" && errors.As(err, &ee) && ee.ExitCode() == 1 {
			return []PackageUpdate{}, nil
		}
		return nil, err
	}
	return parsePacmanUpdates(out), nil
}

func checkZypperUpdates(ctx context.Context) ([]PackageUpdate, error) {
	out, err := runPkgCmd(ctx, false, "zypper", "--non-interactive", "--no-refresh", "list-updates")
	if err != nil {
		return nil, err
	}
	return parseZypperUpdates(out), nil
}

func checkApkUpdates(ctx context.Context) ([]PackageUpdate, error) {
	out, err := runPkgCmd(ctx, false, "apk", "--no-progress", "list", "--upgradable")
	if err != nil {
		return nil, err
	}
	return parseApkUpgradable(out), nil
}

// CheckUpdates reads the host package manager's pending upgrade list without
// root. The manager is detected from /etc/os-release and installed binaries.
func CheckUpdates(ctx context.Context) UpdateStatus {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	mgr := detectPackageManager()
	res := UpdateStatus{
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
		Manager:   mgr,
		Packages:  []PackageUpdate{},
	}
	res.RebootRequired = rebootRequired(ctx, mgr)
	if mgr == "" {
		res.Error = "desteklenen paket yöneticisi bulunamadı (apt, dnf, pacman, zypper, apk)"
		return res
	}
	res.ListsUpdatedAt = listsUpdatedAt(mgr)
	var pkgs []PackageUpdate
	var err error
	switch mgr {
	case "apt":
		pkgs, err = checkAptUpdates(ctx)
	case "dnf", "yum":
		pkgs, err = checkDnfUpdates(ctx, mgr)
	case "pacman":
		pkgs, err = checkPacmanUpdates(ctx)
	case "zypper":
		pkgs, err = checkZypperUpdates(ctx)
	case "apk":
		pkgs, err = checkApkUpdates(ctx)
	default:
		err = fmt.Errorf("bilinmeyen paket yöneticisi: %s", mgr)
	}
	if err != nil {
		res.Error = PackageManagerLabel(mgr) + " güncelleme listesi okunamadı: " + err.Error()
		return res
	}
	res.Packages = pkgs
	res.Count = len(pkgs)
	return res
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
