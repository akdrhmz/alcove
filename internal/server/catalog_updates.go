package server

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/akdrhmz/alcove/internal/catalog"
	"github.com/akdrhmz/alcove/internal/docker"
)

var catalogImageLine = regexp.MustCompile(`(?m)^[ \t]*image:[ \t]*["']?([^"'\s#]+)["']?`)

var numericVersion = regexp.MustCompile(`^[vV]?(\d+(?:\.\d+){0,3})(?:$|[-+])`)

// splitCatalogImageTag separates repository and tag while ignoring colons and
// slashes inside Compose variable expressions such as ${VERSION:-latest}.
func splitCatalogImageTag(ref string) (repo, tag string) {
	ref = strings.TrimSpace(ref)
	if i := strings.Index(ref, "@"); i >= 0 {
		ref = ref[:i]
	}
	depth := 0
	lastSlash := -1
	lastColon := -1
	for i := 0; i < len(ref); i++ {
		if ref[i] == '$' && i+1 < len(ref) && ref[i+1] == '{' {
			depth++
			i++
			continue
		}
		if ref[i] == '}' && depth > 0 {
			depth--
			continue
		}
		if depth > 0 {
			continue
		}
		if ref[i] == '/' {
			lastSlash = i
		} else if ref[i] == ':' {
			lastColon = i
		}
	}
	if lastColon > lastSlash {
		return ref[:lastColon], ref[lastColon+1:]
	}
	return ref, ""
}

func refRepository(ref string) string {
	repo, _ := splitCatalogImageTag(ref)
	return repo
}

func versionFromRef(ref string) string {
	_, tag := splitCatalogImageTag(ref)
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return ""
	}
	if m := numericVersion.FindStringSubmatch(tag); m != nil {
		return m[1]
	}
	return ""
}

func versionParts(v string) []int {
	m := numericVersion.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return nil
	}
	parts := strings.Split(m[1], ".")
	out := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out[i] = n
	}
	return out
}

func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	if pa == nil || pb == nil {
		return 0
	}
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
	}
	return 0
}

func catalogRepoSet(template string) map[string]bool {
	repos := map[string]bool{}
	for _, m := range catalogImageLine.FindAllStringSubmatch(template, -1) {
		if len(m) > 1 && m[1] != "" {
			if repo := refRepository(m[1]); repo != "" {
				repos[repo] = true
			}
		}
	}
	return repos
}

func installedCatalogVersion(st docker.Stack, detail catalog.CommunityDetail, containers []docker.Container) string {
	if st.Install != nil && strings.TrimSpace(st.Install.TemplateVersion) != "" {
		// Only trust a template version recorded for the same app.
		if versionParts(st.Install.TemplateVersion) != nil {
			return strings.TrimPrefix(strings.TrimPrefix(st.Install.TemplateVersion, "v"), "V")
		}
	}
	repos := catalogRepoSet(detail.Compose)
	if len(repos) == 0 {
		return ""
	}
	best := ""
	consider := func(ref, labelVersion string) {
		if !repos[refRepository(ref)] {
			return
		}
		v := versionFromRef(ref)
		if v == "" && labelVersion != "" {
			if p := versionParts(labelVersion); p != nil {
				v = strings.Join(func() []string {
					out := make([]string, len(p))
					for i, n := range p {
						out[i] = strconv.Itoa(n)
					}
					return out
				}(), ".")
			}
		}
		if v != "" && (best == "" || compareVersions(v, best) > 0) {
			best = v
		}
	}
	for _, c := range containers {
		if c.ComposeProject != st.Name {
			continue
		}
		consider(c.Image, c.Labels["org.opencontainers.image.version"])
	}
	if best == "" {
		// Containers might be stopped/removed; fall back to the compose file.
		p := st.ComposePath
		if p == "" {
			p = st.ExternalComposePath
		}
		if p != "" {
			if b, err := os.ReadFile(p); err == nil && len(b) < 1<<20 {
				for _, m := range catalogImageLine.FindAllStringSubmatch(string(b), -1) {
					if len(m) > 1 {
						consider(m[1], "")
					}
				}
			}
		}
	}
	return best
}

func catalogInstallOrigin(st docker.Stack) (source, appID string, ok bool) {
	if st.Install == nil {
		return "", "", false
	}
	src := strings.ToLower(strings.TrimSpace(st.Install.Source))
	if src != "casaos" && src != "umbrel" && src != "runtipi" {
		return "", "", false
	}
	if !communityID.MatchString(st.Install.AppID) {
		return "", "", false
	}
	return src, st.Install.AppID, true
}

func (s *Server) annotateCatalogUpdates(ctx context.Context, stacks []docker.Stack) {
	if s.community == nil {
		return
	}
	containers, _ := s.docker.Containers(ctx)
	for i := range stacks {
		src, appID, ok := catalogInstallOrigin(stacks[i])
		if !ok {
			continue
		}
		detail, err := s.community.CachedDetail(ctx, src, appID)
		if err != nil || detail.Compose == "" {
			continue
		}
		latest := strings.TrimSpace(detail.Version)
		if versionParts(latest) == nil {
			continue
		}
		current := installedCatalogVersion(stacks[i], detail, containers)
		if current == "" {
			continue
		}
		stacks[i].CurrentVersion = current
		stacks[i].CatalogVersion = latest
		stacks[i].UpdateAvailable = compareVersions(latest, current) > 0
	}
}

// catalogUpgradeFor returns the catalog template only when a newer version is
// actually available; otherwise update falls back to a normal pull.
func (s *Server) catalogUpgradeFor(ctx context.Context, name string) (template, latest string, ok bool) {
	if s.community == nil {
		return "", "", false
	}
	stacks, err := s.compose.ListStacks(ctx)
	if err != nil {
		return "", "", false
	}
	for _, st := range stacks {
		if st.Name != name {
			continue
		}
		src, appID, good := catalogInstallOrigin(st)
		if !good {
			return "", "", false
		}
		detail, err := s.community.CachedDetail(ctx, src, appID)
		if err != nil || detail.Compose == "" || versionParts(detail.Version) == nil {
			return "", "", false
		}
		containers, _ := s.docker.Containers(ctx)
		current := installedCatalogVersion(st, detail, containers)
		if current == "" || compareVersions(detail.Version, current) <= 0 {
			return "", "", false
		}
		return detail.Compose, strings.TrimSpace(detail.Version), true
	}
	return "", "", false
}

var catalogSources = []string{"casaos", "runtipi", "umbrel"}

// refreshCatalogLists reloads community catalog lists and drops cached details
// so the next annotateCatalogUpdates reads fresh store versions.
func (s *Server) refreshCatalogLists(ctx context.Context) []string {
	if s.community == nil {
		return nil
	}
	var errs []string
	for _, src := range catalogSources {
		if _, _, err := s.community.List(ctx, src, true); err != nil && ctx.Err() == nil {
			errs = append(errs, "Mağaza "+src+": "+err.Error())
		}
	}
	s.community.ResetDetails()
	return errs
}

// refreshCatalogForScan refreshes store data for update scans and annotates
// installed stacks with the current catalog versions.
func (s *Server) refreshCatalogForScan(ctx context.Context) []string {
	errs := s.refreshCatalogLists(ctx)
	if s.community == nil || ctx.Err() != nil {
		return errs
	}
	stacks, err := s.compose.ListStacks(ctx)
	if err != nil {
		return append(errs, "Mağaza uygulamaları: "+err.Error())
	}
	s.annotateCatalogUpdates(ctx, stacks)
	return errs
}
