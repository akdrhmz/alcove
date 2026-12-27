package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/store"
)

// Reverse proxy integration: NPM keeps its credential-based API, while
// Traefik/Caddy/Nginx routes are read from Docker labels or container configs.

type proxyDetection struct {
	Type      string `json:"type"`
	Label     string `json:"label"`
	Container string `json:"container"`
	Image     string `json:"image,omitempty"`
	Supported bool   `json:"supported"`
}

type proxyRoute struct {
	Domain        string
	Host          string
	Port          int
	ContainerID   string
	ContainerName string
}

type proxyTarget struct {
	Host string
	Port int
}

var proxyProviders = map[string]string{
	"npm":     "Nginx Proxy Manager",
	"traefik": "Traefik",
	"caddy":   "Caddy",
	"nginx":   "Nginx",
}

var proxyPriority = []string{"npm", "traefik", "caddy", "nginx"}

func normalizeProxyProvider(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "auto" {
		return "auto"
	}
	if _, ok := proxyProviders[p]; ok {
		return p
	}
	return "auto"
}

func isProxyDomain(raw string) bool {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.Trim(d, "`\"'")
	d = strings.TrimPrefix(d, "http://")
	d = strings.TrimPrefix(d, "https://")
	if i := strings.IndexAny(d, "/?#"); i >= 0 {
		d = d[:i]
	}
	if i := strings.LastIndex(d, ":"); i > 0 && !strings.Contains(d, "]") {
		if _, err := strconv.Atoi(d[i+1:]); err == nil {
			d = d[:i]
		}
	}
	d = strings.TrimSuffix(d, ".")
	if d == "" || len(d) > 253 || strings.ContainsAny(d, " \t\r\n{}()[]$*@,;") {
		return false
	}
	if d == "localhost" {
		return true
	}
	if !strings.Contains(d, ".") {
		return false
	}
	labels := strings.Split(d, ".")
	if len(labels) < 2 {
		return false
	}
	for i, part := range labels {
		if part == "" || len(part) > 63 || strings.HasPrefix(part, "-") || strings.HasSuffix(part, "-") {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
				return false
			}
		}
		if i == len(labels)-1 && len(part) < 2 {
			return false
		}
	}
	return true
}

func parseProxyTarget(raw string) (proxyTarget, bool) {
	raw = strings.TrimSpace(strings.Trim(raw, "`\"'"))
	raw = strings.TrimRight(raw, ";,{")
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "$") || strings.Contains(raw, "{{") {
		return proxyTarget{}, false
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return proxyTarget{}, false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return proxyTarget{}, false
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return proxyTarget{}, false
		}
		port = n
	}
	return proxyTarget{Host: host, Port: port}, true
}

func parseTraefikHosts(labels map[string]string) []string {
	if strings.EqualFold(strings.TrimSpace(labels["traefik.enable"]), "false") {
		return nil
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		kl := strings.ToLower(k)
		if strings.HasPrefix(kl, "traefik.http.routers.") && strings.HasSuffix(kl, ".rule") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	seen := map[string]bool{}
	var out []string
	for _, k := range keys {
		rule := labels[k]
		low := strings.ToLower(rule)
		for pos := 0; pos < len(low); {
			i := strings.Index(low[pos:], "host(")
			if i < 0 {
				break
			}
			start := pos + i + len("host(")
			j := strings.IndexByte(low[start:], ')')
			if j < 0 {
				break
			}
			arg := rule[start : start+j]
			for _, part := range strings.Split(arg, ",") {
				d := strings.TrimSpace(part)
				if d == "" || !isProxyDomain(d) {
					continue
				}
				d = strings.ToLower(strings.TrimSuffix(strings.Trim(d, "`\"'"), "."))
				if !seen[d] {
					seen[d] = true
					out = append(out, d)
				}
			}
			pos = start + j + 1
		}
	}
	return out
}

var caddyLabelKey = regexp.MustCompile(`^caddy(_\d+)?$`)

func parseCaddyLabelHosts(labels map[string]string) []string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		kl := strings.ToLower(k)
		if caddyLabelKey.MatchString(kl) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	seen := map[string]bool{}
	var out []string
	for _, k := range keys {
		for _, line := range strings.Split(labels[k], "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if brace := strings.IndexByte(line, '{'); brace >= 0 {
				line = line[:brace]
			}
			// Directive lines without a site address do not define hosts.
			fields := strings.Fields(strings.ReplaceAll(line, ",", " "))
			for _, f := range fields {
				fl := strings.ToLower(f)
				if strings.HasPrefix(fl, "reverse_proxy") || strings.HasPrefix(fl, "handle") || strings.HasPrefix(fl, "root") ||
					strings.HasPrefix(fl, "file_server") || strings.HasPrefix(fl, "encode") || strings.HasPrefix(fl, "header") ||
					strings.HasPrefix(fl, "tls") || strings.HasPrefix(fl, "route") || strings.HasPrefix(fl, "respond") ||
					strings.HasPrefix(fl, "redir") || strings.HasPrefix(fl, "import") || strings.HasPrefix(fl, "log") {
					continue
				}
				if !isProxyDomain(f) {
					continue
				}
				d := strings.ToLower(strings.Trim(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(f, "http://"), "https://"), "."), "`\"'"))
				if strings.ContainsAny(d, "/") || !isProxyDomain(d) {
					continue
				}
				if !seen[d] {
					seen[d] = true
					out = append(out, d)
				}
			}
		}
	}
	return out
}

