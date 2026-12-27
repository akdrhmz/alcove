package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/akdrhmz/alcove/internal/netguard"
	"hash/fnv"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type CommunityApp struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Source   string `json:"source"` // casaos | runtipi
	IconURL  string `json:"icon_url"`
	Category string `json:"category"`
	Summary  string `json:"summary,omitempty"`
}

type CommunityDetail struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	IconURL     string `json:"icon_url"`
	Description string `json:"description"`
	DefaultPort int    `json:"default_port"`
	Compose     string `json:"compose"`
	Version     string `json:"version,omitempty"`
}

type preview struct {
	digest  [sha256.Size]byte
	version string
}

type cacheBucket struct {
	items      []CommunityApp
	fetchedAt  time.Time
	refreshErr error
}

type CommunityClient struct {
	http        *http.Client
	mu          sync.Mutex
	cache       map[string]cacheBucket
	previews    map[[2]string]preview
	details     map[[2]string]detailCache
	alcove      *alcoveSnapshot
	alcoveErr   error
	alcoveErrAt time.Time
	custom      map[string]*customSnapshot
}

type detailCache struct {
	detail    CommunityDetail
	fetchedAt time.Time
}

// isPublicIP reports whether ip is safe to reach from a catalog/import fetch.
// Only globally routable unicast addresses outside IANA special-purpose ranges
// are accepted (netguard rejects 0.0.0.0/8, 192.0.0.0/24, 198.18.0.0/15,
// 240.0.0.0/4 and the IPv6 special ranges as well).
func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return netguard.IsPublicAddr(addr)
}

// publicOnlyDialContext re-validates resolved addresses at dial time so a
// hostname cannot pass validatePublicHTTPS and later rebind to a private IP.
func publicOnlyDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, addr := range ips {
		if !isPublicIP(addr.IP) {
			return nil, errors.New("özel/yerel IP adresine bağlantı güvenlik nedeniyle engellendi")
		}
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	var lastErr error
	for _, addr := range ips {
		conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(addr.IP.String(), port))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	if lastErr == nil {
		lastErr = errors.New("alan adı adrese çözümlenemedi")
	}
	return nil, lastErr
}

func NewCommunityClient() *CommunityClient {
	return &CommunityClient{
		http: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				DialContext:     publicOnlyDialContext,
				IdleConnTimeout: 30 * time.Second,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("çok fazla yönlendirme")
				}
				return validatePublicHTTPS(req.Context(), req.URL.String())
			},
		},
		cache:   map[string]cacheBucket{},
		details: map[[2]string]detailCache{},
		custom:  map[string]*customSnapshot{},
	}
}

func (c *CommunityClient) HasPackage(source, id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, a := range c.cache[source].items {
		if a.ID == id {
			return true
		}
	}
	return false
}

// A refresh error must never advance the last successful timestamp.
func (c *CommunityClient) List(ctx context.Context, source string, refresh bool) ([]CommunityApp, time.Time, error) {
	if source != "casaos" && source != "runtipi" && source != "umbrel" {
		return nil, time.Time{}, errors.New("bilinmeyen kaynak")
	}
	c.mu.Lock()
	b := c.cache[source]
	c.mu.Unlock()
	if !refresh && len(b.items) > 0 && time.Since(b.fetchedAt) < 30*time.Minute {
		return b.items, b.fetchedAt, b.refreshErr
	}
	items, err := c.fetchList(ctx, source)
	if err == nil && len(items) == 0 {
		err = errors.New("katalog boş")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		b = cacheBucket{items: items, fetchedAt: time.Now().UTC()}
	} else {
		b = c.cache[source]
		if ctx.Err() == nil {
			b.refreshErr = err
		}
	}
	c.cache[source] = b
	return b.items, b.fetchedAt, err
}

func (c *CommunityClient) fetchList(ctx context.Context, source string) ([]CommunityApp, error) {

	var apiURL string
	switch source {
	case "runtipi":
		apiURL = "https://api.github.com/repos/runtipi/runtipi-appstore/contents/apps"
	case "umbrel":
		apiURL = "https://api.github.com/repos/getumbrel/umbrel-apps/contents"
	default:
		apiURL = "https://api.github.com/repos/IceWhaleTech/CasaOS-AppStore/contents/Apps"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Alcove/2.2")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("topluluk mağazasına ulaşılamadı: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("GitHub katalog yanıtı: %s", resp.Status)
	}

	var raw []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw); err != nil {
		return nil, err
	}

	items := make([]CommunityApp, 0, len(raw))
	for _, r := range raw {
		if r.Type != "dir" || strings.HasPrefix(r.Name, ".") || strings.HasPrefix(r.Name, "_") {
			continue
		}
		var iconURL string
		switch source {
		case "runtipi":
			iconURL = fmt.Sprintf("https://raw.githubusercontent.com/runtipi/runtipi-appstore/master/apps/%s/metadata/logo.jpg", url.PathEscape(r.Name))
		case "umbrel":
			iconURL = fmt.Sprintf("https://cdn.jsdelivr.net/gh/selfhst/icons/svg/%s.svg", url.PathEscape(strings.ToLower(r.Name)))
		default:
			iconURL = fmt.Sprintf("https://raw.githubusercontent.com/IceWhaleTech/CasaOS-AppStore/main/Apps/%s/icon.png", url.PathEscape(r.Name))
		}
		items = append(items, CommunityApp{
			ID:       r.Name,
			Name:     prettyAppName(r.Name),
			Source:   source,
			IconURL:  iconURL,
			Category: guessCategory(r.Name),
		})
	}
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })

	return items, nil
}

