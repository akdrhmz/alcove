package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akdrhmz/alcove/internal/store"
)

func TestAuditRemoteSysDemoModeAndUpgradeConflict(t *testing.T) {
	srv, _ := newTestServer(t) // DemoMode is true

	// 1. VNC WS rejected in DemoMode with 403.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/vnc/ws?id=local-5900", nil)
	srv.handleVNCWS(rec, req, store.Session{Token: "tok"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("handleVNCWS in demo mode = %d, want 403", rec.Code)
	}

	// 2. System upgrade rejected in DemoMode with 403.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/system/upgrade", strings.NewReader(`{"password":"secret"}`))
	srv.handleSystemUpgrade(rec, req, store.Session{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("handleSystemUpgrade in demo mode = %d, want 403", rec.Code)
	}

	// 3. System reboot rejected in DemoMode with 403.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/system/reboot", strings.NewReader(`{"password":"secret"}`))
	srv.handleSystemReboot(rec, req, store.Session{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("handleSystemReboot in demo mode = %d, want 403", rec.Code)
	}

	// 4. Concurrent system upgrade returns 409 Conflict when DemoMode is off.
	srv.cfg.DemoMode = false
	srv.sysUpgradeMu.Lock()
	srv.sysUpgrading = true
	srv.sysUpgradeMu.Unlock()
	defer func() {
		srv.sysUpgradeMu.Lock()
		srv.sysUpgrading = false
		srv.sysUpgradeMu.Unlock()
	}()
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/system/upgrade", strings.NewReader(`{"password":"secret"}`))
	srv.handleSystemUpgrade(rec, req, store.Session{})
	if rec.Code != http.StatusConflict {
		t.Fatalf("concurrent handleSystemUpgrade = %d, want 409", rec.Code)
	}
}
