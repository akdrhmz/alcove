package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akdrhmz/alcove/internal/store"
)

func TestImmichRemotePlaceholderPassword(t *testing.T) {
	compose := "services:\n  immich:\n    environment:\n      - DB_PASSWORD=${DB_PASSWORD:-immich-local-db-password}\n  db:\n    environment:\n      - POSTGRES_PASSWORD=${DB_PASSWORD:-immich-local-db-password}\n"
	out, err := immichSetup(compose)
	if err != nil {
		t.Fatal(err)
	}
	values := credentialLine.FindAllStringSubmatch(out, -1)
	if len(values) != 2 || values[0][2] != values[1][2] || len(values[0][2]) < 24 || strings.Contains(out, "${DB_PASSWORD:-") {
		t.Fatalf("remote placeholder not replaced: %q", out)
	}
	out2, err := immichSetup(compose)
	if err != nil {
		t.Fatal(err)
	}
	v2 := credentialLine.FindAllStringSubmatch(out2, -1)
	if len(v2) != 2 || v2[0][2] == values[0][2] {
		t.Fatal("password was not regenerated")
	}
	bad := strings.Replace(compose, "POSTGRES_PASSWORD=${DB_PASSWORD:-immich-local-db-password}", "POSTGRES_PASSWORD=something-else-entirely", 1)
	if _, err := immichSetup(bad); err == nil {
		t.Fatal("accepted mismatched remote password pair")
	}
}

func TestCatalogFallsBackToBundledWithoutBotCatalog(t *testing.T) {
	s, _ := newTestServer(t)
	s.community = nil
	req := httptest.NewRequest("GET", "/api/catalog", nil)
	w := httptest.NewRecorder()
	s.handleCatalog(w, req, store.Session{})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"source":"bundled"`) || !strings.Contains(w.Body.String(), `"uptime-kuma"`) {
		t.Fatalf("fallback: %d %s", w.Code, w.Body.String())
	}
}
