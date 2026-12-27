package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var stackNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

type Stack struct {
	Selection           string        `json:"selection,omitempty"` // fresh external project identity
	Install             *Installation `json:"install,omitempty"`
	Name                string        `json:"name"`
	Managed             bool          `json:"managed"`
	HasDraft            bool          `json:"has_draft,omitempty"`
	ComposePath         string        `json:"compose_path,omitempty"`
	ExternalComposePath string        `json:"external_compose_path,omitempty"`
	ExternalMultiFile   bool          `json:"external_multi_file,omitempty"`
	Running             int           `json:"running"`
	Total               int           `json:"total"`
	WebPort             int           `json:"web_port,omitempty"`
	CurrentVersion      string        `json:"current_version,omitempty"`
	CatalogVersion      string        `json:"catalog_version,omitempty"`
	UpdateAvailable     bool          `json:"update_available,omitempty"`
}

const draftFile = ".alcove-draft.yml"

var errBusy = errors.New("başka bir Compose işlemi sürüyor; tekrar dene")

type ComposeManager struct {
	writeMu   sync.Mutex
	stacksDir string
	client    *Client
}

func NewComposeManager(stacksDir string, client *Client) *ComposeManager {
	_ = os.MkdirAll(stacksDir, 0o755)
	return &ComposeManager{stacksDir: stacksDir, client: client}
}

func ValidStackName(name string) bool {
	return stackNameRe.MatchString(name)
}

func validateExternalComposePath(p string) error {
	if !filepath.IsAbs(p) {
		return errors.New("geçersiz Compose yolu")
	}
	ext := strings.ToLower(filepath.Ext(p))
	if ext != ".yml" && ext != ".yaml" {
		return errors.New("geçersiz Compose dosyası")
	}
	li, err := os.Lstat(p)
	if err != nil {
		return errors.New("dosyaya erişilemedi (Compose)")
	}
	if li.Mode()&os.ModeSymlink != 0 || !li.Mode().IsRegular() {
		return errors.New("sembolik bağlantı veya geçersiz Compose dosyası reddedildi")
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil || filepath.Clean(real) != filepath.Clean(p) {
		return errors.New("sembolik bağlantı içeren Compose yolu reddedildi")
	}
	return nil
}

func externalComposeMultiFile(c Container) bool {
	raw := strings.TrimSpace(c.Labels["com.docker.compose.project.config_files"])
	if raw == "" {
		return false
	}
	count := 0
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) != "" {
			count++
		}
	}
	return count > 1
}

func externalComposeFile(c Container) string {
	candidates := make([]string, 0, 5)
	if raw := strings.TrimSpace(c.Labels["com.docker.compose.project.config_files"]); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				candidates = append(candidates, p)
			}
		}
	}
	if wd := strings.TrimSpace(c.Labels["com.docker.compose.project.working_dir"]); wd != "" {
		candidates = append(candidates, filepath.Join(wd, "compose.yaml"), filepath.Join(wd, "compose.yml"), filepath.Join(wd, "docker-compose.yml"))
	}
	// Eski etiketler /projects/<ad> gösterebilir; yerleşik kök /opt/stacks/<ad> altında ara.
	if ValidStackName(c.ComposeProject) {
		base := filepath.Join("/opt/stacks", c.ComposeProject)
		candidates = append(candidates, filepath.Join(base, "compose.yaml"), filepath.Join(base, "compose.yml"), filepath.Join(base, "docker-compose.yml"))
	}
	for _, p := range candidates {
		if validateExternalComposePath(p) != nil {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		f.Close()
		return p
	}
	return ""
}

func (m *ComposeManager) stackFile(name string) (string, error) {
	if !ValidStackName(name) {
		return "", fmt.Errorf("geçersiz stack adı %q (yalnız küçük harf, rakam, - ve _)", name)
	}
	if _, err := os.Lstat(m.linkPath(name)); !errors.Is(err, os.ErrNotExist) {
		return "", ErrProjectExists
	}
	return filepath.Join(m.stacksDir, name, "docker-compose.yml"), nil
}