// parseCaddyfile extracts site blocks with a reverse_proxy target.
func parseCaddyfile(content string) []proxyRoute {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			lines[i] = line[:idx]
		}
	}
	clean := strings.Join(lines, "\n")
	var routes []proxyRoute
	depth := 0
	var header, body strings.Builder
	inSite := false
	siteHeader := ""
	process := func(head, body string) {
		domains := caddySiteDomains(head)
		if len(domains) == 0 {
			return
		}
		target, ok := caddyReverseProxyTarget(body)
		if !ok {
			return
		}
		for _, d := range domains {
			routes = append(routes, proxyRoute{Domain: d, Host: target.Host, Port: target.Port})
		}
	}
	for _, r := range clean {
		switch r {
		case '{':
			if depth == 0 {
				siteHeader = strings.TrimSpace(header.String())
				header.Reset()
				body.Reset()
				inSite = len(caddySiteDomains(siteHeader)) > 0
			} else if inSite {
				body.WriteRune(r)
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
			if depth == 0 && inSite {
				process(siteHeader, body.String())
				inSite = false
				body.Reset()
				siteHeader = ""
			} else if inSite {
				body.WriteRune(r)
			}
		default:
			if depth == 0 {
				header.WriteRune(r)
			} else if inSite {
				body.WriteRune(r)
			}
		}
	}
	return routes
}

func caddySiteDomains(header string) []string {
	header = strings.TrimSpace(header)
	if header == "" || strings.HasPrefix(header, "(") || strings.HasPrefix(header, "&(") {
		return nil
	}
	fields := strings.FieldsFunc(header, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n' })
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || strings.HasPrefix(f, "(") {
			continue
		}
		// Caddyfile naming route: @name or &(snippet) are not site addresses.
		if strings.HasPrefix(f, "@") || strings.HasPrefix(f, "&") {
			continue
		}
		host := f
		if i := strings.Index(host, "://"); i >= 0 {
			host = host[i+3:]
		}
		if i := strings.IndexAny(host, "/"); i >= 0 {
			host = host[:i]
		}
		if i := strings.LastIndex(host, ":"); i > 0 && !strings.Contains(host, "]") {
			if _, err := strconv.Atoi(host[i+1:]); err == nil {
				host = host[:i]
			}
		}
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if !isProxyDomain(host) || seen[host] {
			continue
		}
		seen[host] = true
		out = append(out, host)
	}
	return out
}

