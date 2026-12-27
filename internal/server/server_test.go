package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/akdrhmz/alcove/internal/config"
	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/store"
	"github.com/akdrhmz/alcove/internal/system"
	"github.com/akdrhmz/alcove/internal/terminal"
)

func newTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{
		Listen:         "127.0.0.1:0",
		DataDir:        dir,
		StacksDir:      dir + "/stacks",
		FilesRoot:      dir + "/files",
		DockerSocket:   "/nonexistent.sock",
		EnableTerminal: true,
		ForwardAuth:    true,
		DemoMode:       true,
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	dc := docker.NewClient(cfg.DockerSocket, true)
	cm := docker.NewComposeManager(cfg.StacksDir, dc)
	sc := system.NewCollector()
	fm, err := files.NewManager(cfg.FilesRoot)
	if err != nil {
		t.Fatal(err)
	}
	tr := terminal.NewRunner(cfg.EnableTerminal, cfg.FilesRoot)
	web := fstest.MapFS{
		"index.html":           &fstest.MapFile{Data: []byte("<!doctype html><title>Alcove</title>")},
		"sw.js":                &fstest.MapFile{Data: []byte("self.addEventListener('install', () => {})")},
		"manifest.webmanifest": &fstest.MapFile{Data: []byte(`{"name":"Alcove"}`)},
	}
	srv := New(cfg, st, dc, cm, sc, fm, tr, web)
	testSetupToken = srv.SetupToken()
	return srv, srv.Handler()
}

// testSetupToken carries the setup token of the most recently created test
// server so first-run setup calls can prove they hold the host console secret.
var testSetupToken string

func setupBody(username, password string) map[string]string {
	return map[string]string{"username": username, "password": password, "setup_token": testSetupToken}
}

func setupJSON(username, password string) string {
	raw, _ := json.Marshal(setupBody(username, password))
	return string(raw)
}

