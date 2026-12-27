package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akdrhmz/alcove/internal/store"
)

func setupMemberSession(t *testing.T, srv *Server, h http.Handler, username, password string, folders []string) (adminCookie *http.Cookie, adminCSRF string, memberCookie *http.Cookie, memberCSRF string) {
	t.Helper()
	adminCookie, adminCSRF = setupTestAdminCookieAndCSRF(t, h)
	if _, err := srv.store.CreateFamilyUser(username, password, folders, nil); err != nil {
		t.Fatalf("CreateFamilyUser: %v", err)
	}
	loginBody, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("member login: %d %s", rec.Code, rec.Body.String())
	}
	var loginResp struct {
		CSRF string `json:"csrf"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	memberCookie = rec.Result().Cookies()[0]
	memberCSRF = loginResp.CSRF

	// Complete first-login password change so member can access file APIs.
	pwBody, _ := json.Marshal(map[string]string{"current_password": password, "new_password": password + "-new"})
	req = httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/first-password", bytes.NewReader(pwBody))
	req.Header.Set("Origin", "http://localhost:8080")
	req.Header.Set("X-CSRF-Token", memberCSRF)
	req.AddCookie(memberCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("member first-password: %d %s", rec.Code, rec.Body.String())
	}
	return adminCookie, adminCSRF, memberCookie, memberCSRF
}

func TestSharePostBypassDisabledOwnerAndSymlinkReplacement(t *testing.T) {
	srv, h := newTestServer(t)
	if err := os.MkdirAll(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "Gizli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "rapor.txt"), []byte("RAPOR"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "Gizli", "sir.txt"), []byte("SIR"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, memberCookie, memberCSRF := setupMemberSession(t, srv, h, "ali", "ali-pass-1", []string{"Belgeler"})

	// Member creates password-protected file share and folder share.
	createShare := func(payload string) store.FileShareInfo {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/shares", bytes.NewBufferString(payload))
		req.Header.Set("Origin", "http://localhost:8080")
		req.Header.Set("X-CSRF-Token", memberCSRF)
		req.AddCookie(memberCookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create share %s: %d %s", payload, rec.Code, rec.Body.String())
		}
		var info store.FileShareInfo
		_ = json.Unmarshal(rec.Body.Bytes(), &info)
		return info
	}
	fileShare := createShare(`{"path":"Belgeler/rapor.txt","ttl_hours":1,"password":"pw1"}`)
	dirShare := createShare(`{"path":"Belgeler","ttl_hours":1,"password":"pw2"}`)

	// 1. Revoke member's access to Belgeler -> POST /s/{token} must return 404 (not serve file or zip).
	if _, err := srv.store.UpdateFamilyUserAccess("ali", []string{"Baska"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ tok, pw string }{
		{fileShare.Token, "pw1"},
		{dirShare.Token, "pw2"},
	} {
		form := url.Values{"password": {tc.pw}}
		req := httptest.NewRequest(http.MethodPost, "/s/"+tc.tok, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "10.0.1.1:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("POST /s/%s after access revoked expected 404, got %d", tc.tok, rec.Code)
		}
	}

	// 2. Restore access with !Belgeler/Gizli exclusion, then disable member -> both GET & POST return 404.
	if _, err := srv.store.UpdateFamilyUserAccess("ali", []string{"Belgeler", "!Belgeler/Gizli"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.SetFamilyUserDisabled("ali", true); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/s/"+fileShare.Token, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET share of disabled member expected 404, got %d", rec.Code)
	}
	form := url.Values{"password": {"pw1"}}
	req := httptest.NewRequest(http.MethodPost, "/s/"+fileShare.Token, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "10.0.1.2:1234"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("POST share of disabled member expected 404, got %d", rec.Code)
	}

	// 3. Re-enable member; verify symlink inside Belgeler pointing to !Belgeler/Gizli is denied by shareOwnerDeny.
	if _, err := srv.store.SetFamilyUserDisabled("ali", false); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(srv.cfg.FilesRoot, "Belgeler", "kacak.txt")
	if err := os.Symlink(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "Gizli", "sir.txt"), escapeLink); err != nil {
		t.Fatal(err)
	}
	sh, _ := srv.store.GetShare(dirShare.Token)
	if srv.sharePathAllowed(sh, "Belgeler/kacak.txt") {
		t.Fatal("symlink pointing into !excluded subfolder must be denied by sharePathAllowed")
	}

	// 4. Replace shared file with symlink after creation -> serveConsumedShare must refuse with 404.
	raporPath := filepath.Join(srv.cfg.FilesRoot, "Belgeler", "rapor.txt")
	if err := os.Remove(raporPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "Gizli", "sir.txt"), raporPath); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/s/"+fileShare.Token, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "10.0.1.3:1234"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("POST share replaced by symlink expected 404, got %d", rec.Code)
	}
}

func TestRenameCopyMoveTrailingSlashAndDotNormalization(t *testing.T) {
	srv, h := newTestServer(t)
	if err := os.MkdirAll(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "Gizli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "Acik"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "Acik", "not.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, memberCookie, memberCSRF := setupMemberSession(t, srv, h, "veli", "veli-pass-1", []string{"Belgeler", "!Belgeler/Gizli"})

	post := func(endpoint, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8080"+endpoint, bytes.NewBufferString(body))
		req.Header.Set("Origin", "http://localhost:8080")
		req.Header.Set("X-CSRF-Token", memberCSRF)
		req.AddCookie(memberCookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Trailing slash on rename must not compute wrong parent and allow renaming into excluded sibling "Gizli".
	if rec := post("/api/files/rename", `{"path":"Belgeler/Acik/","new_name":"Gizli"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("rename trailing slash into excluded target expected 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/files/rename", `{"path":"Belgeler/Acik/.","new_name":"Gizli"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("rename /. into excluded target expected 403, got %d %s", rec.Code, rec.Body.String())
	}

	// Copy / move with trailing "/." or "/" must compute real base name ("Gizli") and deny excluded target.
	if err := os.MkdirAll(filepath.Join(srv.cfg.FilesRoot, "Belgeler", "Acik", "Gizli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if rec := post("/api/files/copy", `{"paths":["Belgeler/Acik/Gizli/."],"dest":"Belgeler"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("copy /. into excluded destination expected 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/files/move", `{"paths":["Belgeler/Acik/Gizli/"],"dest":"Belgeler"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("move trailing slash into excluded destination expected 403, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestLocalUploadSequentialConflictSkipAndRename(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	// conflict=skip: first uploads as batch.txt, second same-name upload is skipped.
	rec, _ := uploadViaAPI(t, h, cookie, csrf, "", "batch.txt", "first", "skip")
	if rec.Code != http.StatusOK {
		t.Fatalf("first upload: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = uploadViaAPI(t, h, cookie, csrf, "", "batch.txt", "second", "skip")
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate skip upload: %d %s", rec.Code, rec.Body.String())
	}
	var skipBody struct {
		Items   []any    `json:"items"`
		Skipped []string `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &skipBody); err != nil || len(skipBody.Items) != 0 || len(skipBody.Skipped) != 1 || skipBody.Skipped[0] != "batch.txt" {
		t.Fatalf("skip response mismatch: %s (%v)", rec.Body.String(), err)
	}
	got, err := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "batch.txt"))
	if err != nil || string(got) != "first" {
		t.Fatalf("expected first upload kept as batch.txt, got %q err=%v", got, err)
	}

	// conflict=rename into clean subdir: first is batch.txt, second is batch (1).txt.
	if err := os.MkdirAll(filepath.Join(srv.cfg.FilesRoot, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec, _ = uploadViaAPI(t, h, cookie, csrf, "sub", "batch.txt", "first", "rename")
	if rec.Code != http.StatusOK {
		t.Fatalf("first sub upload: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = uploadViaAPI(t, h, cookie, csrf, "sub", "batch.txt", "second", "rename")
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate rename upload: %d %s", rec.Code, rec.Body.String())
	}
	got1, err1 := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "sub", "batch.txt"))
	got2, err2 := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "sub", "batch (1).txt"))
	if err1 != nil || string(got1) != "first" || err2 != nil || string(got2) != "second" {
		t.Fatalf("expected batch.txt='first' and batch (1).txt='second', got (%q,%v) (%q,%v)", got1, err1, got2, err2)
	}
}

