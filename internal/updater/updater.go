package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/akdrhmz/alcove/internal/netguard"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Target is one unique container image to check.
type Target struct {
	Image        string
	LocalDigests []string
	LocalError   string
}

// ImageCheck is the update status of one image.
type ImageCheck struct {
	Image           string `json:"image"`
	Registry        string `json:"registry,omitempty"`
	Tag             string `json:"tag,omitempty"`
	LocalDigest     string `json:"local_digest,omitempty"`
	RemoteDigest    string `json:"remote_digest,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
	Error           string `json:"error,omitempty"`
}

// Result is a complete scan snapshot.
type Result struct {
	CheckedAt string       `json:"checked_at"`
	Checked   int          `json:"checked"`
	Updates   int          `json:"updates"`
	Errors    int          `json:"errors"`
	Error     string       `json:"error,omitempty"`
	Items     []ImageCheck `json:"items"`
}

// ImageRef is a parsed registry image reference.
type ImageRef struct {
	Raw        string
	Registry   string
	Repository string
	Tag        string
	Digest     string
}

var refPattern = regexp.MustCompile(`^[a-zA-Z0-9._/:@-]+$`)

// ParseRef parses Docker Hub short names and explicit registry references.
func ParseRef(raw string) (ImageRef, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || !refPattern.MatchString(raw) {
		return ImageRef{}, fmt.Errorf("geçersiz imaj adı")
	}
	ref := ImageRef{Raw: raw}
	name := raw
	if i := strings.IndexByte(name, '@'); i >= 0 {
		ref.Digest = name[i+1:]
		name = name[:i]
	}
	parts := strings.Split(name, "/")
	if len(parts) > 1 && (strings.Contains(parts[0], ".") || strings.Contains(parts[0], ":") || parts[0] == "localhost") {
		ref.Registry = parts[0]
		ref.Repository = strings.Join(parts[1:], "/")
	} else {
		ref.Registry = "registry-1.docker.io"
		ref.Repository = name
		if !strings.Contains(ref.Repository, "/") {
			ref.Repository = "library/" + ref.Repository
		}
	}
	if ref.Registry == "docker.io" || ref.Registry == "index.docker.io" {
		ref.Registry = "registry-1.docker.io"
	}
	slash := strings.LastIndexByte(ref.Repository, '/')
	colon := strings.LastIndexByte(ref.Repository, ':')
	if colon > slash {
		ref.Tag = ref.Repository[colon+1:]
		ref.Repository = ref.Repository[:colon]
	} else {
		ref.Tag = "latest"
	}
	if ref.Repository == "" || ref.Tag == "" {
		return ImageRef{}, fmt.Errorf("geçersiz imaj adı")
	}
	return ref, nil
}

func digestFromRepoDigest(s string) string {
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		return s[i+1:]
	}
	return ""
}

func digestInLocal(remote string, locals []string) bool {
	for _, l := range locals {
		if digestFromRepoDigest(l) == remote {
			return true
		}
	}
	return false
}

func localDigestLabel(locals []string) string {
	for _, l := range locals {
		if d := digestFromRepoDigest(l); d != "" {
			return d
		}
	}
	return ""
}

type bearerChallenge struct {
	Realm   string
	Service string
	Scope   string
}

var authParamPattern = regexp.MustCompile(`([a-zA-Z]+)="([^"]*)"`)

func parseBearerChallenge(header string) (bearerChallenge, bool) {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(header)), "bearer ") {
		return bearerChallenge{}, false
	}
	var c bearerChallenge
	for _, m := range authParamPattern.FindAllStringSubmatch(header, -1) {
		switch strings.ToLower(m[1]) {
		case "realm":
			c.Realm = m[2]
		case "service":
			c.Service = m[2]
		case "scope":
			c.Scope = m[2]
		}
	}
	return c, c.Realm != ""
}

func isPublicUpdaterIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return netguard.IsPublicAddr(addr)
}

func publicOnlyUpdaterDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, errors.New("token alan adı çözümlenemedi")
	}
	for _, addr := range ips {
		if !isPublicUpdaterIP(addr.IP) {
			return nil, errors.New("token adresi özel veya yerel bir IP'ye çözümlendi")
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
		lastErr = errors.New("token alan adına bağlanılamadı")
	}
	return nil, lastErr
}

func validateBearerRealm(ctx context.Context, raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("token adresi geçersiz")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("token alan adı çözümlenemedi")
	}
	for _, addr := range ips {
		if !isPublicUpdaterIP(addr.IP) {
			return nil, errors.New("token adresi özel veya yerel bir IP'ye çözümlendi")
		}
	}
	return u, nil
}

