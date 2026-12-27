package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFileOpsAndCloudEndpoints(t *testing.T) {
	srv, h := newTestServer(t)

	// Setup admin session
	req := httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	var setupResp struct {
		CSRF string `json:"csrf"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setupResp)
	cookie := rec.Result().Cookies()[0]

	// Seed a quick place, file and zip archive
	_ = os.MkdirAll(filepath.Join(srv.cfg.FilesRoot, "Belgeler"), 0o755)
	_ = os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "note.txt"), []byte("merhaba"), 0o644)
	zf, err := os.Create(filepath.Join(srv.cfg.FilesRoot, "pack.zip"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("inside.txt")
	_, _ = w.Write([]byte("zipped"))
	_ = zw.Close()
	_ = zf.Close()

	// Unauthenticated places/cloud rejected
	for _, path := range []string{"/api/files/places", "/api/cloud/status", "/api/cloud/remotes"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s expected 401, got %d", path, r.Code)
		}
	}

	// GET /api/files/places
	req = httptest.NewRequest("GET", "http://localhost:8080/api/files/places", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"Belgeler"`)) {
		t.Fatalf("GET /api/files/places failed: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/files/copy requires CSRF
	req = httptest.NewRequest("POST", "http://localhost:8080/api/files/copy", bytes.NewBufferString(`{"paths":["note.txt"],"dest":"Belgeler"}`))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("copy without CSRF expected 403, got %d", rec.Code)
	}

	// POST /api/files/copy works and logs a job
	req = httptest.NewRequest("POST", "http://localhost:8080/api/files/copy", bytes.NewBufferString(`{"paths":["note.txt"],"dest":"Belgeler"}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("copy failed: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/files/move works
	req = httptest.NewRequest("POST", "http://localhost:8080/api/files/move", bytes.NewBufferString(`{"paths":["pack.zip"],"dest":"Belgeler"}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("move failed: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/files/extract works
	req = httptest.NewRequest("POST", "http://localhost:8080/api/files/extract", bytes.NewBufferString(`{"path":"Belgeler/pack.zip","dest":"Belgeler/unpacked"}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"extracted":1`)) {
		t.Fatalf("extract failed: %d %s", rec.Code, rec.Body.String())
	}

	// GET /api/cloud/status & /api/cloud/remotes succeed
	req = httptest.NewRequest("GET", "http://localhost:8080/api/cloud/remotes", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cloud remotes failed: %d %s", rec.Code, rec.Body.String())
	}

	// Fake/unlisted mount must be rejected with 400
	req = httptest.NewRequest("GET", "http://localhost:8080/api/files?mount=/etc/nonexistent", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid mount expected 400, got %d %s", rec.Code, rec.Body.String())
	}

	// Real disk mount from sys.Snapshot().Disks must return 200 OK
	disks := srv.sys.Snapshot().Disks
	targetMount := ""
	for _, d := range disks {
		if d.Mount == "/" {
			targetMount = d.Mount
			break
		}
		if fi, err := os.Stat(d.Mount); err == nil && fi.IsDir() && targetMount == "" {
			targetMount = d.Mount
		}
	}
	if targetMount != "" {
		req = httptest.NewRequest("GET", "http://localhost:8080/api/files?mount="+targetMount, nil)
		req.AddCookie(cookie)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("real mount %q expected 200, got %d %s", targetMount, rec.Code, rec.Body.String())
		}
	}

	// Mutation endpoints also reject invalid mounts
	req = httptest.NewRequest("POST", "http://localhost:8080/api/files/copy", bytes.NewBufferString(`{"paths":["note.txt"],"dest":"","src_mount":"/etc/nonexistent"}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("copy with invalid src_mount expected 400, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("PUT", "http://localhost:8080/api/files/content", bytes.NewBufferString(`{"path":"x.txt","content":"hi","mount":"/etc/nonexistent"}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("write with invalid mount expected 400, got %d %s", rec.Code, rec.Body.String())
	}

	// New cloud install/oauth endpoints enforce auth + CSRF
	for _, tc := range []struct {
		method, path, body string
	}{
		{"POST", "/api/cloud/install-rclone", `{}`},
		{"POST", "/api/cloud/oauth/start", `{"provider":"drive"}`},
		{"POST", "/api/cloud/oauth/complete", `{"session_id":"oa-none","redirect_url":"http://127.0.0.1:53682/?code=x","name":"gdrive"}`},
		{"DELETE", "/api/cloud/oauth/oa-none", ``},
	} {
		// Unauthenticated -> 401
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(tc.method, "http://localhost:8080"+tc.path, bytes.NewBufferString(tc.body)))
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without auth expected 401, got %d", tc.method, tc.path, r.Code)
		}
		// Missing CSRF -> 403
		req = httptest.NewRequest(tc.method, "http://localhost:8080"+tc.path, bytes.NewBufferString(tc.body))
		req.AddCookie(cookie)
		r = httptest.NewRecorder()
		h.ServeHTTP(r, req)
		if r.Code != http.StatusForbidden {
			t.Fatalf("%s %s without CSRF expected 403, got %d", tc.method, tc.path, r.Code)
		}
	}

	// DELETE /api/cloud/oauth/{id} with valid CSRF succeeds
	req = httptest.NewRequest("DELETE", "http://localhost:8080/api/cloud/oauth/oa-none", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/cloud/oauth/oa-none expected 200, got %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/cloud/oauth/start with unsupported provider returns 400
	req = httptest.NewRequest("POST", "http://localhost:8080/api/cloud/oauth/start", bytes.NewBufferString(`{"provider":"mega"}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/cloud/oauth/start invalid provider expected 400, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestSysMountUnlockLockAndDeleteProtection(t *testing.T) {
	srv, h := newTestServer(t)

	// Setup admin
	req := httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	var setupResp struct {
		CSRF string `json:"csrf"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setupResp)
	cookie := rec.Result().Cookies()[0]

	hasRoot := false
	for _, d := range srv.sys.Snapshot().Disks {
		if d.Mount == "/" {
			hasRoot = true
			break
		}
	}
	if !hasRoot {
		t.Skip("system root (/) mount not present in disks snapshot")
	}

	doReq := func(method, target, body, confirmPw string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost:8080"+target, bytes.NewBufferString(body))
		r.AddCookie(cookie)
		r.Header.Set("X-CSRF-Token", setupResp.CSRF)
		r.Header.Set("Origin", "http://localhost:8080")
		if confirmPw != "" {
			r.Header.Set("X-Confirm-Password", confirmPw)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// 1. Locked by default: DELETE / mkdir / write on mount=/ must return 403
	if w := doReq("DELETE", "/api/files?mount=/&path=tmp/nonexistent", "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("locked DELETE mount=/ expected 403, got %d %s", w.Code, w.Body.String())
	}
	if w := doReq("POST", "/api/files/mkdir", `{"path":"tmp","name":"hc-lock-test","mount":"/"}`, ""); w.Code != http.StatusForbidden {
		t.Fatalf("locked mkdir mount=/ expected 403, got %d %s", w.Code, w.Body.String())
	}
	if w := doReq("PUT", "/api/files/content", `{"path":"tmp/hc-lock-test.txt","content":"x","mount":"/"}`, ""); w.Code != http.StatusForbidden {
		t.Fatalf("locked write mount=/ expected 403, got %d %s", w.Code, w.Body.String())
	}

	// 2. Wrong password unlock -> 401
	if w := doReq("POST", "/api/files/sys-unlock", `{"password":"wrong"}`, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong sys-unlock expected 401, got %d %s", w.Code, w.Body.String())
	}

	// 3. Right password unlock -> 200 with unlocked_until
	w := doReq("POST", "/api/files/sys-unlock", `{"password":"password123"}`, "")
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"unlocked_until"`)) {
		t.Fatalf("valid sys-unlock expected 200, got %d %s", w.Code, w.Body.String())
	}

	// Auth status reflects unlocked state
	req = httptest.NewRequest("GET", "http://localhost:8080/api/auth/status", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var stResp struct {
		SysUnlockedUntil string `json:"sys_unlocked_until"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &stResp)
	if stResp.SysUnlockedUntil == "" {
		t.Fatalf("expected non-empty sys_unlocked_until in /api/auth/status, got %s", rec.Body.String())
	}

	// 4. Unlocked but missing X-Confirm-Password on DELETE -> 403
	if w := doReq("DELETE", "/api/files?mount=/&path=hc-nonexistent-audit-test", "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("DELETE mount=/ without X-Confirm-Password expected 403, got %d %s", w.Code, w.Body.String())
	}

	// 5. Unlocked with wrong X-Confirm-Password on DELETE -> 401
	if w := doReq("DELETE", "/api/files?mount=/&path=hc-nonexistent-audit-test", "", "wrong"); w.Code != http.StatusUnauthorized {
		t.Fatalf("DELETE mount=/ with wrong X-Confirm-Password expected 401, got %d %s", w.Code, w.Body.String())
	}

	// 6. Critical system root (etc) cannot be deleted even with correct password -> 403
	if w := doReq("DELETE", "/api/files?mount=/&path=etc", "", "password123"); w.Code != http.StatusForbidden {
		t.Fatalf("DELETE mount=/ etc expected 403, got %d %s", w.Code, w.Body.String())
	}

	// Protected descendants and other write operations are blocked before any mutation.
	for _, test := range []struct{ method, target, body string }{
		{"DELETE", "/api/files?mount=/&path=etc/alcove-audit-test", ""},
		{"PUT", "/api/files/content", `{"path":"etc/alcove-audit-test","content":"x","mount":"/"}`},
		{"POST", "/api/files/mkdir", `{"path":"boot","name":"alcove-audit-test","mount":"/"}`},
		{"POST", "/api/files/rename", `{"path":"etc/alcove-audit-test","new_name":"changed","mount":"/"}`},
		{"POST", "/api/files/copy", `{"paths":["nonexistent"],"dest":"usr/share","dst_mount":"/"}`},
		{"POST", "/api/files/move", `{"paths":["etc/alcove-audit-test"],"dest":"","src_mount":"/"}`},
		{"POST", "/api/files/extract", `{"path":"nonexistent.zip","dest":"etc","mount":"/"}`},
		{"POST", "/api/files/zip-create", `{"paths":["nonexistent"],"dir":"etc","name":"test.zip","mount":"/"}`},
		{"POST", "/api/cloud/transfer", `{"mode":"move","src_type":"local","src_mount":"/","src_paths":["etc/alcove-audit-test"],"dst_type":"cloud","dst_remote":"test"}`},
	} {
		if w := doReq(test.method, test.target, test.body, "password123"); w.Code != http.StatusForbidden {
			t.Errorf("%s %s: expected 403, got %d %s", test.method, test.target, w.Code, w.Body.String())
		}
	}

	// 7. Critical system root (etc) cannot be moved -> 403
	if w := doReq("POST", "/api/files/move", `{"paths":["etc"],"dest":"tmp","src_mount":"/","dst_mount":"/"}`, ""); w.Code != http.StatusForbidden {
		t.Fatalf("move mount=/ etc expected 403, got %d %s", w.Code, w.Body.String())
	}

	// 8. Re-lock immediately restores 403 protection
	if w := doReq("POST", "/api/files/sys-lock", `{}`, ""); w.Code != http.StatusOK {
		t.Fatalf("sys-lock expected 200, got %d %s", w.Code, w.Body.String())
	}
	if w := doReq("POST", "/api/files/mkdir", `{"path":"tmp","name":"hc-lock-test","mount":"/"}`, ""); w.Code != http.StatusForbidden {
		t.Fatalf("re-locked mkdir mount=/ expected 403, got %d %s", w.Code, w.Body.String())
	}
}

func TestProtectedSystemRootDescendants(t *testing.T) {
	for _, p := range []string{"etc", "/etc/fstab", "boot/vmlinuz", "usr/local/bin/x", "tmp/../var/log/x", `etc\fstab`, "/", "."} {
		if !isProtectedSystemRootPath(p) {
			t.Errorf("unprotected path: %q", p)
		}
	}
	if isProtectedSystemRootPath("alcove-audit-unprotected/file") {
		t.Fatal("unprotected top-level directory was blocked")
	}
}
