package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecoveryCodeEndpointResetAndRotate(t *testing.T) {
	_, h := newTestServer(t)
	call := func(method, path, body, cookie, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost:8080"+path, bytes.NewBufferString(body))
		req.Header.Set("Origin", "http://localhost:8080")
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	setup := call("POST", "/api/auth/setup", setupJSON("admin", "password123"), "", "")
	if setup.Code != http.StatusOK {
		t.Fatalf("setup %d %s", setup.Code, setup.Body)
	}
	var setupResp struct {
		CSRF          string   `json:"csrf"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if err := json.Unmarshal(setup.Body.Bytes(), &setupResp); err != nil {
		t.Fatal(err)
	}
	if len(setupResp.RecoveryCodes) != 8 {
		t.Fatalf("setup recovery codes=%d", len(setupResp.RecoveryCodes))
	}
	oldCookie := setup.Result().Cookies()[0].String()

	if rec := call("POST", "/api/auth/recover", `{"username":"admin","code":"AAAA-BBBB-CCCC-DDDD-EEEE-FFFF-GGGG-HHHH","new_password":"newpass123"}`, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong code status=%d %s", rec.Code, rec.Body)
	}
	body := fmt.Sprintf(`{"username":"admin","code":%q,"new_password":"newpass123"}`, setupResp.RecoveryCodes[0])
	rec := call("POST", "/api/auth/recover", body, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("recover %d %s", rec.Code, rec.Body)
	}
	var recovered struct {
		CSRF          string   `json:"csrf"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &recovered); err != nil {
		t.Fatal(err)
	}
	if recovered.CSRF == "" || len(recovered.RecoveryCodes) != 8 || recovered.RecoveryCodes[0] == setupResp.RecoveryCodes[0] {
		t.Fatalf("bad recovery response: %+v", recovered)
	}
	newCookie := rec.Result().Cookies()[0].String()
	if got := call("GET", "/api/containers", "", oldCookie, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("old session after recovery: %d", got.Code)
	}
	if got := call("GET", "/api/containers", "", newCookie, ""); got.Code != http.StatusOK {
		t.Fatalf("new session after recovery: %d", got.Code)
	}
	// The used code is dead and the new set works.
	if got := call("POST", "/api/auth/recover", body, "", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("reused code status=%d", got.Code)
	}
	body2 := fmt.Sprintf(`{"username":"admin","code":%q,"new_password":"thirdpass"}`, recovered.RecoveryCodes[1])
	third := call("POST", "/api/auth/recover", body2, "", "")
	if third.Code != http.StatusOK {
		t.Fatalf("second recovery %d %s", third.Code, third.Body)
	}
	var thirdResp struct {
		CSRF          string   `json:"csrf"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if err := json.Unmarshal(third.Body.Bytes(), &thirdResp); err != nil {
		t.Fatal(err)
	}
	thirdCookie := third.Result().Cookies()[0].String()
	if got := call("POST", "/api/auth/recovery-codes", `{"current_password":"wrong"}`, thirdCookie, thirdResp.CSRF); got.Code != http.StatusBadRequest {
		t.Fatalf("wrong current password regenerate: %d %s", got.Code, got.Body)
	}
	if got := call("POST", "/api/auth/recovery-codes", `{"current_password":"thirdpass"}`, thirdCookie, ""); got.Code != http.StatusForbidden {
		t.Fatalf("regenerate without CSRF: %d", got.Code)
	}
	rotated := call("POST", "/api/auth/recovery-codes", `{"current_password":"thirdpass"}`, thirdCookie, thirdResp.CSRF)
	if rotated.Code != http.StatusOK || !bytes.Contains(rotated.Body.Bytes(), []byte(`"recovery_codes"`)) {
		t.Fatalf("regenerate: %d %s", rotated.Code, rotated.Body)
	}
}

func TestMemberCanRegenerateOwnRecoveryCodes(t *testing.T) {
	_, h := newTestServer(t)
	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var setupResp struct {
		CSRF string `json:"csrf"`
	}
	if err := json.Unmarshal(raw, &setupResp); err != nil {
		t.Fatal(err)
	}
	admin.csrf = setupResp.CSRF
	code, raw = admin.do(t, http.MethodPost, "/api/users", map[string]any{
		"username": "pelin", "password": "pelin-pass-1", "folders": []string{}, "apps": []string{},
	})
	if code != http.StatusCreated {
		t.Fatalf("create member: %d %s", code, raw)
	}
	pelin := &familyTestClient{h: h}
	pelin.login(t, "pelin", "pelin-pass-1")
	code, raw = pelin.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{
		"current_password": "pelin-pass-1", "new_password": "pelin-pass-2",
	})
	if code != http.StatusOK {
		t.Fatalf("first password: %d %s", code, raw)
	}
	code, raw = pelin.do(t, http.MethodGet, "/api/auth/status", nil)
	if code != http.StatusOK {
		t.Fatalf("status: %d %s", code, raw)
	}
	var statusResp struct {
		RecoveryCodesRemaining int `json:"recovery_codes_remaining"`
	}
	if err := json.Unmarshal(raw, &statusResp); err != nil {
		t.Fatal(err)
	}
	if statusResp.RecoveryCodesRemaining != 8 {
		t.Fatalf("member recovery count in status=%d", statusResp.RecoveryCodesRemaining)
	}
	if code, raw := pelin.do(t, http.MethodPost, "/api/auth/recovery-codes", map[string]string{"current_password": "wrong"}); code != http.StatusBadRequest {
		t.Fatalf("wrong current password: %d %s", code, raw)
	}
	savedCSRF := pelin.csrf
	pelin.csrf = ""
	if code, _ := pelin.do(t, http.MethodPost, "/api/auth/recovery-codes", map[string]string{"current_password": "pelin-pass-2"}); code != http.StatusForbidden {
		t.Fatalf("regenerate without CSRF: %d", code)
	}
	pelin.csrf = savedCSRF
	code, raw = pelin.do(t, http.MethodPost, "/api/auth/recovery-codes", map[string]string{"current_password": "pelin-pass-2"})
	if code != http.StatusOK {
		t.Fatalf("member regenerate: %d %s", code, raw)
	}
	var regenResp struct {
		RecoveryCodes          []string `json:"recovery_codes"`
		RecoveryCodesRemaining int      `json:"recovery_codes_remaining"`
	}
	if err := json.Unmarshal(raw, &regenResp); err != nil {
		t.Fatal(err)
	}
	if len(regenResp.RecoveryCodes) != 8 || regenResp.RecoveryCodesRemaining != 8 {
		t.Fatalf("regen response: %+v", regenResp)
	}
}
