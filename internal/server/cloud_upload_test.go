package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	listLog := filepath.Join(srv.cfg.DataDir, "lsjson")
	t.Setenv("ALCOVE_TEST_UPLOAD_LOG", writeLog)
	t.Setenv("ALCOVE_TEST_LSJSON_LOG", listLog)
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
      *) echo '[{"Name":"var.txt","Size":3,"IsDir":false}]' ;;
    esac ;;
  rcat) cat >/dev/null && printf '%s\n' "$2" >> "$ALCOVE_TEST_UPLOAD_LOG" ;;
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
	h.ServeHTTP(rec, uploadRequest(t, "/api/cloud/upload?remote=testbox&path=unavailable", "yeni.txt", "yeni", cookie, csrf))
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

	// With overwrite=1 the existing name is replaced without listing.
	_ = os.Remove(listLog)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/cloud/upload?remote=testbox&path=&overwrite=1", "var.txt", "yeni", cookie, csrf))
	if rec.Code != http.StatusOK {
		t.Fatalf("overwrite cloud upload: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(listLog); !os.IsNotExist(err) {
		t.Fatalf("overwrite upload should not call lsjson")
	}

	// conflict=rename lists the target directory ONCE even for duplicate batch parts:
	// first dup uploads as dup.txt, second renames to dup (1).txt.
	_ = os.Remove(listLog)
	_ = os.Remove(writeLog)
	var dupBuf bytes.Buffer
	mw := multipart.NewWriter(&dupBuf)
	for _, c := range []string{"one", "two"} {
		fw, _ := mw.CreateFormFile("files", "dup.txt")
		_, _ = fw.Write([]byte(c))
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/cloud/upload?remote=testbox&path=&conflict=rename", &dupBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename duplicate batch failed: %d %s", rec.Code, rec.Body.String())
	}
	lsLines, _ := os.ReadFile(listLog)
	if bytes.Count(lsLines, []byte("\n")) != 1 {
		t.Fatalf("expected single lsjson call for cloud upload batch, got:\n%s", lsLines)
	}
	upLines, _ := os.ReadFile(writeLog)
	if !strings.Contains(string(upLines), "testbox:dup.txt\n") || !strings.Contains(string(upLines), "testbox:dup (1).txt\n") {
		t.Fatalf("expected dup.txt and dup (1).txt uploaded, got:\n%s", upLines)
	}
}
