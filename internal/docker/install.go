package docker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const installFile = ".alcove-install.json"

// Origin describes which preview created the project, not the publisher of edited YAML.
type Origin struct {
	TemplateVersion string `json:"template_version,omitempty"`
	Source          string `json:"source"`
	AppID           string `json:"app_id"`
	WebPort         int    `json:"web_port,omitempty"` // curated template's selected host port
}

type Installation struct {
	Origin
	ID       string `json:"id"`
	Status   string `json:"status"`
	External bool   `json:"external,omitempty"`
	Health   string `json:"health,omitempty"`
}

type receipt struct {
	Origin
	ID, Engine, Project, Revision string
}

func (m *ComposeManager) engineID(ctx context.Context) string {
	if m.client.demoMode {
		return "demo"
	}
	var info struct{ ID string }
	if m.client.doJSON(ctx, http.MethodGet, "/info", &info) != nil || info.ID == "" {
		return ""
	}
	return "engine:" + info.ID
}

func revision(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// Written only inside a freshly reserved project, before the first Compose command.
func (m *ComposeManager) record(ctx context.Context, dir, name, content string, origin Origin) error {
	engine := m.engineID(ctx)
	if engine == "" {
		return fmt.Errorf("motor kimliği doğrulanamadı; kurulum başlatılmadı")
	}
	return writeReceipt(filepath.Join(dir, installFile), receipt{origin, rand.Text(), engine, name, revision([]byte(content))})
}

func writeReceipt(file string, rec receipt) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		// The exclusive create above reserved a new file. A partial receipt
		// would block every subsequent attempt, even after storage recovers.
		_ = os.Remove(file)
	}
	return err
}

func (m *ComposeManager) reconcile(ctx context.Context, stacks map[string]*Stack, containers []Container, readErr error) {
	var engine string
	checked := false
	for _, st := range stacks {
		if !st.Managed {
			continue
		}
		dir := filepath.Join(m.stacksDir, st.Name)
		file := filepath.Join(dir, installFile)
		rec, ok := readReceipt(file, st.Name)
		if !ok {
			continue
		}
		st.Install = &Installation{Origin: rec.Origin, ID: rec.ID, Status: "unknown"}
		if st.ComposePath == "" {
			st.Install.Status = "draft"
			continue
		}
		if readErr != nil {
			continue
		}
		if !checked {
			engine, checked = m.engineID(ctx), true
		}
		if engine == "" || engine != rec.Engine {
			continue
		}
		info, err := os.Lstat(st.ComposePath)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			continue
		}
		active, err := os.ReadFile(st.ComposePath)
		if err != nil {
			continue
		}
		if revision(active) != rec.Revision {
			st.Install.Status = "changed"
			continue
		}
		if m.client.demoMode {
			st.Install.Status = "demo"
			continue
		}
		st.Install.Status = projectStatus(st, dir, containers)
	}
}

func projectStatus(st *Stack, dir string, containers []Container) string {
	if st.Total == 0 {
		return "missing"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "unknown"
	}
	// A proxy may publish 80 and 443 as well as its management UI.
	// Never substitute a different listener for the selected web port.
	st.WebPort = 0
	var port, healthy int
	var ambiguous, starting, unhealthy bool
	services := map[string]bool{}
	for _, c := range containers {
		if c.ComposeProject != st.Name {
			continue
		}
		if c.Labels["com.docker.compose.project.working_dir"] != abs || c.ComposeService == "" {
			return "unknown"
		}
		if c.State != "running" && c.State != "exited" && c.State != "created" {
			return "unknown"
		}
		services[c.ComposeService] = true
		switch c.Health {
		case "healthy":
			healthy++
		case "starting":
			starting = true
		case "unhealthy":
			unhealthy = true
		}
		for _, p := range c.Ports {
			if p.Type != "tcp" || p.PublicPort <= 0 || (st.Install.WebPort != 0 && st.Install.WebPort != p.PublicPort) {
				continue
			}
			ambiguous = ambiguous || (port != 0 && port != p.PublicPort)
			port = p.PublicPort
		}
	}
	if st.Running == st.Total {
		if !st.Install.External && st.Install.Source == "curated" && st.Install.AppID == "immich" && (!services["immich-server"] || !services["immich_postgres"] || !services["immich_redis"]) {
			return "partial"
		}
		switch {
		case unhealthy:
			st.Install.Health = "unhealthy"
		case starting:
			st.Install.Health = "starting"
		case healthy == st.Total:
			st.Install.Health = "healthy"
		}
		if !ambiguous && !starting && !unhealthy {
			st.WebPort = port
		}
		return "running"
	}
	if st.Running == 0 {
		return "stopped"
	}
	return "partial"
}

