package docker

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestInstallationIdentityAndStart(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	socket := filepath.Join(base, "test.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var mode atomic.Value
	mode.Store("empty")
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := mode.Load().(string)
		if r.URL.Path == "/info" {
			id := "A"
			if state == "other" {
				id = "B"
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"ID": id})
			return
		}
		if state == "error" {
			w.WriteHeader(503)
			return
		}
		var rows []map[string]any
		if state != "empty" {
			dir := filepath.Join(base, "stacks", "album")
			if state == "foreign" {
				dir += "-other"
			}
			status := "exited"
			if state == "running" || state == "partial" {
				status = "running"
			}
			labels := map[string]string{"com.docker.compose.project": "album", "com.docker.compose.service": "web", "com.docker.compose.project.working_dir": dir}
			rows = append(rows, map[string]any{"Id": "a", "State": status, "Labels": labels})
			if state == "partial" {
				rows = append(rows, map[string]any{"Id": "b", "State": "exited", "Labels": labels})
			}
		}
		_ = json.NewEncoder(w).Encode(rows)
	})}
	go srv.Serve(ln)
	defer srv.Close()
	// A recording CLI, never the host Docker daemon.
	t.Setenv("PATH", base)
	t.Setenv("DOCKER_CONTEXT", "other")
	const cli = `#!/bin/sh
[ "$2" = version ] && exit 0
[ -f "$5" ] && [ -z "$DOCKER_CONTEXT" ] && [ "$DOCKER_HOST" = "unix://$EXPECT_SOCKET" ] || exit 1
printf '%s' "$*"
`
	t.Setenv("EXPECT_SOCKET", socket)
	if err := os.WriteFile(filepath.Join(base, "docker"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	cm := NewComposeManager("stacks", NewClient(socket, false))
	origin := Origin{Source: "umbrel", AppID: "immich"}
	path, out, err := cm.Install(t.Context(), "album", "services: {}", origin)
	if err != nil || !strings.HasSuffix(out, " up -d --no-recreate") {
		t.Fatal(out, err)
	}
	cm = NewComposeManager("stacks", NewClient(socket, false))
	var id string
	check := func(input, want string) {
		t.Helper()
		mode.Store(input)
		rows, err := cm.ListStacks(t.Context())
		if err != nil || len(rows) != 1 || rows[0].Install == nil {
			t.Fatal(input, rows, err)
		}
		got := rows[0].Install
		if id == "" {
			id = got.ID
		}
		if got.ID == "" || got.ID != id || got.Origin != origin || got.Status != want {
			t.Fatal(input, got, want)
		}
		out, err := cm.RunAction(t.Context(), "album", "start")
		if want == "stopped" {
			if err != nil || out != "compose -p album -f "+filepath.Join(base, path)+" start" {
				t.Fatal(input, out, err)
			}
		} else if err == nil {
			t.Fatal("unexpected start", input)
		}
	}
	for input, want := range map[string]string{"empty": "missing", "other": "unknown", "foreign": "unknown", "error": "unknown", "running": "running", "partial": "partial", "exited": "stopped"} {
		check(input, want)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	check("exited", "changed")
	if err := os.Rename(path, filepath.Join(filepath.Dir(path), draftFile)); err != nil {
		t.Fatal(err)
	}
	check("exited", "draft")
}

func TestInstalledWebPort(t *testing.T) {
	dir := t.TempDir()
	c := Container{ComposeProject: "proxy", ComposeService: "app", State: "running",
		Labels: map[string]string{"com.docker.compose.project.working_dir": dir},
		Ports:  []PortBinding{{PublicPort: 80, Type: "tcp"}, {PublicPort: 8181, Type: "tcp"}, {PublicPort: 443, Type: "tcp"}, {PublicPort: 53, Type: "udp"}}}
	for selected, want := range map[int]int{8181: 8181, 81: 0, 53: 0, 0: 0} {
		st := Stack{Name: "proxy", Total: 1, Running: 1, WebPort: 80, Install: &Installation{Origin: Origin{WebPort: selected}}}
		if projectStatus(&st, dir, []Container{c}) != "running" || st.WebPort != want {
			t.Errorf("selected %d: got %d, want %d", selected, st.WebPort, want)
		}
	}
}

func TestStoreConflicts(t *testing.T) {
	containers := []Container{{Name: "old", Ports: []PortBinding{{PublicPort: 9000, Type: "tcp"}}}}
	for _, bad := range []string{
		"  container_name: 'old'",
		"ports:\n  - \"9000:80\"",
		"ports:\n  - \"127.0.0.1:9000:80\"",
		"ports:\n  - 9001:80\n  - 9001:81/tcp",
		"ports:\n  - 65536:80",
		"ports:\n  - 53:80/udp",
		"ports:\n  - 53:81/udp",
		"devices:\n  - /dev/alcove-yok-boyle-bir-aygit:/dev/x",
	} {
		if conflicts(bad, []Container{{Name: "old", Ports: []PortBinding{{PublicPort: 9000, Type: "tcp"}, {PublicPort: 53, Type: "udp"}}}}) == nil {
			t.Error("conflict missed", bad)
		}
	}
	if err := conflicts("ports:\n  - 9000:80/udp\nvolumes:\n  - 9000:80\ndevices:\n  - /dev/null:/dev/null", containers); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureBindDirs(t *testing.T) {
	dir := t.TempDir()
	content := "services:\n  main:\n    volumes:\n      - ./data/data:/var/opt/memos\n      - ./settings.json:/app/settings.json\n      - cache:/cache\n"
	ensureBindDirs(dir, content)
	if fi, err := os.Stat(filepath.Join(dir, "data", "data")); err != nil || !fi.IsDir() {
		t.Fatalf("expected ./data/data directory, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("file-like bind target should not be created, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cache")); !os.IsNotExist(err) {
		t.Fatalf("named volumes should not be created, err=%v", err)
	}
}
