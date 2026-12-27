//go:build hcguest

package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/akdrhmz/alcove/internal/catalog"
	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/store"
)

// Only build into the disposable, NIC-less guest. The host daemon is never a fallback.
func TestCatalogGuest(t *testing.T) {
	host, _ := os.Hostname()
	interfaces, err := os.ReadDir("/sys/class/net")
	if host != "hcvm" || err != nil || len(interfaces) != 1 || interfaces[0].Name() != "lo" {
		t.Fatal("requires disposable guest")
	}
	const socket = "/run/lab.sock"
	cli := func(t *testing.T, args ...string) string {
		t.Helper()
		b, e := exec.Command("docker", append([]string{"-H", "unix://" + socket}, args...)...).CombinedOutput()
		if e != nil {
			t.Fatal(args[0], e)
		}
		return strings.TrimSpace(string(b))
	}
	s := &Server{compose: docker.NewComposeManager("/stacks", docker.NewClient(socket, false))}
	install := func(id, name string) int {
		r := httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"stack_name":%q}`, name)))
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		s.handleCatalogInstall(w, r, store.Session{})
		if w.Code != 200 && w.Code != 409 && id != "immich" {
			t.Log(id, w.Code, w.Body.String())
		}
		return w.Code
	}
	client := http.Client{Timeout: 3 * time.Second}
	for _, tc := range []struct{ id, path, marker string }{{"it-tools", "/", "it-tools"}, {"adguardhome", "/install.html", "adguard"}, {"npm", "/", "nginx proxy manager"}, {"jellyfin", "/System/Info/Public", "jellyfin"}, {"immich", "/api/server/ping", "pong"}} {
		t.Run(tc.id, func(t *testing.T) {
			tpl, _ := catalog.Find(tc.id)
			if cli(t, "image", "ls", "-q", tpl.Image) == "" {
				t.Fatal("required image not loaded", tpl.Image)
			}
			name := "test-" + tc.id
			if tc.id == "adguardhome" {
				// IT-Tools already owns 8086. The same name must be reusable after rejection.
				r := httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"stack_name":%q,"port":8086}`, name)))
				r.SetPathValue("id", tc.id)
				w := httptest.NewRecorder()
				s.handleCatalogInstall(w, r, store.Session{})
				if w.Code != 400 || !strings.Contains(w.Body.String(), "8086/tcp") {
					t.Fatal("port conflict not identified", w.Code)
				}
				t.Log("8086/tcp conflict blocked; retrying with default port")
			}
			if code := install(tc.id, name); code != 200 {
				t.Fatal("install", code)
			}
			if install(tc.id, name) != 409 {
				t.Fatal("duplicate accepted")
			}
			if tc.id == "immich" {
				mounts := cli(t, "inspect", "-f", `{{range .Mounts}}{{.Name}}:{{.Destination}} {{end}}`, "immich_postgres", "immich_server")
				if !strings.Contains(mounts, name+"_immich_pg19:/var/lib/postgresql") || !strings.Contains(mounts, name+"_immich_upload:/data") {
					t.Fatal("missing named data volumes", mounts)
				}
				t.Log("Immich volumes", mounts)
			}
			url := fmt.Sprintf("http://127.0.0.1:%d%s", tpl.DefaultPort, tc.path)
			// A cold media database can serve 503 while migrations are running.
			start := time.Now()
			deadline := start.Add(3 * time.Minute)
			var last string
			var previous int
			for time.Now().Before(deadline) {
				res, err := client.Get(url)
				if err == nil {
					b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
					res.Body.Close()
					last = fmt.Sprintf("status=%d bytes=%d", res.StatusCode, len(b))
					if previous != res.StatusCode {
						t.Log(tc.id, time.Since(start).Round(time.Second), last)
						previous = res.StatusCode
					}
					if res.StatusCode == 200 && strings.Contains(strings.ToLower(string(b)), tc.marker) {
						stacks, err := s.compose.ListStacks(t.Context())
						if err != nil {
							t.Fatal(err)
						}
						for _, st := range stacks {
							if st.Name == name && st.Install != nil && st.Install.Status == "running" && st.WebPort == tpl.DefaultPort {
								t.Log(name, tc.path, last, tc.marker, "duplicate blocked", st.Total, "containers")
								return
							}
						}
					}
				} else {
					last = err.Error()
				}
				time.Sleep(time.Second)
			}
			t.Fatal("first open", last)
		})
	}
	t.Run("external", func(t *testing.T) {
		// A separate root sees IT-Tools as an external Compose project.
		const project = "test-it-tools"
		root := t.TempDir()
		client := docker.NewClient(socket, false)
		read := func() docker.Stack {
			t.Helper()
			rows, err := docker.NewComposeManager(root, client).ListStacks(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.Name == project && !row.Managed && row.Running == 1 {
					return row
				}
			}
			t.Fatal("external project not running")
			return docker.Stack{}
		}
		inspect := func() string { return cli(t, "inspect", "-f", "{{.Id}} {{.State.StartedAt}}", "it-tools") }
		before := inspect()
		manager := docker.NewComposeManager(root, client)
		origin := docker.Origin{Source: "curated", AppID: "it-tools"}
		if err := manager.Link(t.Context(), project, read().Selection, origin); err != nil {
			t.Fatal(err)
		}
		link := read().Install
		if link == nil || !link.External || link.Status != "running" || link.Origin != origin || before != inspect() {
			t.Fatal("link changed project or was not persisted")
		}
		if err := manager.Unlink(project, link.ID); err != nil {
			t.Fatal(err)
		}
		if read().Install != nil || before != inspect() {
			t.Fatal("unlink changed project or left a receipt")
		}
		t.Log("external link and unlink: same container ID and StartedAt")
	})
}
