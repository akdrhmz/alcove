package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cloudShareFakeRclone = `#!/bin/sh
cmd=""
while [ $# -gt 0 ]; do
  case "$1" in
    --config) shift 2 ;;
    listremotes|lsjson|cat) cmd="$1"; shift; break ;;
    *) shift ;;
  esac
done
target=""
isstat=0
for a in "$@"; do
  case "$a" in
    -*) [ "$a" = "--stat" ] && isstat=1 ;;
    *) target="$a" ;;
  esac
done
case "$cmd" in
  listremotes) printf 'testbox: local\n' ;;
  lsjson)
    case "$target" in
      "testbox:docs/merhaba.txt") printf '{"Name":"merhaba.txt","Size":7,"IsDir":false,"ModTime":"2026-01-01T00:00:00Z"}\n' ;;
      "testbox:paylas")
        if [ "$isstat" = "1" ]; then
          printf '{"Name":"paylas","IsDir":true,"Size":-1}\n'
        else
          printf '[{"Name":"a.txt","Size":5,"IsDir":false,"ModTime":"2026-01-01T00:00:00Z"},{"Name":"alt","Size":-1,"IsDir":true}]\n'
        fi ;;
      "testbox:paylas/alt") printf '[{"Name":"b.txt","Size":6,"IsDir":false}]\n' ;;
      "testbox:paylas/a.txt") printf '{"Name":"a.txt","Size":5,"IsDir":false}\n' ;;
      "testbox:paylas/alt/b.txt") printf '{"Name":"b.txt","Size":6,"IsDir":false}\n' ;;
      *) echo "object not found" >&2; exit 4 ;;
    esac ;;
  cat)
    case "$target" in
      "testbox:docs/merhaba.txt") printf 'merhaba' ;;
      "testbox:paylas/a.txt") printf 'ALPHA' ;;
      "testbox:paylas/alt/b.txt") printf 'BETA!' ;;
      *) echo "object not found" >&2; exit 4 ;;
    esac ;;
  *) exit 1 ;;
esac
`

func setupCloudShareTest(t *testing.T) (*Server, *familyTestClient) {
	t.Helper()
	srv, h := newTestServer(t)
	binDir := filepath.Join(srv.cfg.DataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "rclone"), []byte(cloudShareFakeRclone), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.DataDir, "rclone.conf"), []byte("[testbox]\ntype = local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	admin.csrf, _ = out["csrf"].(string)
	return srv, admin
}

func TestCloudShareFileDownloadsAndPassword(t *testing.T) {
	_, admin := setupCloudShareTest(t)
	h := admin.h

	code, raw := admin.do(t, http.MethodPost, "/api/shares", map[string]any{
		"path": "docs/merhaba.txt", "source": "cloud", "remote": "testbox", "ttl_hours": 24, "max_downloads": 2,
	})
	if code != http.StatusCreated {
		t.Fatalf("create cloud file share: %d %s", code, raw)
	}
	var sh struct {
		Token  string `json:"token"`
		Source string `json:"source"`
		Remote string `json:"remote"`
		IsDir  bool   `json:"is_dir"`
	}
	if err := json.Unmarshal(raw, &sh); err != nil || sh.Token == "" || sh.Source != "cloud" || sh.Remote != "testbox" || sh.IsDir {
		t.Fatalf("cloud share response: %s", raw)
	}
	// The public card is available and the direct download streams rclone bytes.
	code, raw = admin.do(t, http.MethodGet, "/s/"+sh.Token, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), "merhaba.txt") {
		t.Fatalf("cloud share page: %d %s", code, raw)
	}
	code, raw = admin.do(t, http.MethodGet, "/s/"+sh.Token+"?dl=1", nil)
	if code != http.StatusOK || string(raw) != "merhaba" {
		t.Fatalf("cloud share download: %d %q", code, raw)
	}
	// Consume the second download; a third is rejected by the limit.
	code, _ = admin.do(t, http.MethodGet, "/s/"+sh.Token+"?dl=1", nil)
	if code != http.StatusOK {
		t.Fatalf("second cloud share download: %d", code)
	}
	code, _ = admin.do(t, http.MethodGet, "/s/"+sh.Token+"?dl=1", nil)
	if code != http.StatusNotFound {
		t.Fatalf("third download should be rejected, got %d", code)
	}

	// Password-protected cloud file: wrong password asks again, valid password downloads.
	code, raw = admin.do(t, http.MethodPost, "/api/shares", map[string]any{
		"path": "docs/merhaba.txt", "source": "cloud", "remote": "testbox", "ttl_hours": 1, "password": "cloud-pw",
	})
	if code != http.StatusCreated {
		t.Fatalf("create password cloud share: %d %s", code, raw)
	}
	_ = json.Unmarshal(raw, &sh)
	code, raw = admin.do(t, http.MethodGet, "/s/"+sh.Token, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `type="password"`) {
		t.Fatalf("password cloud share page: %d %s", code, raw)
	}
	code, _ = cloudSharePostForm(t, h, sh.Token, "wrong")
	if code != http.StatusUnauthorized {
		t.Fatalf("wrong cloud share password expected 401, got %d", code)
	}
	code, raw = cloudSharePostForm(t, h, sh.Token, "cloud-pw")
	if code != http.StatusOK || string(raw) != "merhaba" {
		t.Fatalf("valid cloud share password download: %d %q", code, raw)
	}

	// Members may not create cloud shares.
	member := &familyTestClient{h: admin.h}
	code, raw = admin.do(t, http.MethodPost, "/api/users", map[string]any{
		"username": "ayse", "password": "member-pass-123", "folders": []string{"docs"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create member: %d %s", code, raw)
	}
	member.login(t, "ayse", "member-pass-123")
	code, raw = member.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{
		"current_password": "member-pass-123", "new_password": "member-pass-456",
	})
	if code != http.StatusOK {
		t.Fatalf("member first password: %d %s", code, raw)
	}
	code, _ = member.do(t, http.MethodPost, "/api/shares", map[string]any{
		"path": "docs/merhaba.txt", "source": "cloud", "remote": "testbox",
	})
	if code != http.StatusForbidden {
		t.Fatalf("member cloud share expected 403, got %d", code)
	}
	// Missing remote/path traversal are rejected before touching the cloud.
	code, _ = admin.do(t, http.MethodPost, "/api/shares", map[string]any{"path": "docs/merhaba.txt", "source": "cloud", "remote": ""})
	if code != http.StatusBadRequest {
		t.Fatalf("empty remote expected 400, got %d", code)
	}
	code, _ = admin.do(t, http.MethodPost, "/api/shares", map[string]any{"path": "../docs/merhaba.txt", "source": "cloud", "remote": "testbox"})
	if code != http.StatusBadRequest {
		t.Fatalf("cloud traversal expected 400, got %d", code)
	}
}

