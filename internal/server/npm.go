package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/netguard"
	"github.com/akdrhmz/alcove/internal/store"
)

type npmConfig struct {
	URL      string `json:"url"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type npmProxyHost struct {
	ID            int      `json:"id"`
	DomainNames   []string `json:"domain_names"`
	ForwardScheme string   `json:"forward_scheme"`
	ForwardHost   string   `json:"forward_host"`
	ForwardPort   int      `json:"forward_port"`
	Enabled       bool     `json:"enabled"`
}

type npmMapping struct {
	ContainerID   string `json:"container_id"`
	ContainerName string `json:"container_name"`
	Domain        string `json:"domain"`
	ForwardHost   string `json:"forward_host"`
	ForwardPort   int    `json:"forward_port"`
}

type npmExternal struct {
	Name   string `json:"name"`
	Domain string `json:"domain"`
}

type npmStatusView struct {
	Configured     bool             `json:"configured"`
	URL            string           `json:"url,omitempty"`
	Email          string           `json:"email,omitempty"`
	HostCount      int              `json:"host_count"`
	MatchedCount   int              `json:"matched_count"`
	LastSync       string           `json:"last_sync,omitempty"`
	LastError      string           `json:"last_error,omitempty"`
	Mappings       []npmMapping     `json:"mappings,omitempty"`
	Externals      []npmExternal    `json:"externals,omitempty"`
	Detected       []proxyDetection `json:"detected,omitempty"`
	Preference     string           `json:"preference,omitempty"`
	Effective      string           `json:"effective,omitempty"`
	EffectiveLabel string           `json:"effective_label,omitempty"`
	Source         string           `json:"source,omitempty"`
}

func (s *Server) npmConfigPath() string {
	return filepath.Join(s.cfg.DataDir, "npm-integration.json")
}

func (s *Server) loadNPMConfig() {
	raw, err := os.ReadFile(s.npmConfigPath())
	if err != nil {
		return
	}
	var cfg npmConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return
	}
	cfg.URL = strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	if cfg.URL == "" || cfg.Email == "" || cfg.Password == "" {
		return
	}
	s.npmMu.Lock()
	s.npmCfg = cfg
	s.npmConfigured = true
	s.npmMu.Unlock()
}

func (s *Server) saveNPMConfig(cfg npmConfig) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	path := s.npmConfigPath()
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func validateNPMURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", errors.New("NPM adresi gerekli")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("NPM adresi http:// veya https:// ile tam bir adres olmalı")
	}
	if u.User != nil {
		return "", errors.New("NPM adresi kullanıcı/parola içermemeli")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	local := strings.EqualFold(host, "localhost") || (ip != nil && (ip.IsLoopback() || ip.IsPrivate()))
	if u.Scheme != "https" && !local {
		return "", errors.New("uzak NPM adresi için https zorunlu; yerel ağ adresleri http olabilir")
	}
	return raw, nil
}

var npmHTTPClient = &http.Client{
	Timeout: 6 * time.Second,
	Transport: &http.Transport{
		DialContext:     netguard.NonLinkLocalDialContext,
		IdleConnTimeout: 30 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func npmHTTP(ctx context.Context, method, target string, payload any, token string) ([]byte, int, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, 0, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := npmHTTPClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("NPM bağlantısı kurulamadı: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

func fetchNPMProxyHosts(ctx context.Context, cfg npmConfig) ([]npmProxyHost, error) {
	base := strings.TrimRight(cfg.URL, "/")
	raw, status, err := npmHTTP(ctx, http.MethodPost, base+"/api/tokens", map[string]string{
		"identity": cfg.Email,
		"secret":   cfg.Password,
	}, "")
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("NPM girişi başarısız (HTTP %d): kullanıcı veya parolayı kontrol et", status)
	}
	var tok struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.Token == "" {
		return nil, errors.New("NPM giriş yanıtı geçersiz")
	}
	raw, status, err = npmHTTP(ctx, http.MethodGet, base+"/api/nginx/proxy-hosts", nil, tok.Token)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("NPM proxy kayıtları okunamadı (HTTP %d)", status)
	}
	var hosts []npmProxyHost
	if err := json.Unmarshal(raw, &hosts); err != nil {
		return nil, errors.New("NPM proxy kayıtları çözümlenemedi")
	}
	return hosts, nil
}

func isLocalForwardHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || h == "host.docker.internal" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func matchNPMHosts(hosts []npmProxyHost, containers []docker.Container, details map[string]docker.ContainerDetail) []npmMapping {
	byName := make(map[string]string)
	byIP := make(map[string]string)
	byPublicPort := make(map[int]string)
	byHostExposed := make(map[int]string)
	names := make(map[string]string)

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

	seen := make(map[string]bool)
	out := make([]npmMapping, 0)
	for _, h := range hosts {
		if !h.Enabled || len(h.DomainNames) == 0 {
			continue
		}
		domain := strings.TrimSpace(h.DomainNames[0])
		if domain == "" {
			continue
		}
		host := strings.TrimSpace(h.ForwardHost)
		low := strings.ToLower(host)
		id := byName[low]
		if id == "" {
			id = byIP[host]
		}
		if id == "" && isLocalForwardHost(host) {
			id = byHostExposed[h.ForwardPort]
		}
		if id == "" && isLocalForwardHost(host) {
			id = byPublicPort[h.ForwardPort]
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, npmMapping{
			ContainerID:   id,
			ContainerName: names[id],
			Domain:        domain,
			ForwardHost:   host,
			ForwardPort:   h.ForwardPort,
		})
	}
	return out
}

func (s *Server) listenPort() int {
	addr := strings.TrimSpace(s.cfg.Listen)
	i := strings.LastIndex(addr, ":")
	if i < 0 || i == len(addr)-1 {
		return 0
	}
	port := 0
	for _, ch := range addr[i+1:] {
		if ch < '0' || ch > '9' {
			return 0
		}
		port = port*10 + int(ch-'0')
	}
	return port
}

func npmExternalLabel(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	if d == "" {
		return domain
	}
	parts := strings.Split(d, ".")
	if len(parts) <= 2 || parts[0] == "www" {
		return "Ana Site"
	}
	switch parts[0] {
	case "s", "go", "link", "links":
		return "Kısa Link"
	case "yedek", "backup", "backups":
		return "Yedek"
	}
	sub := parts[0]
	if sub == "" {
		return domain
	}
	return strings.ToUpper(sub[:1]) + sub[1:]
}

func collectNPMExternals(hosts []npmProxyHost, mappings []npmMapping, selfPort int) []npmExternal {
	mapped := make(map[string]bool, len(mappings))
	for _, m := range mappings {
		mapped[strings.ToLower(m.Domain)] = true
	}
	seen := make(map[string]bool)
	out := make([]npmExternal, 0)
	for _, h := range hosts {
		if !h.Enabled || len(h.DomainNames) == 0 {
			continue
		}
		domain := strings.TrimSpace(h.DomainNames[0])
		if domain == "" {
			continue
		}
		low := strings.ToLower(domain)
		if mapped[low] || seen[low] {
			continue
		}
		if selfPort > 0 && h.ForwardPort == selfPort && isLocalForwardHost(h.ForwardHost) {
			continue
		}
		seen[low] = true
		out = append(out, npmExternal{Name: npmExternalLabel(domain), Domain: domain})
	}
	return out
}

func (s *Server) npmProxyMap() map[string]string {
	s.npmMu.Lock()
	defer s.npmMu.Unlock()
	out := make(map[string]string, len(s.npmMappings))
	for _, m := range s.npmMappings {
		out[m.ContainerID] = "https://" + m.Domain
	}
	return out
}

func (s *Server) npmStatusView() npmStatusView {
	s.npmMu.Lock()
	defer s.npmMu.Unlock()
	v := npmStatusView{
		Configured:   s.npmConfigured,
		HostCount:    s.npmHostCount,
		MatchedCount: len(s.npmMappings),
		LastError:    s.npmLastErr,
		Preference:   normalizeProxyProvider(s.proxyPref),
		Effective:    s.proxyEffective,
		Source:       s.proxySource,
	}
	if s.proxyEffective != "" {
		v.EffectiveLabel = proxyProviders[s.proxyEffective]
	}
	if len(s.proxyDetected) > 0 {
		v.Detected = append([]proxyDetection(nil), s.proxyDetected...)
	}
	if s.npmConfigured {
		v.URL = s.npmCfg.URL
		v.Email = s.npmCfg.Email
	}
	if !s.npmLastSync.IsZero() {
		v.LastSync = s.npmLastSync.Format(time.RFC3339)
	}
	if len(s.npmMappings) > 0 {
		v.Mappings = append([]npmMapping(nil), s.npmMappings...)
	}
	if len(s.npmExternals) > 0 {
		v.Externals = append([]npmExternal(nil), s.npmExternals...)
	}
	return v
}

func (s *Server) handleNPMStatus(w http.ResponseWriter, r *http.Request, _ store.Session) {
	s.ensureProxySync(r.Context())
	writeJSON(w, http.StatusOK, s.npmStatusView())
}

func (s *Server) handleNPMSave(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		URL      string `json:"url"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cleanURL, err := validateNPMURL(body.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	email := strings.TrimSpace(body.Email)
	if email == "" {
		writeErr(w, http.StatusBadRequest, "NPM kullanıcı e-postası gerekli")
		return
	}
	password := body.Password
	if password == "" {
		s.npmMu.Lock()
		if s.npmConfigured && s.npmCfg.URL == cleanURL && s.npmCfg.Email == email {
			password = s.npmCfg.Password
		}
		s.npmMu.Unlock()
	}
	if password == "" {
		writeErr(w, http.StatusBadRequest, "NPM parolası gerekli")
		return
	}
	cfg := npmConfig{URL: cleanURL, Email: email, Password: password}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if _, err := fetchNPMProxyHosts(ctx, cfg); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.saveNPMConfig(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, "NPM ayarı kaydedilemedi")
		return
	}
	s.npmMu.Lock()
	s.proxyGen++
	s.npmCfg = cfg
	s.npmConfigured = true
	s.npmLastSync = time.Time{}
	s.npmLastErr = ""
	s.npmMu.Unlock()
	if err := s.syncProxy(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.npmStatusView())
}

func (s *Server) handleNPMSync(w http.ResponseWriter, r *http.Request, _ store.Session) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := s.syncProxy(ctx); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.npmStatusView())
}

func (s *Server) handleNPMDelete(w http.ResponseWriter, r *http.Request, _ store.Session) {
	if err := os.Remove(s.npmConfigPath()); err != nil && !os.IsNotExist(err) {
		writeErr(w, http.StatusInternalServerError, "NPM ayarı kaldırılamadı")
		return
	}
	s.npmMu.Lock()
	s.proxyGen++
	s.npmCfg = npmConfig{}
	s.npmConfigured = false
	s.npmMappings = nil
	s.npmExternals = nil
	s.npmHostCount = 0
	s.npmLastSync = time.Time{}
	s.npmLastErr = ""
	s.npmMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	_ = s.syncProxy(ctx)
	writeJSON(w, http.StatusOK, s.npmStatusView())
}
