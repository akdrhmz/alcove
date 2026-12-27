package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"time"

	"github.com/akdrhmz/alcove/internal/config"
)

//go:embed demo/*
var demoFiles embed.FS

func publicDemoHandler() http.Handler {
	// Explicit routes: neither a filesystem path nor an admin handler derives from a request.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Bu demo salt okunur.", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/healthz" && r.URL.EscapedPath() == "/healthz" {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "demo": true, "version": config.Version})
			}
			return
		}
		var source fs.FS = demoFiles
		var file, mediaType string
		switch r.URL.EscapedPath() {
		case "/":
			file, mediaType = "demo/index.html", "text/html; charset=utf-8"
		case "/demo.css":
			file, mediaType = "demo/style.css", "text/css; charset=utf-8"
		case "/demo.js":
			file, mediaType = "demo/app.js", "text/javascript; charset=utf-8"
		case "/icons.js":
			source, file, mediaType = embeddedWeb, "web/icons.js", "text/javascript; charset=utf-8"
		case "/alcove.svg":
			source, file, mediaType = embeddedWeb, "web/alcove.svg", "image/svg+xml"
		default:
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(source, file)
		if err != nil {
			http.Error(w, "Örnek içerik bulunamadı.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", mediaType)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	})
}

func servePublicDemo(address string) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	return (&http.Server{
		Handler: publicDemoHandler(), ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}).Serve(listener)
}
