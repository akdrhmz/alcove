package vnc

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/akdrhmz/alcove/internal/ws"
)

func TestParseVNCAddr(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"vnc://100.82.115.27", "100.82.115.27:5900", true},
		{"vnc://100.82.115.27:5901", "100.82.115.27:5901", true},
		{"vnc://my-host.local:5905/", "my-host.local:5905", true},
		{"vnc://[::1]", "[::1]:5900", true},
		{"vnc://[::1]:5902", "[::1]:5902", true},
		{"", "", false},
		{"http://127.0.0.1:5900", "", false},
		{"vnc://", "", false},
		{"vnc://host:0", "", false},
		{"vnc://host:70000", "", false},
		{"vnc://host:abc", "", false},
		{"vnc://user:pass@host:5900", "", false},
		{"vnc://host:5900/path", "", false},
		{"vnc://host:5900?x=1", "", false},
	}
	for _, tc := range cases {
		got, err := ParseVNCAddr(tc.in)
		if tc.ok && (err != nil || got != tc.want) {
			t.Errorf("ParseVNCAddr(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
		if !tc.ok && err == nil {
			t.Errorf("ParseVNCAddr(%q) succeeded with %q, want error", tc.in, got)
		}
	}
}

func writeMaskedClientFrame(w io.Writer, fin bool, opcode byte, payload []byte) error {
	var hdr [14]byte
	if fin {
		hdr[0] = 0x80 | (opcode & 0x0F)
	} else {
		hdr[0] = opcode & 0x0F
	}
	n := len(payload)
	idx := 2
	switch {
	case n < 126:
		hdr[1] = 0x80 | byte(n)
	case n <= 65535:
		hdr[1] = 0x80 | 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		idx = 4
	default:
		hdr[1] = 0x80 | 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		idx = 10
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	copy(hdr[idx:idx+4], mask[:])
	idx += 4
	if _, err := w.Write(hdr[:idx]); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	_, err := w.Write(masked)
	return err
}

func TestServeProxyHandshakeAndRoundTrip(t *testing.T) {
	// Fake VNC server: sends RFB greeting then echoes all incoming bytes.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, aerr := ln.Accept()
		if aerr != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("RFB 003.008\n"))
		_, _ = io.Copy(conn, conn)
	}()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeProxy(w, r, ln.Addr().String())
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	wsKey := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	req := "GET /api/vnc/ws HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + wsKey + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Protocol: binary\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: "GET"})
	if err != nil {
		t.Fatalf("ReadResponse: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("expected 101, got %d", resp.StatusCode)
	}
	sum := sha1.Sum([]byte(wsKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	wantAccept := base64.StdEncoding.EncodeToString(sum[:])
	if got := resp.Header.Get("Sec-WebSocket-Accept"); got != wantAccept {
		t.Fatalf("Sec-WebSocket-Accept = %q, want %q", got, wantAccept)
	}
	if got := resp.Header.Get("Sec-WebSocket-Protocol"); got != "binary" {
		t.Fatalf("Sec-WebSocket-Protocol = %q, want binary", got)
	}

	// 1. Read RFB greeting
	_, op, greeting, err := ws.ReadFrame(br, maxWSFrameBytes, false)
	if err != nil || op != 0x2 || string(greeting) != "RFB 003.008\n" {
		t.Fatalf("greeting = (op=%d, %q, err=%v), want RFB 003.008\\n", op, greeting, err)
	}

	// 2. Fragmented binary frame echo
	if err := writeMaskedClientFrame(conn, false, 0x2, []byte("hello ")); err != nil {
		t.Fatal(err)
	}
	if err := writeMaskedClientFrame(conn, true, 0x0, []byte("vnc-world")); err != nil {
		t.Fatal(err)
	}
	gotFrag := make([]byte, 0, 15)
	for len(gotFrag) < 15 {
		_, op, chunk, err := ws.ReadFrame(br, maxWSFrameBytes, false)
		if err != nil || op != 0x2 {
			t.Fatalf("frag read: op=%d err=%v", op, err)
		}
		gotFrag = append(gotFrag, chunk...)
	}
	if string(gotFrag) != "hello vnc-world" {
		t.Fatalf("frag echo = %q, want %q", gotFrag, "hello vnc-world")
	}

	// 3. Ping -> Pong
	if err := writeMaskedClientFrame(conn, true, 0x9, []byte("ping1")); err != nil {
		t.Fatal(err)
	}
	_, op, pong, err := ws.ReadFrame(br, maxWSFrameBytes, false)
	if err != nil || op != 0xA || string(pong) != "ping1" {
		t.Fatalf("pong = (op=%d, %q, err=%v), want (10, ping1)", op, pong, err)
	}

	// 4. Extended 16-bit/64-bit length binary frame (> 64 KiB crosses TCP 32 KiB chunks)
	large := bytes.Repeat([]byte{0x42, 0x7E, 0x11, 0x99}, 20000) // 80,000 bytes
	if err := writeMaskedClientFrame(conn, true, 0x2, large); err != nil {
		t.Fatal(err)
	}
	gotLarge := make([]byte, 0, len(large))
	for len(gotLarge) < len(large) {
		_, op, chunk, err := ws.ReadFrame(br, maxWSFrameBytes, false)
		if err != nil || op != 0x2 {
			t.Fatalf("large read: op=%d err=%v (got %d/%d)", op, err, len(gotLarge), len(large))
		}
		gotLarge = append(gotLarge, chunk...)
	}
	if !bytes.Equal(gotLarge, large) {
		t.Fatalf("large echo mismatch (len=%d)", len(gotLarge))
	}

	// 5. Close cleanly
	if err := writeMaskedClientFrame(conn, true, 0x8, nil); err != nil {
		t.Fatal(err)
	}
}

func TestServeProxyDialFailureReturns502(t *testing.T) {
	// Grab an unused port by listening then closing immediately.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.Addr().String()
	_ = ln.Close()

	req := httptest.NewRequest("GET", "/api/vnc/ws", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	rec := httptest.NewRecorder()
	ServeProxy(rec, req, closedAddr)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on dial failure, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), closedAddr) || strings.Contains(rec.Body.String(), "connection refused") {
		t.Fatalf("502 error leaked internal dial details: %q", rec.Body.String())
	}
}

func TestServeProxyBlocksLinkLocalAndNonRFB(t *testing.T) {
	// 1. Link-local / cloud metadata IP must be blocked with 403.
	req := httptest.NewRequest("GET", "/api/vnc/ws", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	rec := httptest.NewRecorder()
	ServeProxy(rec, req, "169.254.169.254:5900")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for link-local IP, got %d", rec.Code)
	}

	// 2. Non-RFB server (e.g. SSH banner) must be rejected with 502 before WS upgrade.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write([]byte("SSH-2.0-OpenSSH_9.0\r\n"))
	}()
	rec2 := httptest.NewRecorder()
	ServeProxy(rec2, req, ln.Addr().String())
	if rec2.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for non-RFB banner, got %d", rec2.Code)
	}
}

