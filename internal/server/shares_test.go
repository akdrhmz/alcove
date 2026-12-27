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
	"sync/atomic"
	"testing"

	"github.com/akdrhmz/alcove/internal/config"
	"github.com/akdrhmz/alcove/internal/store"
)

func TestPublicFileSharesAndLogoutAll(t *testing.T) {
	srv, h := newTestServer(t)

	// Prepare test file and directory inside files root
	if err := os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "merhaba.txt"), []byte("Alcove Paylasim Testi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srv.cfg.FilesRoot, "klasor"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Setup admin session #1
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
	cookie1 := rec.Result().Cookies()[0]

	// Unauthenticated /api/shares rejected
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/shares", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /api/shares, got %d", rec.Code)
	}

	// Invalid share targets rejected (traversal, root, nonexistent)
	for _, badPath := range []string{"", "../secret.txt", "olmayan.txt"} {
		body, _ := json.Marshal(map[string]any{"path": badPath, "ttl_hours": 1})
		r := httptest.NewRequest("POST", "http://localhost:8080/api/shares", bytes.NewReader(body))
		r.AddCookie(cookie1)
		r.Header.Set("X-CSRF-Token", setupResp.CSRF)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for share path %q, got %d: %s", badPath, w.Code, w.Body.String())
		}
	}

	// 1. Passwordless single-download share
	r := httptest.NewRequest("POST", "http://localhost:8080/api/shares", bytes.NewBufferString(`{"path":"merhaba.txt","ttl_hours":24,"max_downloads":1}`))
	r.AddCookie(cookie1)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create share expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var sh1 store.FileShareInfo
	if err := json.Unmarshal(w.Body.Bytes(), &sh1); err != nil {
		t.Fatal(err)
	}

	// Backup export must never include share token/hash
	r = httptest.NewRequest("GET", "http://localhost:8080/api/backup/export", nil)
	r.AddCookie(cookie1)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || bytes.Contains(w.Body.Bytes(), []byte(sh1.Token)) || bytes.Contains(w.Body.Bytes(), []byte("pass_hash")) {
		t.Fatalf("backup export leaked share secret: %s", w.Body.String())
	}

	// Invalid token returns 404 HTML
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/not!valid", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("invalid token expected 404, got %d", w.Code)
	}

	// Default generated token is 10-char Base62
	if len(sh1.Token) != 10 {
		t.Fatalf("expected 10-char base62 share token, got %q (len=%d)", sh1.Token, len(sh1.Token))
	}

	// GET /s/{token} shows download card without consuming download (bot-safe)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+sh1.Token, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("share card expected 200, got %d", w.Code)
	}
	cardHTML := w.Body.String()
	if !strings.Contains(cardHTML, "merhaba.txt") || !strings.Contains(cardHTML, "?dl=1") {
		t.Fatalf("unexpected share card HTML: %s", cardHTML)
	}
	if strings.Contains(strings.ToLower(cardHTML), "<script") || strings.Contains(strings.ToLower(cardHTML), "onclick=") {
		t.Fatalf("share card HTML violates strict CSP")
	}

	// HEAD /s/{token}?dl=1 must not consume single-download limit
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("HEAD", "/s/"+sh1.Token+"?dl=1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("HEAD share expected 200, got %d", w.Code)
	}

	// First GET /s/{token}?dl=1 downloads file and consumes limit
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+sh1.Token+"?dl=1", nil))
	if w.Code != http.StatusOK || w.Body.String() != "Alcove Paylasim Testi" {
		t.Fatalf("share download failed: code=%d body=%q", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Fatalf("expected attachment Content-Disposition, got %q", cd)
	}
	if xcto := w.Header().Get("X-Content-Type-Options"); xcto != "nosniff" {
		t.Fatalf("expected nosniff header, got %q", xcto)
	}

	// Second GET /s/{token}?dl=1 returns 404 (limit exhausted)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+sh1.Token+"?dl=1", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("second download after limit=1 expected 404, got %d", w.Code)
	}

	// 2. Password-protected share
	r = httptest.NewRequest("POST", "http://localhost:8080/api/shares", bytes.NewBufferString(`{"path":"merhaba.txt","ttl_hours":24,"max_downloads":2,"password":"secret-share-pw"}`))
	r.AddCookie(cookie1)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create password share expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var sh2 store.FileShareInfo
	_ = json.Unmarshal(w.Body.Bytes(), &sh2)
	if !sh2.HasPassword {
		t.Fatal("expected has_password=true")
	}

	// GET returns password form
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+sh2.Token, nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="password"`) {
		t.Fatalf("expected password form HTML, got %d", w.Code)
	}
	if strings.Contains(strings.ToLower(w.Body.String()), "<script") {
		t.Fatal("password share HTML violates strict CSP")
	}

	// POST wrong password -> 401
	formBad := url.Values{"password": {"wrong"}}
	r = httptest.NewRequest("POST", "/s/"+sh2.Token, strings.NewReader(formBad.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "10.0.0.5:12345"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Parola hatal") {
		t.Fatalf("wrong share password expected 401, got %d", w.Code)
	}

	// POST right password -> 200 with file content
	formOK := url.Values{"password": {"secret-share-pw"}}
	r = httptest.NewRequest("POST", "/s/"+sh2.Token, strings.NewReader(formOK.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "10.0.0.5:12346"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != "Alcove Paylasim Testi" {
		t.Fatalf("valid share password download failed: %d %q", w.Code, w.Body.String())
	}

	// Delete share -> 404 on subsequent GET
	r = httptest.NewRequest("DELETE", "http://localhost:8080/api/shares/"+sh2.Token, nil)
	r.AddCookie(cookie1)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("delete share expected 200, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+sh2.Token, nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("deleted share expected 404, got %d", w.Code)
	}

	// 2b. Custom alias share + conflict rejection
	r = httptest.NewRequest("POST", "http://localhost:8080/api/shares", bytes.NewBufferString(`{"path":"merhaba.txt","ttl_hours":1,"max_downloads":0,"alias":"ozel-sunum"}`))
	r.AddCookie(cookie1)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("custom alias share expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var shAlias store.FileShareInfo
	_ = json.Unmarshal(w.Body.Bytes(), &shAlias)
	if shAlias.Token != "ozel-sunum" {
		t.Fatalf("expected alias token ozel-sunum, got %q", shAlias.Token)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/ozel-sunum?dl=1", nil))
	if w.Code != http.StatusOK || w.Body.String() != "Alcove Paylasim Testi" {
		t.Fatalf("alias download failed: %d %q", w.Code, w.Body.String())
	}
	r = httptest.NewRequest("POST", "http://localhost:8080/api/shares", bytes.NewBufferString(`{"path":"merhaba.txt","ttl_hours":1,"alias":"ozel-sunum"}`))
	r.AddCookie(cookie1)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("duplicate alias expected 400, got %d: %s", w.Code, w.Body.String())
	}

	// 3. Second login + sessions_count + LogoutAll
	r = httptest.NewRequest("POST", "http://localhost:8080/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"password123"}`))
	r.Header.Set("Origin", "http://localhost:8080")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("second login failed: %d", w.Code)
	}
	cookie2 := w.Result().Cookies()[0]

	r = httptest.NewRequest("GET", "/api/auth/status", nil)
	r.AddCookie(cookie1)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var statusResp struct {
		Authenticated bool `json:"authenticated"`
		SessionsCount int  `json:"sessions_count"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &statusResp)
	if !statusResp.Authenticated || statusResp.SessionsCount != 2 {
		t.Fatalf("expected sessions_count=2, got %+v", statusResp)
	}

	r = httptest.NewRequest("POST", "http://localhost:8080/api/auth/logout-all", nil)
	r.AddCookie(cookie1)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("logout-all failed: %d", w.Code)
	}

	// Both sessions must now be invalid
	for i, c := range []*http.Cookie{cookie1, cookie2} {
		r = httptest.NewRequest("GET", "/api/shares", nil)
		r.AddCookie(c)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("session %d expected 401 after logout-all, got %d", i+1, w.Code)
		}
	}
}

func TestFolderSharesAndMultiZipEndpoints(t *testing.T) {
	srv, h := newTestServer(t)

	// Prepare folder structure + symlink escape attempt
	outside := t.TempDir()
	secretFile := filepath.Join(outside, "disari-sir.txt")
	_ = os.WriteFile(secretFile, []byte("SECRET"), 0o600)
	_ = os.MkdirAll(filepath.Join(srv.cfg.FilesRoot, "album", "alt"), 0o755)
	_ = os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "album", "kapak.txt"), []byte("KAPAK"), 0o644)
	_ = os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "album", "alt", "not.txt"), []byte("ALT-NOT"), 0o644)
	_ = os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "tekil.txt"), []byte("TEKIL"), 0o644)
	_ = os.Symlink(secretFile, filepath.Join(srv.cfg.FilesRoot, "album", "kacak.txt"))

	// Setup admin
	req := httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var setupResp struct {
		CSRF string `json:"csrf"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setupResp)
	cookie := rec.Result().Cookies()[0]

	// 1. Create passwordless folder share
	r := httptest.NewRequest("POST", "http://localhost:8080/api/shares", bytes.NewBufferString(`{"path":"album","ttl_hours":24,"max_downloads":2}`))
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create folder share expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var dirShare store.FileShareInfo
	_ = json.Unmarshal(w.Body.Bytes(), &dirShare)
	if !dirShare.IsDir {
		t.Fatalf("expected is_dir=true, got %+v", dirShare)
	}

	// GET /s/{token} shows folder card (strict CSP, lists real files, hides symlink)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+dirShare.Token, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("folder share card expected 200, got %d", w.Code)
	}
	html := w.Body.String()
	if !strings.Contains(html, "Tümünü .zip Olarak İndir") || !strings.Contains(html, "alt/not.txt") || !strings.Contains(html, "?dl=zip") {
		t.Fatalf("unexpected folder card HTML: %s", html)
	}
	if strings.Contains(html, "kacak.txt") {
		t.Fatalf("symlink leaked into folder share listing")
	}
	if strings.Contains(strings.ToLower(html), "<script") || strings.Contains(strings.ToLower(html), "onclick=") {
		t.Fatalf("folder share card HTML violates strict CSP")
	}

	// HEAD ?dl=zip must not consume download limit
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("HEAD", "/s/"+dirShare.Token+"?dl=zip", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("HEAD ?dl=zip expected 200, got %d", w.Code)
	}

	// Single sub-file download (?file=alt/not.txt) consumes 1 download
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+dirShare.Token+"?file="+url.QueryEscape("alt/not.txt"), nil))
	if w.Code != http.StatusOK || w.Body.String() != "ALT-NOT" {
		t.Fatalf("subfile download failed: %d %q", w.Code, w.Body.String())
	}

	// Sub-file traversal & symlink rejected
	for _, bad := range []string{"../tekil.txt", "kacak.txt"} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+dirShare.Token+"?file="+url.QueryEscape(bad), nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for bad subfile %q, got %d", bad, w.Code)
		}
	}

	// Full folder zip download (?dl=zip) consumes 2nd download
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+dirShare.Token+"?dl=zip", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("folder zip download expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("expected application/zip, got %q", ct)
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("invalid folder zip: %v", err)
	}
	found := map[string]bool{}
	for _, zf := range zr.File {
		found[zf.Name] = true
		if strings.Contains(zf.Name, "kacak") {
			t.Fatalf("symlink leaked into folder share zip: %q", zf.Name)
		}
	}
	if !found["kapak.txt"] || !found["alt/not.txt"] {
		t.Fatalf("missing expected files in folder zip: %+v", found)
	}

	// Limit exhausted -> 404
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+dirShare.Token+"?dl=zip", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after folder share limit reached, got %d", w.Code)
	}

	// 2. Password-protected folder share
	r = httptest.NewRequest("POST", "http://localhost:8080/api/shares", bytes.NewBufferString(`{"path":"album","ttl_hours":1,"password":"klasor-pw"}`))
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create pw folder share expected 201, got %d", w.Code)
	}
	var pwDir store.FileShareInfo
	_ = json.Unmarshal(w.Body.Bytes(), &pwDir)

	// GET hides file listing when password protected
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/s/"+pwDir.Token, nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="password"`) || strings.Contains(w.Body.String(), "kapak.txt") {
		t.Fatalf("pw folder GET should show form and hide filenames: %d", w.Code)
	}

	// POST right password streams zip
	formOK := url.Values{"password": {"klasor-pw"}}
	r = httptest.NewRequest("POST", "/s/"+pwDir.Token, strings.NewReader(formOK.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "10.0.0.9:12345"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("pw folder POST zip failed: %d %q", w.Code, w.Header().Get("Content-Type"))
	}

	// 3. Multi-select POST /api/files/zip-download (auth + CSRF required)
	r = httptest.NewRequest("POST", "http://localhost:8080/api/files/zip-download", bytes.NewBufferString(`{"paths":["tekil.txt","album"],"name":"secim.zip"}`))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauth zip-download expected 401, got %d", w.Code)
	}

	r = httptest.NewRequest("POST", "http://localhost:8080/api/files/zip-download", bytes.NewBufferString(`{"paths":["tekil.txt","album"],"name":"secim.zip"}`))
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("zip-download failed: %d %s", w.Code, w.Body.String())
	}
	zr2, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("invalid multi zip: %v", err)
	}
	got2 := map[string]string{}
	for _, zf := range zr2.File {
		if strings.HasSuffix(zf.Name, "/") {
			continue
		}
		rc, _ := zf.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		got2[zf.Name] = string(b)
	}
	if got2["tekil.txt"] != "TEKIL" || got2["album/kapak.txt"] != "KAPAK" {
		t.Fatalf("unexpected multi zip contents: %+v", got2)
	}

	// 4. Multi-select POST /api/files/zip-create creates archive + records job + conflict returns 409
	r = httptest.NewRequest("POST", "http://localhost:8080/api/files/zip-create", bytes.NewBufferString(`{"dir":"","name":"paket-test","paths":["tekil.txt","album"]}`))
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("zip-create expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var createResp struct {
		OK    bool `json:"ok"`
		Entry struct {
			Name string `json:"name"`
			Path string `json:"path"`
			Kind string `json:"kind"`
		} `json:"entry"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &createResp)
	if !createResp.OK || createResp.Entry.Name != "paket-test.zip" || createResp.Entry.Kind != "archive" {
		t.Fatalf("unexpected zip-create response: %+v", createResp)
	}

	// Duplicate archive returns 409 Conflict
	r = httptest.NewRequest("POST", "http://localhost:8080/api/files/zip-create", bytes.NewBufferString(`{"dir":"","name":"paket-test.zip","paths":["tekil.txt"]}`))
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", setupResp.CSRF)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate zip-create expected 409, got %d: %s", w.Code, w.Body.String())
	}

	// Job center recorded the archive creation job
	jobs := srv.jobs.List()
	foundJob := false
	for _, j := range jobs {
		if j.Kind == "archive" && j.Status == "done" {
			foundJob = true
			break
		}
	}
	if !foundJob {
		t.Fatalf("expected archive job in JobManager, got %+v", jobs)
	}
}

func TestIsNewerVersionAndUpdateCheck(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"2.5.1", "2.5.0", true},
		{"v2.6.0", "2.5.0", true},
		{"3.0.0", "2.99.99", true},
		{"2.5.0", "2.5.0", false},
		{"v2.5.0", "2.5.0", false},
		{"2.4.9", "2.5.0", false},
		{"2.5.0", "2.5.0-rc.1", true},
		{"2.5.0-rc.2", "2.5.0", false},
		{"invalid", "2.5.0", false},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.latest, tc.current); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}

	var calls atomic.Int32
	fakeGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "Alcove/") {
			t.Errorf("expected Alcove User-Agent, got %q", r.Header.Get("User-Agent"))
		}
		if n == 1 {
			_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","html_url":"https://github.com/akdrhmz/alcove/releases/tag/v9.9.9"}`))
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v` + config.Version + `","html_url":"https://github.com/akdrhmz/alcove/releases/latest"}`))
	}))
	defer fakeGH.Close()

	srv, h := newTestServer(t)
	srv.updateURL = fakeGH.URL

	// Auth setup
	req := httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	cookie := rec.Result().Cookies()[0]

	// Unauthenticated rejected
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/update-check", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on update-check, got %d", rec.Code)
	}

	// First check hits fakeGH
	req = httptest.NewRequest("GET", "/api/system/update-check", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var res updateCheckResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.UpdateAvailable || res.Latest != "9.9.9" || res.Current != config.Version {
		t.Fatalf("unexpected update check result: %+v", res)
	}

	// Second check uses cache (still 1 call)
	req = httptest.NewRequest("GET", "/api/system/update-check", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if calls.Load() != 1 {
		t.Fatalf("expected cached response (1 call), got %d", calls.Load())
	}

	// ?refresh=1 forces fresh call
	req = httptest.NewRequest("GET", "/api/system/update-check?refresh=1", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if calls.Load() != 2 || res.UpdateAvailable {
		t.Fatalf("expected refreshed up-to-date result (2 calls), got calls=%d res=%+v", calls.Load(), res)
	}

	// Offline/error returns 200 OK with error field
	srv.updateURL = "http://127.0.0.1:1"
	req = httptest.NewRequest("GET", "/api/system/update-check?refresh=1", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("offline update check expected 200, got %d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res.Latest != "" || res.UpdateAvailable || res.Error == "" {
		t.Fatalf("expected graceful offline error payload, got %+v", res)
	}
}
