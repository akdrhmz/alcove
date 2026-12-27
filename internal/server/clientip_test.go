package server

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPUsesForwardedChainOnlyFromTrustedProxy(t *testing.T) {
	s := &Server{trustedProxies: parseTrustedProxySet([]string{"172.18.0.0/16"})}
	req := httptest.NewRequest("GET", "http://localhost/", nil)
	req.RemoteAddr = "172.18.0.5:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 172.18.0.5")
	if got := s.clientIP(req); got != "203.0.113.7" {
		t.Fatalf("trusted proxy chain: got %q, want forwarded client IP", got)
	}

	req = httptest.NewRequest("GET", "http://localhost/", nil)
	req.RemoteAddr = "172.18.0.5:1234"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.7")
	if got := s.clientIP(req); got != "203.0.113.7" {
		t.Fatalf("spoofed prefix must not win: got %q, want rightmost untrusted IP", got)
	}

	req = httptest.NewRequest("GET", "http://localhost/", nil)
	req.RemoteAddr = "198.51.100.20:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	if got := s.clientIP(req); got != "198.51.100.20" {
		t.Fatalf("untrusted peer must ignore forwarded header, got %q", got)
	}

	defaults := &Server{}
	req = httptest.NewRequest("GET", "http://localhost/", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	if got := defaults.clientIP(req); got != "10.0.0.5" {
		t.Fatalf("unconfigured private peer must ignore forwarded header, got %q", got)
	}

	req = httptest.NewRequest("GET", "http://localhost/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := defaults.clientIP(req); got != "203.0.113.9" {
		t.Fatalf("default loopback proxy should use forwarded IP, got %q", got)
	}

	req = httptest.NewRequest("GET", "http://localhost/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "not-an-ip")
	if got := defaults.clientIP(req); got != "127.0.0.1" {
		t.Fatalf("invalid forwarded value must fall back, got %q", got)
	}
}
