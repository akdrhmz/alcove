package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSplitSSAddressAndExposure(t *testing.T) {
	cases := []struct {
		in    string
		host  string
		port  int
		ok    bool
		expo  string
		label string
	}{
		{"127.0.0.1:20241", "127.0.0.1", 20241, true, "loopback", "Yalnız yerel"},
		{"0.0.0.0:443", "0.0.0.0", 443, true, "all", "Tüm arayüzler"},
		{"*:53", "*", 53, true, "all", "Tüm arayüzler"},
		{"[::]:22", "::", 22, true, "all", "Tüm arayüzler"},
		{"[fd7a:115c:a1e0::6c38:dd7e]%tailscale0:35411", "fd7a:115c:a1e0::6c38:dd7e", 35411, true, "tailscale", "Tailscale"},
		{"100.64.0.5%tailscale0:56709", "100.64.0.5", 56709, true, "tailscale", "Tailscale"},
		{"192.168.1.10:8181", "192.168.1.10", 8181, true, "lan", "Özel ağ"},
		{"10.0.0.5:18080", "10.0.0.5", 18080, true, "lan", "Özel ağ"},
		{"8.8.8.8:53", "8.8.8.8", 53, true, "public", "Genel ağ"},
	}
	for _, tc := range cases {
		host, port, ok := splitSSAddress(tc.in)
		if ok != tc.ok || host != tc.host || port != tc.port {
			t.Errorf("splitSSAddress(%q) = %q,%d,%v; want %q,%d,%v", tc.in, host, port, ok, tc.host, tc.port, tc.ok)
		}
		expo, label := classifyPortExposure(host)
		if expo != tc.expo || label != tc.label {
			t.Errorf("classify(%q) = %q,%q; want %q,%q", host, expo, label, tc.expo, tc.label)
		}
	}
	if _, _, ok := splitSSAddress("bad-address"); ok {
		t.Fatal("bad address accepted")
	}
}

func TestAggregateTrivyDocDedupesPackagesAndPicksCVSS(t *testing.T) {
	raw := `{"SchemaVersion":2,"ArtifactName":"test","Results":[{"Target":"debian","Vulnerabilities":[
		{"VulnerabilityID":"CVE-2026-0001","PkgName":"libfoo","InstalledVersion":"1.0","FixedVersion":"1.1","Severity":"high","Title":"foo bug","PrimaryURL":"https://example.test/cve","CVSS":{"nvd":{"V3Score":7.5}}},
		{"VulnerabilityID":"CVE-2026-0001","PkgName":"libfoo-common","InstalledVersion":"1.0","FixedVersion":"1.1","Severity":"HIGH","Title":"foo bug"},
		{"VulnerabilityID":"CVE-2026-0002","PkgName":"libbar","InstalledVersion":"2.0","Severity":"CRITICAL","Title":"bar bug"},
		{"VulnerabilityID":"CVE-2026-0003","PkgName":"libbaz","InstalledVersion":"3.0","Severity":"medium"}
	]}]}`
	path := filepath.Join(t.TempDir(), "trivy.json")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, err := parseTrivyFile(path, "image", "demo:latest")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	if rows[0].ID != "CVE-2026-0002" || rows[0].Severity != "CRITICAL" {
		t.Fatalf("top row = %+v", rows[0])
	}
	var first securityVuln
	for _, r := range rows {
		if r.ID == "CVE-2026-0001" {
			first = r
		}
	}
	if len(first.Packages) != 2 || !first.Fixable || first.Fixed != "1.1" || first.CVSS != 7.5 {
		t.Fatalf("aggregated row = %+v", first)
	}
	if first.Source != "image" || first.Target != "demo:latest" || first.URL != "https://example.test/cve" {
		t.Fatalf("metadata = %+v", first)
	}
}

func TestSecurityRiskScoreAndBand(t *testing.T) {
	if score, band := securityRiskScore(securitySummary{}, nil, nil); score != 0 || band != "none" {
		t.Fatalf("clean score = %d/%s", score, band)
	}
	score, band := securityRiskScore(securitySummary{High: 1}, nil, nil)
	if score == 0 || band == "none" {
		t.Fatalf("single high = %d/%s", score, band)
	}
	if score2, _ := securityRiskScore(securitySummary{Critical: 50, High: 500}, nil, nil); score2 < score {
		t.Fatalf("risk did not increase: %d -> %d", score, score2)
	}
	if score, _ := securityRiskScore(securitySummary{Critical: 1000, High: 10000}, nil, nil); score > 100 {
		t.Fatalf("score exceeded 100: %d", score)
	}
}

func TestSecurityRoutesRequireAuth(t *testing.T) {
	_, h := newTestServer(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/security/report"},
		{"POST", "/api/security/scan"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Errorf("%s %s = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}
}