func caddyReverseProxyTarget(body string) (proxyTarget, bool) {
	var inReverse bool
	var depth int
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		fields := strings.Fields(strings.ReplaceAll(line, "{", " {"))
		if len(fields) == 0 {
			continue
		}
		if strings.EqualFold(fields[0], "reverse_proxy") {
			for _, f := range fields[1:] {
				if f == "{" || strings.HasPrefix(f, "/") || strings.HasPrefix(f, "@") || strings.HasPrefix(f, "*") {
					continue
				}
				if t, ok := parseProxyTarget(f); ok {
					return t, true
				}
			}
			inReverse = true
			continue
		}
		if inReverse {
			if strings.EqualFold(fields[0], "to") {
				for _, f := range fields[1:] {
					if f == "{" || f == "}" {
						continue
					}
					if t, ok := parseProxyTarget(f); ok {
						return t, true
					}
				}
			}
			if strings.Contains(line, "{") {
				depth++
			}
			if strings.Contains(line, "}") {
				if depth > 0 {
					depth--
				} else {
					inReverse = false
				}
			}
		}
	}
	return proxyTarget{}, false
}

var nginxProxyPassLine = regexp.MustCompile(`(?i)\bproxy_pass\s+([^;\s]+)`)
var nginxServerNameLine = regexp.MustCompile(`(?i)\bserver_name\s+([^;]+);`)

func parseNginxConfig(content string) []proxyRoute {
	// Strip comments and pull upstream blocks first so proxy_pass can point at a name.
	clean := stripNginxComments(content)
	upstreams := map[string]proxyTarget{}
	upRe := regexp.MustCompile(`(?is)upstream\s+([A-Za-z0-9_.-]+)\s*\{(.*?)\}`)
	for _, m := range upRe.FindAllStringSubmatch(clean, -1) {
		name := strings.ToLower(strings.TrimSpace(m[1]))
		body := m[2]
		serverRe := regexp.MustCompile(`(?i)\bserver\s+([^\s;]+)`)
		if sm := serverRe.FindStringSubmatch(body); len(sm) == 2 {
			if t, ok := parseProxyTarget(sm[1]); ok {
				upstreams[name] = t
			}
		}
	}
	var routes []proxyRoute
	// Find server blocks by brace matching from top level.
	for pos := 0; pos < len(clean); {
		idx := strings.Index(strings.ToLower(clean[pos:]), "server")
		if idx < 0 {
			break
		}
		start := pos + idx
		if (start > 0 && isNginxWordChar(clean[start-1])) || (start+6 < len(clean) && isNginxWordChar(clean[start+6])) {
			pos = start + 6
			continue
		}
		brace := strings.IndexByte(clean[start:], '{')
		if brace < 0 {
			break
		}
		open := start + brace
		header := clean[start : start+brace]
		// server directive inside upstream has a ;, not a {; if '{' found after another ; this is a block.
		if strings.Contains(header, ";") {
			pos = start + 6
			continue
		}
		depth := 1
		i := open + 1
		for i < len(clean) && depth > 0 {
			switch clean[i] {
			case '{':
				depth++
			case '}':
				depth--
			}
			i++
		}
		if depth != 0 {
			break
		}
		body := clean[open+1 : i-1]
		processNginxServerBlock(body, upstreams, &routes)
		pos = i
	}
	return routes
}

func isNginxWordChar(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func stripNginxComments(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			lines[i] = line[:idx]
		}
	}
	return strings.Join(lines, "\n")
}

func proxyPassHasExplicitPort(raw string) bool {
	raw = strings.TrimSpace(strings.Trim(raw, "`\"'"))
	raw = strings.TrimRight(raw, ";,{")
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	return err == nil && u.Port() != ""
}

func processNginxServerBlock(body string, upstreams map[string]proxyTarget, out *[]proxyRoute) {
	seen := map[string]bool{}
	var domains []string
	for _, m := range nginxServerNameLine.FindAllStringSubmatch(body, -1) {
		for _, f := range strings.Fields(m[1]) {
			f = strings.Trim(f, `"'; ,`)
			d := strings.ToLower(f)
			if d == "" || d == "_" || strings.HasPrefix(d, "~") || strings.HasPrefix(d, "*") || strings.Contains(d, "$") {
				continue
			}
			if !isProxyDomain(d) || seen[d] {
				continue
			}
			seen[d] = true
			domains = append(domains, d)
		}
	}
	if len(domains) == 0 {
		return
	}
	target := proxyTarget{}
	found := false
	for _, m := range nginxProxyPassLine.FindAllStringSubmatch(body, -1) {
		t, ok := parseProxyTarget(m[1])
		if !ok {
			continue
		}
		if up, ok := upstreams[t.Host]; ok && !proxyPassHasExplicitPort(m[1]) {
			t = up
		}
		target = t
		found = true
		break
	}
	if !found {
		return
	}
	for _, d := range domains {
		*out = append(*out, proxyRoute{Domain: d, Host: target.Host, Port: target.Port})
	}
}

