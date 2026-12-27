package cloud

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	remoteNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{1,31}$`)
	hostCharRe   = regexp.MustCompile(`^[a-zA-Z0-9._:\[\]-]+$`)
)

// Status describes the local rclone installation and Alcove config location.
type Status struct {
	Available     bool   `json:"available"`
	Version       string `json:"version"`
	Binary        string `json:"binary"`
	ConfigPath    string `json:"config_path"`
	Managed       bool   `json:"managed"`
	SupportedArch bool   `json:"supported_arch"`
}

// Remote represents a configured rclone remote from Alcove or system config.
type Remote struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Source string `json:"source"` // "alcove" | "system"
}

// Entry represents a file or directory on a remote cloud storage backend.
type Entry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	IsDir   bool   `json:"is_dir"`
	ModTime int64  `json:"mod_time"`
	Kind    string `json:"kind"` // dir | image | text | video | audio | archive | file
}

// AddRemoteRequest describes parameters used to create a new Alcove-managed rclone remote.
type AddRemoteRequest struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	URL          string `json:"url"`
	Vendor       string `json:"vendor"`
	Host         string `json:"host"`
	Port         string `json:"port"`
	User         string `json:"user"`
	Pass         string `json:"pass"`
	AccessKey    string `json:"access_key"`
	SecretKey    string `json:"secret_key"`
	Endpoint     string `json:"endpoint"`
	Region       string `json:"region"`
	Token        string `json:"token"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RenameTo     string `json:"rename_to"`
}

// Manager provides a FUSE-less rclone wrapper with zero external Go dependencies.
type Manager struct {
	dataDir      string
	configPath   string
	systemConfig string // optional override for tests; empty uses rclone default

	mu        sync.RWMutex
	bin       string
	managed   bool
	installMu sync.Mutex
	confMu    sync.Mutex

	oauthMu      sync.Mutex
	oauthSession *oauthSession
}

func NewManager(dataDir string) *Manager {
	m := &Manager{
		dataDir:    dataDir,
		configPath: filepath.Join(dataDir, "rclone.conf"),
	}
	m.refreshBinary()
	return m
}

func (m *Manager) managedBinPath() string {
	if strings.TrimSpace(m.dataDir) == "" {
		return ""
	}
	return filepath.Join(m.dataDir, "bin", "rclone")
}

func isExecutableFile(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() {
		return false
	}
	return fi.Mode().Perm()&0o111 != 0
}

func detectBinary(managedPath string) (bin string, managed bool) {
	if managedPath != "" && isExecutableFile(managedPath) {
		return managedPath, true
	}
	if p, err := exec.LookPath("rclone"); err == nil {
		return p, false
	}
	return "", false
}

func (m *Manager) refreshBinary() {
	bin, managed := detectBinary(m.managedBinPath())
	m.mu.Lock()
	m.bin = bin
	m.managed = managed
	m.mu.Unlock()
}

func (m *Manager) findBinInfo() (string, bool) {
	if mp := m.managedBinPath(); mp != "" && isExecutableFile(mp) {
		return mp, true
	}
	m.mu.RLock()
	bin := m.bin
	managed := m.managed
	m.mu.RUnlock()
	if bin != "" {
		if !managed || isExecutableFile(bin) {
			return bin, managed
		}
	}
	if p, err := exec.LookPath("rclone"); err == nil {
		return p, false
	}
	return "", false
}

func (m *Manager) findBin() string {
	bin, _ := m.findBinInfo()
	return bin
}

func (m *Manager) Status() Status {
	bin, managed := m.findBinInfo()
	_, archErr := rcloneDownloadURL(runtime.GOOS, runtime.GOARCH)
	st := Status{
		Available:     bin != "",
		Binary:        bin,
		ConfigPath:    m.configPath,
		Managed:       managed,
		SupportedArch: archErr == nil,
	}
	if bin == "" {
		return st
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").Output()
	if err == nil {
		if line := strings.TrimSpace(firstLine(string(out))); line != "" {
			st.Version = line
		}
	}
	return st
}

func firstLine(s string) string {
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		return s[:idx]
	}
	return s
}

func validRemoteName(name string) bool {
	return remoteNameRe.MatchString(name)
}

// ValidRemoteName reports whether name is a safe rclone remote identifier.
func ValidRemoteName(name string) bool {
	return validRemoteName(name)
}

func cleanCloudPath(subPath string) (string, error) {
	if strings.ContainsRune(subPath, 0) {
		return "", errors.New("geçersiz bulut yolu: null karakter yasak")
	}
	norm := strings.ReplaceAll(strings.TrimSpace(subPath), "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", errors.New("geçersiz bulut yolu: üst dizin referansı yasak")
		}
	}
	norm = strings.TrimLeft(norm, "/")
	if norm == "" {
		return "", nil
	}
	cleaned := path.Clean(norm)
	if cleaned == "." || cleaned == "/" {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", errors.New("geçersiz bulut yolu: üst dizin referansı yasak")
	}
	return strings.Trim(cleaned, "/"), nil
}