func TestCloudShareFolderListingZipAndSubFile(t *testing.T) {
	_, admin := setupCloudShareTest(t)
	h := admin.h

	code, raw := admin.do(t, http.MethodPost, "/api/shares", map[string]any{
		"path": "paylas", "source": "cloud", "remote": "testbox",
	})
	if code != http.StatusCreated {
		t.Fatalf("create cloud folder share: %d %s", code, raw)
	}
	var sh struct {
		Token string `json:"token"`
		IsDir bool   `json:"is_dir"`
	}
	_ = json.Unmarshal(raw, &sh)
	if !sh.IsDir || sh.Token == "" {
		t.Fatalf("folder share response: %s", raw)
	}
	code, raw = admin.do(t, http.MethodGet, "/s/"+sh.Token, nil)
	if code != http.StatusOK || !strings.Contains(string(raw), "a.txt") || !strings.Contains(string(raw), "b.txt") {
		t.Fatalf("cloud folder page: %d %s", code, raw)
	}
	// Individual nested file download.
	code, raw = admin.do(t, http.MethodGet, "/s/"+sh.Token+"?file="+url.QueryEscape("alt/b.txt"), nil)
	if code != http.StatusOK || string(raw) != "BETA!" {
		t.Fatalf("cloud folder subfile: %d %q", code, raw)
	}
	code, _ = admin.do(t, http.MethodGet, "/s/"+sh.Token+"?file="+url.QueryEscape("../docs/merhaba.txt"), nil)
	if code != http.StatusNotFound {
		t.Fatalf("cloud folder traversal expected 404, got %d", code)
	}
	// Archive stream contains relative paths for all nested files.
	code, raw = admin.do(t, http.MethodGet, "/s/"+sh.Token+"?dl=zip", nil)
	if code != http.StatusOK {
		t.Fatalf("cloud folder zip: %d %s", code, raw)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("cloud zip parse: %v", err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		got[f.Name] = string(b)
	}
	if got["a.txt"] != "ALPHA" || got["alt/b.txt"] != "BETA!" || len(got) != 2 {
		t.Fatalf("cloud zip entries: %+v", got)
	}

	// Password + single-download folder share: POST returns one zip, second attempt fails.
	code, raw = admin.do(t, http.MethodPost, "/api/shares", map[string]any{
		"path": "paylas", "source": "cloud", "remote": "testbox", "password": "dir-pw", "max_downloads": 1,
	})
	if code != http.StatusCreated {
		t.Fatalf("create password cloud folder: %d %s", code, raw)
	}
	_ = json.Unmarshal(raw, &sh)
	code, raw = cloudSharePostForm(t, h, sh.Token, "dir-pw")
	if code != http.StatusOK || len(raw) < 4 {
		t.Fatalf("password cloud folder zip: %d", code)
	}
	code, _ = admin.do(t, http.MethodGet, "/s/"+sh.Token+"?dl=zip", nil)
	if code != http.StatusNotFound {
		t.Fatalf("consumed cloud folder expected 404, got %d", code)
	}

	// A cloud folder that no longer exists is reported missing.
	code, _ = admin.do(t, http.MethodPost, "/api/shares", map[string]any{"path": "yok", "source": "cloud", "remote": "testbox"})
	if code != http.StatusBadRequest {
		t.Fatalf("missing cloud path expected 400, got %d", code)
	}
}

func TestCloudShareTokenRejectsMissingShare(t *testing.T) {
	_, admin := setupCloudShareTest(t)
	code, _ := admin.do(t, http.MethodGet, "/s/nonexistenttoken", nil)
	if code != http.StatusNotFound {
		t.Fatalf("unknown share expected 404, got %d", code)
	}
}

func cloudSharePostForm(t *testing.T, h http.Handler, token, password string) (int, []byte) {
	t.Helper()
	form := url.Values{"password": {password}}
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/s/"+token, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}