func imageMatchesProxy(image string, names ...string) bool {
	img := strings.ToLower(strings.TrimSpace(image))
	if i := strings.IndexByte(img, '@'); i >= 0 {
		img = img[:i]
	}
	if i := strings.IndexByte(img, ':'); i >= 0 {
		// Keep registry ports (host:5000/name:tag) by cutting only the final tag.
		slash := strings.LastIndexByte(img, '/')
		if i > slash {
			img = img[:i]
		}
	}
	last := img
	if i := strings.LastIndexByte(last, '/'); i >= 0 {
		last = last[i+1:]
	}
	for _, n := range names {
		if last == n || img == n || strings.HasSuffix(img, "/"+n) {
			return true
		}
	}
	return false
}

func classifyProxyContainer(c docker.Container) string {
	if imageMatchesProxy(c.Image, "nginx-proxy-manager") || strings.Contains(strings.ToLower(c.Name), "nginx-proxy-manager") {
		return "npm"
	}
	if imageMatchesProxy(c.Image, "traefik") || strings.EqualFold(c.Name, "traefik") {
		return "traefik"
	}
	if imageMatchesProxy(c.Image, "caddy") || imageMatchesProxy(c.Image, "caddy-docker-proxy") || strings.Contains(strings.ToLower(c.Name), "caddy") {
		return "caddy"
	}
	if imageMatchesProxy(c.Image, "nginx", "openresty") || strings.EqualFold(c.Name, "nginx") {
		name := strings.ToLower(strings.TrimPrefix(c.Name, "/"))
		if name == "nginx" || strings.Contains(name, "proxy") || strings.Contains(name, "nginx-proxy") {
			return "nginx"
		}
		for _, p := range c.Ports {
			if p.PublicPort == 80 || p.PublicPort == 443 {
				return "nginx"
			}
		}
	}
	return ""
}

func detectProxyContainers(containers []docker.Container) []proxyDetection {
	seen := map[string]bool{}
	var out []proxyDetection
	for _, c := range containers {
		if c.State != "running" && c.State != "" {
			continue
		}
		typ := classifyProxyContainer(c)
		if typ == "" {
			continue
		}
		key := typ + "|" + c.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, proxyDetection{
			Type:      typ,
			Label:     proxyProviders[typ],
			Container: c.Name,
			Image:     c.Image,
			Supported: true,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		pi, pj := 9, 9
		for k, t := range proxyPriority {
			if out[i].Type == t {
				pi = k
			}
			if out[j].Type == t {
				pj = k
			}
		}
		if pi != pj {
			return pi < pj
		}
		return strings.ToLower(out[i].Container) < strings.ToLower(out[j].Container)
	})
	return out
}

func hasDetectedProxy(detected []proxyDetection, typ string) bool {
	for _, d := range detected {
		if d.Type == typ {
			return true
		}
	}
	return false
}

func proxyPrefPath(dataDir string) string {
	return filepath.Join(dataDir, "proxy-preference.json")
}

func (s *Server) loadProxyPref() {
	raw, err := os.ReadFile(proxyPrefPath(s.cfg.DataDir))
	if err != nil {
		s.proxyPref = "auto"
		return
	}
	var body struct {
		Provider string `json:"provider"`
	}
	if json.Unmarshal(raw, &body) != nil {
		s.proxyPref = "auto"
		return
	}
	s.proxyPref = normalizeProxyProvider(body.Provider)
}

