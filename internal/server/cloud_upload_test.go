package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// cloudUploadViaAPI, tek dosyayı parçalı uç noktalarla (init → chunk → complete)
// verilen uzak depoya yükler. complete yanıtı arka plan işi başlatır.
func cloudUploadViaAPI(t *testing.T, h http.Handler, cookie *http.Cookie, csrf, remote, dir, filename, content, conflict string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	q := url.Values{}
	q.Set("remote", remote)
	q.Set("path", dir)
	q.Set("name", filename)
	q.Set("size", strconv.Itoa(len(content)))
	rec, init := doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/cloud/upload/init?"+q.Encode(), nil)
	if rec.Code != http.StatusOK {
		return rec, init
	}
	id, _ := init["id"].(string)
	if len(content) > 0 {
		rec, _ = doUploadAPI(t, h, cookie, csrf, http.MethodPut, "/api/cloud/upload/chunk?id="+url.QueryEscape(id)+"&offset=0", []byte(content))
		if rec.Code != http.StatusOK {
			return rec, nil
		}
	}
	complete := "/api/cloud/upload/complete?id=" + url.QueryEscape(id)
	switch conflict {
	case "":
	case "overwrite=1":
		complete += "&overwrite=1"
	default:
		complete += "&conflict=" + url.QueryEscape(conflict)
	}
	return doUploadAPI(t, h, cookie, csrf, http.MethodPost, complete, nil)
}

func waitForFile(t *testing.T, path, substr string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), substr) {
			return string(data)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %q in %s (last: %q err=%v)", substr, path, string(data), err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCloudUploadConflictRequiresOverwrite(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	binDir := filepath.Join(srv.cfg.DataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	remoteDir := filepath.Join(srv.cfg.DataDir, "remote")
	if err := os.MkdirAll(remoteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLog := filepath.Join(srv.cfg.DataDir, "rcat.log")
	listLog := filepath.Join(srv.cfg.DataDir, "lsjson")
	t.Setenv("ALCOVE_TEST_UPLOAD_LOG", writeLog)
	t.Setenv("ALCOVE_TEST_LSJSON_LOG", listLog)
	t.Setenv("ALCOVE_TEST_CLOUD_DIR", remoteDir)
	script := `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in
    --config) shift 2 ;;
    *) break ;;
  esac
done
cmd="$1"
case "$cmd" in
  listremotes) echo "testbox: local" ;;
  lsjson)
    printf '%s\n' "$*" >> "$ALCOVE_TEST_LSJSON_LOG"
    case "$*" in
      *testbox:unavailable*) echo "WebDAV gateway not found" >&2; exit 1 ;;
    esac
    rel=$(printf '%s\n' "$@" | sed -n 's/.*testbox:\(.*\)/\1/p' | tail -1)
    d="$ALCOVE_TEST_CLOUD_DIR/$rel"
    printf '['
    first=1
    for f in "$d"/*; do
      [ -e "$f" ] || continue
      [ $first -eq 1 ] || printf ','
      first=0
      printf '{"Name":"%s","Size":%s,"IsDir":false}' "$(basename "$f")" "$(wc -c < "$f")"
    done
    printf ']\n'
    ;;
  rcat)
    target="$2"
    dest="$ALCOVE_TEST_CLOUD_DIR/${target#testbox:}"
    mkdir -p "$(dirname "$dest")"
    cat > "$dest"
    printf '%s\n' "$target" >> "$ALCOVE_TEST_UPLOAD_LOG"
    ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "rclone"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.DataDir, "rclone.conf"), []byte("[testbox]\ntype = local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remoteDir, "var.txt"), []byte("var"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Uploading an existing name without overwrite must ask first (409 + conflicts).
	rec, _ := cloudUploadViaAPI(t, h, cookie, csrf, "testbox", "", "var.txt", "yeni", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflicting cloud upload expected 409, got %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Conflicts []string `json:"conflicts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Conflicts) != 1 || body.Conflicts[0] != "var.txt" {
		t.Fatalf("conflict list mismatch: %s (%v)", rec.Body.String(), err)
	}

	// A failed destination lookup must neither report success nor start rcat.
	rec, _ = cloudUploadViaAPI(t, h, cookie, csrf, "testbox", "unavailable", "yeni.txt", "yeni", "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unavailable destination lookup: want 400, got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(writeLog); !os.IsNotExist(err) {
		t.Fatalf("failed lookup unexpectedly attempted an upload: %v", err)
	}

	// A new name uploads normally (background job writes file).
	rec, _ = cloudUploadViaAPI(t, h, cookie, csrf, "testbox", "", "yeni.txt", "içerik", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("new cloud upload: %d %s", rec.Code, rec.Body.String())
	}
	waitForFile(t, writeLog, "testbox:yeni.txt")

	// With overwrite=1 the existing name is replaced without listing.
	_ = os.Remove(listLog)
	rec, _ = cloudUploadViaAPI(t, h, cookie, csrf, "testbox", "", "var.txt", "yeni", "overwrite=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("overwrite cloud upload: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(listLog); !os.IsNotExist(err) {
		t.Fatalf("overwrite upload should not call lsjson")
	}
	waitForFile(t, writeLog, "testbox:var.txt")
	got, _ := os.ReadFile(filepath.Join(remoteDir, "var.txt"))
	if string(got) != "yeni" {
		t.Fatalf("overwrite content not applied: %q", got)
	}

	// conflict=rename: second same-name upload becomes dup (1).txt.
	_ = os.Remove(listLog)
	rec, _ = cloudUploadViaAPI(t, h, cookie, csrf, "testbox", "", "dup.txt", "one", "rename")
	if rec.Code != http.StatusOK {
		t.Fatalf("rename first upload: %d %s", rec.Code, rec.Body.String())
	}
	waitForFile(t, writeLog, "testbox:dup.txt")
	rec, _ = cloudUploadViaAPI(t, h, cookie, csrf, "testbox", "", "dup.txt", "two", "rename")
	if rec.Code != http.StatusOK {
		t.Fatalf("rename second upload: %d %s", rec.Code, rec.Body.String())
	}
	upLines := waitForFile(t, writeLog, "testbox:dup (1).txt")
	if !strings.Contains(upLines, "testbox:dup.txt\n") {
		t.Fatalf("expected dup.txt uploaded, got:\n%s", upLines)
	}
}