// Recognise the short, literal forms used by our templates. Not a general YAML parser.
var fixedName = regexp.MustCompile(`(?m)^\s*container_name:\s*["']?([a-zA-Z0-9_.-]+)["']?[ 	]*(?:#.*)?$`)
var publishedPort = regexp.MustCompile(`^-\s+["']?(?:(?:\d{1,3}\.){3}\d{1,3}:)?(\d+):(\d+)(?:/(tcp|udp))?["']?(?:\s+#.*)?$`)

func conflicts(content string, containers []Container) error {
	names := map[string]bool{}
	ports := map[string]string{}
	for _, c := range containers {
		names[c.Name] = true
		for _, p := range c.Ports {
			if p.PublicPort > 0 {
				ports[fmt.Sprintf("%d/%s", p.PublicPort, p.Type)] = c.Name
			}
		}
	}
	for _, match := range fixedName.FindAllStringSubmatch(content, -1) {
		if names[match[1]] {
			return fmt.Errorf("%s konteyner adı kullanımda; gelişmiş ayarlardan değiştir", match[1])
		}
	}
	inPorts := false
	for _, line := range strings.Split(content, "\n") {
		text := strings.TrimSpace(line)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if !strings.HasPrefix(text, "-") {
			inPorts = text == "ports:"
		}
		if !inPorts {
			continue
		}
		match := publishedPort.FindStringSubmatch(text)
		if match == nil {
			continue
		}
		pub, errPub := strconv.Atoi(match[1])
		priv, errPriv := strconv.Atoi(match[2])
		if errPub != nil || errPriv != nil || pub < 1 || pub > 65535 || priv < 1 || priv > 65535 {
			return fmt.Errorf("geçersiz port: %s:%s", match[1], match[2])
		}
		proto := strings.ToLower(match[3])
		if proto == "" {
			proto = "tcp"
		}
		key := fmt.Sprintf("%d/%s", pub, proto)
		if owner := ports[key]; owner != "" {
			if owner == "aynı şablon" {
				return fmt.Errorf("%s portu Compose içinde birden fazla kez tanımlanmış", key)
			}
			return fmt.Errorf("%s portu %s tarafından kullanılıyor", key, owner)
		}
		ports[key] = "aynı şablon"
	}
	if err := checkComposeDevices(content); err != nil {
		return err
	}
	return nil
}

// checkComposeDevices only checks literal host device paths; unknown forms are
// left to Compose so a valid long-form definition is not rejected here.
func checkComposeDevices(content string) error {
	inDevices := false
	for _, line := range strings.Split(content, "\n") {
		text := strings.TrimSpace(line)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if !strings.HasPrefix(text, "-") {
			inDevices = text == "devices:"
			continue
		}
		if !inDevices {
			continue
		}
		spec := strings.Trim(text[1:], " 	\"'")
		host := strings.SplitN(spec, ":", 2)[0]
		if !strings.HasPrefix(host, "/") {
			continue
		}
		if _, err := os.Stat(host); err != nil {
			return fmt.Errorf("gerekli aygıt bulunamadı: %s", host)
		}
	}
	return nil
}