func (c *CommunityClient) FetchDetail(ctx context.Context, source, id string) (CommunityDetail, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	id = strings.TrimSpace(id)
	if !versionID.MatchString(id) || strings.Contains(id, "..") {
		return CommunityDetail{}, errors.New("geçersiz uygulama kimliği")
	}
	var d CommunityDetail
	var err error
	switch source {
	case "runtipi":
		d, err = c.fetchRuntipiDetail(ctx, id)
	case "umbrel":
		d, err = c.fetchUmbrelDetail(ctx, id)
	case "casaos":
		d, err = c.fetchCasaOSDetail(ctx, id)
	default:
		return d, errors.New("bilinmeyen kaynak")
	}
	if err == nil {
		p := preview{sha256.Sum256([]byte(d.Compose)), d.Version}
		c.mu.Lock()
		if c.previews == nil || len(c.previews) >= 128 {
			c.previews = make(map[[2]string]preview)
		}
		c.previews[[2]string{source, id}] = p
		c.mu.Unlock()
	}
	return d, err
}

// CachedDetail keeps catalog version checks from hitting GitHub on every
// stack list request. On a refresh error the last good detail is still used.
func (c *CommunityClient) CachedDetail(ctx context.Context, source, id string) (CommunityDetail, error) {
	key := [2]string{strings.ToLower(strings.TrimSpace(source)), strings.TrimSpace(id)}
	c.mu.Lock()
	e, ok := c.details[key]
	c.mu.Unlock()
	if ok && time.Since(e.fetchedAt) < 30*time.Minute {
		return e.detail, nil
	}
	d, err := c.FetchDetail(ctx, source, id)
	if err != nil {
		if ok && d.Compose == "" && e.detail.Compose != "" {
			return e.detail, nil
		}
		return CommunityDetail{}, err
	}
	c.mu.Lock()
	if c.details == nil || len(c.details) >= 128 {
		c.details = map[[2]string]detailCache{}
	}
	c.details[key] = detailCache{detail: d, fetchedAt: time.Now().UTC()}
	c.mu.Unlock()
	return d, nil
}

// PreviewVersion only attributes unchanged previews. Eviction means unknown.
func (c *CommunityClient) PreviewVersion(source, id, compose string) string {
	c.mu.Lock()
	p, ok := c.previews[[2]string{source, id}]
	c.mu.Unlock()
	if ok && p.digest == sha256.Sum256([]byte(compose)) {
		return p.version
	}
	return ""
}

func (c *CommunityClient) fetchUmbrelDetail(ctx context.Context, id string) (CommunityDetail, error) {
	compURL := fmt.Sprintf("https://raw.githubusercontent.com/getumbrel/umbrel-apps/master/%s/docker-compose.yml", url.PathEscape(id))
	metaURL := fmt.Sprintf("https://raw.githubusercontent.com/getumbrel/umbrel-apps/master/%s/umbrel-app.yml", url.PathEscape(id))

	body, err := c.fetchText(ctx, compURL)
	if err != nil {
		return CommunityDetail{}, err
	}
	slug := sanitizeStackSlug(id)
	cleaned := strings.ReplaceAll(body, "${APP_DATA_DIR}", "./data")
	cleaned = strings.ReplaceAll(cleaned, "${UMBREL_ROOT}", ".")
	desc := ""
	name := prettyAppName(id)
	port := extractFirstPort(cleaned)
	metaPort := 0
	metaRaw, merr := c.fetchText(ctx, metaURL)
	if merr == nil {
		for _, line := range strings.Split(metaRaw, "\n") {
			tr := strings.TrimSpace(line)
			if strings.HasPrefix(tr, "name:") && name == prettyAppName(id) {
				name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(tr, "name:")), `"'`)
			} else if strings.HasPrefix(tr, "tagline:") {
				desc = strings.Trim(strings.TrimSpace(strings.TrimPrefix(tr, "tagline:")), `"'`)
			} else if strings.HasPrefix(tr, "port:") {
				if p, perr := strconv.Atoi(strings.Trim(strings.TrimSpace(strings.TrimPrefix(tr, "port:")), `"'`)); perr == nil && p > 0 {
					port = p
					metaPort = p
				}
			}
		}
	}
	cleaned = sanitizeUmbrelCompose(cleaned, slug, metaPort)
	if port == 0 && metaPort > 0 {
		port = metaPort
	}
	return CommunityDetail{
		ID:          slug,
		Name:        name,
		Source:      "umbrel",
		Version:     packageVersion("umbrel", metaRaw),
		IconURL:     fmt.Sprintf("https://cdn.jsdelivr.net/gh/selfhst/icons/svg/%s.svg", url.PathEscape(strings.ToLower(id))),
		Description: desc,
		DefaultPort: port,
		Compose:     cleaned,
	}, nil
}

