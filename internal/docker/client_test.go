package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

func TestUnixSocketClientAndDemux(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/info", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ServerVersion":     "27.5.0",
			"OperatingSystem":   "Fedora Linux",
			"Architecture":      "x86_64",
			"Containers":        2,
			"ContainersRunning": 1,
			"ContainersStopped": 1,
			"Images":            3,
		})
	})
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"Id":     "abcdef1234567890",
				"Names":  []string{"/jellyfin"},
				"Image":  "jellyfin/jellyfin:latest",
				"State":  "running",
				"Status": "Up 3 days (healthy)",
				"Labels": map[string]string{"com.docker.compose.project": "media"},
				"Ports": []map[string]any{
					{"PrivatePort": 1900, "PublicPort": 1900, "Type": "udp"},
					{"PrivatePort": 8096, "PublicPort": 8096, "Type": "tcp"},
				},
			},
		})
	})
	mux.HandleFunc("/containers/abcdef1234567890/restart", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/containers/abcdef1234567890/logs", func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		for _, msg := range []string{"line one\n", "line two\n"} {
			hdr := make([]byte, 8)
			hdr[0] = 1
			binary.BigEndian.PutUint32(hdr[4:8], uint32(len(msg)))
			buf.Write(hdr)
			buf.WriteString(msg)
		}
		_, _ = w.Write(buf.Bytes())
	})

	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	c := NewClient(sock, false)
	ctx := context.Background()

	t.Setenv("PATH", t.TempDir())
	cm := NewComposeManager(t.TempDir(), c)
	for _, name := range []string{"media", "unused"} {
		if _, _, err := cm.SaveCompose(ctx, name, "services: {}", false); err != nil {
			t.Fatal(err)
		}
	}
	if err := cm.DeleteStack(ctx, "media"); err == nil {
		t.Fatal("existing project must be kept")
	}
	if err := cm.DeleteStack(ctx, "unused"); err != nil {
		t.Fatal(err)
	}

	info := c.Info(ctx)
	if !info.Available || info.Version != "27.5.0" || info.ContainersRunning != 1 {
		t.Fatalf("unexpected info: %+v", info)
	}

	list, err := c.Containers(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("Containers: %+v err=%v", list, err)
	}
	if list[0].Name != "jellyfin" || list[0].WebPort != 8096 || list[0].Health != "healthy" {
		t.Fatalf("unexpected container parsed: %+v", list[0])
	}

	if err := c.Action(ctx, list[0].ID, "restart"); err != nil {
		t.Fatalf("Action restart: %v", err)
	}
	logs, err := c.Logs(ctx, list[0].ID, 50, false)
	if err != nil || logs != "line one\nline two\n" {
		t.Fatalf("unexpected logs: %q err=%v", logs, err)
	}
}

func TestValidStackName(t *testing.T) {
	for _, good := range []string{"adguard", "uptime-kuma", "stack_1"} {
		if !ValidStackName(good) {
			t.Errorf("expected valid stack name: %s", good)
		}
	}
	for _, bad := range []string{"", "../evil", "BadUpper", "a/b", "-dash"} {
		if ValidStackName(bad) {
			t.Errorf("expected invalid stack name: %s", bad)
		}
	}
}

func TestComposeManagerLifecycle(t *testing.T) {
	dir := t.TempDir()
	c := NewClient("/nonexistent.sock", true)
	cm := NewComposeManager(dir, c)
	ctx := context.Background()

	if _, _, err := cm.SaveCompose(ctx, "../escape", "services:\n  a:\n    image: alpine\n", false); err == nil {
		t.Fatal("path traversal stack name should fail")
	}
	const yaml = "services:\n  web:\n    image: nginx:alpine\n"
	if _, _, err := cm.SaveCompose(ctx, "myapp", yaml, false); err != nil {
		t.Fatal(err)
	}
	if active, draft, err := cm.ReadCompose("myapp"); err != nil || active != "" || draft != yaml {
		t.Fatal("expected draft only", err)
	}
	if _, _, err := cm.SaveCompose(ctx, "myapp", yaml, true); err != nil {
		t.Fatalf("SaveCompose: %v", err)
	}
	got, draft, err := cm.ReadCompose("myapp")
	if err != nil || got != yaml || draft != "" {
		t.Fatalf("ReadCompose: %q err=%v", got, err)
	}
	stacks, err := cm.ListStacks(ctx)
	if err != nil {
		t.Fatalf("ListStacks: %v", err)
	}
	found := false
	for _, st := range stacks {
		if st.Name == "myapp" && st.Managed {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected managed stack 'myapp' in %+v", stacks)
	}
	if err := cm.DeleteStack(ctx, "myapp"); err != nil {
		t.Fatalf("DeleteStack: %v", err)
	}
	if _, _, err := cm.ReadCompose("myapp"); err == nil {
		t.Fatal("deleted stack should not be readable")
	}
}
