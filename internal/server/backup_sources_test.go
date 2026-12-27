package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFakeRestic(t *testing.T, stdout string, stderr string, exitCode int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "restic-fake.sh")
	script := fmt.Sprintf("#!/bin/sh\ncat <<'JSON'\n%s\nJSON\n", stdout)
	if stderr != "" {
		script += fmt.Sprintf("cat >&2 <<'ERR'\n%s\nERR\n", stderr)
	}
	if exitCode != 0 {
		script += fmt.Sprintf("exit %d\n", exitCode)
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBackupSourcesCRUDPersistsAndRedactsSecrets(t *testing.T) {
	s, h := newTestServer(t)
	s.cfg.BackrestURL = "http://127.0.0.1:9898"
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	rec := doWidgetJSON(t, h, "GET", "/api/maintenance/sources", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list sources = %d %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Items []backupSourceView `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 1 || listed.Items[0].ID != "backrest-env" || listed.Items[0].Type != "backrest" {
		t.Fatalf("env source = %+v", listed.Items)
	}

	rawRepo := "rest:http://user:topsecret@example.test/repo"
	body := map[string]any{
		"type": "restic", "name": "Gece Deposu", "enabled": true,
		"repository": rawRepo, "password": "s3cretpass",
	}
	rec = doWidgetJSON(t, h, "POST", "/api/maintenance/sources", cookie, csrf, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("save source = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "topsecret") || strings.Contains(rec.Body.String(), "s3cretpass") {
		t.Fatalf("save response leaked a secret: %s", rec.Body.String())
	}
	var saved struct {
		OK     bool             `json:"ok"`
		Source backupSourceView `json:"source"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.OK || saved.Source.ID == "" || saved.Source.Type != "restic" || !saved.Source.HasPassword || strings.Contains(saved.Source.Repository, "topsecret") {
		t.Fatalf("saved source = %+v", saved)
	}
	id := saved.Source.ID
	info, err := os.Stat(s.backupSourcesPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("sources file perm = %v err=%v", info.Mode().Perm(), err)
	}

	// Updating with the redacted repository and empty password keeps both secrets.
	edit := map[string]any{
		"id": id, "type": "restic", "name": "Gece Deposu 2", "enabled": true,
		"repository": saved.Source.Repository, "password": "",
	}
	rec = doWidgetJSON(t, h, "POST", "/api/maintenance/sources", cookie, csrf, edit)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit source = %d %s", rec.Code, rec.Body.String())
	}
	sources, err := s.loadBackupSources()
	if err != nil {
		t.Fatal(err)
	}
	var got *backupSourceConfig
	for i := range sources {
		if sources[i].ID == id {
			got = &sources[i]
		}
	}
	if got == nil || got.Repository != rawRepo || got.Password != "s3cretpass" || got.Name != "Gece Deposu 2" {
		t.Fatalf("stored source lost secret or edit: %+v", got)
	}

	rec = doWidgetJSON(t, h, "DELETE", "/api/maintenance/sources/"+id, cookie, csrf, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete source = %d %s", rec.Code, rec.Body.String())
	}
	rec = doWidgetJSON(t, h, "DELETE", "/api/maintenance/sources/"+id, cookie, csrf, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing source = %d", rec.Code)
	}
}

func TestResticSourceCoverageAndRestore(t *testing.T) {
	s, h := newTestServer(t)
	writeTestStack(t, s, "demo", testCompose)
	snapJSON := fmt.Sprintf(`[{"id":"resticsnap123","short_id":"resticsnap","time":"2026-12-25T12:00:00Z","paths":["/srv",%q]}]`, s.cfg.StacksDir)
	s.cfg.ResticBin = writeFakeRestic(t, snapJSON, "", 0)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	rawRepo := "rest:http://user:repo-pass@example.test/repo"
	body := map[string]any{
		"type": "restic", "name": "Restic Test", "enabled": true,
		"repository": rawRepo, "password": "repo-pass",
	}
	rec := doWidgetJSON(t, h, "POST", "/api/maintenance/sources", cookie, csrf, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("save restic source = %d %s", rec.Code, rec.Body.String())
	}
	var saved struct {
		Source backupSourceView `json:"source"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	sourceID := saved.Source.ID

	rec = doWidgetJSON(t, h, "GET", "/api/maintenance/backup", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("backup overview = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "repo-pass") || strings.Contains(rec.Body.String(), "example.test") {
		t.Fatalf("overview leaked restic repository secret: %s", rec.Body.String())
	}
	var ov backupOverview
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	foundSource := false
	for _, src := range ov.Sources {
		if src.ID == sourceID {
			foundSource = true
			if !src.OK || src.Type != "restic" || src.SnapshotCount != 1 || src.LatestAt == "" {
				t.Fatalf("restic source summary = %+v", src)
			}
		}
	}
	if !foundSource {
		t.Fatalf("restic source missing from overview: %+v", ov.Sources)
	}
	var app *backupApp
	for i := range ov.Apps {
		if ov.Apps[i].Name == "demo" {
			app = &ov.Apps[i]
		}
	}
	if app == nil || !app.Covered || len(app.Mounts) == 0 {
		t.Fatalf("demo app not covered by restic snapshot: %+v", app)
	}
	hit := false
	for _, m := range app.Mounts {
		if m.Covered && m.SourceID == sourceID && m.SourceType == "restic" && m.SnapshotID == "resticsnap123" {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("mount source coverage = %+v", app.Mounts)
	}

	var gotURI, gotPassword, gotSnapshot, gotInclude string
	s.resticRestoreFn = func(_ context.Context, uri, password, snapshot, include, _ string) (string, error) {
		gotURI, gotPassword, gotSnapshot, gotInclude = uri, password, snapshot, include
		return "restored", nil
	}
	target := filepath.Join(t.TempDir(), "restore-target")
	restoreBody := map[string]any{
		"password": "password123", "source_id": sourceID, "repo_id": sourceID,
		"snapshot_id": "resticsnap123", "include": "/srv/demo", "target": target,
	}
	rec = doWidgetJSON(t, h, "POST", "/api/maintenance/restore", cookie, csrf, restoreBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("restic restore = %d %s", rec.Code, rec.Body.String())
	}
	if gotURI != rawRepo || gotPassword != "repo-pass" || gotSnapshot != "resticsnap123" || gotInclude != "/srv/demo" {
		t.Fatalf("restic restore args = %q %q %q %q", gotURI, gotPassword, gotSnapshot, gotInclude)
	}
	logs := s.readRestoreLog()
	if len(logs) == 0 || logs[len(logs)-1].SourceID != sourceID || logs[len(logs)-1].SourceType != "restic" {
		t.Fatalf("restore log source fields = %+v", logs)
	}
}

func TestResticSourceRestoreResolvesRepositoryAndSanitizesError(t *testing.T) {
	s, _ := newTestServer(t)
	snapJSON := `[{"id":"resticsnap123","short_id":"resticsnap","time":"2026-12-25T12:00:00Z","paths":["/srv"]}]`
	s.cfg.ResticBin = writeFakeRestic(t, snapJSON, "", 0)
	cfg := backupSourceConfig{
		ID: "src-restic", Type: "restic", Name: "Restic", Enabled: true,
		Repository: "rest:http://user:repo-pass@example.test/repo", Password: "repo-pass",
	}
	if err := s.saveBackupSources([]backupSourceConfig{cfg}); err != nil {
		t.Fatal(err)
	}
	info, status, err := s.resolveRestoreSource(t.Context(), cfg.ID, cfg.ID, "resticsnap123", "/srv/demo")
	if err != nil || status != 0 || info.RepoURI != cfg.Repository || info.Password != "repo-pass" || info.RepoPath != "" {
		t.Fatalf("resolve restic restore = %+v status=%d err=%v", info, status, err)
	}
	if _, status, err := s.resolveRestoreSource(t.Context(), cfg.ID, cfg.ID, "resticsnap123", "/etc"); err == nil || status != http.StatusBadRequest {
		t.Fatalf("outside snapshot path = status %d err %v", status, err)
	}

	// Error messages must not echo the repository credentials or password.
	cfg.ID = "src-fail"
	cfg.Repository = "rest:http://user:repo-pass@fail.test/repo"
	s.cfg.ResticBin = writeFakeRestic(t, "", "Fatal: "+cfg.Repository+" parola repo-pass yanlış", 10)
	data := s.loadBackupProvider(t.Context(), cfg)
	if data.Summary.OK || data.Summary.Error == "" {
		t.Fatalf("failed restic source summary = %+v", data.Summary)
	}
	if strings.Contains(data.Summary.Error, "repo-pass") || strings.Contains(data.Summary.Error, "example") {
		t.Fatalf("error leaked secret: %q", data.Summary.Error)
	}
}