func (c *CommunityClient) fetchCasaOSDetail(ctx context.Context, id string) (CommunityDetail, error) {
	rawURL := fmt.Sprintf("https://raw.githubusercontent.com/IceWhaleTech/CasaOS-AppStore/main/Apps/%s/docker-compose.yml", url.PathEscape(id))
	body, err := c.fetchText(ctx, rawURL)
	if err != nil {
		return CommunityDetail{}, err
	}
	slug := sanitizeStackSlug(id)
	cleaned := sanitizeCasaOSCompose(body, slug)
	port := extractFirstPort(cleaned)
	desc := extractCasaOSDesc(body)
	return CommunityDetail{
		ID:          slug,
		Name:        prettyAppName(id),
		Source:      "casaos",
		Version:     packageVersion("casaos", body),
		IconURL:     fmt.Sprintf("https://raw.githubusercontent.com/IceWhaleTech/CasaOS-AppStore/main/Apps/%s/icon.png", url.PathEscape(id)),
		Description: desc,
		DefaultPort: port,
		Compose:     cleaned,
	}, nil
}

func (c *CommunityClient) fetchRuntipiDetail(ctx context.Context, id string) (CommunityDetail, error) {
	cfgURL := fmt.Sprintf("https://raw.githubusercontent.com/runtipi/runtipi-appstore/master/apps/%s/config.json", url.PathEscape(id))
	compURL := fmt.Sprintf("https://raw.githubusercontent.com/runtipi/runtipi-appstore/master/apps/%s/docker-compose.yml", url.PathEscape(id))

	var meta struct {
		Name      string `json:"name"`
		ShortDesc string `json:"short_desc"`
		Port      int    `json:"port"`
	}
	cfgRaw, err := c.fetchText(ctx, cfgURL)
	if err == nil {
		_ = json.Unmarshal([]byte(cfgRaw), &meta)
	}

	composeRaw, err := c.fetchText(ctx, compURL)
	if err != nil {
		// Runtipi v2 dynamic apps use docker-compose.json instead of yml
		return CommunityDetail{}, fmt.Errorf("bu Runtipi uygulaması dinamik JSON şablonu kullanıyor; CasaOS sekmesinden veya URL içe aktar ile kurabilirsin (%v)", err)
	}
	slug := sanitizeStackSlug(id)
	cleaned := strings.ReplaceAll(composeRaw, "${APP_DATA_DIR}", "./data")
	cleaned = strings.ReplaceAll(cleaned, "${TZ}", "Europe/Istanbul")
	if meta.Port > 0 {
		cleaned = strings.ReplaceAll(cleaned, "${APP_PORT}", strconv.Itoa(meta.Port))
	}
	cleaned = sanitizeRuntipiCompose(cleaned, slug)
	name := meta.Name
	if name == "" {
		name = prettyAppName(id)
	}
	return CommunityDetail{
		ID:          slug,
		Name:        name,
		Source:      "runtipi",
		Version:     packageVersion("runtipi", cfgRaw),
		IconURL:     fmt.Sprintf("https://raw.githubusercontent.com/runtipi/runtipi-appstore/master/apps/%s/metadata/logo.jpg", url.PathEscape(id)),
		Description: meta.ShortDesc,
		DefaultPort: meta.Port,
		Compose:     cleaned,
	}, nil
}

// ImportComposeURL downloads a docker-compose.yml from a public HTTPS URL (with SSRF guard).
func (c *CommunityClient) ImportComposeURL(ctx context.Context, rawURL string) (string, string, error) {
	normalized, err := normalizeGitHubRawURL(rawURL)
	if err != nil {
		return "", "", err
	}
	if err := validatePublicHTTPS(ctx, normalized); err != nil {
		return "", "", err
	}
	body, err := c.fetchText(ctx, normalized)
	if err != nil {
		return "", "", err
	}
	if !strings.Contains(body, "services:") {
		return "", "", errors.New("indirilen dosya geçerli bir docker-compose.yml değil ('services:' bulunamadı)")
	}
	suggested := guessStackNameFromURL(normalized)
	return suggested, body, nil
}