// CleanPath validates and normalizes a remote sub-path, rejecting traversal.
func CleanPath(subPath string) (string, error) {
	return cleanCloudPath(subPath)
}

func hasControlChars(s string) bool {
	return strings.ContainsAny(s, "\x00\r\n")
}

func validatePort(raw, defaultPort string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return defaultPort, nil
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", errors.New("port 1–65535 arasında olmalı")
	}
	return strconv.Itoa(n), nil
}

func validateHost(raw string) (string, error) {
	h := strings.TrimSpace(raw)
	if h == "" {
		return "", errors.New("sunucu adresi (host) zorunlu")
	}
	if strings.HasPrefix(h, "-") || hasControlChars(h) || !hostCharRe.MatchString(h) {
		return "", errors.New("geçersiz sunucu adresi (host)")
	}
	return h, nil
}

func validateHTTPURL(raw string, required bool) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		if required {
			return "", errors.New("URL zorunlu")
		}
		return "", nil
	}
	if hasControlChars(u) || strings.HasPrefix(u, "-") {
		return "", errors.New("geçersiz URL")
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("URL http:// veya https:// ile başlamalı")
	}
	return u, nil
}

const oneDriveGraphDriveURL = "https://graph.microsoft.com/v1.0/me/drive"

func fetchOneDriveDriveInfo(ctx context.Context, token, endpoint string) (string, string, error) {
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal([]byte(token), &tok); err != nil || strings.TrimSpace(tok.AccessToken) == "" {
		return "", "", errors.New("OneDrive token erişim anahtarı eksik")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(tok.AccessToken))
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("istek başarısız: Microsoft Graph HTTP %d", resp.StatusCode)
	}
	var info struct {
		ID        string `json:"id"`
		DriveType string `json:"driveType"`
	}
	if err := json.Unmarshal(body, &info); err != nil {
		return "", "", errors.New("OneDrive sürücü yanıtı okunamadı")
	}
	if !validDriveValue(info.ID) || !validDriveValue(info.DriveType) {
		return "", "", errors.New("OneDrive sürücü kimliği veya türü eksik")
	}
	return info.ID, info.DriveType, nil
}

func validDriveValue(v string) bool {
	v = strings.TrimSpace(v)
	return v != "" && len(v) <= 128 && !hasControlChars(v)
}

func buildCreateArgs(req AddRemoteRequest) ([]string, error) {
	name := strings.TrimSpace(req.Name)
	if !validRemoteName(name) {
		return nil, errors.New("uzak adı 2–32 karakter olmalı ve harf/rakamla başlayıp yalnızca harf, rakam, - veya _ içermeli")
	}
	typ := strings.ToLower(strings.TrimSpace(req.Type))
	for _, field := range []string{req.Vendor, req.User, req.Pass, req.AccessKey, req.SecretKey, req.Region, req.ClientID, req.ClientSecret} {
		if hasControlChars(field) {
			return nil, errors.New("alanlarda geçersiz kontrol karakteri var")
		}
	}

	args := []string{"config", "create", name, typ}

	switch typ {
	case "webdav":
		u, err := validateHTTPURL(req.URL, true)
		if err != nil {
			return nil, err
		}
		vendor := strings.TrimSpace(req.Vendor)
		if vendor == "" {
			vendor = "other"
		}
		args = append(args, "url="+u, "vendor="+vendor)
		if u := strings.TrimSpace(req.User); u != "" {
			args = append(args, "user="+u)
		}
		if req.Pass != "" {
			args = append(args, "pass="+req.Pass)
		}

	case "s3":
		provider := strings.TrimSpace(req.Vendor)
		if provider == "" {
			provider = "Other"
		}
		endpoint, err := validateHTTPURL(req.Endpoint, false)
		if err != nil {
			return nil, fmt.Errorf("endpoint: %w", err)
		}
		args = append(args, "provider="+provider)
		if ak := strings.TrimSpace(req.AccessKey); ak != "" {
			args = append(args, "access_key_id="+ak)
		}
		if sk := req.SecretKey; sk != "" {
			args = append(args, "secret_access_key="+sk)
		}
		if endpoint != "" {
			args = append(args, "endpoint="+endpoint)
		}
		if rg := strings.TrimSpace(req.Region); rg != "" {
			args = append(args, "region="+rg)
		}

	case "sftp":
		host, err := validateHost(req.Host)
		if err != nil {
			return nil, err
		}
		port, err := validatePort(req.Port, "22")
		if err != nil {
			return nil, err
		}
		args = append(args, "host="+host, "port="+port)
		if u := strings.TrimSpace(req.User); u != "" {
			args = append(args, "user="+u)
		}
		if req.Pass != "" {
			args = append(args, "pass="+req.Pass)
		}

	case "smb":
		host, err := validateHost(req.Host)
		if err != nil {
			return nil, err
		}
		port, err := validatePort(req.Port, "445")
		if err != nil {
			return nil, err
		}
		args = append(args, "host="+host, "port="+port)
		if u := strings.TrimSpace(req.User); u != "" {
			args = append(args, "user="+u)
		}
		if req.Pass != "" {
			args = append(args, "pass="+req.Pass)
		}

	case "drive", "onedrive", "dropbox", "pcloud", "yandex":
		tok := strings.TrimSpace(req.Token)
		if tok == "" {
			return nil, errors.New("OAuth JSON token zorunlu (rclone authorize çıktısı)")
		}
		if strings.ContainsRune(tok, 0) || !strings.HasPrefix(tok, "{") || !json.Valid([]byte(tok)) {
			return nil, errors.New("token geçerli bir JSON nesnesi olmalı")
		}
		var compacted bytes.Buffer
		if err := json.Compact(&compacted, []byte(tok)); err != nil {
			return nil, errors.New("token geçerli bir JSON nesnesi olmalı")
		}
		args = append(args, "token="+compacted.String())
		if strings.TrimSpace(req.ClientID) != "" || strings.TrimSpace(req.ClientSecret) != "" {
			cid := strings.TrimSpace(req.ClientID)
			csec := strings.TrimSpace(req.ClientSecret)
			if cid == "" || csec == "" {
				return nil, errors.New("client ID ve Client Secret birlikte gerekli")
			}
			args = append(args, "client_id="+cid, "client_secret="+csec)
		}

	case "mega":
		user := strings.TrimSpace(req.User)
		if user == "" || req.Pass == "" {
			return nil, errors.New("MEGA için kullanıcı adı (e-posta) ve parola zorunlu")
		}
		args = append(args, "user="+user, "pass="+req.Pass)

	default:
		return nil, fmt.Errorf("desteklenmeyen bulut türü: %s", typ)
	}

	return args, nil
}