func (s *Server) saveProxyPref(provider string) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(map[string]string{"provider": normalizeProxyProvider(provider)}, "", "  ")
	if err != nil {
		return err
	}
	path := proxyPrefPath(s.cfg.DataDir)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func chooseProxyEffective(pref string, detected []proxyDetection, npmConfigured bool) string {
	pref = normalizeProxyProvider(pref)
	if pref != "auto" {
		return pref
	}
	hasOthers := false
	for _, d := range detected {
		if d.Type != "npm" {
			hasOthers = true
			break
		}
	}
	if npmConfigured && (hasDetectedProxy(detected, "npm") || len(detected) == 0) {
		return "npm"
	}
	if hasDetectedProxy(detected, "npm") && !hasOthers {
		return "npm" // show the NPM form so credentials can be entered
	}
	for _, typ := range proxyPriority {
		if typ == "npm" {
			continue
		}
		if hasDetectedProxy(detected, typ) {
			return typ
		}
	}
	if npmConfigured {
		return "npm"
	}
	return ""
}

func firstProxyContainer(containers []docker.Container, typ string) (docker.Container, bool) {
	// Prefer a running container, then any other.
	var found *docker.Container
	for i := range containers {
		c := containers[i]
		if classifyProxyContainer(c) != typ {
			continue
		}
		if c.State == "running" {
			cc := c
			return cc, true
		}
		if found == nil {
			cc := c
			found = &cc
		}
	}
	if found != nil {
		return *found, true
	}
	return docker.Container{}, false
}

func proxyRoutesToMappings(routes []proxyRoute, containers []docker.Container, details map[string]docker.ContainerDetail) []npmMapping {
	byName := map[string]string{}
	byIP := map[string]string{}
	byPublicPort := map[int]string{}
	byHostExposed := map[int]string{}
	names := map[string]string{}
	for _, c := range containers {
		id := c.ID
		names[id] = c.Name
		if n := strings.ToLower(strings.TrimPrefix(c.Name, "/")); n != "" {
			byName[n] = id
		}
		if svc := strings.ToLower(strings.TrimSpace(c.ComposeService)); svc != "" {
			if _, exists := byName[svc]; !exists {
				byName[svc] = id
			}
		}
		d, ok := details[id]
		if ok {
			for _, n := range d.Networks {
				if ip := strings.TrimSpace(n.IPAddress); ip != "" {
					byIP[ip] = id
				}
			}
			if svc := strings.ToLower(strings.TrimSpace(d.Labels["com.docker.compose.service"])); svc != "" {
				if _, exists := byName[svc]; !exists {
					byName[svc] = id
				}
			}
			if strings.EqualFold(d.NetworkMode, "host") {
				for _, port := range d.ExposedPorts {
					if port > 0 {
						if _, exists := byHostExposed[port]; !exists {
							byHostExposed[port] = id
						}
					}
				}
			}
		}
		for _, p := range c.Ports {
			if p.PublicPort > 0 {
				if _, exists := byPublicPort[p.PublicPort]; !exists {
					byPublicPort[p.PublicPort] = id
				}
			}
		}
	}
	seen := map[string]bool{}
	out := make([]npmMapping, 0)
	for _, r := range routes {
		id := r.ContainerID
		name := r.ContainerName
		if id == "" {
			low := strings.ToLower(strings.TrimSpace(r.Host))
			id = byName[low]
			if id == "" {
				id = byIP[r.Host]
			}
			if id == "" && isLocalForwardHost(r.Host) {
				id = byHostExposed[r.Port]
			}
			if id == "" && isLocalForwardHost(r.Host) {
				id = byPublicPort[r.Port]
			}
			if id != "" {
				name = names[id]
			}
		}
		if id == "" || seen[id] || r.Domain == "" {
			continue
		}
		seen[id] = true
		out = append(out, npmMapping{
			ContainerID:   id,
			ContainerName: name,
			Domain:        r.Domain,
			ForwardHost:   r.Host,
			ForwardPort:   r.Port,
		})
	}
	return out
}

func uniqueRouteDomainCount(routes []proxyRoute) int {
	seen := map[string]bool{}
	for _, r := range routes {
		if r.Domain != "" {
			seen[r.Domain] = true
		}
	}
	return len(seen)
}

