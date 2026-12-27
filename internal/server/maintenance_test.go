package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testCompose = `services:
  demo:
    image: postgres:16
    container_name: demo
    volumes:
      - /srv/demo:/var/lib/postgresql/data
`

func writeTestStack(t *testing.T, s *Server, name, content string) {
	t.Helper()
	dir := filepath.Join(s.cfg.StacksDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fakeBackrest(t *testing.T, snapID string, planPaths []string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1.Backrest/GetConfig", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("GetConfig method = %s", r.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"repos": []map[string]any{{"id": "repo1", "uri": "local:/var/lib/backrest/repo1", "password": "BACKREST_SUPER_SECRET"}},
			"plans": []map[string]any{{"id": "plan1", "repo": "repo1", "paths": planPaths}},
		})
	})
	mux.HandleFunc("/v1.Backrest/ListSnapshots", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"snapshots": []map[string]any{{
				"id": snapID, "unixTimeMs": "1798157228000", "hostname": "sunucu", "paths": planPaths,
			}},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestBackupOverviewMapsCoverageAndNeverLeaksBackrestSecret(t *testing.T) {
	s, h := newTestServer(t)
	writeTestStack(t, s, "demo", testCompose)
	br := fakeBackrest(t, "snapshot123", []string{s.cfg.StacksDir, "/srv"})
	s.cfg.BackrestURL = br.URL

	cookie, _ := setupTestAdminCookieAndCSRF(t, h)
	rec := doWidgetJSON(t, h, "GET", "/api/maintenance/backup", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("backup status = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "BACKREST_SUPER_SECRET") || strings.Contains(rec.Body.String(), "local:/var/lib/backrest") {
		t.Fatal("backup overview leaked Backrest secret or repo URI")
	}
	var ov backupOverview
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if !ov.Configured || len(ov.Apps) == 0 {
		t.Fatalf("overview = %+v", ov)
	}
	var app *backupApp
	for i := range ov.Apps {
		if ov.Apps[i].Name == "demo" {
			app = &ov.Apps[i]
		}
	}
	if app == nil || app.Database != "PostgreSQL" || !app.Covered {
		t.Fatalf("demo app coverage wrong: %+v", app)
	}
	if len(app.Mounts) != 1 || !app.Mounts[0].Covered || app.Mounts[0].RepoID != "repo1" || app.Mounts[0].SnapshotID != "snapshot123" {
		t.Fatalf("mount = %+v", app.Mounts)
	}
	if ov.MissingCount == 0 {
		t.Fatalf("missing count = %d, demo stacks in fixture are not all covered", ov.MissingCount)
	}
}

func TestMaintenanceOverviewCacheAndRefresh(t *testing.T) {
	s, h := newTestServer(t)
	var snapCalls atomic.Int32
	br := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.Backrest/GetConfig":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"repos": []map[string]any{{"id": "repo1", "uri": "local:/repo1", "password": "secret"}},
				"plans": []map[string]any{},
			})
		case "/v1.Backrest/ListSnapshots":
			snapCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": []map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer br.Close()
	s.cfg.BackrestURL = br.URL
	cookie, _ := setupTestAdminCookieAndCSRF(t, h)

	rec := doWidgetJSON(t, h, "GET", "/api/maintenance/overview", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("first overview: %d %s", rec.Code, rec.Body.String())
	}
	if got := snapCalls.Load(); got != 1 {
		t.Fatalf("first overview ListSnapshots calls = %d, want 1", got)
	}
	rec = doWidgetJSON(t, h, "GET", "/api/maintenance/overview", cookie, "", nil)
	if rec.Code != http.StatusOK || snapCalls.Load() != 1 {
		t.Fatalf("cached overview: %d calls=%d", rec.Code, snapCalls.Load())
	}
	rec = doWidgetJSON(t, h, "GET", "/api/maintenance/overview?refresh=1", cookie, "", nil)
	if rec.Code != http.StatusOK || snapCalls.Load() != 2 {
		t.Fatalf("refresh overview: %d calls=%d", rec.Code, snapCalls.Load())
	}
}

