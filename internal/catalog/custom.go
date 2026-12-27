package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// Custom store sources follow the akdrhmz/alcove-apps layout: a single
// index.json (schema: 1) plus apps/<id>/compose.yaml relative to it.

type CustomApp struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category,omitempty"`
	TaglineTR   string `json:"tagline_tr,omitempty"`
	TaglineEN   string `json:"tagline_en,omitempty"`
	DescTR      string `json:"desc_tr,omitempty"`
	DescEN      string `json:"desc_en,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Logo        string `json:"logo,omitempty"`
	Tone        string `json:"tone,omitempty"`
	IconURL     string `json:"icon_url,omitempty"`
	DefaultPort int    `json:"default_port"`
	Version     string `json:"version,omitempty"`
}

type CustomCatalog struct {
	Name      string      `json:"name"`
	Revision  string      `json:"revision,omitempty"`
	Items     []CustomApp `json:"items"`
	FetchedAt time.Time   `json:"fetched_at"`
}

type CustomDetail struct {
	CustomApp
	Compose string `json:"compose"`
}

type customSourceIndex struct {
	Schema   int          `json:"schema"`
	Name     string       `json:"name"`
	Revision string       `json:"revision"`
	Apps     []alcoveMeta `json:"apps"`
}

type customSnapshot struct {
	catalog    CustomCatalog
	paths      map[string]string
	fetchedAt  time.Time
	refreshErr error
	errorAt    time.Time
}

const (
	customCatalogTTL       = 30 * time.Minute
	customCatalogErrTTL    = 2 * time.Minute
	maxCustomSourcesCached = 16
	maxCustomSourceURL     = 500
)

var (
	customSourcePathRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,159}$`)
	customSourceLogoRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,60}$`)
)

// validateCustomSourceURL normalizes a user supplied catalog URL and applies
// the public-HTTPS guard used by compose imports. Replaced in tests.
var validateCustomSourceURL = func(ctx context.Context, raw string) (string, error) {
	normalized, err := normalizeGitHubRawURL(raw)
	if err != nil {
		return "", err
	}
	if len(normalized) > maxCustomSourceURL {
		return "", errors.New("kaynak adresi çok uzun")
	}
	if err := validatePublicHTTPS(ctx, normalized); err != nil {
		return "", err
	}
	return normalized, nil
}

// CustomCatalog lists a third-party index.json with the same validation and
// caching model as the Alcove catalog. A refresh error keeps the last good
// snapshot and reports the error alongside it.
func (c *CommunityClient) CustomCatalog(ctx context.Context, rawURL string, refresh bool) (CustomCatalog, error) {
	normalized, err := validateCustomSourceURL(ctx, strings.TrimSpace(rawURL))
	if err != nil {
		return CustomCatalog{}, err
	}
	c.mu.Lock()
	snap := c.custom[normalized]
	var errAt time.Time
	var lastErr error
	if snap != nil {
		errAt, lastErr = snap.errorAt, snap.refreshErr
	}
	c.mu.Unlock()
	if !refresh && snap != nil && len(snap.catalog.Items) > 0 && time.Since(snap.fetchedAt) < customCatalogTTL {
		return snap.catalog, nil
	}
	if !refresh && !errAt.IsZero() && time.Since(errAt) < customCatalogErrTTL {
		if snap != nil && len(snap.catalog.Items) > 0 {
			return snap.catalog, lastErr
		}
		if lastErr != nil {
			return CustomCatalog{}, lastErr
		}
	}
	cat, paths, err := c.fetchCustomCatalog(ctx, normalized)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		now := time.Now().UTC()
		if snap != nil && len(snap.catalog.Items) > 0 {
			snap.refreshErr = err
			snap.errorAt = now
			return snap.catalog, err
		}
		if c.custom == nil || len(c.custom) >= maxCustomSourcesCached {
			c.custom = map[string]*customSnapshot{}
		}
		c.custom[normalized] = &customSnapshot{refreshErr: err, errorAt: now}
		return CustomCatalog{}, err
	}
	if c.custom == nil || len(c.custom) >= maxCustomSourcesCached {
		c.custom = map[string]*customSnapshot{}
	}
	c.custom[normalized] = &customSnapshot{catalog: cat, paths: paths, fetchedAt: cat.FetchedAt}
	return cat, nil
}

func (c *CommunityClient) fetchCustomCatalog(ctx context.Context, normalized string) (CustomCatalog, map[string]string, error) {
	raw, err := c.fetchText(ctx, normalized)
	if err != nil {
		return CustomCatalog{}, nil, fmt.Errorf("kaynak kataloğu alınamadı: %w", err)
	}
	var idx customSourceIndex
	if err := json.Unmarshal([]byte(raw), &idx); err != nil {
		return CustomCatalog{}, nil, errors.New("kaynak kataloğu geçerli bir JSON değil")
	}
	if idx.Schema != 1 {
		return CustomCatalog{}, nil, fmt.Errorf("desteklenmeyen kaynak şeması: %d (schema: 1 gerekli)", idx.Schema)
	}
	if len(idx.Apps) == 0 {
		return CustomCatalog{}, nil, errors.New("kaynak kataloğu boş")
	}
	name := strings.TrimSpace(idx.Name)
	if name == "" {
		if u, perr := url.Parse(normalized); perr == nil {
			name = u.Host
		}
	}
	if rs := []rune(name); len(rs) > 60 {
		name = string(rs[:60])
	}
	rev := strings.TrimSpace(idx.Revision)
	if rev != "" && !versionValue.MatchString(rev) {
		return CustomCatalog{}, nil, errors.New("geçersiz katalog revizyonu")
	}
	seen := make(map[string]bool, len(idx.Apps))
	items := make([]CustomApp, 0, len(idx.Apps))
	paths := make(map[string]string, len(idx.Apps))
	for _, a := range idx.Apps {
		if !versionID.MatchString(a.ID) || strings.Contains(a.ID, "..") || seen[a.ID] {
			return CustomCatalog{}, nil, fmt.Errorf("geçersiz ya da yinelenen uygulama kimliği: %q", a.ID)
		}
		seen[a.ID] = true
		if strings.TrimSpace(a.Name) == "" {
			return CustomCatalog{}, nil, fmt.Errorf("%s: ad eksik", a.ID)
		}
		if a.DefaultPort <= 0 || a.DefaultPort > 65535 {
			return CustomCatalog{}, nil, fmt.Errorf("%s: geçersiz port", a.ID)
		}
		if a.Version != "" && !versionValue.MatchString(a.Version) {
			return CustomCatalog{}, nil, fmt.Errorf("%s: geçersiz sürüm", a.ID)
		}
		if !customSourcePathRe.MatchString(a.Path) || strings.Contains(a.Path, "..") {
			return CustomCatalog{}, nil, fmt.Errorf("%s: geçersiz uygulama yolu", a.ID)
		}
		cleanPath := path.Clean(a.Path)
		if cleanPath == "." || strings.HasPrefix(cleanPath, "..") {
			return CustomCatalog{}, nil, fmt.Errorf("%s: geçersiz uygulama yolu", a.ID)
		}
		iconURL := ""
		switch logo := strings.TrimSpace(a.Logo); {
		case logo != "" && customSourceLogoRe.MatchString(logo):
			iconURL = "https://cdn.jsdelivr.net/gh/selfhst/icons/svg/" + url.PathEscape(strings.ToLower(logo)) + ".svg"
		case strings.HasPrefix(strings.TrimSpace(a.IconURL), "https://"):
			iconURL = strings.TrimSpace(a.IconURL)
		}
		items = append(items, CustomApp{
			ID: a.ID, Name: a.Name, Category: a.Category,
			TaglineTR: a.TaglineTR, TaglineEN: a.TaglineEN,
			DescTR: a.DescTR, DescEN: a.DescEN,
			Icon: a.Icon, Logo: a.Logo, Tone: a.Tone, IconURL: iconURL,
			DefaultPort: a.DefaultPort, Version: a.Version,
		})
		paths[a.ID] = cleanPath
	}
	return CustomCatalog{Name: name, Revision: rev, Items: items, FetchedAt: time.Now().UTC()}, paths, nil
}

// CustomDetail resolves one app of a custom source and fetches its
// compose.yaml next to the manifest path.
func (c *CommunityClient) CustomDetail(ctx context.Context, rawURL, id string) (CustomDetail, error) {
	id = strings.TrimSpace(id)
	if !versionID.MatchString(id) || strings.Contains(id, "..") {
		return CustomDetail{}, errors.New("geçersiz uygulama kimliği")
	}
	normalized, err := validateCustomSourceURL(ctx, strings.TrimSpace(rawURL))
	if err != nil {
		return CustomDetail{}, err
	}
	cat, err := c.CustomCatalog(ctx, normalized, false)
	if err != nil && len(cat.Items) == 0 {
		return CustomDetail{}, err
	}
	c.mu.Lock()
	var snap *customSnapshot
	if c.custom != nil {
		snap = c.custom[normalized]
	}
	c.mu.Unlock()
	if snap == nil {
		return CustomDetail{}, errors.New("kaynak kataloğu bulunamadı")
	}
	var app *CustomApp
	for i := range snap.catalog.Items {
		if snap.catalog.Items[i].ID == id {
			app = &snap.catalog.Items[i]
			break
		}
	}
	if app == nil {
		return CustomDetail{}, errors.New("uygulama bu kaynakta yok")
	}
	composeURL, err := customComposeURL(normalized, snap.paths[id])
	if err != nil {
		return CustomDetail{}, err
	}
	body, err := c.fetchText(ctx, composeURL)
	if err != nil {
		return CustomDetail{}, fmt.Errorf("compose dosyası alınamadı: %w", err)
	}
	if !strings.Contains(body, "services:") {
		return CustomDetail{}, errors.New("compose dosyası geçerli değil ('services:' bulunamadı)")
	}
	return CustomDetail{CustomApp: *app, Compose: strings.TrimSpace(body) + "\n"}, nil
}

func customComposeURL(indexURL, relPath string) (string, error) {
	u, err := url.Parse(indexURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("geçersiz kaynak adresi")
	}
	clean := path.Clean(relPath)
	if clean == "." || clean == "" || strings.HasPrefix(clean, "..") {
		return "", errors.New("geçersiz uygulama yolu")
	}
	u.Path = path.Join(path.Dir(u.Path), clean, "compose.yaml")
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}