func TestCloudSharePasswordGateAndDownloadMaxValidation(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	binDir := filepath.Join(srv.cfg.DataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lsLog := filepath.Join(srv.cfg.DataDir, "ls.log")
	t.Setenv("ALCOVE_TEST_CLOUD_LS_LOG", lsLog)
	script := `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in
    --config) shift 2 ;;
    *) break ;;
  esac
done
cmd="$1"
case "$cmd" in
  listremotes) echo "box: webdav" ;;
  lsjson)
    case "$*" in
      *--stat*) echo '{"Name":"shared","Path":"shared","Size":-1,"IsDir":true}' ;;
      *)
        printf '%s\n' "$*" >> "$ALCOVE_TEST_CLOUD_LS_LOG"
        echo '[{"Name":"sub","IsDir":true,"Size":-1}]'
        ;;
    esac ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "rclone"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.DataDir, "rclone.conf"), []byte("[box]\ntype = webdav\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Create password-protected cloud directory share.
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/shares", bytes.NewBufferString(`{"source":"cloud","remote":"box","path":"shared","ttl_hours":1,"password":"pw"}`))
	req.Header.Set("Origin", "http://localhost:8080")
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create cloud share: %d %s", rec.Code, rec.Body.String())
	}
	var sh store.FileShareInfo
	_ = json.Unmarshal(rec.Body.Bytes(), &sh)

	// GET on password-protected cloud dir share must NOT walk remote directory.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/s/"+sh.Token, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="password"`) {
		t.Fatalf("expected password gate 200, got %d", rec.Code)
	}
	if _, err := os.Stat(lsLog); !os.IsNotExist(err) {
		t.Fatalf("password-protected cloud dir share enumerated remote files before password check")
	}

	// addCloudDirToZip enforces depth cap (> 16).
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	err := srv.addCloudDirToZip(context.Background(), zw, "box", "shared", "", 0, &cloudZipStats{})
	_ = zw.Close()
	if err == nil || !strings.Contains(err.Error(), "derinlik") {
		t.Fatalf("expected depth limit error from addCloudDirToZip, got %v", err)
	}

	// handleCloudDownload validates max before setting Content-Disposition attachment header.
	req = httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/cloud/download?remote=box&path=a.txt&max=999999999", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid max expected 400, got %d", rec.Code)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != "" {
		t.Fatalf("error response must not carry Content-Disposition header, got %q", cd)
	}
}
