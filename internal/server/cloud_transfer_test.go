package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestCloudTransferFinishesAfterRequestCancellation(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)
	dir := srv.cfg.DataDir
	t.Setenv("ALCOVE_TEST_TRANSFER_DIR", dir)
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	for path, contents := range map[string]string{
		filepath.Join(dir, "rclone.conf"):              "[fixture]\ntype = webdav\n",
		filepath.Join(srv.cfg.FilesRoot, "report.txt"): "fixture content",
		filepath.Join(dir, "bin/rclone"): `#!/bin/sh
			[ "$1" = --config ] && shift 2
			case "$1" in
			listremotes) printf 'fixture: webdav\n' ;;
			lsjson) printf '[]\n' ;;
			copy)
			cd "$ALCOVE_TEST_TRANSFER_DIR" || exit 1
			touch started || exit 1
			n=0
			while [ ! -f release ] && [ "$n" -lt 300 ]; do sleep .01; n=$((n+1)); done
			[ -f release ] || exit 1
			touch finished ;;
			*) exit 1 ;;
			esac
			`,
	} {
		if err := os.WriteFile(path, []byte(contents), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/cloud/transfer", bytes.NewBufferString(`{"mode":"copy","src_type":"local","src_paths":["report.txt"],"dst_type":"cloud","dst_remote":"fixture","dst_path":"incoming"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://example.com")
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); h.ServeHTTP(rec, req) }()
	release := filepath.Join(dir, "release")
	t.Cleanup(func() {
		_ = os.WriteFile(release, nil, 0600)
		<-done
	})
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("transfer did not reach the copy subprocess")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
		t.Fatalf("handler quit before the blocked copy was released: %d", rec.Code)
	case <-time.After(100 * time.Millisecond):
	}
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("copy did not finish after request cancellation")
	}
	if _, err := os.Stat(filepath.Join(dir, "finished")); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("copy completion: status=%d, trace=%v", rec.Code, err)
	}
}
