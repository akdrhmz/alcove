package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akdrhmz/alcove/internal/catalog"
	"github.com/akdrhmz/alcove/internal/store"
)

func TestStoreOriginVersions(t *testing.T) {
	s, _ := newTestServer(t)
	for _, tc := range []struct{ name, body, version string }{
		{"original", `{"stack_name":"original","port":13344}`, catalog.TemplateRevision},
		{"edited", `{"stack_name":"edited","compose":"services: {}"}`, ""},
		{"custom", `{"create_only":true,"deploy":true,"compose":"services: {}","origin":{"source":"umbrel","app_id":"it-tools","template_version":"fake"}}`, ""},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		if tc.name == "custom" {
			r.SetPathValue("name", tc.name)
			s.handleSaveStack(w, r, store.Session{})
		} else {
			r.SetPathValue("id", "it-tools")
			s.handleCatalogInstall(w, r, store.Session{})
		}
		if w.Code != 200 {
			t.Fatal(tc.name, w.Code)
		}
		stacks, err := s.compose.ListStacks(t.Context())
		found := false
		for _, st := range stacks {
			if st.Name == tc.name && st.Install != nil && st.Install.TemplateVersion == tc.version {
				found = true
			}
		}
		if err != nil || !found {
			t.Fatal(tc.name, err, "wrong version")
		}
	}
}

func TestLinkRouteGuards(t *testing.T) {
	s, h := newTestServer(t)
	for _, method := range []string{"POST", "DELETE"} {
		r := httptest.NewRequest(method, "/api/catalog/links", strings.NewReader(`{}`))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal(method, w.Code)
		}
	}
	for _, src := range []string{"curated", "umbrel", "unknown"} {
		r := httptest.NewRequest("POST", "/api/catalog/links", strings.NewReader(`{"source":"`+src+`","app_id":"not-in-catalog","project":"video","selection":"old"}`))
		w := httptest.NewRecorder()
		s.handleProjectLink(w, r, store.Session{})
		if w.Code != 400 {
			t.Fatal(src, w.Code)
		}
	}
}