func TestMaintenanceOverviewServesStaleCacheWhileRefreshing(t *testing.T) {
	s, h := newTestServer(t)
	var snapCalls atomic.Int32
	refreshStarted := make(chan struct{})
	releaseRefresh := make(chan struct{})
	br := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.Backrest/GetConfig":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"repos": []map[string]any{{"id": "repo1", "uri": "local:/repo1", "password": "secret"}},
				"plans": []map[string]any{},
			})
		case "/v1.Backrest/ListSnapshots":
			if n := snapCalls.Add(1); n == 2 {
				close(refreshStarted)
				<-releaseRefresh
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": []map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer br.Close()
	s.cfg.BackrestURL = br.URL
	cookie, _ := setupTestAdminCookieAndCSRF(t, h)

	rec := doWidgetJSON(t, h, "GET", "/api/maintenance/overview", cookie, "", nil)
	if rec.Code != http.StatusOK || snapCalls.Load() != 1 {
		t.Fatalf("first overview: %d calls=%d", rec.Code, snapCalls.Load())
	}
	// Age the cached overview past the refresh threshold: the next request
	// must still return immediately and refresh asynchronously.
	s.maintOvMu.Lock()
	s.maintOvAt = time.Now().Add(-2 * time.Minute)
	s.maintOvMu.Unlock()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- doWidgetJSON(t, h, "GET", "/api/maintenance/overview", cookie, "", nil)
	}()
	select {
	case rec = <-done:
		if rec.Code != http.StatusOK {
			t.Fatalf("stale overview: %d %s", rec.Code, rec.Body.String())
		}
	case <-time.After(2 * time.Second):
		close(releaseRefresh)
		t.Fatal("stale overview blocked on refresh")
	}
	select {
	case <-refreshStarted:
	case <-time.After(2 * time.Second):
		close(releaseRefresh)
		t.Fatal("stale overview did not trigger background refresh")
	}
	close(releaseRefresh)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.maintOvMu.Lock()
		busy := s.maintOvRefreshing
		s.maintOvMu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := snapCalls.Load(); got != 2 {
		t.Fatalf("background ListSnapshots calls = %d, want 2", got)
	}
}

