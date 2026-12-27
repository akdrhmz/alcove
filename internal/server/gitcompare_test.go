package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitLinkValidationAndMaskedCompare(t *testing.T) {
	cases := []struct {
		in      gitLink
		wantErr bool
	}{
		{gitLink{URL: "https://github.com/owner/repo", Branch: "main"}, false},
		{gitLink{URL: "https://gitlab.com/group/sub/repo", Provider: "gitlab", Branch: "dev", Subdir: "apps/demo", File: "compose.yaml"}, false},
		{gitLink{URL: "http://127.0.0.1:9000/owner/repo", Provider: "gitea", Branch: "main"}, false},
		{gitLink{URL: "https://user:pass@github.com/owner/repo"}, true},
		{gitLink{URL: "file:///etc/passwd"}, true},
		{gitLink{URL: "https://github.com/owner/repo", Branch: "../evil"}, true},
		{gitLink{URL: "https://github.com/owner/repo", Subdir: "../x"}, true},
		{gitLink{URL: "https://github.com/owner/repo", File: "secrets.env"}, true},
		{gitLink{URL: "https://github.com/only-owner"}, true},
	}
	for _, tc := range cases {
		_, err := validateGitLink(tc.in)
		if (err != nil) != tc.wantErr {
			t.Errorf("%+v: err=%v wantErr=%v", tc.in, err, tc.wantErr)
		}
	}
}

func TestGitCompareBlocksDivergenceAndMasksSecrets(t *testing.T) {
	s, _ := newTestServer(t)
	writeTestStack(t, s, "demo", "services:\n  web:\n    image: nginx:1\n    environment:\n      - DB_PASSWORD=local-secret\n")

	remote := "services:\n  web:\n    image: nginx:1\n    environment:\n      - DB_PASSWORD=remote-secret\n"
	var rawHits int
	var commitHits int
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/raw/branch/main/docker-compose.yml"):
			rawHits++
			_, _ = w.Write([]byte(remote))
		case strings.HasSuffix(r.URL.Path, "/commits"):
			commitHits++
			_, _ = w.Write([]byte(`[{"sha":"abc1234def"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	link, err := validateGitLink(gitLink{Stack: "demo", Provider: "gitea", URL: gh.URL + "/owner/repo", Branch: "main", File: "docker-compose.yml"})
	if err != nil {
		t.Fatal(err)
	}

	cmp := s.compareStackGit(context.Background(), "demo", &link)
	if cmp.Status != "no_baseline" || !cmp.CanApply || cmp.RemoteCommit != "abc1234def" || rawHits != 1 || commitHits != 1 {
		t.Fatalf("initial compare = %+v hits=%d/%d", cmp, rawHits, commitHits)
	}
	diff := strings.Join(cmp.Diff, "\n")
	if strings.Contains(diff, "local-secret") || strings.Contains(diff, "remote-secret") {
		t.Fatalf("diff leaked secret: %s", diff)
	}
	if !strings.Contains(diff, "DB_PASSWORD=***") {
		t.Fatalf("diff missing masked line: %s", diff)
	}

	// After applying remote, local edits must block a remote overwrite.
	link.AppliedHash = cmp.RemoteHash
	link.AppliedCommit = cmp.RemoteCommit
	if err := os.WriteFile(filepath.Join(s.cfg.StacksDir, "demo", "docker-compose.yml"), []byte(remote+"# local edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmp = s.compareStackGit(context.Background(), "demo", &link)
	if cmp.Status != "local_changed" || cmp.CanApply {
		t.Fatalf("local change compare = %+v", cmp)
	}
	// Restore local to applied; remote changes next and becomes applicable.
	if err := os.WriteFile(filepath.Join(s.cfg.StacksDir, "demo", "docker-compose.yml"), []byte(remote), 0o644); err != nil {
		t.Fatal(err)
	}
	remote = strings.Replace(remote, "nginx:1", "nginx:2", 1)
	cmp = s.compareStackGit(context.Background(), "demo", &link)
	if cmp.Status != "remote_changed" || !cmp.CanApply {
		t.Fatalf("remote change compare = %+v", cmp)
	}
	// Both changed must stop.
	if err := os.WriteFile(filepath.Join(s.cfg.StacksDir, "demo", "docker-compose.yml"), []byte(remote+"# local edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmp = s.compareStackGit(context.Background(), "demo", &link)
	if cmp.Status != "both_changed" || cmp.CanApply {
		t.Fatalf("both changed compare = %+v", cmp)
	}
}

func TestGitRollbackWalksBackOnlyCurrentAppliedVersion(t *testing.T) {
	link := gitLink{
		AppliedHash: "hash-v3",
		History: []gitHistoryEntry{
			{Action: "apply", Hash: "hash-v2", PrevHash: "hash-v1", Backup: "/backup/v2.yml"},
			{Action: "apply", Hash: "hash-v3", PrevHash: "hash-v2", Backup: "/backup/v3.yml"},
		},
	}
	entry := rollbackTargetEntry(link)
	if entry == nil || entry.Hash != "hash-v3" || entry.PrevHash != "hash-v2" {
		t.Fatalf("initial rollback target = %+v", entry)
	}
	// After rolling back to v2, the next rollback must use v2's own apply
	// record, not the stale v3 record again.
	link.AppliedHash = "hash-v2"
	entry = rollbackTargetEntry(link)
	if entry == nil || entry.Hash != "hash-v2" || entry.PrevHash != "hash-v1" {
		t.Fatalf("second rollback target = %+v", entry)
	}
	// A local-only change after the last apply has no recorded target.
	link.AppliedHash = "local-hash"
	if entry := rollbackTargetEntry(link); entry != nil {
		t.Fatalf("unknown applied hash picked stale entry %+v", entry)
	}
}

func TestGitAlreadyAppliedIsIdempotent(t *testing.T) {
	s, h := newTestServer(t)
	writeTestStack(t, s, "demo", testCompose)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/raw/branch/main/docker-compose.yml"):
			_, _ = w.Write([]byte(testCompose))
		case strings.HasSuffix(r.URL.Path, "/commits"):
			_, _ = w.Write([]byte(`[{"sha":"deadbee"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	link, err := validateGitLink(gitLink{Stack: "demo", Provider: "gitea", URL: gh.URL + "/owner/repo", Branch: "main", File: "docker-compose.yml"})
	if err != nil {
		t.Fatal(err)
	}
	link.AppliedHash = hashCompose(testCompose)
	link.AppliedCommit = "deadbee"
	links := map[string]gitLink{"demo": link}
	if err := s.saveGitLinks(links); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)
	rec := doWidgetJSON(t, h, "POST", "/api/stacks/demo/git/apply", cookie, csrf, map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("already applied = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		OK             bool `json:"ok"`
		AlreadyApplied bool `json:"already_applied"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !out.OK || !out.AlreadyApplied {
		t.Fatalf("response = %s", rec.Body.String())
	}
}
