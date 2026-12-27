package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func testProbePort(t *testing.T, raw string) int {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestProbeInstallClassifiesResponses(t *testing.T) {
	ready := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("<title>IT-Tools</title>"))
	}))
	defer ready.Close()
	if v := (&Server{}).probeInstall(context.Background(), testProbePort(t, ready.URL), installProbe{path: "/", marker: "it-tools"}); v.State != "ready" || v.Label != "Hazır" {
		t.Fatalf("ready: %+v", v)
	}

	setup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<h1>AdGuard Home Setup</h1>"))
	}))
	defer setup.Close()
	if v := (&Server{}).probeInstall(context.Background(), testProbePort(t, setup.URL), installProbe{path: "/", marker: "adguard", needsSetup: true}); v.State != "needs_setup" || v.Label != "İlk ayar gerekli" {
		t.Fatalf("setup: %+v", v)
	}

	wrong := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("another service"))
	}))
	defer wrong.Close()
	if v := (&Server{}).probeInstall(context.Background(), testProbePort(t, wrong.URL), installProbe{path: "/", marker: "nginx proxy manager"}); v.State != "problem" || v.Label != "Sorun var" {
		t.Fatalf("wrong marker: %+v", v)
	}

	starting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "starting", http.StatusServiceUnavailable)
	}))
	defer starting.Close()
	if v := (&Server{}).probeInstall(context.Background(), testProbePort(t, starting.URL), installProbe{path: "/", marker: "immich"}); v.State != "unverified" || v.Label != "Hazır olduğu doğrulanamadı" {
		t.Fatalf("starting: %+v", v)
	}
}

func TestProbeInstallRefusedIsUnverified(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	v := (&Server{}).probeInstall(context.Background(), port, installProbe{path: "/", marker: "it-tools"})
	if v.State != "unverified" || v.Detail == "" {
		t.Fatalf("refused: %+v", v)
	}
}