func (s *Server) syncProxy(ctx context.Context) error {
	s.proxySyncMu.Lock()
	defer s.proxySyncMu.Unlock()

	s.npmMu.Lock()
	gen := s.proxyGen
	pref := normalizeProxyProvider(s.proxyPref)
	s.npmLastAttempt = time.Now()
	s.npmSyncing = true
	cfg := s.npmCfg
	configured := s.npmConfigured
	s.npmMu.Unlock()
	defer func() {
		s.npmMu.Lock()
		s.npmSyncing = false
		s.npmMu.Unlock()
	}()

	var containers []docker.Container
	var dockerErr error
	if s.docker != nil {
		list, err := s.docker.Containers(ctx)
		if err != nil {
			dockerErr = err
		} else {
			containers = list
		}
	}
	detected := detectProxyContainers(containers)
	effective := chooseProxyEffective(pref, detected, configured)

	fail := func(err error) error {
		s.npmMu.Lock()
		if s.proxyGen == gen {
			s.proxyDetected = detected
			s.proxyEffective = effective
			s.npmLastErr = err.Error()
		}
		s.npmMu.Unlock()
		return err
	}

	finish := func(mappings []npmMapping, externals []npmExternal, hostCount int, source string) error {
		s.npmMu.Lock()
		if s.proxyGen == gen {
			s.npmMappings = mappings
			s.npmExternals = externals
			s.npmHostCount = hostCount
			s.proxyDetected = detected
			s.proxyEffective = effective
			s.proxySource = source
			s.npmLastSync = time.Now()
			s.npmLastErr = ""
		}
		s.npmMu.Unlock()
		return nil
	}

	if effective == "" {
		return finish(nil, nil, 0, "")
	}
	if effective == "npm" && !configured {
		return finish(nil, nil, 0, "")
	}
	if dockerErr != nil && effective != "npm" {
		return fail(dockerErr)
	}

	inspectAll := func() map[string]docker.ContainerDetail {
		details := map[string]docker.ContainerDetail{}
		if s.docker == nil {
			return details
		}
		for _, c := range containers {
			if d, err := s.docker.Inspect(ctx, c.ID); err == nil {
				details[c.ID] = d
			}
		}
		return details
	}

	var routes []proxyRoute
	var source string
	var details map[string]docker.ContainerDetail

	switch effective {
	case "npm":
		hosts, err := fetchNPMProxyHosts(ctx, cfg)
		if err != nil {
			return fail(err)
		}
		details = inspectAll()
		mappings := matchNPMHosts(hosts, containers, details)
		externals := collectNPMExternals(hosts, mappings, s.listenPort())
		return finish(mappings, externals, len(hosts), "NPM API")

	case "traefik":
		for _, c := range containers {
			for _, h := range parseTraefikHosts(c.Labels) {
				routes = append(routes, proxyRoute{Domain: h, ContainerID: c.ID, ContainerName: c.Name})
			}
		}
		source = "Docker etiketleri (Traefik)"
		if len(routes) == 0 {
			return fail(errors.New("etiket bulunamadı: Traefik (traefik.http.routers.*.rule)"))
		}

	case "caddy":
		for _, c := range containers {
			for _, h := range parseCaddyLabelHosts(c.Labels) {
				routes = append(routes, proxyRoute{Domain: h, ContainerID: c.ID, ContainerName: c.Name})
			}
		}
		if len(routes) > 0 {
			source = "Docker etiketleri (Caddy)"
		} else {
			container, ok := firstProxyContainer(containers, "caddy")
			if !ok {
				return fail(errors.New("konteyner veya etiket bulunamadı: Caddy"))
			}
			var content string
			var readErr error
			for _, p := range []string{"/etc/caddy/Caddyfile", "/config/Caddyfile"} {
				raw, err := s.docker.ReadContainerFile(ctx, container.ID, p)
				if err == nil {
					content = string(raw)
					readErr = nil
					break
				}
				readErr = err
			}
			if content == "" {
				if readErr != nil {
					return fail(fmt.Errorf("dosya okunamadı: Caddyfile: %w", readErr))
				}
				return fail(errors.New("yapılandırma boş: Caddy"))
			}
			routes = parseCaddyfile(content)
			source = "Caddyfile (" + container.Name + ")"
			if len(routes) == 0 {
				return fail(errors.New("reverse_proxy kuralı bulunamadı: Caddyfile"))
			}
			details = inspectAll()
		}

	case "nginx":
		container, ok := firstProxyContainer(containers, "nginx")
		if !ok {
			return fail(errors.New("konteyner bulunamadı: Nginx"))
		}
		var parts []string
		for _, dir := range []string{"/etc/nginx/conf.d", "/etc/nginx/sites-enabled"} {
			files, err := s.docker.ReadContainerDir(ctx, container.ID, dir)
			if err != nil {
				continue
			}
			names := make([]string, 0, len(files))
			for name := range files {
				if strings.HasSuffix(strings.ToLower(name), ".conf") || dir == "/etc/nginx/sites-enabled" {
					names = append(names, name)
				}
			}
			sort.Strings(names)
			for _, name := range names {
				parts = append(parts, string(files[name]))
			}
		}
		if raw, err := s.docker.ReadContainerFile(ctx, container.ID, "/etc/nginx/nginx.conf"); err == nil {
			parts = append(parts, string(raw))
		}
		if len(parts) == 0 {
			return fail(errors.New("yapılandırma okunamadı: Nginx"))
		}
		routes = parseNginxConfig(strings.Join(parts, "\n"))
		source = "Nginx yapılandırması (" + container.Name + ")"
		if len(routes) == 0 {
			return fail(errors.New("server_name + proxy_pass bulunamadı: Nginx yapılandırması"))
		}
		details = inspectAll()
	default:
		return finish(nil, nil, 0, "")
	}

	mappings := proxyRoutesToMappings(routes, containers, details)
	return finish(mappings, nil, uniqueRouteDomainCount(routes), source)
}