func TestRestoreRequiresPasswordTargetAndRecordsResult(t *testing.T) {
	s, h := newTestServer(t)
	writeTestStack(t, s, "demo", testCompose)
	br := fakeBackrest(t, "snapshot123", []string{s.cfg.StacksDir, "/srv"})
	s.cfg.BackrestURL = br.URL
	var gotURI, gotSnap, gotInclude, gotTarget string
	s.resticRestoreFn = func(_ context.Context, uri, _, snap, include, target string) (string, error) {
		gotURI, gotSnap, gotInclude, gotTarget = uri, snap, include, target
		return "restored", nil
	}
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)
	target := filepath.Join(t.TempDir(), "restore-here")
	body := map[string]any{
		"password": "password123", "repo_id": "repo1", "snapshot_id": "snapshot123",
		"include": "/srv", "target": target,
	}
	rec := doWidgetJSON(t, h, "POST", "/api/maintenance/restore", cookie, csrf, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body.String())
	}
	if gotURI != "local:/var/lib/backrest/repo1" || gotSnap != "snapshot123" || gotInclude != "/srv" || gotTarget != target {
		t.Fatalf("restic args = %q %q %q %q", gotURI, gotSnap, gotInclude, gotTarget)
	}
	if strings.Contains(rec.Body.String(), "BACKREST_SUPER_SECRET") || strings.Contains(rec.Body.String(), "password123") {
		t.Fatal("restore response leaked a secret")
	}
	logs := s.readRestoreLog()
	if len(logs) != 1 || logs[0].Status != "success" || logs[0].Target != target {
		t.Fatalf("restore log = %+v", logs)
	}
	// Second restore to the same non-empty directory is rejected as an overwrite.
	if err := os.WriteFile(filepath.Join(target, "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = doWidgetJSON(t, h, "POST", "/api/maintenance/restore", cookie, csrf, body)
	if rec.Code != http.StatusConflict {
		t.Fatalf("non-empty target status = %d %s", rec.Code, rec.Body.String())
	}
	// Wrong password and includes outside a plan path are rejected.
	body["password"] = "wrong"
	rec = doWidgetJSON(t, h, "POST", "/api/maintenance/restore", cookie, csrf, body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong password status = %d", rec.Code)
	}
	body["password"] = "password123"
	body["include"] = "/etc"
	body["target"] = filepath.Join(t.TempDir(), "other")
	rec = doWidgetJSON(t, h, "POST", "/api/maintenance/restore", cookie, csrf, body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("outside plan include status = %d %s", rec.Code, rec.Body.String())
	}
}

func TestMaintenancePureHelpers(t *testing.T) {
	if !pathWithin("/srv", "/srv/demo/data") || pathWithin("/srv", "/srv2/x") {
		t.Fatal("pathWithin prefix boundary wrong")
	}
	if !pathsOverlap("/a/b", "/a/b/c") || !pathsOverlap("/a/b/c", "/a/b") || pathsOverlap("/a/b", "/a/bc") {
		t.Fatal("pathsOverlap wrong")
	}
	cs := summarizeCompose(testCompose)
	if len(cs.Services) != 1 || cs.Services[0] != "demo" || cs.Images["demo"] != "postgres:16" || cs.Database != "PostgreSQL" {
		t.Fatalf("compose summary = %+v", cs)
	}
	diff := strings.Join(maskedDiff("A=1\nDB_PASSWORD=oldsecret\nB=2\n", "A=1\nDB_PASSWORD=newsecret\nB=3\n"), "\n")
	if strings.Contains(diff, "oldsecret") || strings.Contains(diff, "newsecret") {
		t.Fatalf("diff leaked secret: %s", diff)
	}
	if !strings.Contains(diff, "DB_PASSWORD=***") || !strings.Contains(diff, "+B=3") {
		t.Fatalf("diff did not show masked value/change: %s", diff)
	}
	if normalizeImageRef("nginx") != "nginx:latest" || normalizeImageRef("registry:5000/app") != "registry:5000/app:latest" {
		t.Fatal("normalizeImageRef wrong")
	}
}

func TestSecurityOverviewReportsUnscannedImagesAndConfig(t *testing.T) {
	s, h := newTestServer(t)
	s.cfg.EnableTerminal = false
	s.cfg.TrivyDir = filepath.Join(t.TempDir(), "missing")
	cookie, _ := setupTestAdminCookieAndCSRF(t, h)
	rec := doWidgetJSON(t, h, "GET", "/api/maintenance/security", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("security = %d %s", rec.Code, rec.Body.String())
	}
	var ov securityOverview
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	hasTerminal := false
	for _, f := range ov.Config {
		if f.ID == "terminal" && f.Severity == "ok" {
			hasTerminal = true
		}
	}
	if !hasTerminal {
		t.Fatalf("terminal-off config finding missing: %+v", ov.Config)
	}
	if len(ov.Reports) != 0 || len(ov.Notes) == 0 {
		t.Fatalf("expected unscanned/no reports state: %+v", ov)
	}
}

func TestRiskReadinessTracksImageReportFreshness(t *testing.T) {
	s, _ := newTestServer(t)
	dir := t.TempDir()
	s.cfg.TrivyDir = dir
	created := time.Now().UTC().Add(-40 * 24 * time.Hour).Format(time.RFC3339)
	doc := map[string]any{
		"SchemaVersion": 2, "ArtifactName": "postgres:16", "CreatedAt": created,
		"Metadata": map[string]any{"ImageID": "sha256:abc"},
		"Results":  []map[string]any{{"Target": "postgres", "Vulnerabilities": []map[string]any{{"VulnerabilityID": "CVE-1", "PkgName": "libfoo", "InstalledVersion": "1", "FixedVersion": "1.1", "Severity": "HIGH"}}}},
	}
	raw, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(dir, "postgres.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	reports, err := s.readTrivyReports(time.Now().UTC())
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports=%+v err=%v", reports, err)
	}
	if !reports[0].Stale || reports[0].Total != 1 || reports[0].Counts["HIGH"] != 1 || reports[0].Findings[0].Fixed != "1.1" {
		t.Fatalf("report summary = %+v", reports[0])
	}
	if !imageMatchReport("postgres:16", reports[0]) || imageMatchReport("redis:7", reports[0]) {
		t.Fatal("image match wrong")
	}
}

func TestCoverageRequiresActualSnapshotPath(t *testing.T) {
	cfg := backrestConfig{Plans: []backrestPlan{{ID: "plan1", Repo: "repo1", Paths: []string{"/srv"}}}}
	latest := map[string]backrestSnapshot{"repo1": {ID: "snap1", Paths: []string{"/other"}, time: time.Unix(100, 0)}}
	if covered, _, _, _, _ := coverageFor("/srv/demo", cfg, latest); covered {
		t.Fatal("plan path without matching snapshot path counted as covered")
	}
	latest["repo1"] = backrestSnapshot{ID: "snap1", Paths: []string{"/srv"}, time: time.Unix(100, 0)}
	if covered, _, _, _, _ := coverageFor("/srv/demo", cfg, latest); !covered {
		t.Fatal("matching snapshot path not covered")
	}
	latest["repo1"] = backrestSnapshot{ID: "snap1", time: time.Unix(100, 0)}
	if covered, _, _, _, _ := coverageFor("/srv/demo", cfg, latest); covered {
		t.Fatal("snapshot without path list counted as covered")
	}
}

func TestBackrestRestoreScopeUsesOnlySelectedRepoPlans(t *testing.T) {
	s, _ := newTestServer(t)
	br := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.Backrest/ListSnapshots":
			_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": []map[string]any{
				{"id": "snap1", "unixTimeMs": "1798157228000", "paths": []string{"/srv"}},
				{"id": "snap-other", "unixTimeMs": "1798157228000", "paths": []string{"/other"}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer br.Close()
	cfg := backrestConfig{
		Repos: []backrestRepo{{ID: "repo1"}, {ID: "repo2"}},
		Plans: []backrestPlan{
			{ID: "plan1", Repo: "repo1", Paths: []string{"/srv"}},
			{ID: "plan2", Repo: "repo2", Paths: []string{"/data"}},
		},
	}
	if _, _, err := resolveBackrestRestore(context.Background(), s, br.URL, cfg, "repo1", "snap1", "/data"); err == nil {
		t.Fatal("restore include from another repo's plan was accepted")
	}
	if _, _, err := resolveBackrestRestore(context.Background(), s, br.URL, cfg, "repo1", "snap1", "/srv"); err != nil {
		t.Fatalf("restore include from selected repo plan rejected: %v", err)
	}
}

func TestResticEnvDropsInheritedPasswordOverrides(t *testing.T) {
	t.Setenv("RESTIC_PASSWORD", "parent-secret")
	t.Setenv("RESTIC_PASSWORD_FILE", "/tmp/other-pass")
	t.Setenv("RESTIC_PASSWORD_COMMAND", "echo other")
	t.Setenv("HC_KEEP_ENV", "1")
	env := resticEnv("configured-secret")
	for _, kv := range env {
		if strings.HasPrefix(kv, "RESTIC_PASSWORD=") && kv != "RESTIC_PASSWORD=configured-secret" {
			t.Fatalf("unexpected inherited password entry %q", kv)
		}
		if strings.HasPrefix(kv, "RESTIC_PASSWORD_FILE=") || strings.HasPrefix(kv, "RESTIC_PASSWORD_COMMAND=") {
			t.Fatalf("inherited restic override survived: %q", kv)
		}
	}
	foundPass, foundKeep := false, false
	for _, kv := range env {
		if kv == "RESTIC_PASSWORD=configured-secret" {
			foundPass = true
		}
		if kv == "HC_KEEP_ENV=1" {
			foundKeep = true
		}
	}
	if !foundPass || !foundKeep {
		t.Fatalf("restic env missing configured password or unrelated env: %v", env)
	}
}

func TestBackupNonDataMountReason(t *testing.T) {
	root := "/home/alice"
	cases := []struct {
		source string
		want   bool
	}{
		{"/var/run/docker.sock", true},
		{"/run/docker.sock", true},
		{"/dev/null", true},
		{"/proc/1", true},
		{"/home/alice", true},
		{"/home/alice/.hermes", false},
		{"/opt/stacks/openlist/data", false},
		{"/home/docker/data/volumes/vaultwarden_vw-data/_data", false},
	}
	for _, tc := range cases {
		got := backupNonDataReason(tc.source, "/data", root) != ""
		if got != tc.want {
			t.Errorf("backupNonDataReason(%q) marked excluded=%v, want %v", tc.source, got, tc.want)
		}
	}
}