func (m *ComposeManager) ListStacks(ctx context.Context) ([]Stack, error) {
	byName := map[string]*Stack{}

	// 1) Managed stacks on disk
	entries, err := os.ReadDir(m.stacksDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || !ValidStackName(e.Name()) {
			continue
		}
		dir := filepath.Join(m.stacksDir, e.Name())
		p := filepath.Join(dir, "docker-compose.yml")
		_, draftErr := os.Stat(filepath.Join(dir, draftFile))
		if _, err := os.Stat(p); err != nil {
			if draftErr != nil {
				continue
			}
			p = ""
		}
		byName[e.Name()] = &Stack{Name: e.Name(), Managed: true, ComposePath: p, HasDraft: draftErr == nil}
	}

	// 2) Live Compose projects from containers
	containers, readErr := m.client.Containers(ctx)
	if readErr == nil {
		for _, c := range containers {
			if c.ComposeProject == "" {
				continue
			}
			st, ok := byName[c.ComposeProject]
			if !ok {
				st = &Stack{Name: c.ComposeProject}
				byName[c.ComposeProject] = st
			}
			st.Total++
			if !st.Managed {
				if externalComposeMultiFile(c) {
					st.ExternalMultiFile = true
				}
				if st.ExternalComposePath == "" {
					st.ExternalComposePath = externalComposeFile(c)
				}
			}
			if c.State == "running" {
				st.Running++
				if st.WebPort == 0 && c.WebPort > 0 {
					st.WebPort = c.WebPort
				}
			}
		}
	}

	m.reconcile(ctx, byName, containers, readErr)
	m.externalLinks(ctx, entries, byName, containers, readErr)
	out := make([]Stack, 0, len(byName))
	for _, st := range byName {
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *ComposeManager) ReadCompose(name string) (active, draft string, err error) {
	p, err := m.stackFile(name)
	if err != nil {
		return "", "", err
	}
	d, err := os.ReadFile(filepath.Join(filepath.Dir(p), draftFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	b, err := os.ReadFile(p)
	if len(d) > 0 && errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return string(b), string(d), err
}

// SaveCompose stages in the project directory so relative paths keep working.
// A failed up can affect containers, but cannot replace the last good YAML.
func (m *ComposeManager) SaveCompose(ctx context.Context, name, content string, deploy bool) (path, output string, err error) {
	return m.save(ctx, name, content, deploy, false, nil)
}

var ErrProjectExists = errors.New("bu ad zaten kullanılıyor; mevcut projeyi Docker Studio’dan yönet veya yeni bir ad seç")

// CreateCompose reserves a new project. Never treat a store install as an edit.
func (m *ComposeManager) CreateCompose(ctx context.Context, name, content string, deploy bool) (string, string, error) {
	return m.save(ctx, name, content, deploy, true, nil)
}

func (m *ComposeManager) Install(ctx context.Context, name, content string, origin Origin) (string, string, error) {
	return m.save(ctx, name, content, true, true, &origin)
}

func (m *ComposeManager) save(ctx context.Context, name, content string, deploy, createOnly bool, origin *Origin) (string, string, error) {
	if strings.TrimSpace(content) == "" {
		return "", "", errors.New("docker-compose.yml içeriği boş olamaz")
	}
	if !m.writeMu.TryLock() {
		return "", "", errBusy
	}
	defer m.writeMu.Unlock()
	p, err := m.stackFile(name)
	if err != nil {
		return "", "", err
	}
	dir := filepath.Dir(p)
	if createOnly {
		// Reserve the name atomically, including draft-only projects and symlinks.
		if err := os.Mkdir(dir, 0o755); errors.Is(err, os.ErrExist) {
			return "", "", ErrProjectExists
		} else if err != nil {
			return "", "", err
		}
		// Only remove an empty reservation; never discard a failed install's draft.
		defer os.Remove(dir)
		containers, err := m.client.Containers(ctx)
		if err != nil {
			return "", "", fmt.Errorf("mevcut projeler kontrol edilemedi: %w", err)
		}
		for _, c := range containers {
			if c.ComposeProject == name || c.Name == name {
				return "", "", ErrProjectExists
			}
		}
		if deploy {
			if err := conflicts(content, containers); err != nil {
				return "", "", err
			}
		}
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	f, err := os.CreateTemp(dir, ".draft-*")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(content)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", "", err
	}
	draft := filepath.Join(dir, draftFile)
	if err := os.Rename(f.Name(), draft); err != nil {
		return "", "", err
	}
	if !deploy {
		return draft, "", nil
	}
	if origin != nil {
		if err := m.record(ctx, dir, name, content, *origin); err != nil {
			return draft, "", fmt.Errorf("taslak saklandı; kurulum kaydı oluşturulamadı: %w", err)
		}
	}
	action := "up"
	if createOnly {
		action = "create"
	}
	if origin != nil && (origin.Source == "umbrel" || origin.Source == "casaos" || origin.Source == "runtipi") {
		// Community templates (Umbrel/CasaOS/Runtipi) use relative bind paths;
		// pre-creating them as the invoking user avoids Docker creating them as
		// root, which breaks non-root containers (user: 1000).
		ensureBindDirs(dir, content)
	}
	out, err := m.run(ctx, name, draft, action)
	if err != nil {
		return draft, out, fmt.Errorf("taslak saklandı, etkin YAML değiştirilmedi: %w", err)
	}
	if err := os.Rename(draft, p); err != nil {
		return draft, out, fmt.Errorf("başlatıldı ancak YAML kaydedilemedi: %w", err)
	}
	return p, out, nil
}

func (m *ComposeManager) ComposeStatus(ctx context.Context) (bool, string) {
	if m.client.demoMode {
		return true, "demo"
	}
	bin, prefix, err := detectComposeCmd()
	if err != nil {
		return false, ""
	}
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	args := append(append([]string{}, prefix...), "version", "--short")
	out, err := exec.CommandContext(tctx, bin, args...).Output()
	if err != nil {
		return false, ""
	}
	version := strings.TrimSpace(string(out))
	if version == "" {
		return false, ""
	}
	return true, version
}

func detectComposeCmd() (string, []string, error) {
	if p, err := exec.LookPath("docker"); err == nil {
		if exec.Command(p, "compose", "version").Run() == nil {
			return p, []string{"compose"}, nil
		}
	}
	if p, err := exec.LookPath("docker-compose"); err == nil {
		return p, nil, nil
	}
	if p, err := exec.LookPath("podman"); err == nil {
		if exec.Command(p, "compose", "version").Run() == nil {
			return p, []string{"compose"}, nil
		}
	}
	return "", nil, errors.New("docker compose (veya podman compose) sistemde bulunamadı")
}

func (m *ComposeManager) RunAction(ctx context.Context, name, action string) (string, error) {
	// Creation is reserved for CreateCompose, never an action on an existing stack.
	if action == "create" {
		return "", ErrProjectExists
	}
	if !m.writeMu.TryLock() {
		return "", errBusy
	}
	defer m.writeMu.Unlock()
	p, err := m.stackFile(name)
	if err != nil {
		return "", err
	}
	if action == "start" {
		stacks, err := m.ListStacks(ctx)
		if err != nil {
			return "", err
		}
		for _, st := range stacks {
			if st.Name == name && st.Managed && st.Install != nil && !st.Install.External && st.Install.Status == "stopped" {
				return m.run(ctx, name, p, "start")
			}
		}
		return "", errors.New("durmuş kurulum doğrulanamadı; listeyi yenile")
	}
	if action == "update" {
		if out, err := m.run(ctx, name, p, "pull"); err != nil {
			return out, err
		}
		action = "up"
	}
	return m.run(ctx, name, p, action)
}

func (m *ComposeManager) run(ctx context.Context, name, p, action string) (string, error) {
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("%s için yönetilen docker-compose.yml bulunamadı", name)
	}
	if m.client.demoMode {
		return fmt.Sprintf("[demo] %s stack için '%s' tamamlandı", name, action), nil
	}

	bin, prefix, err := detectComposeCmd()
	if err != nil {
		return "", err
	}
	// The child runs in the project directory. Resolve both paths before chdir.
	p, err = filepath.Abs(p)
	if err != nil {
		return "", err
	}
	socket, err := filepath.Abs(m.client.SocketPath())
	if err != nil || m.client.SocketPath() == "" {
		return "", errors.New("motor soketi belirlenemedi")
	}
	args := append([]string{}, prefix...)
	args = append(args, "-p", name, "-f", p)
	switch action {
	case "create":
		args = append(args, "up", "-d", "--no-recreate")
	case "up":
		args = append(args, "up", "-d", "--remove-orphans")
	case "down":
		args = append(args, "down")
	case "restart", "start":
		args = append(args, action)
	case "pull":
		args = append(args, "pull")
	default:
		return "", fmt.Errorf("geçersiz compose işlemi: %s", action)
	}

	// Cold image pulls can legitimately take many minutes on a home connection.
	timeout := 5 * time.Minute
	switch action {
	case "create", "up", "pull":
		timeout = 20 * time.Minute
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, bin, args...)
	cmd.Dir = filepath.Dir(p)
	// Compose must target the same socket used for inventory and receipts.
	cmd.Env = append(cmd.Environ(), "DOCKER_CONTEXT=", "DOCKER_HOST=unix://"+socket, "CONTAINER_HOST=unix://"+socket)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("compose %s başarısız: %v\n%s", action, err, text)
	}
	return text, nil
}

// UpdateStack handles both managed stacks and external Compose projects
// discovered via Docker labels (also when linked into Alcove).
func (m *ComposeManager) UpdateStack(ctx context.Context, name, action string) (string, error) {
	p, err := m.stackFile(name)
	if err == nil {
		if _, statErr := os.Stat(p); statErr == nil {
			return m.RunAction(ctx, name, action)
		}
	}
	if !ValidStackName(name) {
		return "", fmt.Errorf("geçersiz stack adı %q (yalnız küçük harf, rakam, - ve _)", name)
	}
	st, ferr := m.findStack(ctx, name)
	if ferr != nil {
		return "", ferr
	}
	ep, eerr := m.externalPathForStack(st, true)
	if eerr != nil {
		if err != nil {
			return "", err
		}
		return "", eerr
	}
	if !m.writeMu.TryLock() {
		return "", errBusy
	}
	defer m.writeMu.Unlock()
	switch action {
	case "update":
		if out, err := m.run(ctx, name, ep, "pull"); err != nil {
			return out, err
		}
		action = "up"
	case "up", "down", "restart", "start":
	default:
		return "", errors.New("desteklenmeyen yığın işlemi")
	}
	out, err := m.run(ctx, name, ep, action)
	if err == nil {
		m.refreshExternalLink(ctx, name, "")
	}
	return out, err
}

func (m *ComposeManager) DeleteStack(ctx context.Context, name string) error {
	p, err := m.stackFile(name)
	if err != nil {
		return err
	}
	if !m.writeMu.TryLock() {
		return errBusy
	}
	defer m.writeMu.Unlock()
	if _, _, err := m.ReadCompose(name); err != nil {
		return err
	}
	if _, downErr := m.run(ctx, name, p, "down"); downErr != nil {
		containers, err := m.client.Containers(ctx)
		if err != nil {
			return fmt.Errorf("konteyner durumu doğrulanamadı; YAML silinmedi: %w", err)
		}
		for _, c := range containers {
			if c.ComposeProject == name {
				return fmt.Errorf("projeye bağlı konteynerler var; YAML silinmedi: %w", downErr)
			}
		}
	}
	return os.RemoveAll(filepath.Dir(p))
}

var (
	bindShortRe = regexp.MustCompile(`^\s*-\s*["']?\./([^:"'\s]+):`)
	bindLongRe  = regexp.MustCompile(`^\s*source:\s*["']?\./([^"'\s]+)["']?\s*$`)
)

// ensureBindDirs pre-creates relative bind-mount directories as the current
// user so containers that run as uid 1000 can write into them.
func ensureBindDirs(dir, content string) {
	for _, line := range strings.Split(content, "\n") {
		m := bindShortRe.FindStringSubmatch(line)
		if m == nil {
			m = bindLongRe.FindStringSubmatch(line)
		}
		if m == nil {
			continue
		}
		rel := filepath.Clean(m[1])
		if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		if strings.Contains(filepath.Base(rel), ".") {
			continue // likely a bind-mounted file, not a directory
		}
		_ = os.MkdirAll(filepath.Join(dir, rel), 0o755)
	}
}