func (c *CommunityClient) fetchText(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Alcove/2.1")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("dosya alınamadı: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// normalizeGitHubRawURL turns github.com/<owner>/<repo>/blob/<branch>/<path> into raw.githubusercontent.com.
func normalizeGitHubRawURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("yalnızca geçerli https:// bağlantıları kabul edilir")
	}
	if strings.EqualFold(u.Host, "github.com") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 5 && parts[2] == "blob" {
			u.Host = "raw.githubusercontent.com"
			u.Path = "/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")
		}
	}
	return u.String(), nil
}

func validatePublicHTTPS(ctx context.Context, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return errors.New("yalnızca https:// adresine izin verilir")
	}
	host := u.Hostname()
	if host == "" || strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return errors.New("yerel ağ adreslerinden içe aktarma engellendi")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("alan adı çözümlenemedi: %s", host)
	}
	for _, ip := range ips {
		if !isPublicIP(ip.IP) {
			return errors.New("özel/yerel IP adreslerine bağlantı güvenlik nedeniyle engellendi")
		}
	}
	return nil
}

// sanitizeCasaOSCompose strips CasaOS-specific x-casaos metadata blocks and resolves $PUID/$PGID/$TZ/$AppID.
func sanitizeCasaOSCompose(raw, slug string) string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	skipIndent := -1
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if skipIndent >= 0 {
			if trimmed != "" && indent <= skipIndent {
				skipIndent = -1
			} else {
				continue
			}
		}
		if strings.HasPrefix(trimmed, "x-casaos:") {
			skipIndent = indent
			continue
		}
		// Replace CasaOS runtime placeholders with sensible defaults
		line = strings.ReplaceAll(line, "$PUID", "1000")
		line = strings.ReplaceAll(line, "$PGID", "1000")
		line = strings.ReplaceAll(line, "$TZ", "Europe/Istanbul")
		line = strings.ReplaceAll(line, "$AppID", slug)
		line = strings.ReplaceAll(line, "/DATA/AppData/"+slug, "./data")
		line = strings.ReplaceAll(line, "/DATA/Media", "./media")
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n")) + "\n"
}

// sanitizeUmbrelCompose makes an Umbrel app compose standalone. Umbrel OS
// routes apps itself and keeps only metadata in the image-less `app_proxy`
// block (APP_HOST/APP_PORT); Docker rejects such a service, so the block is
// removed and the app port is published on the target service when known.
// Leftover Umbrel template variables are resolved with safe defaults because
// umbrelOS normally exports them and bare compose would fail to parse.
func sanitizeUmbrelCompose(raw, slug string, hostPort int) string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	appHost := ""
	appPort := 0
	skipIndent := -1
	envSkip := -1
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if envSkip >= 0 {
			if trimmed == "" || indent > envSkip {
				continue
			}
			envSkip = -1
		}
		if skipIndent >= 0 {
			if trimmed != "" && indent <= skipIndent {
				skipIndent = -1
			} else {
				if strings.HasPrefix(trimmed, "APP_HOST:") {
					appHost = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "APP_HOST:")), `"'`)
				} else if strings.HasPrefix(trimmed, "APP_PORT:") {
					appPort, _ = strconv.Atoi(strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "APP_PORT:")), `"'`))
				}
				continue
			}
		}
		if trimmed == "app_proxy:" && indent >= 1 && indent <= 6 {
			skipIndent = indent
			continue
		}
		if strings.HasPrefix(trimmed, "env_file:") {
			// Umbrel ships these files next to the app; they do not exist in a
			// standalone stack, and Compose aborts on a missing env file.
			if trimmed == "env_file:" {
				envSkip = indent
			}
			continue
		}
		if indent == 0 && strings.HasPrefix(trimmed, "version:") {
			continue
		}
		out = append(out, line)
	}
	if hostPort >= 1 && hostPort <= 65535 && appPort >= 1 && appPort <= 65535 {
		service := strings.TrimSuffix(appHost, "_1")
		if strings.HasPrefix(service, slug+"_") {
			service = strings.TrimPrefix(service, slug+"_")
		}
		if i, childIndent := findUmbrelServiceLine(out, service); i >= 0 && childIndent > 0 {
			if !umbrelServiceHasPorts(out, i) {
				pad := strings.Repeat(" ", childIndent)
				insert := []string{pad + "ports:", pad + "  - \"" + strconv.Itoa(hostPort) + ":" + strconv.Itoa(appPort) + "\""}
				out = append(out[:i+1], append(insert, out[i+1:]...)...)
			}
		}
	}
	return resolveComposeVars(strings.TrimSpace(strings.Join(out, "\n"))+"\n", slug)
}

func umbrelIndentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

// findUmbrelServiceLine locates the service block and the indentation its
// child keys use (Umbrel templates are not always indented by two spaces).
func findUmbrelServiceLine(lines []string, service string) (int, int) {
	if service != "" {
		for i, line := range lines {
			ind := umbrelIndentOf(line)
			if ind >= 1 && ind <= 4 && strings.TrimSpace(line) == service+":" {
				return i, umbrelChildIndent(lines, i)
			}
		}
	}
	// Fallback: first service under `services:` that has an image.
	inServices := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		ind := umbrelIndentOf(line)
		if strings.HasPrefix(line, "services:") {
			inServices = true
			continue
		}
		if !inServices {
			continue
		}
		if trimmed != "" && ind == 0 {
			break
		}
		if ind >= 1 && ind <= 4 && strings.HasSuffix(trimmed, ":") {
			for j := i + 1; j < len(lines); j++ {
				if strings.TrimSpace(lines[j]) == "" {
					continue
				}
				if umbrelIndentOf(lines[j]) <= ind {
					break
				}
				if strings.HasPrefix(strings.TrimSpace(lines[j]), "image:") {
					return i, umbrelChildIndent(lines, i)
				}
			}
		}
	}
	return -1, 0
}

func umbrelChildIndent(lines []string, i int) int {
	base := umbrelIndentOf(lines[i])
	for j := i + 1; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == "" {
			continue
		}
		if ind := umbrelIndentOf(lines[j]); ind > base {
			return ind
		}
		break
	}
	return base + 2
}

func umbrelServiceHasPorts(lines []string, i int) bool {
	base := umbrelIndentOf(lines[i])
	for j := i + 1; j < len(lines); j++ {
		l := lines[j]
		if strings.TrimSpace(l) == "" {
			continue
		}
		if umbrelIndentOf(l) <= base {
			break
		}
		if strings.HasPrefix(strings.TrimSpace(l), "ports:") {
			return true
		}
	}
	return false
}

// resolveComposeVars replaces leftover ${VAR} / $VAR references that umbrelOS
// or Runtipi would normally export. Required-variable forms (${VAR:?msg}) and
// plain references get deterministic, type-appropriate defaults so the YAML
// passes Compose validation instead of aborting the install. `$$` escapes and
// explicitly defaulted forms (${VAR:-x}) keep their meaning.
func resolveComposeVars(s, slug string) string {
	secrets := map[string]string{}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c != '$' {
			b.WriteByte(c)
			i++
			continue
		}
		if i+1 < len(s) && s[i+1] == '$' {
			b.WriteString("$$")
			i += 2
			continue
		}
		if i+1 < len(s) && s[i+1] == '{' {
			j := i + 2
			for j < len(s) && isComposeVarChar(s[j], j == i+2) {
				j++
			}
			name := s[i+2 : j]
			if name != "" {
				if j < len(s) && s[j] == '}' {
					b.WriteString(composeVarValue(name, slug, "", secrets))
					i = j + 1
					continue
				}
				if end := strings.IndexByte(s[j:], '}'); end > 0 && isComposeVarSpec(s[j:j+end]) {
					b.WriteString(composeVarValue(name, slug, s[j:j+end], secrets))
					i = j + end + 1
					continue
				}
			}
			b.WriteByte(c)
			i++
			continue
		}
		if i+1 < len(s) && (s[i+1] == '_' || (s[i+1] >= 'A' && s[i+1] <= 'Z')) {
			j := i + 1
			for j < len(s) && (s[j] == '_' || (s[j] >= 'A' && s[j] <= 'Z') || (s[j] >= '0' && s[j] <= '9')) {
				j++
			}
			if j-(i+1) >= 2 {
				b.WriteString(composeVarValue(s[i+1:j], slug, "", secrets))
				i = j
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func isComposeVarChar(c byte, first bool) bool {
	if c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
		return true
	}
	return !first && c >= '0' && c <= '9'
}

func isComposeVarSpec(spec string) bool {
	return strings.HasPrefix(spec, ":-") || strings.HasPrefix(spec, ":?") || strings.HasPrefix(spec, "-") || strings.HasPrefix(spec, "?")
}

func composeVarValue(name, slug, spec string, secrets map[string]string) string {
	switch {
	case strings.HasPrefix(spec, ":-"):
		return yamlSafeDefault(spec[2:])
	case strings.HasPrefix(spec, "-"):
		return yamlSafeDefault(spec[1:])
	}
	if isSecretVarName(name) {
		// Random per installation, shared across repeated uses of the same
		// variable in one compose file. Never derived from public slug/name.
		key := strings.ToUpper(name)
		if v, ok := secrets[key]; ok {
			return v
		}
		v := randomSecretValue()
		secrets[key] = v
		return v
	}
	return composeVarDefault(name, slug)
}

func isSecretVarName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "password") || strings.Contains(n, "passwd") || strings.Contains(n, "passphrase") ||
		strings.HasSuffix(n, "_pass") || strings.Contains(n, "secret") || strings.Contains(n, "token") ||
		strings.Contains(n, "seed") || strings.Contains(n, "macaroon") || strings.Contains(n, "hidden_service") ||
		strings.HasSuffix(n, "_key") || strings.Contains(n, "apikey")
}