func TestPWAAssetsUseInstallableContentTypesAndCachePolicy(t *testing.T) {
	_, h := newTestServer(t)
	for _, tc := range []struct {
		path, contentType, cacheControl string
	}{
		{"/sw.js", "text/javascript; charset=utf-8", "no-cache"},
		{"/manifest.webmanifest", "application/manifest+json", "no-cache"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != tc.contentType || rec.Header().Get("Cache-Control") != tc.cacheControl {
			t.Errorf("%s headers = status %d, Content-Type %q, Cache-Control %q", tc.path, rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
		}
	}
}

func TestAuthCSRFOriginAndAPIFlow(t *testing.T) {
	_, h := newTestServer(t)

	// 1. Healthz works publicly
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz expected 200, got %d", rec.Code)
	}

	// 2. Protected route rejects unauthenticated
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/containers", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// 3. Cross-origin setup is blocked
	req := httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	req.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin expected 403, got %d", rec.Code)
	}

	// 4. Valid setup returns cookie + CSRF
	req = httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var setupResp struct {
		Authenticated bool   `json:"authenticated"`
		CSRF          string `json:"csrf"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setupResp)
	cookies := rec.Result().Cookies()
	if !setupResp.Authenticated || setupResp.CSRF == "" || len(cookies) == 0 {
		t.Fatalf("invalid setup response: %+v cookies=%d", setupResp, len(cookies))
	}

	// 5. Authenticated GET /api/containers succeeds
	req = httptest.NewRequest("GET", "http://localhost:8080/api/containers", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("containers expected 200, got %d", rec.Code)
	}

	// 6. Mutation without CSRF is rejected
	req = httptest.NewRequest("POST", "http://localhost:8080/api/bookmarks", bytes.NewBufferString(`{"name":"NAS","url":"http://192.168.1.5"}`))
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("mutation without CSRF expected 403, got %d", rec.Code)
	}

	// 7. Mutation with valid CSRF succeeds (catalog install in demo mode)
	req = httptest.NewRequest("POST", "http://localhost:8080/api/catalog/uptime-kuma/install", bytes.NewBufferString(`{"stack_name":"my-kuma","port":3010,"data_dir":"./data/kuma"}`))
	req.AddCookie(cookies[0])
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	// A different project name and port do not free a fixed container name.
	if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("uptime-kuma konteyner")) {
		t.Fatalf("expected fixed-name collision, got %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "http://localhost:8080/api/catalog/it-tools/install", bytes.NewBufferString(`{"stack_name":"my-tools","port":3010}`))
	req.AddCookie(cookies[0])
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog install expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 8. Files API mkdir + list
	req = httptest.NewRequest("POST", "http://localhost:8080/api/files/mkdir", bytes.NewBufferString(`{"path":"","name":"Medya"}`))
	req.AddCookie(cookies[0])
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("files mkdir expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("GET", "http://localhost:8080/api/files", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Medya")) {
		t.Fatalf("files list failed: %d %s", rec.Code, rec.Body.String())
	}

	// 9. Terminal exec & Remote Desktop endpoints
	req = httptest.NewRequest("POST", "http://localhost:8080/api/terminal/exec", bytes.NewBufferString(`{"target":"host","command":"echo hi-term"}`))
	req.AddCookie(cookies[0])
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("hi-term")) {
		t.Fatalf("terminal exec failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("POST", "http://localhost:8080/api/desktops", bytes.NewBufferString(`{"name":"Webtop","url":"http://192.168.1.10:3015","protocol":"webtop"}`))
	req.AddCookie(cookies[0])
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Webtop")) {
		t.Fatalf("desktops upsert failed: %d %s", rec.Code, rec.Body.String())
	}

	// Backup export includes prefs/desktops and never leaks password_hash or session tokens
	req = httptest.NewRequest("GET", "http://localhost:8080/api/backup/export", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Webtop")) || bytes.Contains(rec.Body.Bytes(), []byte("password_hash")) {
		t.Fatalf("backup export failed or leaked secret: %d %s", rec.Code, rec.Body.String())
	}

	// Backup import restores bookmarks & prefs cleanly
	req = httptest.NewRequest("POST", "http://localhost:8080/api/backup/import", bytes.NewBufferString(`{"prefs":{"theme":"light","accent":"emerald","locale":"tr"},"bookmarks":[{"name":"NAS","url":"http://192.168.1.20"}]}`))
	req.AddCookie(cookies[0])
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"bookmarks":1`)) {
		t.Fatalf("backup import failed: %d %s", rec.Code, rec.Body.String())
	}

	// 10. SPA fallback returns index.html
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/some/client/route", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Alcove")) {
		t.Fatalf("SPA fallback failed: %d", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	_, h := newTestServer(t)

	// Setup admin
	req := httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d", rec.Code)
	}

	// 10 failed logins from same IP -> 11th must return 429
	for i := 0; i < loginMaxFailures; i++ {
		r := httptest.NewRequest("POST", "http://localhost:8080/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"wrong"}`))
		r.RemoteAddr = "192.168.1.50:43210"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "http://localhost:8080/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"password123"}`))
	r.RemoteAddr = "192.168.1.50:43211"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after rate limit exceeded, got %d", w.Code)
	}
}

func TestWebSocketRequiresOrigin(t *testing.T) {
	_, h := newTestServer(t)
	cookie, _ := setupTestAdminCookieAndCSRF(t, h)
	for _, endpoint := range []string{"/api/terminal/ws", "/api/vnc/ws"} {
		for _, origin := range []string{"", "http://evil.example"} {
			req := httptest.NewRequest("GET", "http://localhost:8080"+endpoint, nil)
			req.AddCookie(cookie)
			req.Header.Set("Upgrade", "websocket")
			if origin != "" {
				req.Header.Set("Origin", origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s origin %q: got %d", endpoint, origin, rec.Code)
			}
		}
		req := httptest.NewRequest("GET", "http://localhost:8080"+endpoint, nil)
		req.Header.Set("Origin", "http://localhost:8080")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s valid origin without session: got %d", endpoint, rec.Code)
		}
	}
}

func TestLockedSessionRequiresPassword(t *testing.T) {
	_, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)
	call := func(method, endpoint, body string, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost:8080"+endpoint, bytes.NewBufferString(body))
		req.Header.Set("Origin", "http://localhost:8080")
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if w := call("POST", "/api/auth/lock", "", cookie, ""); w.Code != http.StatusForbidden {
		t.Fatalf("lock without CSRF: %d", w.Code)
	}
	if w := call("POST", "/api/auth/lock", "", cookie, csrf); w.Code != http.StatusOK {
		t.Fatalf("lock: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/auth/status", "", cookie, ""); !bytes.Contains(w.Body.Bytes(), []byte(`"locked":true`)) {
		t.Fatalf("status did not report lock: %s", w.Body)
	}
	for _, endpoint := range []string{"/api/containers", "/api/files", "/api/terminal/ws", "/api/vnc/ws"} {
		if w := call("GET", endpoint, "", cookie, ""); w.Code != http.StatusLocked {
			t.Errorf("locked GET %s returned %d", endpoint, w.Code)
		}
	}
	if w := call("PUT", "/api/prefs", "{}", cookie, csrf); w.Code != http.StatusLocked {
		t.Fatalf("locked mutation: %d", w.Code)
	}
	if w := call("POST", "/api/auth/login", `{"username":"admin","password":"wrong"}`, cookie, csrf); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", w.Code)
	}
	if w := call("GET", "/api/auth/status", "", cookie, ""); !bytes.Contains(w.Body.Bytes(), []byte(`"locked":true`)) {
		t.Fatal("wrong password cleared lock")
	}
	login := call("POST", "/api/auth/login", `{"username":"admin","password":"password123"}`, cookie, csrf)
	if login.Code != http.StatusOK {
		t.Fatalf("unlock: %d %s", login.Code, login.Body)
	}
	fresh := login.Result().Cookies()[0]
	if w := call("GET", "/api/containers", "", fresh, ""); w.Code != http.StatusOK {
		t.Fatalf("unlocked session: %d", w.Code)
	}
	if w := call("GET", "/api/containers", "", cookie, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("old session: %d", w.Code)
	}
	var result struct {
		CSRF string `json:"csrf"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w := call("POST", "/api/auth/lock", "", fresh, result.CSRF); w.Code != http.StatusOK {
		t.Fatal("relock failed")
	}
	if w := call("POST", "/api/auth/logout", "", fresh, result.CSRF); w.Code != http.StatusOK {
		t.Fatal("locked logout failed")
	}
}
