package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBackupOverviewReportsRepoSnapshotErrors(t *testing.T) {
	s, h := newTestServer(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/v1.Backrest/GetConfig", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"repos": []map[string]any{
				{"id": "repo1", "uri": "local:/tmp/repo1", "password": "SUPER_SECRET_A"},
				{"id": "repo2", "uri": "sftp:host:/repo2", "password": "SUPER_SECRET_B"},
			},
			"plans": []map[string]any{{"id": "plan1", "repo": "repo1", "paths": []string{s.cfg.StacksDir}}},
		})
	})
	mux.HandleFunc("/v1.Backrest/ListSnapshots", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			RepoID string `json:"repoId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.RepoID == "repo2" {
			http.Error(w, "repo2 erişilemedi", http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"snapshots": []map[string]any{{"id": "snap1", "unixTimeMs": "1798157228000", "paths": []string{s.cfg.StacksDir}}},
		})
	})
	br := httptest.NewServer(mux)
	defer br.Close()
	s.cfg.BackrestURL = br.URL

	cookie, _ := setupTestAdminCookieAndCSRF(t, h)
	rec := doWidgetJSON(t, h, "GET", "/api/maintenance/backup", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("backup status = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "SUPER_SECRET") {
		t.Fatal("backup overview leaked Backrest secret")
	}
	var ov backupOverview
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	byID := map[string]backrestRepoSummary{}
	for _, r := range ov.Repos {
		byID[r.ID] = r
	}
	if byID["repo1"].Error != "" || byID["repo1"].SnapshotCount != 1 {
		t.Fatalf("repo1 should be readable: %+v", byID["repo1"])
	}
	if byID["repo2"].Error == "" {
		t.Fatalf("repo2 snapshot error must be exposed: %+v", byID["repo2"])
	}
	found := false
	for _, w := range ov.Warnings {
		if strings.Contains(w, "repo2") {
			found = true
		}
	}
	if !found {
		t.Fatalf("overview warnings missing repo2 error: %+v", ov.Warnings)
	}
}