// randomSecretValue returns a 128-bit random secret suitable for a compose
// environment variable (hex, prefixed so it is recognisably generated).
func randomSecretValue() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		sum := sha256.Sum256([]byte(fmt.Sprintf("fallback:%d:%p", time.Now().UnixNano(), &b)))
		return "hc" + hex.EncodeToString(sum[:16])
	}
	return "hc" + hex.EncodeToString(b)
}

// yamlSafeDefault quotes defaults that YAML would read as a list, mapping or
// other non-string type (Compose rejects those in environment values).
func yamlSafeDefault(v string) string {
	t := strings.TrimSpace(v)
	if t == "" {
		return v
	}
	switch t[0] {
	case '[', '{', '&', '*', '!', '|', '>', '%', '@', '`', '\'', '"':
		return strconv.Quote(v)
	}
	if strings.Contains(t, ": ") || strings.HasPrefix(t, "- ") {
		return strconv.Quote(v)
	}
	return v
}

// fixRuntipiDepends repairs depends_on entries that name a service the
// template does not define (for example a renamed database service): the
// closest service containing the same name parts is used, otherwise the
// entry is dropped so Compose does not reject the project.
func fixRuntipiDepends(lines []string) []string {
	services := map[string]bool{}
	inServices := false
	for _, l := range lines {
		if strings.HasPrefix(l, "services:") {
			inServices = true
			continue
		}
		if !inServices {
			continue
		}
		t := strings.TrimSpace(l)
		ind := umbrelIndentOf(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if ind == 0 {
			break
		}
		if ind == 2 && strings.HasSuffix(t, ":") && !strings.HasPrefix(t, "-") {
			services[strings.TrimSuffix(t, ":")] = true
		}
	}
	if len(services) == 0 {
		return lines
	}
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		ind := umbrelIndentOf(l)
		if t != "depends_on:" {
			out = append(out, l)
			continue
		}
		j := i + 1
		var kept []string
		for j < len(lines) {
			tj := strings.TrimSpace(lines[j])
			ij := umbrelIndentOf(lines[j])
			if tj == "" {
				j++
				continue
			}
			if ij <= ind {
				break
			}
			if strings.HasPrefix(tj, "- ") {
				name := strings.TrimSpace(strings.TrimPrefix(tj, "- "))
				if services[name] {
					kept = append(kept, lines[j])
				} else if m := matchService(name, services); m != "" {
					kept = append(kept, strings.Repeat(" ", ij)+"- "+m)
				}
				j++
				continue
			}
			if idx := strings.Index(tj, ":"); idx > 0 {
				name := strings.TrimSpace(tj[:idx])
				k := j + 1
				for k < len(lines) {
					tk := strings.TrimSpace(lines[k])
					if tk == "" {
						k++
						continue
					}
					if umbrelIndentOf(lines[k]) <= ij {
						break
					}
					k++
				}
				if services[name] {
					kept = append(kept, lines[j:k]...)
				} else if m := matchService(name, services); m != "" {
					kept = append(kept, strings.Replace(lines[j], name+":", m+":", 1))
					kept = append(kept, lines[j+1:k]...)
				}
				j = k
				continue
			}
			j++
		}
		if len(kept) > 0 {
			out = append(out, l)
			out = append(out, kept...)
		}
		i = j - 1
	}
	return out
}

func matchService(name string, services map[string]bool) string {
	want := strings.Split(name, "-")
	best := ""
	for s := range services {
		parts := strings.Split(s, "-")
		ok := true
		for _, w := range want {
			found := false
			for _, p := range parts {
				if p == w {
					found = true
					break
				}
			}
			if !found {
				ok = false
				break
			}
		}
		if ok && (best == "" || len(s) < len(best)) {
			best = s
		}
	}
	return best
}

