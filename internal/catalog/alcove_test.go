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

func TestAlcoveCatalogFetchCacheAndStale(t *testing.T) {
	var hits atomic.Int32
	var fail atomic.Bool
	index := `{"schema":1,"name":"Alcove Apps","revision":"2026.12.24-1","apps":[
		{"id":"alpha","name":"Alpha","category":"tools","tagline_tr":"a","tagline_en":"A","desc_tr":"d","desc_en":"D","icon":"box","tone":"sky","default_port":8080,"image":"x/alpha:latest","version":"1.2.3","path":"apps/alpha"},
		{"id":"beta","name":"Beta","category":"media","tagline_tr":"b","tagline_en":"B","desc_tr":"d","desc_en":"D","icon":"play","logo":"beta","tone":"violet","default_port":9000,"image":"x/beta:2","path":"apps/beta"}]}`
	mux := http.NewServeMux()
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, index)
	})
	mux.HandleFunc("/apps/alpha/compose.yaml", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "services:\n  alpha:\n    image: x/alpha:latest\n    ports:\n      - \"${PORT:-8080}:80\"\n")
	})
	mux.HandleFunc("/apps/beta/compose.yaml", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "services:\n  beta:\n    image: x/beta:2\n    ports:\n      - \"${PORT:-9000}:80\"\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	oldBase := alcoveAppsRawBase
	alcoveAppsRawBase = srv.URL + "/"
	defer func() { alcoveAppsRawBase = oldBase }()

	c := &CommunityClient{http: srv.Client()}
	items, rev, at, err := c.AlcoveCatalog(context.Background(), false)
	if err != nil || len(items) != 2 || rev != "2026.12.24-1" || at.IsZero() {
		t.Fatalf("catalog: %v %d %q", err, len(items), rev)
	}
	if items[0].ID != "alpha" || items[0].DefaultPort != 8080 || items[0].Version != "1.2.3" || items[1].Logo != "beta" ||
		!strings.Contains(items[0].Compose, "${PORT:-8080}") || !strings.HasSuffix(items[1].Compose, "\n") {
		t.Fatalf("mapping: %+v", items)
	}
	// Cached snapshot must not refetch.
	if _, _, _, err := c.AlcoveCatalog(context.Background(), false); err != nil || hits.Load() != 1 {
		t.Fatalf("cache: err=%v hits=%d", err, hits.Load())
	}
	tpl, trev, ok := c.AlcoveTemplate("beta")
	if !ok || trev != rev || tpl.Name != "Beta" {
		t.Fatalf("template lookup: %v %q %v", ok, trev, tpl.Name)
	}
	if _, _, ok := c.AlcoveTemplate("missing"); ok {
		t.Fatal("unexpected template for unknown id")
	}
	// Refresh failure returns the stale snapshot plus the error.
	fail.Store(true)
	items2, rev2, _, err2 := c.AlcoveCatalog(context.Background(), true)
	if err2 == nil || len(items2) != 2 || rev2 != rev {
		t.Fatalf("stale: err=%v items=%d rev=%q", err2, len(items2), rev2)
	}
	// A cold client with a failing upstream returns nothing so callers fall back.
	cold := &CommunityClient{http: srv.Client()}
	if got, _, _, err := cold.AlcoveCatalog(context.Background(), false); err == nil || len(got) != 0 {
		t.Fatalf("cold error path: %v %d", err, len(got))
	}
}

func TestRenderComposeRemotePlaceholder(t *testing.T) {
	tpl := AppTemplate{
		DefaultPort: 8096,
		Compose:     "ports:\n  - \"${PORT:-8096}:8096\"\nenv:\n  - WEBUI_PORT=${PORT:-8096}\n",
	}
	got := RenderCompose(tpl, 8196, "")
	want := "ports:\n  - \"8196:8096\"\nenv:\n  - WEBUI_PORT=8196\n"
	if got != want {
		t.Fatalf("render: %q", got)
	}
	if def := RenderCompose(tpl, 0, ""); !strings.Contains(def, "\"8096:8096\"") || !strings.Contains(def, "WEBUI_PORT=8096") {
		t.Fatalf("default: %q", def)
	}
}