func (s *Server) ensureProxySync(ctx context.Context) {
	s.npmMu.Lock()
	pref := normalizeProxyProvider(s.proxyPref)
	syncing := s.npmSyncing
	stale := s.npmLastSync.IsZero() || s.proxyEffective != chooseProxyEffective(pref, s.proxyDetected, s.npmConfigured) || time.Since(s.npmLastSync) > 5*time.Minute
	// After a failure wait a minute; after a success coalesce bursts briefly.
	cooldown := time.Minute
	if s.npmLastErr == "" {
		cooldown = 5 * time.Second
	}
	waiting := !s.npmLastAttempt.IsZero() && time.Since(s.npmLastAttempt) < cooldown
	s.npmMu.Unlock()
	if syncing || waiting || !stale {
		return
	}
	_ = s.syncProxy(ctx)
}

func (s *Server) handleProxyStatus(w http.ResponseWriter, r *http.Request, _ store.Session) {
	s.ensureProxySync(r.Context())
	writeJSON(w, http.StatusOK, s.npmStatusView())
}

func (s *Server) handleProxySave(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		Provider string `json:"provider"`
	}
	if err := decodeJSON(w, r, &body, 1<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	p := strings.ToLower(strings.TrimSpace(body.Provider))
	if p != "auto" {
		if _, ok := proxyProviders[p]; !ok {
			writeErr(w, http.StatusBadRequest, "Geçersiz ters proxy türü")
			return
		}
	}
	if err := s.saveProxyPref(p); err != nil {
		writeErr(w, http.StatusInternalServerError, "Proxy tercihi kaydedilemedi")
		return
	}
	s.npmMu.Lock()
	s.proxyGen++
	s.proxyPref = normalizeProxyProvider(p)
	s.npmLastSync = time.Time{}
	s.npmLastAttempt = time.Time{}
	s.npmLastErr = ""
	s.npmMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	_ = s.syncProxy(ctx)
	writeJSON(w, http.StatusOK, s.npmStatusView())
}

func (s *Server) handleProxySync(w http.ResponseWriter, r *http.Request, _ store.Session) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := s.syncProxy(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.npmStatusView())
}
