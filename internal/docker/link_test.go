package docker

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestExternalLink(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "test.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var mode atomic.Value
	mode.Store("running")
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected engine write %s", r.Method)
			w.WriteHeader(405)
			return
		}
		state := mode.Load().(string)
		if state == "offline" {
			w.WriteHeader(503)
			return
		}
		if r.URL.Path == "/info" {
			id := "A"
			if state == "other" {
				id = "B"
			}
			json.NewEncoder(w).Encode(map[string]string{"ID": id})
			return
		}
		var rows []map[string]any
		if state != "gone" {
			id := "first"
			if state == "recreated" {
				id = "second"
			}
			status := "running"
			if state == "stopped" {
				status = "exited"
			}
			rows = append(rows, map[string]any{"Id": id, "State": status, "Labels": map[string]string{"com.docker.compose.project": "cinema", "com.docker.compose.service": "video", "com.docker.compose.project.working_dir": "/outside/compose"}})
		}
		json.NewEncoder(w).Encode(rows)
	})}
	go srv.Serve(listener)
	defer srv.Close()
	ctx := t.Context()
	root := filepath.Join(dir, "stacks")
	client := NewClient(socket, false)
	cm := NewComposeManager(root, client)
	get := func() Stack {
		t.Helper()
		rows, err := cm.ListStacks(ctx)
		if err != nil || len(rows) != 1 || rows[0].Managed {
			t.Fatal(rows, err)
		}
		return rows[0]
	}
	o := Origin{Source: "curated", AppID: "jellyfin"}
	st := get()
	if st.Selection == "" || st.Install != nil {
		t.Fatal(st)
	}
	for _, state := range []string{"offline", "recreated", "other", "gone"} {
		mode.Store(state)
		if cm.Link(ctx, st.Name, st.Selection, o) == nil {
			t.Fatal("stale", state)
		}
	}
	mode.Store("running")
	if err := cm.Link(ctx, st.Name, st.Selection, o); err != nil {
		t.Fatal(err)
	}
	cm = NewComposeManager(root, client)
	if cm.Link(ctx, st.Name, st.Selection, o) == nil {
		t.Fatal("rebound")
	}
	link := get().Install
	if link == nil || !link.External || link.Origin != o || link.Status != "running" {
		t.Fatal(link)
	}
	for state, want := range map[string]string{"offline": "unknown", "other": "unknown", "stopped": "stopped", "recreated": "changed"} {
		mode.Store(state)
		s := get()
		if s.Install == nil || s.Install.Status != want || s.Selection != "" {
			t.Fatal(state, s)
		}
	}
	mode.Store("stopped")
	if _, err := cm.RunAction(ctx, st.Name, "start"); err == nil {
		t.Fatal("managed external")
	}
	if _, _, err := cm.SaveCompose(ctx, st.Name, "services: {}", false); err == nil {
		t.Fatal("external overwritten")
	}
	// A same-name local file appearing later is not consent to manage the project.
	local := filepath.Join(root, st.Name)
	if err := os.Mkdir(local, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(local, "docker-compose.yml")
	if err := os.WriteFile(file, []byte("services: {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if s := get(); s.Install == nil || !s.Install.External || s.Install.ID != link.ID {
		t.Fatal("link hidden by directory", s)
	}
	if _, err := cm.RunAction(ctx, st.Name, "down"); err != ErrProjectExists || cm.DeleteStack(ctx, st.Name) != ErrProjectExists {
		t.Fatal("linked project must stay read-only")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(local); err != nil {
		t.Fatal(err)
	}
	if cm.Unlink(st.Name, "stale") == nil || cm.Unlink("../cinema", link.ID) == nil {
		t.Fatal("bad unlink")
	}
	if err := cm.Unlink(st.Name, link.ID); err != nil {
		t.Fatal(err)
	}
	if get().Install != nil || get().Selection != st.Selection {
		t.Fatal("not unlinked")
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	// A linked project with no containers left (e.g. after `compose down`)
	// must NOT auto-prune its store link; it remains reported as "missing" so
	// the admin can start it back up or explicitly unlink it.
	relinked := get()
	if err := cm.Link(ctx, st.Name, relinked.Selection, o); err != nil {
		t.Fatal(err)
	}
	mode.Store("gone")
	rows, err := cm.ListStacks(ctx)
	if err != nil || len(rows) != 1 || rows[0].Install == nil || !rows[0].Install.External || rows[0].Install.Status != "missing" {
		t.Fatalf("gone project link should stay as missing: %+v %v", rows, err)
	}
	files, err = os.ReadDir(root)
	if err != nil || len(files) != 1 {
		t.Fatalf("link receipt should stay on disk until unlinked: %v %v", files, err)
	}
	if err := cm.Unlink(st.Name, rows[0].Install.ID); err != nil {
		t.Fatalf("explicit unlink failed: %v", err)
	}
	files, err = os.ReadDir(root)
	if err != nil || len(files) != 0 {
		t.Fatalf("unlinked receipt left on disk: %v %v", files, err)
	}
}

func TestHealthAndDependencies(t *testing.T) {
	dir := t.TempDir()
	c := Container{State: "running", ComposeProject: "p", ComposeService: "immich-server", Labels: map[string]string{"com.docker.compose.project.working_dir": dir}, Ports: []PortBinding{{Type: "tcp", PublicPort: 2283}}}
	for _, health := range []string{"starting", "unhealthy", "healthy"} {
		st := Stack{Name: "p", Running: 1, Total: 1, Install: &Installation{}}
		c.Health = health
		if projectStatus(&st, dir, []Container{c}) != "running" || st.Install.Health != health || (st.WebPort > 0) != (health == "healthy") {
			t.Fatal(health, st)
		}
		st.Install = &Installation{Origin: Origin{Source: "curated", AppID: "immich"}}
		if projectStatus(&st, dir, []Container{c}) != "partial" || st.WebPort != 0 {
			t.Fatal("missing dependencies")
		}
	}
}
