package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestUpdateScanSettingsPersistAndValidate(t *testing.T) {
	srv, h := newTestServer(t)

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

	getSettings := func() updateScanResponse {
		t.Helper()
		r := httptest.NewRequest("GET", "http://localhost:8080/api/updates/scan-settings", nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET scan-settings: %d %s", w.Code, w.Body.String())
		}
		var out updateScanResponse
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	postSettings := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "http://localhost:8080/api/updates/scan-settings", bytes.NewBufferString(body))
		r.AddCookie(cookie)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://localhost:8080")
		r.Header.Set("X-CSRF-Token", setupResp.CSRF)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	def := getSettings()
	if !def.Enabled || def.IntervalMin != defaultUpdateScanInterval {
		t.Fatalf("unexpected default settings: %+v", def)
	}
	if def.NextScanAt == "" {
		t.Fatalf("expected a next scan time when enabled")
	}

	// POST without CSRF is rejected.
	noCSRF := httptest.NewRequest("POST", "http://localhost:8080/api/updates/scan-settings", bytes.NewBufferString(`{"interval_min":60}`))
	noCSRF.AddCookie(cookie)
	noCSRF.Header.Set("Origin", "http://localhost:8080")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, noCSRF)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF, got %d", w.Code)
	}

	// Valid change persists to update-scan.json.
	resp := postSettings(`{"interval_min":60}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("POST scan-settings: %d %s", resp.Code, resp.Body.String())
	}
	var saved updateScanResponse
	_ = json.Unmarshal(resp.Body.Bytes(), &saved)
	if !saved.Enabled || saved.IntervalMin != 60 {
		t.Fatalf("unexpected saved settings: %+v", saved)
	}
	raw, err := os.ReadFile(updateScanPath(srv.cfg.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"interval_min": 60`) {
		t.Fatalf("scan settings file missing interval: %s", raw)
	}

	// Invalid interval rejected and state unchanged.
	bad := postSettings(`{"interval_min":45}`)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid interval, got %d", bad.Code)
	}
	if got := getSettings(); got.IntervalMin != 60 {
		t.Fatalf("invalid POST changed settings: %+v", got)
	}

	// Disabling clears next scan and persists.
	off := postSettings(`{"interval_min":0}`)
	if off.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", off.Code, off.Body.String())
	}
	var offResp updateScanResponse
	_ = json.Unmarshal(off.Body.Bytes(), &offResp)
	if offResp.Enabled || offResp.IntervalMin != 0 || offResp.NextScanAt != "" {
		t.Fatalf("unexpected disabled settings: %+v", offResp)
	}
	if _, ok := srv.nextUpdateScanDelay(); ok {
		t.Fatalf("disabled schedule must not report a delay")
	}

	// Reload from disk keeps the disabled state.
	srv.loadUpdateScanConfig()
	if got := srv.updateScanSnapshot(); got.Enabled || got.IntervalMin != 0 {
		t.Fatalf("reloaded settings mismatch: %+v", got)
	}

	// Re-enabling schedules an immediate scan.
	on := postSettings(`{"interval_min":180}`)
	if on.Code != http.StatusOK {
		t.Fatalf("re-enable: %d %s", on.Code, on.Body.String())
	}
	delay, ok := srv.nextUpdateScanDelay()
	if !ok || time.Until(srv.scanNextAt) > time.Second {
		t.Fatalf("expected immediate scan after re-enable, delay=%v", delay)
	}
}

func TestUpdateScanReloadKeepsCadence(t *testing.T) {
	srv, _ := newTestServer(t)
	if err := srv.saveUpdateScanConfig(updateScanConfig{IntervalMin: 360, LastScanAt: time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	srv.loadUpdateScanConfig()
	delay, ok := srv.nextUpdateScanDelay()
	if !ok {
		t.Fatal("expected a scheduled scan after reload")
	}
	if delay < 5*time.Hour+40*time.Minute || delay > 6*time.Hour {
		t.Fatalf("reload must keep the remaining cadence, got delay=%v", delay)
	}
	if err := srv.saveUpdateScanConfig(updateScanConfig{IntervalMin: 30, LastScanAt: time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	srv.loadUpdateScanConfig()
	if d, ok := srv.nextUpdateScanDelay(); !ok || d > time.Second {
		t.Fatalf("overdue schedule should run immediately, delay=%v ok=%v", d, ok)
	}
}
