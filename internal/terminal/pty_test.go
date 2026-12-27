package terminal

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/akdrhmz/alcove/internal/ws"
)

func TestPTYWebSocketLifecycle(t *testing.T) {
	runner := NewRunner(true, t.TempDir())
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		runner.ServeWS(w, r)
	}))
	defer server.Close()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	fmt.Fprintf(conn, "GET /?target=host HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", server.Listener.Addr())
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("PTY handshake: %v %v", resp, err)
	}
	send := func(op byte, payload string) {
		t.Helper()
		if len(payload) > 125 {
			t.Fatal("test frame too long")
		}
		mask := []byte{1, 2, 3, 4}
		frame := append([]byte{0x80 | op, byte(len(payload)) | 0x80}, mask...)
		for i, b := range []byte(payload) {
			frame = append(frame, b^mask[i%4])
		}
		if _, err := conn.Write(frame); err != nil {
			t.Fatal(err)
		}
	}
	send(1, `{"type":"resize","cols":123,"rows":42}`)
	send(1, "{\"type\":\"input\",\"data\":\"printf '%s%s\\\\n' hc- ok; stty size; printf 'hc-pid:%s\\\\n' \\\"$$\\\"\\n\"}")
	var output strings.Builder
	var pid int
	for {
		_, op, data, err := ws.ReadFrame(reader, 64<<10, false)
		if err != nil {
			t.Fatalf("output: %v (%q)", err, output.String())
		}
		if op != 2 {
			continue
		}
		output.Write(data)
		for _, line := range strings.Split(strings.ReplaceAll(output.String(), "\r", ""), "\n") {
			if strings.HasPrefix(line, "hc-pid:") {
				pid, _ = strconv.Atoi(strings.TrimPrefix(line, "hc-pid:"))
			}
		}
		if pid > 0 && strings.Contains(output.String(), "hc-ok") && strings.Contains(output.String(), "42 123") {
			break
		}
	}
	send(8, "")
	conn.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("PTY handler survived close")
	}
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Fatalf("PTY shell %d still exists: %v", pid, err)
	}
}
