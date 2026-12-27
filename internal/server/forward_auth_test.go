package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthStatusRefreshStaleSSOCookie(t *testing.T) {
	srv, h := newTestServer(t)
	srv.cfg.CookieDomain = ".example.com"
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

	// Simulate a Alcove restart: the persisted session and the browser's old
	// SSO cookie survive, but the in-memory assertion table is gone.
	srv.ssoMu.Lock()
	srv.ssoTokens = nil
	srv.ssoMu.Unlock()

	req := httptest.NewRequest(http.MethodGet, "https://alcove.example.com/api/auth/status?rd=https%3A%2F%2Fadguard.example.com%2F", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: admin.cookie})
	req.AddCookie(&http.Cookie{Name: ssoCookieName, Value: admin.sso})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"authenticated":true`) {
		t.Fatalf("status after restart: %d %s", rec.Code, rec.Body.String())
	}
	var refreshed string
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == ssoCookieName {
			refreshed = ck.Value
		}
	}
	if refreshed == "" || refreshed == admin.sso {
		t.Fatalf("expected a fresh SSO cookie after restart, got %q", refreshed)
	}
	fwd := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/auth/forward-auth", nil)
	fwd.AddCookie(&http.Cookie{Name: ssoCookieName, Value: refreshed})
	fwdRec := httptest.NewRecorder()
	h.ServeHTTP(fwdRec, fwd)
	if fwdRec.Code != http.StatusNoContent || fwdRec.Header().Get("X-Forwarded-User") != "admin" {
		t.Fatalf("fresh SSO cookie forward-auth: %d %q", fwdRec.Code, fwdRec.Header().Get("X-Forwarded-User"))
	}

	// While the browser already carries a valid assertion, status must not
	// mint a new token on every poll and churn the table.
	again := httptest.NewRequest(http.MethodGet, "https://alcove.example.com/api/auth/status", nil)
	again.AddCookie(&http.Cookie{Name: sessionCookieName, Value: admin.cookie})
	again.AddCookie(&http.Cookie{Name: ssoCookieName, Value: refreshed})
	againRec := httptest.NewRecorder()
	h.ServeHTTP(againRec, again)
	if againRec.Code != http.StatusOK {
		t.Fatalf("status with fresh SSO: %d %s", againRec.Code, againRec.Body.String())
	}
	for _, ck := range againRec.Result().Cookies() {
		if ck.Name == ssoCookieName {
			t.Fatalf("valid SSO cookie should not be reissued: %q", ck.Value)
		}
	}
}

func TestForwardAuthGate(t *testing.T) {
	_, h := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/auth/forward-auth", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("missing credentials: %d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}

	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var setupResp map[string]any
	_ = json.Unmarshal(raw, &setupResp)
	admin.csrf, _ = setupResp["csrf"].(string)

	cookieReq := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/auth/forward-auth", nil)
		r.AddCookie(&http.Cookie{Name: ssoCookieName, Value: token})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if rec := cookieReq(admin.sso); rec.Code != http.StatusNoContent || rec.Header().Get("X-Forwarded-User") != "admin" {
		t.Fatalf("sso cookie forward-auth: %d %q", rec.Code, rec.Header().Get("X-Forwarded-User"))
	}
	// The raw session cookie must never satisfy forward-auth: it is host-only
	// and must not be exposed to sibling subdomains.
	if rec := cookieReq(admin.cookie); rec.Code != http.StatusUnauthorized {
		t.Fatalf("session cookie forward-auth expected 401, got %d", rec.Code)
	}
	if rec := cookieReq("invalid-token"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid sso cookie expected 401, got %d", rec.Code)
	}
	// After the shared-domain migration a browser can send a stale cookie;
	// the gate must find the valid one instead of rejecting on the first entry.
	dupReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/auth/forward-auth", nil)
	dupReq.AddCookie(&http.Cookie{Name: ssoCookieName, Value: "stale-token"})
	dupReq.AddCookie(&http.Cookie{Name: ssoCookieName, Value: admin.sso})
	dupRec := httptest.NewRecorder()
	h.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusNoContent || dupRec.Header().Get("X-Forwarded-User") != "admin" {
		t.Fatalf("duplicate cookie forward-auth: %d %q", dupRec.Code, dupRec.Header().Get("X-Forwarded-User"))
	}
	statusReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/auth/status", nil)
	statusReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "stale-host-only-token"})
	statusReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: admin.cookie})
	statusRec := httptest.NewRecorder()
	h.ServeHTTP(statusRec, statusReq)
	if statusRec.Code != http.StatusOK || !json.Valid(statusRec.Body.Bytes()) || !strings.Contains(statusRec.Body.String(), `"authenticated":true`) {
		t.Fatalf("duplicate cookie auth status: %d %s", statusRec.Code, statusRec.Body.String())
	}

	basicReq := func(user, pass string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/auth/forward-auth", nil)
		r.SetBasicAuth(user, pass)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if rec := basicReq("admin", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password expected 401, got %d", rec.Code)
	}
	rec = basicReq("admin", "admin-pass-123")
	if rec.Code != http.StatusNoContent || rec.Header().Get("X-Forwarded-User") != "admin" {
		t.Fatalf("valid admin forward-auth: %d %q", rec.Code, rec.Header().Get("X-Forwarded-User"))
	}
	// A member flagged must-change-password is refused by the Basic-auth gate
	// (like the session-cookie path) until the forced password change is done.
	code, raw = admin.do(t, http.MethodPost, "/api/users", map[string]any{"username": "pelin", "password": "member-pass-1"})
	if code != http.StatusCreated {
		t.Fatalf("create member: %d %s", code, raw)
	}
	if rec := basicReq("pelin", "member-pass-1"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("must-change member forward-auth expected 401, got %d", rec.Code)
	}
	member := &familyTestClient{h: h}
	member.login(t, "pelin", "member-pass-1")
	code, raw = member.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{"current_password": "member-pass-1", "new_password": "member-pass-2"})
	if code != http.StatusOK {
		t.Fatalf("member first password: %d %s", code, raw)
	}
	if rec := basicReq("pelin", "member-pass-2"); rec.Code != http.StatusNoContent || rec.Header().Get("X-Forwarded-User") != "pelin" {
		t.Fatalf("valid member forward-auth: %d %q", rec.Code, rec.Header().Get("X-Forwarded-User"))
	}
	if rec := basicReq("unknown", "whatever"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unknown user expected 401, got %d", rec.Code)
	}
	// A cached Basic-auth success must stop working as soon as the password
	// is changed, not only after the cache TTL expires.
	code, raw = admin.do(t, http.MethodPost, "/api/users/pelin/password", map[string]string{"new_password": "member-pass-3"})
	if code != http.StatusOK {
		t.Fatalf("reset member password: %d %s", code, raw)
	}
	if rec := basicReq("pelin", "member-pass-2"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old cached password expected 401, got %d", rec.Code)
	}
	// The reset re-arms the forced password change, so the new password is
	// also refused at the forward-auth gate until the member changes it.
	if rec := basicReq("pelin", "member-pass-3"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("reset member expected 401 until first password change, got %d", rec.Code)
	}
	member.login(t, "pelin", "member-pass-3")
	code, raw = member.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{"current_password": "member-pass-3", "new_password": "member-pass-4"})
	if code != http.StatusOK {
		t.Fatalf("member second first-password: %d %s", code, raw)
	}
	if rec := basicReq("pelin", "member-pass-4"); rec.Code != http.StatusNoContent {
		t.Fatalf("new password expected 204, got %d", rec.Code)
	}
	code, raw = admin.do(t, http.MethodPost, "/api/users/pelin/suspend", map[string]bool{"disabled": true})
	if code != http.StatusOK {
		t.Fatalf("suspend member: %d %s", code, raw)
	}
	if rec := basicReq("pelin", "member-pass-4"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("suspended member expected 401, got %d", rec.Code)
	}
}