func configArgs(cfgPath string) []string {
	if cfgPath == "" {
		return nil
	}
	return []string{"--config", cfgPath}
}

func parseListRemotesOutput(out []byte, source string) []Remote {
	var items []Remote
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		name, typ, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		typ = strings.TrimSpace(typ)
		if !validRemoteName(name) {
			continue
		}
		items = append(items, Remote{
			Name:   name,
			Type:   typ,
			Source: source,
		})
	}
	return items
}

func (m *Manager) listRemotesFrom(ctx context.Context, bin, cfgPath, source string) []Remote {
	args := append(configArgs(cfgPath), "listremotes", "--long")
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseListRemotesOutput(out, source)
}

// ListRemotes returns remotes from Alcove's rclone.conf merged with system rclone remotes.
// Alcove remotes take precedence on name collision. Returns an empty slice when rclone is missing.
func (m *Manager) ListRemotes(ctx context.Context) ([]Remote, error) {
	bin := m.findBin()
	if bin == "" {
		return []Remote{}, nil
	}
	seen := make(map[string]bool)
	result := []Remote{}

	if _, err := os.Stat(m.configPath); err == nil {
		for _, r := range m.listRemotesFrom(ctx, bin, m.configPath, "alcove") {
			if !seen[r.Name] {
				seen[r.Name] = true
				result = append(result, r)
			}
		}
	}

	sysCfg := m.systemConfig
	if sysCfg == "" || filepath.Clean(sysCfg) != filepath.Clean(m.configPath) {
		for _, r := range m.listRemotesFrom(ctx, bin, sysCfg, "system") {
			if !seen[r.Name] {
				seen[r.Name] = true
				result = append(result, r)
			}
		}
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Source != result[j].Source {
			return result[i].Source == "alcove"
		}
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})
	return result, nil
}

func (m *Manager) resolveRemote(ctx context.Context, name string) (cfgPath, source string, err error) {
	if !validRemoteName(name) {
		return "", "", errors.New("geçersiz uzak depolama adı")
	}
	remotes, err := m.ListRemotes(ctx)
	if err != nil {
		return "", "", err
	}
	for _, r := range remotes {
		if r.Name == name {
			if r.Source == "alcove" {
				return m.configPath, "alcove", nil
			}
			return m.systemConfig, "system", nil
		}
	}
	return "", "", fmt.Errorf("uzak depolama bulunamadı: %s", name)
}

