package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicDemoServeOnlyExamples(t *testing.T) {
	handler := publicDemoHandler()
	for _, tt := range []struct {
		method, url string
		code        int
		contains    string
	}{
		{"GET", "/", 200, "Kısıtlı demo"}, {"GET", "/healthz", 200, `"demo":true`},
		{"HEAD", "/demo.css", 200, ""}, {"GET", "/icons.js", 200, "export"},
		{"GET", "/api/auth/status", 404, ""}, {"GET", "/api/system", 404, ""},
		{"GET", "/api/files", 404, ""}, {"GET", "/terminal-standalone.html", 404, ""},
		{"GET", "/sw.js", 404, ""}, {"GET", "/assets/anything", 404, ""},
		{"POST", "/api/auth/setup", 405, ""}, {"POST", "/api/containers", 405, ""},
		{"DELETE", "/api/files", 405, ""}, {"POST", "/", 405, ""},
	} {
		req := httptest.NewRequest(tt.method, tt.url, nil)
		req.Header.Set("Cookie", "alcove_session=unrelated; alcove_sso=unrelated")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tt.code || !strings.Contains(res.Body.String(), tt.contains) {
			t.Errorf("%s %s status %d; want %d and expected content", tt.method, tt.url, res.Code, tt.code)
		}
		if tt.method == http.MethodHead && res.Body.Len() != 0 {
			t.Error("HEAD returns a body")
		}
		if res.Header().Get("Set-Cookie") != "" || !strings.Contains(res.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("%s: cookie-free or CSP boundary missing", tt.url)
		}
	}
}
