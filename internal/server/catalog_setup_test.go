package server

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/akdrhmz/alcove/internal/store"
)

func TestImmichAutomaticSetup(t *testing.T) {
	s, _ := newTestServer(t)
	prev := ""
	for _, name := range []string{"fotolar", "album"} {
		r := httptest.NewRequest("POST", "/", bytes.NewBufferString(fmt.Sprintf(`{"stack_name":%q}`, name)))
		r.SetPathValue("id", "immich")
		w := httptest.NewRecorder()
		s.handleCatalogInstall(w, r, store.Session{})
		if w.Code != 200 {
			t.Fatalf("install: %d", w.Code)
		}
		active, _, err := s.compose.ReadCompose(name)
		values := credentialLine.FindAllStringSubmatch(active, -1)
		if err != nil || len(values) != 2 || values[0][2] != values[1][2] || values[0][2] == prev || len(values[0][2]) < 24 || strings.Contains(active, "{{") || strings.Contains(w.Body.String(), values[0][2]) {
			t.Fatal("unexpected credential flow")
		}
		// Keep the versioned server, database extension and media mount together.
		for _, part := range []string{"immich-server:v4.0.1", "postgres:19-vectorchord1.5.0", "immich_upload:/data", "immich_pg19:/var/lib/postgresql"} {
			if !strings.Contains(active, part+"\n") {
				t.Fatalf("missing Immich setting: %s", part)
			}
		}
		prev = values[0][2]
		stacks, err := s.compose.ListStacks(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, st := range stacks {
			if st.Name != name {
				continue
			}
			fi, err := os.Stat(st.ComposePath)
			if err != nil || fi.Mode().Perm() != 0600 || st.Install == nil || st.Install.AppID != "immich" || st.Install.WebPort != 2283 || st.Install.Source != "curated" || st.Install.Status != "demo" {
				t.Fatal("bad metadata or permissions")
			}
			found = true
		}
		if !found {
			t.Fatal("no receipt")
		}
	}
	for _, bad := range []string{"- DB_PASSWORD=postgres\n- POSTGRES_PASSWORD=postgres", "- DB_PASSWORD={{AUTO_DB_PASSWORD}}\n- POSTGRES_PASSWORD=wrong", "{{AUTO_DB_PASSWORD}}"} {
		if _, err := immichSetup(bad); err == nil {
			t.Fatal("accepted unsafe password pair")
		}
	}
}