// composeVarDefault returns a type-appropriate placeholder for a template
// variable (ports stay inside a private high range). Secret variables are
// generated with crypto/rand; see isSecretVarName/randomSecretValue.
func composeVarDefault(name, slug string) string {
	n := strings.ToLower(name)
	switch {
	case isSecretVarName(name):
		return randomSecretValue()
	case strings.Contains(n, "dir"), strings.Contains(n, "path"), strings.Contains(n, "folder"), strings.Contains(n, "mount"):
		return "./data"
	case strings.Contains(n, "port"):
		h := fnv.New32a()
		_, _ = h.Write([]byte(slug + "|" + name))
		return strconv.Itoa(20000 + int(h.Sum32()%10000))
	case strings.Contains(n, "ip"):
		return "127.0.0.1"
	case strings.Contains(n, "domain"), strings.Contains(n, "hostname"), strings.Contains(n, "host"):
		return "localhost"
	case strings.Contains(n, "network"):
		return "mainnet"
	case strings.Contains(n, "url"), strings.Contains(n, "origin"), strings.Contains(n, "uri"):
		return "http://localhost"
	case strings.Contains(n, "user"):
		return "umbrel"
	case strings.Contains(n, "ifaces"), strings.Contains(n, "interface"):
		return "eth0"
	case strings.Contains(n, "debug"):
		return "false"
	}
	return "umbrel"
}

var (
	portColonRe = regexp.MustCompile(`["']?(\d{2,5}):\d{2,5}`)
	portPubRe   = regexp.MustCompile(`published:\s*["']?(\d{2,5})["']?`)
	trDescRe    = regexp.MustCompile(`tr_TR:\s*["']?(.+?)["']?\s*$`)
	enDescRe    = regexp.MustCompile(`en_US:\s*["']?(.+?)["']?\s*$`)
)

func extractFirstPort(compose string) int {
	if m := portPubRe.FindStringSubmatch(compose); len(m) == 2 {
		if p, err := strconv.Atoi(m[1]); err == nil && p > 0 && p < 65536 {
			return p
		}
	}
	if m := portColonRe.FindStringSubmatch(compose); len(m) == 2 {
		if p, err := strconv.Atoi(m[1]); err == nil && p > 0 && p < 65536 {
			return p
		}
	}
	return 8080
}

func extractCasaOSDesc(raw string) string {
	// Look for tagline block first
	idx := strings.Index(raw, "tagline:")
	if idx < 0 {
		idx = strings.Index(raw, "description:")
	}
	if idx < 0 {
		return ""
	}
	seg := raw[idx:]
	if len(seg) > 1500 {
		seg = seg[:1500]
	}
	for _, line := range strings.Split(seg, "\n") {
		if m := trDescRe.FindStringSubmatch(strings.TrimSpace(line)); len(m) == 2 && !strings.HasPrefix(m[1], "|") {
			return strings.Trim(m[1], `"'`)
		}
	}
	for _, line := range strings.Split(seg, "\n") {
		if m := enDescRe.FindStringSubmatch(strings.TrimSpace(line)); len(m) == 2 && !strings.HasPrefix(m[1], "|") {
			return strings.Trim(m[1], `"'`)
		}
	}
	return ""
}

// sanitizeRuntipiCompose drops the obsolete version key and Runtipi's shared
// network reference (tipi_main_network is created outside the compose file,
// so Compose rejects it as undefined). Services then share the project's
// default network, which is all a single-host stack needs. It also repairs
// the list-of-maps environment form (Compose requires KEY=value strings),
// drops missing env_file references and resolves leftover template variables.
func sanitizeRuntipiCompose(raw, slug string) string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	envIndent := -1
	envSkip := -1
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if envSkip >= 0 {
			if trimmed == "" || indent > envSkip {
				continue
			}
			envSkip = -1
		}
		if indent == 0 && strings.HasPrefix(trimmed, "version:") {
			continue
		}
		if trimmed == "networks:" {
			j := i + 1
			var items []string
			for j < len(lines) {
				t := strings.TrimSpace(lines[j])
				if t == "" {
					j++
					continue
				}
				if len(lines[j])-len(strings.TrimLeft(lines[j], " ")) <= indent {
					break
				}
				if strings.TrimSpace(strings.TrimPrefix(t, "-")) != "tipi_main_network" {
					items = append(items, lines[j])
				}
				j++
			}
			if len(items) > 0 {
				out = append(out, line)
				out = append(out, items...)
			}
			i = j - 1
			continue
		}
		if strings.HasPrefix(trimmed, "env_file:") {
			if trimmed == "env_file:" {
				envSkip = indent
			}
			continue
		}
		if strings.Contains(line, "network-mode:") {
			line = strings.Replace(line, "network-mode:", "network_mode:", 1)
			trimmed = strings.TrimSpace(line)
		}
		if envIndent >= 0 {
			if trimmed != "" && indent <= envIndent {
				envIndent = -1
			} else if strings.HasPrefix(trimmed, "- ") {
				if conv, ok := runtipiEnvItem(trimmed); ok {
					line = strings.Repeat(" ", indent) + conv
				}
			}
		}
		if trimmed == "environment:" {
			envIndent = indent
		}
		out = append(out, line)
	}
	out = fixRuntipiDepends(out)
	return resolveComposeVars(strings.TrimSpace(strings.Join(out, "\n"))+"\n", slug)
}