func (m *Manager) ensureConfigFile() error {
	if err := os.MkdirAll(m.dataDir, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(m.configPath); errors.Is(err, os.ErrNotExist) {
		f, cerr := os.OpenFile(m.configPath, os.O_CREATE|os.O_WRONLY, 0o600)
		if cerr != nil {
			return cerr
		}
		return f.Close()
	}
	return os.Chmod(m.configPath, 0o600)
}

func formatCmdErr(prefix string, stderr []byte, err error) error {
	msg := strings.TrimSpace(string(stderr))
	if msg != "" {
		return fmt.Errorf("%s: %s", prefix, firstLine(msg))
	}
	return fmt.Errorf("%s: %w", prefix, err)
}

// AddRemote creates a new Alcove-managed rclone remote without invoking a shell.
func (m *Manager) AddRemote(ctx context.Context, req AddRemoteRequest) (Remote, error) {
	bin := m.findBin()
	if bin == "" {
		return Remote{}, errors.New("rclone kurulu değil")
	}
	createArgs, err := buildCreateArgs(req)
	if err != nil {
		return Remote{}, err
	}
	if strings.EqualFold(strings.TrimSpace(req.Type), "onedrive") {
		driveID, driveType, err := fetchOneDriveDriveInfo(ctx, req.Token, oneDriveGraphDriveURL)
		if err != nil {
			return Remote{}, fmt.Errorf("OneDrive sürücü bilgisi alınamadı: %w", err)
		}
		createArgs = append(createArgs, "drive_id="+driveID, "drive_type="+driveType)
	}
	m.confMu.Lock()
	defer m.confMu.Unlock()
	if err := m.ensureConfigFile(); err != nil {
		return Remote{}, err
	}
	// Write the remote straight into the rclone config (0600). Secrets are
	// obscured via stdin, so no credential ever appears in process arguments.
	typ := strings.ToLower(strings.TrimSpace(req.Type))
	if len(createArgs) > 3 && createArgs[3] != "" {
		typ = createArgs[3]
	}
	pairs := append([][2]string{{"type", typ}}, splitPairArgs(createArgs[4:])...)
	if err := updateRemoteSection(ctx, bin, m.configPath, strings.TrimSpace(req.Name), pairs, true); err != nil {
		return Remote{}, fmt.Errorf("bulut hesabı eklenemedi: %w", err)
	}
	return Remote{
		Name:   strings.TrimSpace(req.Name),
		Type:   strings.ToLower(strings.TrimSpace(req.Type)),
		Source: "alcove",
	}, nil
}

// RemoteDetail is the safe, non-secret view of a Alcove cloud remote used by the edit dialog.
type RemoteDetail struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Source    string `json:"source"`
	URL       string `json:"url,omitempty"`
	Vendor    string `json:"vendor,omitempty"`
	Host      string `json:"host,omitempty"`
	Port      string `json:"port,omitempty"`
	User      string `json:"user,omitempty"`
	AccessKey string `json:"access_key,omitempty"`
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
}

func (m *Manager) configValues(ctx context.Context, cfgPath, name string) (map[string]string, error) {
	bin := m.findBin()
	if bin == "" {
		return nil, errors.New("rclone kurulu değil")
	}
	args := append(configArgs(cfgPath), "config", "dump")
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return nil, formatCmdErr("rclone yapılandırması okunamadı", nil, err)
	}
	var all map[string]map[string]string
	if err := json.Unmarshal(out, &all); err != nil {
		return nil, errors.New("rclone yapılandırması ayrıştırılamadı")
	}
	vals, ok := all[name]
	if !ok {
		return nil, fmt.Errorf("uzak depolama bulunamadı: %s", name)
	}
	return vals, nil
}

// GetRemote returns editable fields of a Alcove remote without exposing secrets.
func (m *Manager) GetRemote(ctx context.Context, name string) (RemoteDetail, error) {
	_, source, err := m.resolveRemote(ctx, name)
	if err != nil {
		return RemoteDetail{}, err
	}
	if source != "alcove" {
		return RemoteDetail{}, errors.New("sistem rclone uzakları Alcove üzerinden düzenlenemez")
	}
	vals, err := m.configValues(ctx, m.configPath, name)
	if err != nil {
		return RemoteDetail{}, err
	}
	d := RemoteDetail{Name: name, Source: source, Type: vals["type"], URL: vals["url"], Vendor: vals["vendor"], Host: vals["host"], Port: vals["port"], User: vals["user"], AccessKey: vals["access_key_id"], Endpoint: vals["endpoint"], Region: vals["region"]}
	if d.Vendor == "" {
		d.Vendor = vals["provider"]
	}
	return d, nil
}

func buildUpdateArgs(typ string, req AddRemoteRequest, vals map[string]string) ([]string, error) {
	typ = strings.ToLower(strings.TrimSpace(typ))
	var pairs []string
	add := func(k, v string) { pairs = append(pairs, k, v) }
	switch typ {
	case "webdav":
		u := strings.TrimSpace(req.URL)
		if u == "" {
			u = vals["url"]
		}
		u, err := validateHTTPURL(u, true)
		if err != nil {
			return nil, err
		}
		vendor := strings.TrimSpace(req.Vendor)
		if vendor == "" {
			vendor = vals["vendor"]
		}
		if vendor == "" {
			vendor = "other"
		}
		add("url", u)
		add("vendor", vendor)
		if user := strings.TrimSpace(req.User); user != "" {
			add("user", user)
		} else if e := vals["user"]; e != "" {
			add("user", e)
		}
		if req.Pass != "" {
			add("pass", req.Pass)
		}
	case "s3":
		provider := strings.TrimSpace(req.Vendor)
		if provider == "" {
			provider = vals["provider"]
		}
		if provider == "" {
			provider = "Other"
		}
		add("provider", provider)
		if ak := strings.TrimSpace(req.AccessKey); ak != "" {
			add("access_key_id", ak)
		}
		if req.SecretKey != "" {
			add("secret_access_key", req.SecretKey)
		}
		endpoint := strings.TrimSpace(req.Endpoint)
		if endpoint == "" {
			endpoint = vals["endpoint"]
		}
		endpoint, err := validateHTTPURL(endpoint, false)
		if err != nil {
			return nil, fmt.Errorf("endpoint: %w", err)
		}
		if endpoint != "" {
			add("endpoint", endpoint)
		}
		if rg := strings.TrimSpace(req.Region); rg != "" {
			add("region", rg)
		}
	case "sftp", "smb":
		host := strings.TrimSpace(req.Host)
		if host == "" {
			host = vals["host"]
		}
		host, err := validateHost(host)
		if err != nil {
			return nil, err
		}
		defaultPort := map[string]string{"sftp": "22", "smb": "445"}[typ]
		rawPort := strings.TrimSpace(req.Port)
		if rawPort == "" {
			rawPort = strings.TrimSpace(vals["port"])
		}
		port, err := validatePort(rawPort, defaultPort)
		if err != nil {
			return nil, err
		}
		add("host", host)
		add("port", port)
		if user := strings.TrimSpace(req.User); user != "" {
			add("user", user)
		} else if e := vals["user"]; e != "" {
			add("user", e)
		}
		if req.Pass != "" {
			add("pass", req.Pass)
		}
	case "mega":
		user := strings.TrimSpace(req.User)
		if user == "" {
			user = vals["user"]
		}
		if user == "" {
			return nil, errors.New("MEGA için kullanıcı adı zorunlu")
		}
		add("user", user)
		if req.Pass != "" {
			add("pass", req.Pass)
		}
	default:
		return nil, errors.New("bu bulut bağlantısı düzenlenemez; kaldırıp yeniden bağlayın")
	}
	return pairs, nil
}