func fetchBearerToken(ctx context.Context, ch bearerChallenge) (string, error) {
	u, err := validateBearerRealm(ctx, ch.Realm)
	if err != nil {
		return "", err
	}
	q := u.Query()
	if ch.Service != "" {
		q.Set("service", ch.Service)
	}
	if ch.Scope != "" {
		q.Set("scope", ch.Scope)
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			DialContext:     publicOnlyUpdaterDialContext,
			IdleConnTimeout: 30 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("çok fazla token yönlendirmesi")
			}
			_, err := validateBearerRealm(req.Context(), req.URL.String())
			return err
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("kimlik doğrulama başarısız (HTTP %d)", resp.StatusCode)
	}
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body); err != nil {
		return "", fmt.Errorf("token yanıtı okunamadı")
	}
	tok := body.Token
	if tok == "" {
		tok = body.AccessToken
	}
	if tok == "" {
		return "", fmt.Errorf("token boş")
	}
	return tok, nil
}

func fetchManifestDigest(ctx context.Context, client *http.Client, ref ImageRef) (string, error) {
	manifestURL := fmt.Sprintf("https://%s/v2/%s/manifests/%s", ref.Registry, ref.Repository, url.PathEscape(ref.Tag))
	accept := strings.Join([]string{
		"application/vnd.oci.image.index.v1+json",
		"application/vnd.oci.image.manifest.v1+json",
		"application/vnd.docker.distribution.manifest.list.v2+json",
		"application/vnd.docker.distribution.manifest.v2+json",
	}, ", ")
	doReq := func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", accept)
		req.Header.Set("User-Agent", "Alcove-ImageUpdateCheck/1.0")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return client.Do(req)
	}
	resp, err := doReq("")
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		ch, ok := parseBearerChallenge(resp.Header.Get("WWW-Authenticate"))
		resp.Body.Close()
		if !ok {
			return "", fmt.Errorf("kayıt defteri kimlik doğrulaması desteklenmiyor")
		}
		if ch.Scope == "" {
			ch.Scope = "repository:" + ref.Repository + ":pull"
		}
		token, err := fetchBearerToken(ctx, ch)
		if err != nil {
			return "", err
		}
		resp, err = doReq(token)
		if err != nil {
			return "", err
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("manifest alınamadı (HTTP %d)", resp.StatusCode)
	}
	digest := strings.TrimSpace(resp.Header.Get("Docker-Content-Digest"))
	if digest == "" {
		return "", fmt.Errorf("imaj özeti (digest) bulunamadı")
	}
	return digest, nil
}

// CheckOne checks one image against its registry. It never mutates local images.
func CheckOne(ctx context.Context, client *http.Client, t Target) ImageCheck {
	out := ImageCheck{Image: t.Image}
	ref, err := ParseRef(t.Image)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Registry = ref.Registry
	out.Tag = ref.Tag
	out.LocalDigest = localDigestLabel(t.LocalDigests)
	if t.LocalError != "" {
		out.Error = "yerel imaj okunamadı"
		return out
	}
	if ref.Digest != "" {
		out.RemoteDigest = ref.Digest
		return out
	}
	if out.LocalDigest == "" {
		out.Error = "yerel RepoDigest yok"
		return out
	}
	digest, err := fetchManifestDigest(ctx, client, ref)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.RemoteDigest = digest
	out.UpdateAvailable = digest != "" && !digestInLocal(digest, t.LocalDigests)
	return out
}

// CheckAll checks unique image targets concurrently and returns a stable snapshot.
func CheckAll(ctx context.Context, targets []Target) Result {
	res := Result{CheckedAt: time.Now().UTC().Format(time.RFC3339), Items: make([]ImageCheck, 0, len(targets))}
	// Registry manifest requests use the same public-only dialer and redirect
	// validation as the bearer-token client, so a malicious image reference or
	// registry redirect cannot reach internal services (SSRF).
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			DialContext:         publicOnlyUpdaterDialContext,
			IdleConnTimeout:     30 * time.Second,
			TLSHandshakeTimeout: 10 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("çok fazla manifest yönlendirmesi")
			}
			_, err := validateBearerRealm(req.Context(), req.URL.String())
			return err
		},
	}
	items := make([]ImageCheck, len(targets))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t Target) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				items[i] = ImageCheck{Image: t.Image, Error: "zaman aşımı"}
				return
			}
			items[i] = CheckOne(ctx, client, t)
		}(i, t)
	}
	wg.Wait()
	res.Items = items
	res.Checked = len(items)
	for _, it := range items {
		if it.UpdateAvailable {
			res.Updates++
		}
		if it.Error != "" {
			res.Errors++
		}
	}
	sort.Slice(res.Items, func(i, j int) bool { return res.Items[i].Image < res.Items[j].Image })
	return res
}
