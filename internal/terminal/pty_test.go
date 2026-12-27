package terminal

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/akdrhmz/alcove/internal/ws"
)

type ptyTestConn struct {
	conn net.Conn
	br   *bufio.Reader
	bw   *bufio.Writer
}

func dialPTYConn(t *testing.T, addr string) *ptyTestConn {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	return &ptyTestConn{conn: conn, br: bufio.NewReader(conn), bw: bufio.NewWriter(conn)}
}

func (c *ptyTestConn) upgrade(t *testing.T, query string) {
	t.Helper()
	fmt.Fprintf(c.conn, "GET /?%s HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", query, c.conn.RemoteAddr())
	resp, err := http.ReadResponse(c.br, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("PTY handshake: %v %v", resp, err)
	}
}

func (c *ptyTestConn) send(t *testing.T, payload string) {
	t.Helper()
	if err := writeMaskedClientFrame(c.bw, 0x1, []byte(payload)); err != nil {
		t.Fatal(err)
	}
}

func (c *ptyTestConn) closeFrame() {
	_ = writeMaskedClientFrame(c.bw, 0x8, nil)
	_ = c.conn.Close()
}

// readSessionID reads frames until the control frame announcing the session id.
func (c *ptyTestConn) readSessionID(t *testing.T) (id string, resumed bool) {
	t.Helper()
	for i := 0; i < 50; i++ {
		_, op, data, err := ws.ReadFrame(c.br, 64<<10, false)
		if err != nil {
			t.Fatalf("session frame: %v", err)
		}
		if op != 0x1 {
			continue
		}
		var msg struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			Resumed bool   `json:"resumed"`
		}
		if json.Unmarshal(data, &msg) == nil && msg.Type == "session" {
			return msg.ID, msg.Resumed
		}
	}
	t.Fatal("session control frame not received")
	return "", false
}

// waitOutput collects binary output until it contains want.
func (c *ptyTestConn) waitOutput(t *testing.T, want string, initial string) string {
	t.Helper()
	out := strings.Builder{}
	out.WriteString(initial)
	for i := 0; i < 500; i++ {
		_, op, data, err := ws.ReadFrame(c.br, 64<<10, false)
		if err != nil {
			t.Fatalf("output: %v (%q)", err, out.String())
		}
		if op == 0x2 {
			out.Write(data)
			if strings.Contains(out.String(), want) {
				return out.String()
			}
		}
	}
	t.Fatalf("output did not contain %q: %q", want, out.String())
	return ""
}

func ptyPid(t *testing.T, out, marker string) int {
	t.Helper()
	re := regexp.MustCompile(regexp.QuoteMeta(marker) + `(\d+)`)
	m := re.FindStringSubmatch(strings.ReplaceAll(out, "\r", ""))
	if len(m) == 2 {
		if pid, err := strconv.Atoi(m[1]); err == nil && pid > 0 {
			return pid
		}
	}
	t.Fatalf("pid marker %q not found in %q", marker, out)
	return 0
}

func TestPTYSessionSurvivesDisconnectAndResumes(t *testing.T) {
	runner := NewRunner(true, t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runner.ServeWS(w, r)
	}))
	defer server.Close()
	addr := server.Listener.Addr().String()

	c1 := dialPTYConn(t, addr)
	defer c1.conn.Close()
	c1.upgrade(t, "target=host")
	id1, resumed := c1.readSessionID(t)
	if !validSessionIDForTest(id1) || resumed {
		t.Fatalf("first session id=%q resumed=%v", id1, resumed)
	}
	c1.send(t, `{"type":"input","data":"printf '%s%s:%s\\n' hc -ok \"$$\"\n"}`)
	out1 := c1.waitOutput(t, "hc-ok:", "")
	pid := ptyPid(t, out1, "hc-ok:")

	// Bağlantı düşer (ekran kapanması / ağ kopması) — kabuk yaşamaya devam etmeli.
	c1.closeFrame()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runner.sessMu.Lock()
		_, alive := runner.ptySessions[id1]
		runner.sessMu.Unlock()
		if alive {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("shell %d died with the socket: %v", pid, err)
	}

	// Yeniden bağlan: aynı oturum + geçmiş çıktı geri gelmeli.
	c2 := dialPTYConn(t, addr)
	defer c2.conn.Close()
	c2.upgrade(t, "target=host&session="+id1)
	id2, resumed := c2.readSessionID(t)
	if id2 != id1 || !resumed {
		t.Fatalf("resume id=%q resumed=%v, want %q", id2, resumed, id1)
	}
	replay := c2.waitOutput(t, "hc-ok:", "")
	if !strings.Contains(replay, "hc-ok:") {
		t.Fatalf("replay missing previous output: %q", replay)
	}
	c2.send(t, `{"type":"input","data":"printf '%s%s:%s\\n' hc -pid \"$$\"\n"}`)
	out2 := c2.waitOutput(t, "hc-pid:", "")
	if got := ptyPid(t, out2, "hc-pid:"); got != pid {
		t.Fatalf("reattached shell pid=%d, want %d", got, pid)
	}

	// Kabuktan çıkınca oturum kapanır ve süreç ölür.
	c2.send(t, `{"type":"input","data":"exit\n"}`)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Fatalf("shell %d still alive after exit: %v", pid, err)
	}
	runner.sessMu.Lock()
	_, stillThere := runner.ptySessions[id1]
	runner.sessMu.Unlock()
	if stillThere {
		t.Fatalf("session %s kept after shell exit", id1)
	}
}

func TestPTYSessionOwnerAndIdleCleanup(t *testing.T) {
	runner := NewRunner(true, t.TempDir())
	runner.ptyIdleTTL = 150 * time.Millisecond
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runner.ServeWSWithAuth(w, r, WSAuth{Owner: r.URL.Query().Get("owner")})
	}))
	defer server.Close()
	addr := server.Listener.Addr().String()

	c1 := dialPTYConn(t, addr)
	defer c1.conn.Close()
	c1.upgrade(t, "target=host&owner=alice")
	id1, _ := c1.readSessionID(t)
	c1.send(t, `{"type":"input","data":"printf '%s%s:%s\\n' hc -x \"$$\"\n"}`)
	pid := ptyPid(t, c1.waitOutput(t, "hc-x:", ""), "hc-x:")

	// Sahibi eşleşen reconnect olur; farklı sahip yeni oturum alır.
	c2 := dialPTYConn(t, addr)
	defer c2.conn.Close()
	c2.upgrade(t, "target=host&owner=alice&session="+id1)
	if id, resumed := c2.readSessionID(t); id != id1 || !resumed {
		t.Fatalf("owner resume failed: id=%q resumed=%v", id, resumed)
	}
	c2.closeFrame()

	// Farklı sahiplik anahtarı aynı oturum kimliğiyle bağlanamaz: yeni kabuk açılır.
	c3 := dialPTYConn(t, addr)
	defer c3.conn.Close()
	c3.upgrade(t, "target=host&owner=bob&session="+id1)
	if id, resumed := c3.readSessionID(t); id == id1 || resumed {
		t.Fatalf("foreign owner hijacked session: id=%q resumed=%v", id, resumed)
	}
	c3.closeFrame()

	// Kimse bağlı değilken ömrü dolan oturum kapatılır.
	c1.closeFrame()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Fatalf("idle session shell %d not reaped: %v", pid, err)
	}
}

func validSessionIDForTest(id string) bool { return ptySessionIDRe.MatchString(id) }