// UpdateRemote updates an existing Alcove-managed rclone remote in place.
func (m *Manager) UpdateRemote(ctx context.Context, name string, req AddRemoteRequest) (Remote, error) {
	bin := m.findBin()
	if bin == "" {
		return Remote{}, errors.New("rclone kurulu değil")
	}
	m.confMu.Lock()
	defer m.confMu.Unlock()
	_, source, err := m.resolveRemote(ctx, name)
	if err != nil {
		return Remote{}, err
	}
	if source != "alcove" {
		return Remote{}, errors.New("sistem rclone uzakları Alcove üzerinden düzenlenemez")
	}
	vals, err := m.configValues(ctx, m.configPath, name)
	if err != nil {
		return Remote{}, err
	}
	typ := vals["type"]
	if typ == "" {
		typ = strings.ToLower(strings.TrimSpace(req.Type))
	}
	for _, field := range []string{req.Vendor, req.User, req.Pass, req.AccessKey, req.SecretKey, req.Region} {
		if hasControlChars(field) {
			return Remote{}, errors.New("alanlarda geçersiz kontrol karakteri var")
		}
	}
	pairs, err := buildUpdateArgs(typ, req, vals)
	if err != nil {
		return Remote{}, err
	}
	if err := updateRemoteSection(ctx, bin, m.configPath, name, splitPairArgs(pairs), false); err != nil {
		return Remote{}, fmt.Errorf("bulut bağlantısı güncellenemedi: %w", err)
	}
	return Remote{Name: name, Type: typ, Source: "alcove"}, nil
}

// RenameRemote renames a remote section in its owning rclone config (Alcove or system).
func (m *Manager) RenameRemote(ctx context.Context, name, newName string) (Remote, error) {
	bin := m.findBin()
	if bin == "" {
		return Remote{}, errors.New("rclone kurulu değil")
	}
	m.confMu.Lock()
	defer m.confMu.Unlock()
	_, source, err := m.resolveRemote(ctx, name)
	if err != nil {
		return Remote{}, err
	}
	newName = strings.TrimSpace(newName)
	if !validRemoteName(newName) {
		return Remote{}, errors.New("geçersiz yeni bağlantı adı (2-32 karakter: harf, rakam, - ve _)")
	}
	if newName == name {
		return Remote{Name: name, Source: source}, nil
	}
	remotes, err := m.ListRemotes(ctx)
	if err != nil {
		return Remote{}, err
	}
	for _, r := range remotes {
		if strings.EqualFold(r.Name, newName) {
			return Remote{}, fmt.Errorf("bu adla bir bağlantı zaten var: %s", newName)
		}
	}
	cfgPath := m.configPath
	if source == "system" {
		cfgPath = m.findSystemConfigPath(ctx, bin)
		if cfgPath == "" {
			return Remote{}, errors.New("sistem rclone yapılandırması bulunamadı")
		}
	}
	if cfgPath == "" {
		return Remote{}, errors.New("rclone yapılandırma yolu bulunamadı")
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return Remote{}, err
	}
	lines := strings.Split(string(raw), "\n")
	found := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) > 2 && trimmed[0] == '[' && trimmed[len(trimmed)-1] == ']' && strings.TrimSpace(trimmed[1:len(trimmed)-1]) == name {
			lead := line[:len(line)-len(strings.TrimLeft(line, " 	"))]
			trail := ""
			if strings.HasSuffix(line, "\r") {
				trail = "\r"
			}
			lines[i] = lead + "[" + newName + "]" + trail
			found = true
			break
		}
	}
	if !found {
		return Remote{}, fmt.Errorf("rclone yapılandırmasında bölüm bulunamadı: %s", name)
	}
	tmp, err := os.CreateTemp(filepath.Dir(cfgPath), ".rclone-rename-*")
	if err != nil {
		return Remote{}, err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return Remote{}, err
	}
	if _, err := tmp.WriteString(strings.Join(lines, "\n")); err != nil {
		_ = tmp.Close()
		return Remote{}, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return Remote{}, err
	}
	if err := tmp.Close(); err != nil {
		return Remote{}, err
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		return Remote{}, err
	}
	_ = os.Chmod(cfgPath, 0o600)
	return Remote{Name: newName, Source: source}, nil
}

