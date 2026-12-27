package terminal

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	// Whitespace / control characters in SSH params are rejected
	for _, bad := range []string{"", "-host", "host name", "user\nname", "host\t1", "bad\x00host"} {
		if validSSHParam(bad) {
			t.Errorf("validSSHParam(%q) = true, want false", bad)
		}
	}
	if !validSSHParam("server-1.local") || !validSSHParam("root") {
		t.Error("validSSHParam rejected valid host/user")
	}
}

func TestLimitedBufferConcurrent(t *testing.T) {
	var b limitedBuffer
	b.max = 64
	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() {
			for j := 0; j < 20; j++ {
				_, _ = b.Write([]byte("12345678"))
				_ = b.String()
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
	if !strings.Contains(b.String(), "kısaltıldı") {
		t.Fatalf("expected truncation marker, got %q", b.String())
	}
}

func writeMaskedClientFrame(w *bufio.Writer, opcode byte, payload []byte) error {
	mask := [4]byte{0x12, 0x34, 0x56, 0x78}
	var hdr [6]byte
	hdr[0] = 0x80 | (opcode & 0x0F)
	hdr[1] = 0x80 | byte(len(payload))
	copy(hdr[2:6], mask[:])
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	masked := make([]byte, len(payload))
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := w.Write(masked); err != nil {
		return err
	}
	return w.Flush()
}

func TestPTYKeepalivePingControlMessage(t *testing.T) {
	if ptyReadTimeout <= 60*time.Second || ptyReadTimeout < 4*ptyPingInterval {
		t.Fatalf("ptyReadTimeout=%v too tight for ptyPingInterval=%v and background tab throttling", ptyReadTimeout, ptyPingInterval)
	}
	if ptmx, pts, err := openPTY(80, 24); err != nil {
		t.Skipf("PTY unavailable: %v", err)
	} else {
		_ = pts.Close()
		_ = ptmx.Close()
	}

	r := NewRunner(true, t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.ServeWS(w, req)
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	reqStr := "GET /api/terminal/ws?target=host&cols=80&rows=24 HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if _, err := conn.Write([]byte(reqStr)); err != nil {
		t.Fatalf("write upgrade: %v", err)
	}
	br := bufio.NewReader(conn)
	bw := bufio.NewWriter(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("expected 101 upgrade, got %q err=%v", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read header: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}

	// Send application-level keepalive ping, then an actual command + exit.
	if err := writeMaskedClientFrame(bw, 0x1, []byte(`{"type":"ping"}`)); err != nil {
		t.Fatalf("send ping: %v", err)
	}
	if err := writeMaskedClientFrame(bw, 0x1, []byte(`{"type":"input","data":"echo keepalive-ok\nexit\n"}`)); err != nil {
		t.Fatalf("send input: %v", err)
	}

	var out bytes.Buffer
	for {
		_, op, payload, err := ws.ReadFrame(br, 64<<10, false)
		if err != nil {
			break
		}
		if op == 0x2 || op == 0x1 {
			out.Write(payload)
			if strings.Contains(out.String(), "keepalive-ok") {
				break
			}
		}
		if op == 0x8 {
			break
		}
	}
	got := out.String()
	if !strings.Contains(got, "keepalive-ok") {
		t.Fatalf("expected keepalive-ok output after ping frame, got %q", got)
	}
	if strings.Contains(got, `"type":"ping"`) {
		t.Fatalf("keepalive ping leaked into PTY stdin: %q", got)
	}
}
