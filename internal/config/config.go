package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const Version = "0.1.51"

// Config holds runtime settings for Alcove.
type Config struct {
	Listen         string
	DataDir        string
	StacksDir      string
	FilesRoot      string
	DockerSocket   string
	EnableTerminal bool
	ForwardAuth    bool
	CookieDomain   string
	DemoMode       bool
	TrustedProxies []string
	BackrestURL    string
	TrivyDir       string
	TrivyBin       string
	ResticBin      string
}

// Load reads settings from environment variables with homelab-friendly defaults.
func Load(getenv func(string) string) (Config, error) {
	listen := strings.TrimSpace(getenv("ALCOVE_LISTEN"))
	if listen == "" {
		// Loopback by default: the admin console must be reached through a
		// reverse proxy or by opting in to an explicit bind address.
		listen = "127.0.0.1:8080"
	}
	if _, portStr, err := net.SplitHostPort(listen); err != nil {
		return Config{}, fmt.Errorf("geçersiz ALCOVE_LISTEN adresi %q: %w", listen, err)
	} else if p, err := strconv.Atoi(portStr); err != nil || p < 1 || p > 65535 {
		return Config{}, fmt.Errorf("geçersiz port: %s", portStr)
	}

	dataDir := strings.TrimSpace(getenv("ALCOVE_DATA_DIR"))
	if dataDir == "" {
		dataDir = "./data"
	}
	dataDir = filepath.Clean(dataDir)

	stacksDir := strings.TrimSpace(getenv("ALCOVE_STACKS_DIR"))
	if stacksDir == "" {
		stacksDir = filepath.Join(dataDir, "stacks")
	}
	stacksDir = filepath.Clean(stacksDir)

	filesRoot := strings.TrimSpace(getenv("ALCOVE_FILES_ROOT"))
	if filesRoot == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
			filesRoot = home
		} else {
			filesRoot = dataDir
		}
	}
	if abs, err := filepath.Abs(filesRoot); err == nil {
		filesRoot = abs
	}

	sock := strings.TrimSpace(getenv("ALCOVE_DOCKER_SOCKET"))
	if sock == "" {
		sock = detectDockerSocket(getenv)
	}

	demo := strings.EqualFold(strings.TrimSpace(getenv("ALCOVE_DEMO")), "1") ||
		strings.EqualFold(strings.TrimSpace(getenv("ALCOVE_DEMO")), "true")

	termEnv := strings.TrimSpace(getenv("ALCOVE_ENABLE_TERMINAL"))
	enableTerminal := true
	if strings.EqualFold(termEnv, "0") || strings.EqualFold(termEnv, "false") {
		enableTerminal = false
	}

	forwardAuth := strings.EqualFold(strings.TrimSpace(getenv("ALCOVE_FORWARD_AUTH")), "1") ||
		strings.EqualFold(strings.TrimSpace(getenv("ALCOVE_FORWARD_AUTH")), "true")

	cookieDomain, err := parseCookieDomain(getenv("ALCOVE_COOKIE_DOMAIN"))
	if err != nil {
		return Config{}, err
	}
	trustedProxies, err := parseTrustedProxies(getenv("ALCOVE_TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}

	backrestURL := strings.TrimRight(strings.TrimSpace(getenv("ALCOVE_BACKREST_URL")), "/")
	trivyDir := strings.TrimSpace(getenv("ALCOVE_TRIVY_DIR"))
	if trivyDir == "" {
		trivyDir = filepath.Join(dataDir, "security", "trivy")
	}
	trivyDir = filepath.Clean(trivyDir)
	trivyBin := strings.TrimSpace(getenv("ALCOVE_TRIVY_BIN"))
	resticBin := strings.TrimSpace(getenv("ALCOVE_RESTIC_BIN"))
	if resticBin == "" {
		resticBin = "restic"
	}

	return Config{
		Listen:         listen,
		DataDir:        dataDir,
		StacksDir:      stacksDir,
		FilesRoot:      filesRoot,
		DockerSocket:   sock,
		EnableTerminal: enableTerminal && !demo,
		ForwardAuth:    forwardAuth,
		CookieDomain:   cookieDomain,
		DemoMode:       demo,
		TrustedProxies: trustedProxies,
		BackrestURL:    backrestURL,
		TrivyDir:       trivyDir,
		TrivyBin:       trivyBin,
		ResticBin:      resticBin,
	}, nil
}

// parseCookieDomain validates an optional parent-domain cookie scope such as
// .example.com so one Alcove login can also authorize proxy subdomains.
func parseCookieDomain(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", nil
	}
	s = strings.TrimPrefix(s, ".")
	if len(s) < 3 || len(s) > 253 || !strings.Contains(s, ".") || strings.HasPrefix(s, "-") || strings.HasSuffix(s, "-") || strings.Contains(s, "..") {
		return "", fmt.Errorf("geçersiz ALCOVE_COOKIE_DOMAIN %q", raw)
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '.' && r != '-' {
			return "", fmt.Errorf("geçersiz ALCOVE_COOKIE_DOMAIN %q", raw)
		}
	}
	return "." + s, nil
}

// parseTrustedProxies accepts comma-separated IPs or CIDRs. Direct loopback
// peers are trusted by default; Docker/LAN proxy networks must be explicit.
func parseTrustedProxies(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "127.0.0.0/8,::1/128"
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "/") {
			_, network, err := net.ParseCIDR(part)
			if err != nil {
				return nil, fmt.Errorf("geçersiz ALCOVE_TRUSTED_PROXIES girişi %q: %w", part, err)
			}
			out = append(out, network.String())
			continue
		}
		ip := net.ParseIP(part)
		if ip == nil {
			return nil, fmt.Errorf("geçersiz ALCOVE_TRUSTED_PROXIES girişi %q", part)
		}
		bits := 128
		if v4 := ip.To4(); v4 != nil {
			ip, bits = v4, 32
		}
		mask := net.CIDRMask(bits, bits)
		out = append(out, (&net.IPNet{IP: ip.Mask(mask), Mask: mask}).String())
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("ALCOVE_TRUSTED_PROXIES en az bir adres içermeli")
	}
	return out, nil
}

// detectDockerSocket checks Docker and Podman sockets automatically.
func detectDockerSocket(getenv func(string) string) string {
	candidates := []string{
		"/var/run/docker.sock",
		"/run/docker.sock",
		"/run/podman/podman.sock",
	}
	if xdg := strings.TrimSpace(getenv("XDG_RUNTIME_DIR")); xdg != "" {
		candidates = append(candidates, filepath.Join(xdg, "podman", "podman.sock"))
		candidates = append(candidates, filepath.Join(xdg, "docker.sock"))
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && info.Mode()&os.ModeSocket != 0 {
			return p
		}
	}
	return "/var/run/docker.sock"
}
