package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

// alcoveAppsCommit pins the akdrhmz/alcove-apps catalog to an immutable
// git commit: a branch push can no longer change the compose files Alcove
// installs. The index is additionally verified against a digest embedded in
// this binary; updating the catalog is an explicit Alcove release change.
const alcoveAppsCommit = "6bfffdf8a7b8c5615d6122b6daf82d34872a5a80"

// alcoveAppsIndexSHA256 is the SHA-256 of index.json at alcoveAppsCommit.
const alcoveAppsIndexSHA256 = "f409d6bacf13ed8583c3c462aa4849c1aed31cacff0de3d645f0af46cd80ce4f"

const alcoveAppsPinnedBase = "https://raw.githubusercontent.com/akdrhmz/alcove-apps/" + alcoveAppsCommit + "/"

// alcoveAppsRawBase is the raw GitHub base of the akdrhmz/alcove-apps
// catalog repository. Layout: index.json + apps/<id>/compose.yaml.
var alcoveAppsRawBase = alcoveAppsPinnedBase

const (
	alcoveCatalogTTL   = 30 * time.Minute
	alcoveErrTTL       = 2 * time.Minute
	alcoveFetchWorkers = 6
)

type alcoveMeta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	TaglineTR   string `json:"tagline_tr"`
	TaglineEN   string `json:"tagline_en"`
	DescTR      string `json:"desc_tr"`
	DescEN      string `json:"desc_en"`
	Icon        string `json:"icon"`
	Logo        string `json:"logo"`
	IconURL     string `json:"icon_url,omitempty"`
	Tone        string `json:"tone"`
	DefaultPort int    `json:"default_port"`
	Image       string `json:"image"`
	Version     string `json:"version,omitempty"`
	Path        string `json:"path"`
}

type alcoveIndex struct {
	Schema   int          `json:"schema"`
	Name     string       `json:"name"`
	Revision string       `json:"revision"`
	Updated  string       `json:"updated"`
	Apps     []alcoveMeta `json:"apps"`
}

type alcoveSnapshot struct {
	items     []AppTemplate
	revision  string
	fetchedAt time.Time
}

// AlcoveCatalog returns the Alcove Apps catalog from GitHub. On a refresh
// error the last successful snapshot is returned together with the error so
// callers can label it stale; with no snapshot the caller falls back to the
// bundled templates.
func (c *CommunityClient) AlcoveCatalog(ctx context.Context, refresh bool) ([]AppTemplate, string, time.Time, error) {
	c.mu.Lock()
	snap := c.alcove
	errAt := c.alcoveErrAt
	lastErr := c.alcoveErr
	c.mu.Unlock()
	if !refresh && snap != nil && len(snap.items) > 0 && time.Since(snap.fetchedAt) < alcoveCatalogTTL {
		return snap.items, snap.revision, snap.fetchedAt, nil
	}
	// A failed fetch is remembered briefly so a store page load does not wait
	// on GitHub again every time loadCoreData runs.
	if !refresh && !errAt.IsZero() && time.Since(errAt) < alcoveErrTTL {
		if snap != nil {
			return snap.items, snap.revision, snap.fetchedAt, lastErr
		}
		return nil, "", time.Time{}, lastErr
	}
	items, revision, err := c.fetchAlcoveCatalog(ctx)
	if err != nil {
		c.mu.Lock()
		c.alcoveErr = err
		c.alcoveErrAt = time.Now().UTC()
		c.mu.Unlock()
		if snap != nil && len(snap.items) > 0 {
			return snap.items, snap.revision, snap.fetchedAt, err
		}
		return nil, "", time.Time{}, err
	}
	snap = &alcoveSnapshot{items: items, revision: revision, fetchedAt: time.Now().UTC()}
	c.mu.Lock()
	c.alcove = snap
	c.alcoveErr = nil
	c.alcoveErrAt = time.Time{}
	c.mu.Unlock()
	return snap.items, snap.revision, snap.fetchedAt, nil
}

// AlcoveTemplate returns an already downloaded GitHub template without any
// network I/O. Install only uses it after a store listing loaded the catalog;
// otherwise the bundled template stays authoritative.
func (c *CommunityClient) AlcoveTemplate(id string) (AppTemplate, string, bool) {
	c.mu.Lock()
	snap := c.alcove
	c.mu.Unlock()
	if snap == nil {
		return AppTemplate{}, "", false
	}
	for _, t := range snap.items {
		if t.ID == id {
			return t, snap.revision, true
		}
	}
	return AppTemplate{}, "", false
}

func (c *CommunityClient) fetchAlcoveCatalog(ctx context.Context) ([]AppTemplate, string, error) {
	raw, err := c.fetchText(ctx, alcoveAppsRawBase+"index.json")
	if err != nil {
		return nil, "", fmt.Errorf("Alcove kataloğu alınamadı: %w", err)
	}
	if alcoveAppsRawBase == alcoveAppsPinnedBase {
		sum := sha256.Sum256([]byte(raw))
		if hex.EncodeToString(sum[:]) != alcoveAppsIndexSHA256 {
			return nil, "", errors.New("Alcove katalog dizini beklenen içerik özetiyle eşleşmiyor; güncelleme reddedildi")
		}
	}
	var idx alcoveIndex
	if err := json.Unmarshal([]byte(raw), &idx); err != nil {
		return nil, "", fmt.Errorf("Alcove kataloğu okunamadı: %w", err)
	}
	if idx.Schema != 1 {
		return nil, "", fmt.Errorf("desteklenmeyen katalog şeması: %d", idx.Schema)
	}
	if len(idx.Apps) == 0 {
		return nil, "", errors.New("Alcove kataloğu boş")
	}
	revision := strings.TrimSpace(idx.Revision)
	if revision != "" && !versionValue.MatchString(revision) {
		return nil, "", errors.New("geçersiz katalog revizyonu")
	}
	seen := make(map[string]bool, len(idx.Apps))
	items := make([]AppTemplate, len(idx.Apps))
	for i, a := range idx.Apps {
		if !versionID.MatchString(a.ID) || strings.Contains(a.ID, "..") || seen[a.ID] {
			return nil, "", fmt.Errorf("geçersiz ya da yinelenen uygulama kimliği: %q", a.ID)
		}
		seen[a.ID] = true
		if strings.TrimSpace(a.Name) == "" || a.DefaultPort <= 0 || a.DefaultPort > 65535 {
			return nil, "", fmt.Errorf("%s: eksik ad ya da port", a.ID)
		}
		items[i] = AppTemplate{
			ID: a.ID, Name: a.Name, Category: a.Category,
			TaglineTR: a.TaglineTR, TaglineEN: a.TaglineEN,
			DescTR: a.DescTR, DescEN: a.DescEN,
			Icon: a.Icon, Logo: a.Logo, Tone: a.Tone,
			DefaultPort: a.DefaultPort, Image: a.Image, Version: a.Version,
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		sem      = make(chan struct{}, alcoveFetchWorkers)
		mu       sync.Mutex
		firstErr error
	)
	for i := range idx.Apps {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			id := idx.Apps[i].ID
			rawURL := alcoveAppsRawBase + "apps/" + url.PathEscape(id) + "/compose.yaml"
			body, err := c.fetchText(ctx, rawURL)
			if err == nil && !strings.Contains(body, "services:") {
				err = fmt.Errorf("%s: compose.yaml geçerli bir compose değil", id)
			}
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				mu.Unlock()
				return
			}
			items[i].Compose = strings.TrimSpace(body) + "\n"
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, "", fmt.Errorf("Alcove şablonu alınamadı: %w", firstErr)
	}
	return items, revision, nil
}
