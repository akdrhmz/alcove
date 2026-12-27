package terminal

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akdrhmz/alcove/internal/ws"
)

func TestWSFrameRoundTripAndPTY(t *testing.T) {
	var buf bytes.Buffer
	want := []byte("merhaba dünya ğüşiöç")
	if err := ws.WriteFrame(&buf, 0x2, want); err != nil {
		t.Fatalf("writeWSFrame: %v", err)
	}
	_, op, got, err := ws.ReadFrame(&buf, 64<<10, false)
	if err != nil || op != 0x2 || !bytes.Equal(got, want) {
		t.Fatalf("readWSFrame: op=%d got=%q err=%v", op, got, err)
	}

	ptmx, pts, err := openPTY(80, 24)
	if err != nil {
		t.Skipf("PTY unavailable in this environment: %v", err)
	}
	_ = pts.Close()
	_ = ptmx.Close()
}

func TestRunnerHostExecAndCwdTracking(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	r := NewRunner(true, dir)
	res, err := r.Run(context.Background(), ExecRequest{Target: "host", Cwd: dir, Command: "echo alcove-ok"})
	if err != nil || res.ExitCode != 0 || !strings.Contains(res.Output, "alcove-ok") {
		t.Fatalf("unexpected echo result: %+v err=%v", res, err)
	}

	// Track cd into sub
	res2, err := r.Run(context.Background(), ExecRequest{Target: "host", Cwd: dir, Command: "cd sub"})
	if err != nil || res2.ExitCode != 0 || res2.Cwd != sub {
		t.Fatalf("cd failed: %+v err=%v", res2, err)
	}

	// Disabled terminal refuses execution
	off := NewRunner(false, dir)
	if _, err := off.Run(context.Background(), ExecRequest{Target: "host", Command: "pwd"}); err == nil {
		t.Fatal("disabled runner must return error")
	}

	// Invalid container reference rejected
	if _, err := r.Run(context.Background(), ExecRequest{Target: "../evil;rm", Command: "ls"}); err == nil {
		t.Fatal("invalid container ref must be rejected")
	}
}

func TestBuildPTYEnv(t *testing.T) {
	env := buildPTYEnv([]string{"PATH=/usr/bin", "TERM=dumb", "COLORTERM=none"})
	has := func(want string) bool {
		for _, e := range env {
			if e == want {
				return true
			}
		}
		return false
	}
	if !has("TERM=xterm-256color") || !has("COLORTERM=truecolor") || !has("LANG=C.UTF-8") {
		t.Fatalf("missing expected PTY env entries: %v", env)
	}
	if has("TERM=dumb") || has("COLORTERM=none") {
		t.Fatalf("old TERM/COLORTERM should be replaced: %v", env)
	}
	env2 := buildPTYEnv([]string{"LANG=tr_TR.UTF-8"})
	foundLang := 0
	for _, e := range env2 {
		if strings.HasPrefix(e, "LANG=") {
			foundLang++
			if e != "LANG=tr_TR.UTF-8" {
				t.Fatalf("existing LANG must be preserved, got %q", e)
			}
		}
	}
	if foundLang != 1 {
		t.Fatalf("expected single LANG entry, got %v", env2)
	}
}

func TestSSHResolverValidation(t *testing.T) {
	r := NewRunner(true, t.TempDir())
	r.SetSSHResolver(func(id string) (string, int, string, bool) {
		if id == "badopt" {
			return "-oProxyCommand=id", 22, "root", true
		}
		return "", 0, "", false
	})

	// Unknown SSH profile returns 404
	rec := httptest.NewRecorder()
	r.ServeWS(rec, httptest.NewRequest("GET", "/api/terminal/ws?target=ssh:missing", nil), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing ssh profile, got %d", rec.Code)
	}

	// Empty SSH ID returns 400
	rec = httptest.NewRecorder()
	r.ServeWS(rec, httptest.NewRequest("GET", "/api/terminal/ws?target=ssh:", nil), nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty ssh id, got %d", rec.Code)
	}

	// Option-injected host from resolver is rejected with 400
	rec = httptest.NewRecorder()
	r.ServeWS(rec, httptest.NewRequest("GET", "/api/terminal/ws?target=ssh:badopt", nil), nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsafe ssh host, got %d", rec.Code)
	}
}
