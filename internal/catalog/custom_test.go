package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCustomCatalogValidateCacheAndDetail(t *testing.T) {
	old := validateCustomSourceURL
	validateCustomSourceURL = func(_ context.Context, raw string) (string, error) {
		return strings.TrimSpace(raw), nil
	}
	defer func() { validateCustomSourceURL = old }()

	var hits atomic.Int32
	index := `{"schema":1,"name":"Benim Mağazam","revision":"2026.12.25-1","apps":[
		{"id":"alpha","name":"Alpha","category":"tools","tagline_tr":"a","tagline_en":"A","desc_tr":"tr açıklama","desc_en":"en desc","icon":"box","logo":"alpha","tone":"sky","default_port":8080,"image":"x/alpha:latest","version":"1.2.3","path":"apps/alpha"},
		{"id":"beta","name":"Beta","category":"media","tagline_tr":"b","tagline_en":"B","desc_tr":"d","desc_en":"D","icon":"play","tone":"violet","default_port":9000,"image":"x/beta:2","path":"apps/beta"}]}`
	mux := http.NewServeMux()
	mux.HandleFunc("/repo/main/index.json", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, index)
	})
	mux.HandleFunc("/repo/main/apps/alpha/compose.yaml", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "services:\n  alpha:\n    image: x/alpha:latest\n    ports:\n      - \"8080:80\"\n")
	})
	mux.HandleFunc("/repo/main/apps/beta/compose.yaml", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "services:\n  beta:\n    image: x/beta:2\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	indexURL := srv.URL + "/repo/main/index.json"

	c := NewCommunityClient()
	c.http = srv.Client()

	cat, err := c.CustomCatalog(context.Background(), indexURL, false)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if cat.Name != "Benim Mağazam" || cat.Revision != "2026.12.25-1" || len(cat.Items) != 2 {
		t.Fatalf("catalog fields: %+v", cat)
	}
	a := cat.Items[0]
	if a.ID != "alpha" || a.Name != "Alpha" || a.DefaultPort != 8080 || a.Version != "1.2.3" ||
		a.DescTR != "tr açıklama" || a.TaglineEN != "A" ||
		!strings.HasPrefix(a.IconURL, "https://cdn.jsdelivr.net/gh/selfhst/icons/") {
		t.Fatalf("item mapping: %+v", a)
	}
	if cat.Items[1].IconURL != "" {
		t.Fatalf("unexpected icon URL: %q", cat.Items[1].IconURL)
	}
	if _, err := c.CustomCatalog(context.Background(), indexURL, false); err != nil || hits.Load() != 1 {
		t.Fatalf("cache: err=%v hits=%d", err, hits.Load())
	}

	d, err := c.CustomDetail(context.Background(), indexURL, "alpha")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if d.ID != "alpha" || d.DefaultPort != 8080 || !strings.Contains(d.Compose, "services:") {
		t.Fatalf("detail: %+v", d)
	}
	if _, err := c.CustomDetail(context.Background(), indexURL, "missing"); err == nil {
		t.Fatal("expected error for unknown app")
	}
	if _, err := c.CustomDetail(context.Background(), indexURL, "../alpha"); err == nil {
		t.Fatal("expected error for traversal id")
	}
}

func TestCustomCatalogRejectsBadSchemaAndPaths(t *testing.T) {
	old := validateCustomSourceURL
	validateCustomSourceURL = func(_ context.Context, raw string) (string, error) {
		return strings.TrimSpace(raw), nil
	}
	defer func() { validateCustomSourceURL = old }()

	cases := map[string]string{
		"bad schema":    `{"schema":2,"name":"X","apps":[]}`,
		"empty":         `{"schema":1,"name":"X","apps":[]}`,
		"bad path":      `{"schema":1,"name":"X","apps":[{"id":"a","name":"A","default_port":80,"path":"../etc"}]}`,
		"missing path":  `{"schema":1,"name":"X","apps":[{"id":"a","name":"A","default_port":80}]}`,
		"bad id":        `{"schema":1,"name":"X","apps":[{"id":"../a","name":"A","default_port":80,"path":"apps/a"}]}`,
		"dup id":        `{"schema":1,"name":"X","apps":[{"id":"a","name":"A","default_port":80,"path":"apps/a"},{"id":"a","name":"A2","default_port":81,"path":"apps/a"}]}`,
		"bad port":      `{"schema":1,"name":"X","apps":[{"id":"a","name":"A","default_port":70000,"path":"apps/a"}]}`,
		"missing name":  `{"schema":1,"name":"X","apps":[{"id":"a","name":"","default_port":80,"path":"apps/a"}]}`,
		"bad version":   `{"schema":1,"name":"X","apps":[{"id":"a","name":"A","default_port":80,"path":"apps/a","version":"bad version"}]}`,
		"invalid json":  `not json`,
		"empty payload": ``,
	}
	for name, body := range cases {
		body := body
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		c := NewCommunityClient()
		c.http = srv.Client()
		if _, err := c.CustomCatalog(context.Background(), srv.URL+"/index.json", false); err == nil {
			t.Errorf("%s: expected error", name)
		}
		srv.Close()
	}
}

func TestCustomComposeURL(t *testing.T) {
	got, err := customComposeURL("https://raw.githubusercontent.com/u/r/main/index.json", "apps/alpha")
	if err != nil || got != "https://raw.githubusercontent.com/u/r/main/apps/alpha/compose.yaml" {
		t.Fatalf("compose URL: %q %v", got, err)
	}
	if _, err := customComposeURL("ftp://example.com/index.json", "apps/a"); err == nil {
		t.Fatal("expected ftp rejection")
	}
	if _, err := customComposeURL("https://example.com/index.json", "../x"); err == nil {
		t.Fatal("expected traversal rejection")
	}
}