// runtipiEnvItem converts a legacy "- KEY: value" list-map entry into the
// compose-spec "- KEY=value" string form.
func runtipiEnvItem(trimmed string) (string, bool) {
	item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
	if item == "" || strings.Contains(item, "=") {
		return "", false
	}
	idx := strings.Index(item, ":")
	if idx <= 0 {
		return "", false
	}
	key := item[:idx]
	for i := 0; i < len(key); i++ {
		if !isComposeVarChar(key[i], i == 0) {
			return "", false
		}
	}
	val := strings.TrimSpace(item[idx+1:])
	val = strings.Trim(val, `"'`)
	return "- " + key + "=" + val, true
}

func sanitizeStackSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "app"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func prettyAppName(raw string) string {
	s := strings.ReplaceAll(raw, "-", " ")
	s = strings.ReplaceAll(s, "_", " ")
	return strings.TrimSpace(s)
}

func guessCategory(name string) string {
	s := strings.ToLower(name)
	switch {
	case strings.Contains(s, "immich") || strings.Contains(s, "photoprism") || strings.Contains(s, "piwigo") || strings.Contains(s, "lychee") || strings.Contains(s, "photoview") || strings.Contains(s, "pigallery") || strings.Contains(s, "chevereto"):
		return "photos"
	case strings.Contains(s, "vault") || strings.Contains(s, "bitwarden") || strings.Contains(s, "keepass") || strings.Contains(s, "passbolt") || strings.Contains(s, "authelia") || strings.Contains(s, "keycloak") || strings.Contains(s, "authentik"):
		return "security"
	case strings.Contains(s, "ollama") || strings.Contains(s, "open-webui") || strings.Contains(s, "openwebui") || strings.Contains(s, "librechat") || strings.Contains(s, "lobe-chat") || strings.Contains(s, "perplexica") || strings.Contains(s, "stable-diffusion") || strings.Contains(s, "comfyui") || strings.Contains(s, "localai"):
		return "ai"
	case strings.Contains(s, "jellyfin") || s == "plex" || strings.HasPrefix(s, "plex-") || strings.HasPrefix(s, "plex_") || strings.Contains(s, "emby") || strings.Contains(s, "navidrome") || strings.Contains(s, "audiobook") || strings.Contains(s, "sonarr") || strings.Contains(s, "radarr") || strings.Contains(s, "lidarr") || strings.Contains(s, "torrent"):
		return "media"
	case strings.Contains(s, "adguard") || strings.Contains(s, "pihole") || strings.Contains(s, "nginx") || strings.Contains(s, "wireguard") || strings.Contains(s, "tailscale") || strings.Contains(s, "cloudflare") || strings.Contains(s, "traefik"):
		return "network"
	case strings.Contains(s, "nextcloud") || strings.HasPrefix(s, "file") || strings.Contains(s, "sync") || strings.Contains(s, "alist") || strings.Contains(s, "owncloud") || strings.Contains(s, "duplicati"):
		return "storage"
	case strings.Contains(s, "kuma") || strings.Contains(s, "grafana") || strings.Contains(s, "dozzle") || strings.Contains(s, "netdata") || strings.Contains(s, "beszel") || strings.Contains(s, "prometheus"):
		return "monitoring"
	case strings.Contains(s, "home") || strings.Contains(s, "zigbee") || strings.Contains(s, "mqtt") || strings.Contains(s, "frigate"):
		return "smarthome"
	case strings.Contains(s, "pdf") || strings.Contains(s, "paperless") || strings.Contains(s, "n8n") || strings.Contains(s, "affine") || strings.Contains(s, "budget") || strings.Contains(s, "memos") || strings.Contains(s, "freshrss") || strings.Contains(s, "mealie") || strings.Contains(s, "actual"):
		return "productivity"
	default:
		return "tools"
	}
}

func guessStackNameFromURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "imported-app"
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := len(parts) - 2; i >= 0; i-- {
		p := strings.ToLower(parts[i])
		if p != "" && p != "main" && p != "master" && p != "apps" && p != "deploy" {
			return sanitizeStackSlug(p)
		}
	}
	return "imported-app"
}