// DeleteRemote deletes a remote from its owning rclone config (Alcove or system).
func (m *Manager) DeleteRemote(ctx context.Context, name string) error {
	bin := m.findBin()
	if bin == "" {
		return errors.New("rclone kurulu değil")
	}
	m.confMu.Lock()
	defer m.confMu.Unlock()
	_, source, err := m.resolveRemote(ctx, name)
	if err != nil {
		return err
	}
	cfgPath := m.configPath
	if source == "system" {
		cfgPath = m.findSystemConfigPath(ctx, bin)
		if cfgPath == "" {
			return errors.New("sistem rclone yapılandırması bulunamadı")
		}
	}
	args := append(configArgs(cfgPath), "config", "delete", name)
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return formatCmdErr("uzak depolama silinemedi", stderr.Bytes(), err)
	}
	_ = os.Chmod(cfgPath, 0o600)
	return nil
}

func remoteSpec(remote, cleanedPath string) string {
	if cleanedPath == "" {
		return remote + ":"
	}
	return remote + ":" + cleanedPath
}

type lsjsonItem struct {
	Name    string `json:"Name"`
	Path    string `json:"Path"`
	Size    int64  `json:"Size"`
	IsDir   bool   `json:"IsDir"`
	ModTime string `json:"ModTime"`
}

func classifyKind(isDir bool, name string) string {
	if isDir {
		return "dir"
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".avif":
		return "image"
	case ".txt", ".md", ".yml", ".yaml", ".json", ".toml", ".ini", ".conf", ".env", ".sh", ".go", ".py", ".js", ".ts", ".css", ".html", ".xml", ".log", ".csv", ".sql":
		return "text"
	case ".mp4", ".mkv", ".webm", ".avi", ".mov":
		return "video"
	case ".mp3", ".flac", ".wav", ".ogg", ".m4a":
		return "audio"
	case ".zip", ".tar", ".gz", ".xz", ".7z", ".rar", ".zst":
		return "archive"
	default:
		return "file"
	}
}

func parseModTime(raw string) int64 {
	if raw == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.Unix()
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.Unix()
	}
	return 0
}

// List returns directory entries at remote:subPath via `rclone lsjson --no-mimetype`.
func (m *Manager) List(ctx context.Context, remote, subPath string) ([]Entry, error) {
	bin := m.findBin()
	if bin == "" {
		return nil, errors.New("rclone kurulu değil")
	}
	cleaned, err := cleanCloudPath(subPath)
	if err != nil {
		return nil, err
	}
	cfgPath, _, err := m.resolveRemote(ctx, remote)
	if err != nil {
		return nil, err
	}
	args := append(configArgs(cfgPath), "lsjson", "--no-mimetype", remoteSpec(remote, cleaned))
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, formatCmdErr("bulut dizini okunamadı", stderr.Bytes(), err)
	}

	var raw []lsjsonItem
	if len(bytes.TrimSpace(stdout.Bytes())) > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
			return nil, fmt.Errorf("rclone yanıtı ayrıştırılamadı: %w", err)
		}
	}
	entries := make([]Entry, 0, len(raw))
	for _, it := range raw {
		name := it.Name
		if name == "" {
			name = path.Base(it.Path)
		}
		itemPath := name
		if cleaned != "" {
			itemPath = cleaned + "/" + name
		}
		size := it.Size
		if size < 0 {
			size = 0
		}
		entries = append(entries, Entry{
			Name:    name,
			Path:    itemPath,
			Size:    size,
			IsDir:   it.IsDir,
			ModTime: parseModTime(it.ModTime),
			Kind:    classifyKind(it.IsDir, name),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries, nil
}

// Stat returns metadata for one remote path via `rclone lsjson --stat`.
func (m *Manager) Stat(ctx context.Context, remote, subPath string) (Entry, error) {
	bin := m.findBin()
	if bin == "" {
		return Entry{}, errors.New("rclone kurulu değil")
	}
	cleaned, err := cleanCloudPath(subPath)
	if err != nil {
		return Entry{}, err
	}
	if cleaned == "" {
		return Entry{}, errors.New("bulut yolu zorunlu")
	}
	cfgPath, _, err := m.resolveRemote(ctx, remote)
	if err != nil {
		return Entry{}, err
	}
	args := append(configArgs(cfgPath), "lsjson", "--no-mimetype", "--stat", remoteSpec(remote, cleaned))
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return Entry{}, formatCmdErr("bulut öğesi okunamadı", stderr.Bytes(), err)
	}
	var it lsjsonItem
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &it); err != nil {
		return Entry{}, fmt.Errorf("rclone yanıtı ayrıştırılamadı: %w", err)
	}
	name := it.Name
	if name == "" {
		name = path.Base(cleaned)
	}
	size := it.Size
	if size < 0 {
		size = 0
	}
	return Entry{
		Name:    name,
		Path:    cleaned,
		Size:    size,
		IsDir:   it.IsDir,
		ModTime: parseModTime(it.ModTime),
		Kind:    classifyKind(it.IsDir, name),
	}, nil
}

