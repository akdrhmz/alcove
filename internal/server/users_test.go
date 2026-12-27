package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type familyTestClient struct {
	h      http.Handler
	cookie string
	sso    string
	csrf   string
}

func (c *familyTestClient) do(t *testing.T, method, target string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, "http://localhost:8080"+target, reader)
	req.Header.Set("Origin", "http://localhost:8080")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: c.cookie})
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == sessionCookieName {
			if ck.MaxAge < 0 || ck.Value == "" {
				c.cookie = ""
			} else {
				c.cookie = ck.Value
			}
		}
		if ck.Name == ssoCookieName {
			if ck.MaxAge < 0 || ck.Value == "" {
				c.sso = ""
			} else {
				c.sso = ck.Value
			}
		}
	}
	return rec.Code, rec.Body.Bytes()
}

func (c *familyTestClient) login(t *testing.T, username, password string) map[string]any {
	t.Helper()
	code, raw := c.do(t, http.MethodPost, "/api/auth/login", map[string]string{"username": username, "password": password})
	if code != http.StatusOK {
		t.Fatalf("login %s: %d %s", username, code, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if csrf, _ := out["csrf"].(string); csrf != "" {
		c.csrf = csrf
	}
	return out
}

func TestFamilyMemberServerAuthorization(t *testing.T) {
	srv, h := newTestServer(t)
	root := srv.cfg.FilesRoot
	for _, dir := range []string{"family", "private"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "family", "hello.txt"), []byte("merhaba aile"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "private", "secret.txt"), []byte("gizli"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../private", filepath.Join(root, "family", "escape")); err != nil {
		t.Fatal(err)
	}

	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var setupResp map[string]any
	if err := json.Unmarshal(raw, &setupResp); err != nil {
		t.Fatal(err)
	}
	admin.csrf, _ = setupResp["csrf"].(string)

	if code, raw = admin.do(t, http.MethodPut, "/api/prefs", map[string]any{
		"theme": "light", "accent": "amber", "locale": "tr", "wallpaper": "sunset",
		"favorite_apps": []string{"files"},
	}); code != http.StatusOK {
		t.Fatalf("admin prefs: %d %s", code, raw)
	}

	code, raw = admin.do(t, http.MethodPost, "/api/users", map[string]any{
		"username": "pelin",
		"password": "pelin-pass-1",
		"folders":  []string{"family"},
		"apps":     []string{"jellyfin"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create member: %d %s", code, raw)
	}
	var created struct {
		User struct {
			Username string   `json:"username"`
			Role     string   `json:"role"`
			Folders  []string `json:"folders"`
		} `json:"user"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.User.Username != "pelin" || created.User.Role != "member" || len(created.User.Folders) != 1 {
		t.Fatalf("create response: %s %v", raw, err)
	}
	code, raw = admin.do(t, http.MethodGet, "/api/users", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte(`"folders"`)) || !bytes.Contains(raw, []byte("family")) {
		t.Fatalf("list users: %d %s", code, raw)
	}

	member := &familyTestClient{h: h}
	login := member.login(t, "pelin", "pelin-pass-1")
	if login["role"] != "member" || login["is_admin"] != false || login["must_change_password"] != true {
		t.Fatalf("member login response: %+v", login)
	}
	if lp, _ := login["prefs"].(map[string]any); lp["wallpaper"] != "aurora" || lp["theme"] != "dark" {
		t.Fatalf("member login inherited admin prefs: %+v", login["prefs"])
	}
	code, raw = member.do(t, http.MethodGet, "/api/auth/status", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte(`"is_admin":false`)) || !bytes.Contains(raw, []byte(`"role":"member"`)) || !bytes.Contains(raw, []byte(`"must_change_password":true`)) {
		t.Fatalf("member auth status: %d %s", code, raw)
	}
	if bytes.Contains(raw, []byte(`"sunset"`)) || bytes.Contains(raw, []byte(`"files"`)) {
		t.Fatalf("member auth status leaked admin prefs: %s", raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files?path=", nil)
	if code != http.StatusPreconditionRequired {
		t.Fatalf("member before first password change expected 428, got %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{
		"current_password": "pelin-pass-1", "new_password": "pelin-pass-2",
	})
	if code != http.StatusOK {
		t.Fatalf("member first password: %d %s", code, raw)
	}
	var firstResp struct {
		MustChange    bool     `json:"must_change_password"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if err := json.Unmarshal(raw, &firstResp); err != nil || firstResp.MustChange || len(firstResp.RecoveryCodes) != 8 {
		t.Fatalf("first password response: %s %v", raw, err)
	}
	code, raw = member.do(t, http.MethodPut, "/api/prefs", map[string]any{
		"theme": "dark", "accent": "sky", "locale": "tr", "wallpaper": "forest",
		"favorite_apps": []string{"newsapp"},
	})
	if code != http.StatusOK {
		t.Fatalf("member prefs save: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/auth/status", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte(`"forest"`)) || !bytes.Contains(raw, []byte(`"newsapp"`)) || bytes.Contains(raw, []byte(`"sunset"`)) {
		t.Fatalf("member saved prefs not reloaded: %d %s", code, raw)
	}

	code, raw = member.do(t, http.MethodGet, "/api/files/places", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte(`"path":"family"`)) || bytes.Contains(raw, []byte(`"files_root":"/`)) {
		t.Fatalf("member places: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files?path=", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte(`"name":"family"`)) || bytes.Contains(raw, []byte(`"name":"private"`)) {
		t.Fatalf("member root listing: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files?path=family", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte("hello.txt")) {
		t.Fatalf("member family listing: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files/download?path=family/hello.txt", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte("merhaba aile")) {
		t.Fatalf("member download allowed file: %d %s", code, raw)
	}
	for _, denied := range []string{"private/secret.txt", "private", "family/escape/secret.txt"} {
		code, raw = member.do(t, http.MethodGet, "/api/files/download?path="+denied, nil)
		if code != http.StatusForbidden {
			t.Fatalf("member download %s expected 403, got %d %s", denied, code, raw)
		}
	}
	code, raw = member.do(t, http.MethodPost, "/api/files/mkdir", map[string]string{"path": "", "name": "root-escape"})
	if code != http.StatusForbidden {
		t.Fatalf("member mkdir at root expected 403, got %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodPost, "/api/files/mkdir", map[string]string{"path": "family", "name": "yeni"})
	if code != http.StatusOK {
		t.Fatalf("member mkdir in family: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/users", nil)
	if code != http.StatusForbidden {
		t.Fatalf("member list users expected 403, got %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/cloud/status", nil)
	if code != http.StatusForbidden {
		t.Fatalf("member cloud status expected 403, got %d %s", code, raw)
	}
	for _, target := range []string{"/api/backup/export", "/api/images", "/api/volumes", "/api/networks", "/api/jobs", "/api/stacks/family"} {
		code, raw = member.do(t, http.MethodGet, target, nil)
		if code != http.StatusForbidden {
			t.Fatalf("member %s expected 403, got %d %s", target, code, raw)
		}
	}
	code, raw = member.do(t, http.MethodGet, "/api/system", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte(`"hostname":"Alcove"`)) || bytes.Contains(raw, []byte(`"disks"`)) || bytes.Contains(raw, []byte(`"ips"`)) {
		t.Fatalf("member system view: %d %s", code, raw)
	}

	code, raw = member.do(t, http.MethodPost, "/api/shares", map[string]any{"path": "family/hello.txt"})
	if code != http.StatusCreated {
		t.Fatalf("member share allowed file: %d %s", code, raw)
	}
	var memberShare struct {
		Token string `json:"token"`
		Owner string `json:"owner"`
	}
	if err := json.Unmarshal(raw, &memberShare); err != nil || memberShare.Token == "" || memberShare.Owner != "pelin" {
		t.Fatalf("member share response: %s %v", raw, err)
	}
	code, raw = member.do(t, http.MethodPost, "/api/shares", map[string]any{"path": "private/secret.txt"})
	if code != http.StatusForbidden {
		t.Fatalf("member share denied file expected 403, got %d %s", code, raw)
	}
	code, raw = admin.do(t, http.MethodPost, "/api/shares", map[string]any{"path": "private/secret.txt"})
	if code != http.StatusCreated {
		t.Fatalf("admin share private: %d %s", code, raw)
	}
	var adminShare struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &adminShare)
	code, raw = member.do(t, http.MethodGet, "/api/shares", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte(memberShare.Token)) || bytes.Contains(raw, []byte(adminShare.Token)) {
		t.Fatalf("member shares list: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodDelete, "/api/shares/"+adminShare.Token, nil)
	if code != http.StatusForbidden {
		t.Fatalf("member delete admin share expected 403, got %d %s", code, raw)
	}

	// Admin suspends the member; existing session must stop working.
	code, raw = admin.do(t, http.MethodPost, "/api/users/pelin/suspend", map[string]bool{"disabled": true})
	if code != http.StatusOK {
		t.Fatalf("suspend member: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files?path=family", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("suspended session expected 401, got %d %s", code, raw)
	}
	if code, _ = member.do(t, http.MethodPost, "/api/auth/login", map[string]string{"username": "pelin", "password": "pelin-pass-2"}); code != http.StatusUnauthorized {
		t.Fatalf("suspended login expected 401, got %d", code)
	}
	// Admin remains able to disable/enable? Re-enable via handler, then delete.
	code, raw = admin.do(t, http.MethodPost, "/api/users/pelin/suspend", map[string]bool{"disabled": false})
	if code != http.StatusOK {
		t.Fatalf("enable member: %d %s", code, raw)
	}
	code, raw = admin.do(t, http.MethodDelete, "/api/users/pelin", nil)
	if code != http.StatusOK {
		t.Fatalf("delete member: %d %s", code, raw)
	}
	if !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("delete response: %s", raw)
	}
	code, raw = admin.do(t, http.MethodGet, "/api/shares", nil)
	if code != http.StatusOK || bytes.Contains(raw, []byte(memberShare.Token)) {
		t.Fatalf("deleted member share survived: %d %s", code, raw)
	}
}

func TestFamilyMemberFolderExclusion(t *testing.T) {
	srv, h := newTestServer(t)
	root := srv.cfg.FilesRoot
	for _, dir := range []string{"Belgeler/Faturalar", "Belgeler/İzinler"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	filesToWrite := map[string]string{
		"Belgeler/direct.txt":            "dogrudan",
		"Belgeler/Faturalar/gorunen.txt": "gorunen",
		"Belgeler/İzinler/gizli.txt":     "gizli",
	}
	for rel, body := range filesToWrite {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var setupResp map[string]any
	if err := json.Unmarshal(raw, &setupResp); err != nil {
		t.Fatal(err)
	}
	admin.csrf, _ = setupResp["csrf"].(string)

	code, raw = admin.do(t, http.MethodPost, "/api/users", map[string]any{
		"username": "pelin", "password": "pelin-pass-1",
		"folders": []string{"Belgeler", "!Belgeler/İzinler"}, "apps": []string{},
	})
	if code != http.StatusCreated {
		t.Fatalf("create member: %d %s", code, raw)
	}
	member := &familyTestClient{h: h}
	member.login(t, "pelin", "pelin-pass-1")
	code, raw = member.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{
		"current_password": "pelin-pass-1", "new_password": "pelin-pass-2",
	})
	if code != http.StatusOK {
		t.Fatalf("first password: %d %s", code, raw)
	}

	code, raw = member.do(t, http.MethodGet, "/api/files?path=Belgeler", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte("Faturalar")) || !bytes.Contains(raw, []byte("direct.txt")) || bytes.Contains(raw, []byte("İzinler")) {
		t.Fatalf("excluded child leaked in listing: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files/download?path=Belgeler/Faturalar/gorunen.txt", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte("gorunen")) {
		t.Fatalf("allowed file download: %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files/download?path=Belgeler/İzinler/gizli.txt", nil)
	if code != http.StatusForbidden {
		t.Fatalf("excluded file download expected 403, got %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files?path=Belgeler/%C4%B0zinler", nil)
	if code != http.StatusForbidden {
		t.Fatalf("excluded folder listing expected 403, got %d %s", code, raw)
	}
	code, raw = member.do(t, http.MethodGet, "/api/files/find?q=txt", nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte("gorunen.txt")) || bytes.Contains(raw, []byte("gizli.txt")) {
		t.Fatalf("excluded child leaked in search: %d %s", code, raw)
	}
}
