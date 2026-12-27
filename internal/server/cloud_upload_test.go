package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCloudUploadConflictRequiresOverwrite(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	binDir := filepath.Join(srv.cfg.DataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLog := filepath.Join(srv.cfg.DataDir, "uploads")
	t.Setenv("ALCOVE_TEST_UPLOAD_LOG", writeLog)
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
    case "$*" in
      *unavailable.txt*) echo "WebDAV gateway not found" >&2; exit 1 ;;
      *var.txt*) echo '{"Name":"var.txt","Size":3,"IsDir":false}' ;;
      *) echo "object not found" >&2; exit 4 ;;
    esac ;;
  rcat) cat >/dev/null && printf 'upload\n' >> "$ALCOVE_TEST_UPLOAD_LOG" ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "rclone"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.DataDir, "rclone.conf"), []byte("[testbox]\ntype = local\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Uploading an existing name without overwrite must ask first (409 + conflicts).
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/cloud/upload?remote=testbox&path=", "var.txt", "yeni", cookie, csrf))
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
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/cloud/upload?remote=testbox&path=", "unavailable.txt", "yeni", cookie, csrf))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unavailable destination lookup: want 400, got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(writeLog); !os.IsNotExist(err) {
		t.Fatalf("failed lookup unexpectedly attempted an upload: %v", err)
	}

	// A new name uploads normally.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/cloud/upload?remote=testbox&path=", "yeni.txt", "içerik", cookie, csrf))
	if rec.Code != http.StatusOK {
		t.Fatalf("new cloud upload: %d %s", rec.Code, rec.Body.String())
	}

	// With overwrite=1 the existing name is replaced.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/cloud/upload?remote=testbox&path=&overwrite=1", "var.txt", "yeni", cookie, csrf))
	if rec.Code != http.StatusOK {
		t.Fatalf("overwrite cloud upload: %d %s", rec.Code, rec.Body.String())
	}
}