// StreamFile streams remote:subPath directly to w using `rclone cat`.
func (m *Manager) StreamFile(ctx context.Context, w io.Writer, remote, subPath string) error {
	bin := m.findBin()
	if bin == "" {
		return errors.New("rclone kurulu değil")
	}
	cleaned, err := cleanCloudPath(subPath)
	if err != nil || cleaned == "" {
		if err != nil {
			return err
		}
		return errors.New("dosya yolu zorunlu")
	}
	cfgPath, _, err := m.resolveRemote(ctx, remote)
	if err != nil {
		return err
	}
	args := append(configArgs(cfgPath), "cat", remoteSpec(remote, cleaned))
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = w
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return formatCmdErr("bulut dosyası okunamadı", stderr.Bytes(), err)
	}
	return nil
}

// UploadFile streams r directly into remote:subDir/filename via `rclone rcat` (no temp file).
func (m *Manager) UploadFile(ctx context.Context, remote, subDir, filename string, r io.Reader) error {
	bin := m.findBin()
	if bin == "" {
		return errors.New("rclone kurulu değil")
	}
	cleanedDir, err := cleanCloudPath(subDir)
	if err != nil {
		return err
	}
	base := path.Base(strings.ReplaceAll(strings.TrimSpace(filename), "\\", "/"))
	if base == "" || base == "." || base == ".." || base == "/" || strings.ContainsRune(base, 0) {
		return errors.New("geçersiz dosya adı")
	}
	target := base
	if cleanedDir != "" {
		target = cleanedDir + "/" + base
	}
	cfgPath, _, err := m.resolveRemote(ctx, remote)
	if err != nil {
		return err
	}
	args := append(configArgs(cfgPath), "rcat", remoteSpec(remote, target))
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = r
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return formatCmdErr("bulut dosyası yüklenemedi", stderr.Bytes(), err)
	}
	return nil
}

// Exists reports whether subPath already exists on the remote via `rclone lsjson --stat`.
// Only rclone's directory/object-not-found exit codes (3/4) mean absence.
func (m *Manager) Exists(ctx context.Context, remote, subPath string) (bool, error) {
	bin := m.findBin()
	if bin == "" {
		return false, errors.New("rclone kurulu değil")
	}
	cleaned, err := cleanCloudPath(subPath)
	if err != nil {
		return false, err
	}
	if cleaned == "" {
		return false, errors.New("bulut yolu zorunlu")
	}
	cfgPath, _, err := m.resolveRemote(ctx, remote)
	if err != nil {
		return false, err
	}
	args := append(configArgs(cfgPath), "lsjson", remoteSpec(remote, cleaned), "--stat")
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && (ee.ExitCode() == 3 || ee.ExitCode() == 4) {
			return false, nil
		}
		return false, formatCmdErr("bulut dosyası sorgulanamadı", stderr.Bytes(), err)
	}
	return true, nil
}

// Mkdir creates a directory at remote:subPath via `rclone mkdir`.
func (m *Manager) Mkdir(ctx context.Context, remote, subPath string) error {
	bin := m.findBin()
	if bin == "" {
		return errors.New("rclone kurulu değil")
	}
	cleaned, err := cleanCloudPath(subPath)
	if err != nil || cleaned == "" {
		if err != nil {
			return err
		}
		return errors.New("klasör yolu zorunlu")
	}
	cfgPath, _, err := m.resolveRemote(ctx, remote)
	if err != nil {
		return err
	}
	args := append(configArgs(cfgPath), "mkdir", remoteSpec(remote, cleaned))
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return formatCmdErr("bulut klasörü oluşturulamadı", stderr.Bytes(), err)
	}
	return nil
}

// Delete removes a file (`deletefile`) or directory (`purge`) at remote:subPath.
func (m *Manager) Delete(ctx context.Context, remote, subPath string, isDir bool) error {
	bin := m.findBin()
	if bin == "" {
		return errors.New("rclone kurulu değil")
	}
	cleaned, err := cleanCloudPath(subPath)
	if err != nil || cleaned == "" {
		if err != nil {
			return err
		}
		return errors.New("kök bulut dizini silinemez")
	}
	cfgPath, _, err := m.resolveRemote(ctx, remote)
	if err != nil {
		return err
	}
	subcmd := "deletefile"
	if isDir {
		subcmd = "purge"
	}
	args := append(configArgs(cfgPath), subcmd, remoteSpec(remote, cleaned))
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return formatCmdErr("bulut öğesi silinemedi", stderr.Bytes(), err)
	}
	return nil
}

