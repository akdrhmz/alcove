package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCloudTransferChecksAllDestinationNamesBeforeWriting(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)
	binDir := filepath.Join(srv.cfg.DataDir, "bin")
	if err := os.Mkdir(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	transferLog := filepath.Join(srv.cfg.DataDir, "transfers")
	t.Setenv("ALCOVE_TEST_TRANSFER_LOG", transferLog)
	script := `#!/bin/sh
[ "$1" = --config ] && shift 2
case "$1" in
  listremotes) printf 'openlist: webdav\n' ;;
  lsjson)
    case "$*" in
      *openlist:ready) printf '[]\n' ;;
      *openlist:occupied) printf '[{"Name":"report.txt","IsDir":false}]\n' ;;
      *openlist:unavailable) printf 'WebDAV gateway not found\n' >&2; exit 1 ;;
      *) exit 1 ;;
    esac ;;
  move|copy) printf '%s\n' "$*" >> "$ALCOVE_TEST_TRANSFER_LOG" ;;
  *) exit 1 ;;
esac
`
	for name, data := range map[string]string{
		"bin/rclone":  script,
		"rclone.conf": "[openlist]\ntype = webdav\n",
	} {
		if err := os.WriteFile(filepath.Join(srv.cfg.DataDir, name), []byte(data), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"first.txt", "report.txt"} {
		if err := os.WriteFile(filepath.Join(srv.cfg.FilesRoot, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, mode, dest string
		paths            []string
		status           int
	}{
		{"move conflict on second item", "move", "occupied", []string{"first.txt", "report.txt"}, http.StatusConflict},
		{"copy conflict", "copy", "occupied", []string{"report.txt"}, http.StatusConflict},
		{"unavailable destination", "move", "unavailable", []string{"report.txt"}, http.StatusBadRequest},
		{"duplicate destination", "move", "ready", []string{"report.txt", "report.txt"}, http.StatusConflict},
		{"new destination names", "move", "ready", []string{"first.txt", "report.txt"}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{
				"mode": tc.mode, "src_type": "local", "src_paths": tc.paths,
				"dst_type": "cloud", "dst_remote": "openlist", "dst_path": tc.dest,
			})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/cloud/transfer", bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "http://example.com")
			req.Header.Set("X-CSRF-Token", csrf)
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Errorf("status %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			log, err := os.ReadFile(transferLog)
			if tc.status == http.StatusOK {
				if err != nil || bytes.Count(log, []byte("\n")) != len(tc.paths) {
					t.Fatalf("expected one transfer per file, got %q (%v)", log, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("rejected transfer must not invoke rclone copy/move; got %q (%v)", log, err)
			}
		})
	}
}
