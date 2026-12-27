package docker

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureComposeDirWritableMessage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "stack")
	if err := os.Mkdir(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	err := ensureComposeDirWritable(dir)
	if err == nil {
		t.Fatal("read-only directory accepted")
	}
	for _, part := range []string{"yazma izni yok", "Çözüm:", "sudo chown -R", dir} {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("error %q lacks %q", err, part)
		}
	}
}

func TestRewriteComposeImagesKeepsUserCompose(t *testing.T) {
	old := "services:\n  app:\n    image: ghcr.io/getumbrel/murmur:0.23\n    ports:\n      - \"64738:64738\"\n"
	latest := "services:\n  app:\n    image: ghcr.io/getumbrel/murmur:v0.24.0@sha256:abc\n"
	out, n := rewriteComposeImages(old, latest)
	if n != 1 || !strings.Contains(out, "image: ghcr.io/getumbrel/murmur:v0.24.0@sha256:abc") || !strings.Contains(out, "64738:64738") {
		t.Fatalf("unexpected rewrite n=%d out=%q", n, out)
	}
}

func setupUpgradeTest(t *testing.T) (*ComposeManager, string, string) {
	t.Helper()
	base := t.TempDir()
	socket := filepath.Join(base, "test.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/info" {
			_ = json.NewEncoder(w).Encode(map[string]string{"ID": "A"})
			return
		}
		_ = json.NewEncoder(w).Encode([]any{})
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { _ = srv.Close() })

	bin := filepath.Join(base, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
if [ "$1" = "compose" ] && [ "$2" = "version" ]; then exit 0; fi
case "$*" in
  *" pull") [ "$FAIL_PULL" = "1" ] && { echo "pull failed" >&2; exit 7; } ;;
  *" up -d --remove-orphans") [ "$FAIL_UP" = "1" ] && { echo "up failed" >&2; exit 8; } ;;
esac
echo ok
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("FAIL_PULL", "")
	t.Setenv("FAIL_UP", "")

	stacksDir := filepath.Join(base, "stacks")
	dir := filepath.Join(stacksDir, "album")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := "services:\n  web:\n    image: ghcr.io/example/app:v1\n"
	p := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(p, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := receipt{
		Origin:   Origin{TemplateVersion: "v1", Source: "curated", AppID: "app"},
		ID:       "test-install",
		Engine:   "engine:A",
		Project:  "album",
		Revision: revision([]byte(old)),
	}
	if err := writeReceipt(filepath.Join(dir, installFile), rec); err != nil {
		t.Fatal(err)
	}
	return NewComposeManager(stacksDir, NewClient(socket, false)), dir, p
}

func TestUpgradeRollback(t *testing.T) {
	for _, tc := range []struct{ name, env string }{{"pull", "FAIL_PULL"}, {"up", "FAIL_UP"}} {
		t.Run(tc.name, func(t *testing.T) {
			cm, dir, p := setupUpgradeTest(t)
			t.Setenv(tc.env, "1")
			old, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			before, ok := readReceipt(filepath.Join(dir, installFile), "album")
			if !ok {
				t.Fatal("initial receipt missing")
			}
			template := "services:\n  web:\n    image: ghcr.io/example/app:v2\n"
			if _, err := cm.UpgradeStackImages(t.Context(), "album", template, "v2"); err == nil {
				t.Fatal("expected upgrade failure")
			}
			after, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(old) {
				t.Fatalf("compose was not rolled back: %q", after)
			}
			got, ok := readReceipt(filepath.Join(dir, installFile), "album")
			if !ok {
				t.Fatal("receipt missing after rollback")
			}
			if got.Origin.TemplateVersion != before.Origin.TemplateVersion || got.Revision != before.Revision {
				t.Fatalf("receipt not rolled back: got %+v before %+v", got, before)
			}
		})
	}
}

func TestUpgradeStackImagesUpdatesReceiptOnSuccess(t *testing.T) {
	cm, dir, p := setupUpgradeTest(t)
	template := "services:\n  web:\n    image: ghcr.io/example/app:v2\n"
	if _, err := cm.UpgradeStackImages(t.Context(), "album", template, "v2"); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updated), "ghcr.io/example/app:v2") {
		t.Fatalf("compose not updated: %q", updated)
	}
	got, ok := readReceipt(filepath.Join(dir, installFile), "album")
	if !ok {
		t.Fatal("receipt missing")
	}
	if got.Origin.TemplateVersion != "v2" || got.Revision != revision(updated) {
		t.Fatalf("receipt not updated: %+v", got)
	}
}
