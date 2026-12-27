package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/store"
)

func TestStackFailureKeepsDefinition(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	const original = "services:\n  web:\n    image: old\n"
	for _, op := range []string{"delete", "deploy", "install", "save-draft"} {
		t.Run(op, func(t *testing.T) {
			s, _ := newTestServer(t)
			path, _, err := s.compose.SaveCompose(t.Context(), "web", original, true)
			if err != nil {
				t.Fatal(err)
			}
			s.compose = docker.NewComposeManager(s.cfg.StacksDir, docker.NewClient(s.cfg.DockerSocket, false))
			body := fmt.Sprintf(`{"compose":"services: {}","deploy":%t,"stack_name":"web"}`, op != "save-draft")
			r := httptest.NewRequest("PUT", "/", bytes.NewBufferString(body))
			r.SetPathValue("name", "web")
			r.SetPathValue("id", "uptime-kuma")
			w := httptest.NewRecorder()
			want := 400
			switch op {
			case "delete":
				s.handleDeleteStack(w, r, store.Session{})
			case "install":
				want = 409
				s.handleCatalogInstall(w, r, store.Session{})
			default:
				s.handleSaveStack(w, r, store.Session{})
				if op == "save-draft" {
					want = 200
				}
			}
			if w.Code != want {
				t.Errorf("status %d, want %d", w.Code, want)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != original {
				t.Fatalf("original lost: %q %v", got, err)
			}
			if op == "install" {
				if _, _, err := s.compose.ReadCompose("web"); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(filepath.Dir(path), ".alcove-draft.yml")); !os.IsNotExist(err) {
					t.Error("rejected installation created a draft")
				}
			} else if op != "delete" {
				if draft, err := os.ReadFile(filepath.Join(filepath.Dir(path), ".alcove-draft.yml")); err != nil || string(draft) != "services: {}" {
					t.Errorf("draft missing: %v", err)
				}
			}
		})
	}
}

func TestNewInstallNeverReplacesProject(t *testing.T) {
	s, _ := newTestServer(t)
	for _, deploy := range []bool{true, false} {
		name := fmt.Sprintf("existing-%t", deploy)
		path, _, err := s.compose.SaveCompose(t.Context(), name, "original", deploy)
		if err != nil {
			t.Fatal(err)
		}
		for _, catalog := range []bool{false, true} {
			w := httptest.NewRecorder()
			body := fmt.Sprintf(`{"stack_name":%q,"compose":"new","deploy":true,"create_only":true}`, name)
			r := httptest.NewRequest("PUT", "/", bytes.NewBufferString(body))
			if catalog {
				r.SetPathValue("id", "it-tools")
				s.handleCatalogInstall(w, r, store.Session{})
			} else {
				r.SetPathValue("name", name)
				s.handleSaveStack(w, r, store.Session{})
			}
			if w.Code != 409 {
				t.Errorf("deploy=%t catalog=%t: got %d, want conflict", deploy, catalog, w.Code)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != "original" {
				t.Fatalf("project overwritten: %q %v", got, err)
			}
		}
	}
}

func TestBackupRoundTripAndAtomicRejection(t *testing.T) {
	s, _ := newTestServer(t)
	session := store.Session{}
	for i := 0; i < 101; i++ {
		b := store.Bookmark{ID: fmt.Sprint(i), Name: "site", URL: "https://example.org"}
		if _, err := s.store.UpsertBookmark(b); err != nil {
			t.Fatal(err)
		}
		if i < 51 {
			if _, err := s.store.UpsertDesktop(store.RemoteDesktop{ID: b.ID, Name: "desktop", URL: b.URL}); err != nil {
				t.Fatal(err)
			}
		}
	}
	exported := httptest.NewRecorder()
	s.handleBackupExport(exported, nil, session)
	target, _ := newTestServer(t)
	restore := func(data []byte) int {
		w := httptest.NewRecorder()
		target.handleBackupImport(w, httptest.NewRequest("POST", "/", bytes.NewReader(data)), session)
		return w.Code
	}
	if restore(exported.Body.Bytes()) != 200 {
		t.Fatal("valid backup rejected")
	}
	check := func() {
		t.Helper()
		disk, err := store.Open(target.cfg.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range []*store.Store{target.store, disk} {
			if !reflect.DeepEqual(s.store.ListBookmarks(), st.ListBookmarks()) || !reflect.DeepEqual(s.store.ListDesktops(), st.ListDesktops()) || !reflect.DeepEqual(s.store.GetPrefs(), st.GetPrefs()) {
				t.Fatalf("incomplete restore: %d bookmarks, %d desktops", len(st.ListBookmarks()), len(st.ListDesktops()))
			}
		}
	}
	check()
	again := httptest.NewRecorder()
	target.handleBackupExport(again, nil, session)
	var roundTrip struct {
		Bookmarks []store.Bookmark
		Desktops  []store.RemoteDesktop
	}
	if json.Unmarshal(again.Body.Bytes(), &roundTrip) != nil || !reflect.DeepEqual(s.store.ListBookmarks(), roundTrip.Bookmarks) || !reflect.DeepEqual(s.store.ListDesktops(), roundTrip.Desktops) {
		t.Fatal("export after restore differs")
	}
	if restore(append(exported.Body.Bytes(), bytes.Repeat([]byte(" "), 256<<10)...)) != 413 {
		t.Fatal("oversize backup accepted")
	}
	check()
	for _, bad := range []string{`{"prefs":{"theme":"light"},"bookmarks":[{"id":"0","name":"changed","url":"http://example.org"}],"desktops":[{"name":"invalid"}]}`, `{"bookmarks":[{"id":"a","name":"a","url":"http://example.org"},{"id":"a","name":"b","url":"http://example.org"}]}`, `{}`} {
		if !json.Valid([]byte(bad)) || restore([]byte(bad)) != 400 {
			t.Fatal("invalid backup accepted")
		}
		check()
	}
	if err := os.Mkdir(filepath.Join(target.cfg.DataDir, "state.json.tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	if restore([]byte(`{"prefs":{"theme":"light"},"bookmarks":[{"id":"0","name":"changed","url":"https://example.org"}]}`)) != 500 {
		t.Fatal("write failure not reported")
	}
	check()
}

func TestVNCWSRejectsArbitraryIDsAndNonRawDesktops(t *testing.T) {
	s, _ := newTestServer(t)
	s.cfg.DemoMode = false
	d, err := s.store.UpsertDesktop(store.RemoteDesktop{Name: "HTTP Webtop", URL: "http://127.0.0.1:3015", Protocol: "webtop"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		id   string
		want int
	}{
		{"", 400},
		{"127.0.0.1:5900", 404},
		{"vnc://10.0.0.1:5900", 404},
		{d.ID, 400},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/vnc/ws?id="+tc.id, nil)
		s.handleVNCWS(rec, req, store.Session{})
		if rec.Code != tc.want {
			t.Errorf("handleVNCWS(id=%q) = %d, want %d", tc.id, rec.Code, tc.want)
		}
	}
}