func splitRemoteSpec(spec string) (remote, rest string, isRemote bool, err error) {
	if strings.ContainsRune(spec, 0) {
		return "", "", false, errors.New("geçersiz aktarım yolu")
	}
	if strings.HasPrefix(spec, "/") {
		return "", spec, false, nil
	}
	colon := strings.IndexByte(spec, ':')
	if colon <= 0 {
		return "", spec, false, nil
	}
	slash := strings.IndexByte(spec, '/')
	if slash >= 0 && slash < colon {
		return "", spec, false, nil
	}
	r := spec[:colon]
	if !validRemoteName(r) {
		return "", "", false, fmt.Errorf("geçersiz uzak depolama adı: %s", r)
	}
	cleaned, err := cleanCloudPath(spec[colon+1:])
	if err != nil {
		return "", "", false, err
	}
	return r, cleaned, true, nil
}

func (m *Manager) findSystemConfigPath(ctx context.Context, bin string) string {
	if m.systemConfig != "" {
		return m.systemConfig
	}
	out, err := exec.CommandContext(ctx, bin, "config", "file").Output()
	if err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(lines[i])
			if cand != "" && filepath.IsAbs(cand) {
				if _, serr := os.Stat(cand); serr == nil {
					return cand
				}
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		cand := filepath.Join(home, ".config", "rclone", "rclone.conf")
		if _, serr := os.Stat(cand); serr == nil {
			return cand
		}
	}
	return ""
}

func extractINISections(raw []byte) (order []string, sections map[string]string) {
	sections = make(map[string]string)
	var curName string
	var curBuf strings.Builder
	flush := func() {
		if curName != "" {
			sections[curName] = curBuf.String()
		}
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") && len(trimmed) > 2 {
			flush()
			curName = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			if _, exists := sections[curName]; !exists {
				order = append(order, curName)
			}
			curBuf.Reset()
			curBuf.WriteString(line)
			curBuf.WriteByte('\n')
			continue
		}
		if curName != "" {
			curBuf.WriteString(line)
			curBuf.WriteByte('\n')
		}
	}
	flush()
	return order, sections
}

func mergeConfigsTemp(sysPath, alcovePath string) (string, func(), error) {
	merged := make(map[string]string)
	var order []string
	addFile := func(p string) {
		if p == "" {
			return
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return
		}
		ord, secs := extractINISections(raw)
		for _, k := range ord {
			if _, exists := merged[k]; !exists {
				order = append(order, k)
			}
			merged[k] = secs[k]
		}
	}
	addFile(sysPath)
	addFile(alcovePath)

	f, err := os.CreateTemp("", "alcove-rclone-*.conf")
	if err != nil {
		return "", nil, err
	}
	tmpPath := f.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, err
	}
	for _, k := range order {
		if _, err := f.WriteString(merged[k]); err != nil {
			_ = f.Close()
			cleanup()
			return "", nil, err
		}
		if _, err := f.WriteString("\n"); err != nil {
			_ = f.Close()
			cleanup()
			return "", nil, err
		}
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return tmpPath, cleanup, nil
}

// Transfer copies or moves data between local paths and/or rclone remotes.
// When source and destination belong to different configs (Alcove vs system),
// a temporary 0600 merged config is created and removed automatically.
func (m *Manager) Transfer(ctx context.Context, mode, srcSpec, dstSpec string) (string, error) {
	bin := m.findBin()
	if bin == "" {
		return "", errors.New("rclone kurulu değil")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "copy" && mode != "move" {
		return "", errors.New("aktarım modu copy veya move olmalı")
	}
	srcRemote, srcRest, srcIsRemote, err := splitRemoteSpec(strings.TrimSpace(srcSpec))
	if err != nil {
		return "", err
	}
	dstRemote, dstRest, dstIsRemote, err := splitRemoteSpec(strings.TrimSpace(dstSpec))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(srcSpec) == "" || strings.TrimSpace(dstSpec) == "" {
		return "", errors.New("kaynak ve hedef yollar zorunlu")
	}

	var srcCfg, srcSource, dstCfg, dstSource string
	if srcIsRemote {
		srcCfg, srcSource, err = m.resolveRemote(ctx, srcRemote)
		if err != nil {
			return "", err
		}
		srcSpec = remoteSpec(srcRemote, srcRest)
	}
	if dstIsRemote {
		dstCfg, dstSource, err = m.resolveRemote(ctx, dstRemote)
		if err != nil {
			return "", err
		}
		dstSpec = remoteSpec(dstRemote, dstRest)
	}

	var cfgPath string
	var cleanup func()
	switch {
	case srcIsRemote && dstIsRemote && srcSource != dstSource:
		sysCfg := m.findSystemConfigPath(ctx, bin)
		cfgPath, cleanup, err = mergeConfigsTemp(sysCfg, m.configPath)
		if err != nil {
			return "", err
		}
		defer cleanup()
	case srcIsRemote:
		cfgPath = srcCfg
	case dstIsRemote:
		cfgPath = dstCfg
	}

	args := append(configArgs(cfgPath), mode, srcSpec, dstSpec)
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), formatCmdErr("bulut aktarımı başarısız", out, err)
	}
	return strings.TrimSpace(string(out)), nil
}