func TestServeProxyClosesWhenSessionRevoked(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write([]byte("RFB 003.008\n"))
		_, _ = io.Copy(io.Discard, c)
	}()

	var valid atomic.Bool
	valid.Store(true)
	handlerDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		ServeProxy(w, r, ln.Addr().String(), valid.Load)
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	wsKey := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	req := "GET /api/vnc/ws HTTP/1.1\r\nHost: " + addr + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: " + wsKey + "\r\nSec-WebSocket-Version: 13\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: "GET"})
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake: %v %v", resp, err)
	}
	_, _, greeting, err := ws.ReadFrame(br, maxWSFrameBytes, false)
	if err != nil || string(greeting) != "RFB 003.008\n" {
		t.Fatalf("greeting: %q %v", greeting, err)
	}

	// Revoke session and verify ServeProxy tears down within ~2s.
	valid.Store(false)
	select {
	case <-handlerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("ServeProxy did not terminate after validFn returned false")
	}
}

func TestWriteWSFrame64BitHeader(t *testing.T) {
	payload := bytes.Repeat([]byte("A"), 70000)
	var buf bytes.Buffer
	if err := ws.WriteFrame(&buf, 0x2, payload); err != nil {
		t.Fatalf("writeWSFrame: %v", err)
	}
	raw := buf.Bytes()
	if raw[1] != 127 {
		t.Fatalf("expected 64-bit length marker 127, got %d", raw[1])
	}
	fin, op, got, err := ws.ReadFrame(bytes.NewReader(raw), maxWSFrameBytes, false)
	if err != nil || !fin || op != 0x2 || !bytes.Equal(got, payload) {
		t.Fatalf("readWSFrame 64-bit mismatch: fin=%v op=%d len=%d err=%v", fin, op, len(got), err)
	}
}

func TestDetectLocalVNCNoPanic(t *testing.T) {
	eps := DetectLocalVNC()
	for _, ep := range eps {
		if !ep.Auto || ep.Protocol != "vnc" || !strings.HasPrefix(ep.URL, "vnc://127.0.0.1:") {
			t.Fatalf("unexpected local endpoint: %+v", ep)
		}
	}
}

func TestVNCReadTimeoutMargin(t *testing.T) {
	if wsReadTimeout <= 60*time.Second {
		t.Fatalf("wsReadTimeout=%v should exceed 60s background-tab/proxy margin", wsReadTimeout)
	}
}
