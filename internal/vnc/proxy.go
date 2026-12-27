package vnc

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/akdrhmz/alcove/internal/ws"
)

const (
	maxWSFrameBytes = 16 << 20 // 16 MiB safety cap for incoming frames
	tcpCopyBufBytes = 32 << 10 // 32 KiB TCP -> WS chunk size
	dialTimeout     = 5 * time.Second
	detectTimeout   = 150 * time.Millisecond
)

// LocalEndpoint describes an auto-detected local VNC server on loopback.
type LocalEndpoint struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Protocol string `json:"protocol"`
	Auto     bool   `json:"auto"`
}

// ParseVNCAddr parses a vnc:// URL into a validated host:port address suitable for net.Dial.
// IPv6 literals are preserved via net.JoinHostPort. Default port is 5900.
func ParseVNCAddr(rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", errors.New("VNC adresi boş olamaz")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", errors.New("geçersiz VNC adresi")
	}
	if !strings.EqualFold(u.Scheme, "vnc") {
		return "", errors.New("VNC adresi vnc:// ile başlamalı")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("VNC adresi yalnızca host veya host:port içermeli")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\") {
		return "", errors.New("geçersiz VNC sunucu adı")
	}
	port := 5900
	if rawPort := u.Port(); rawPort != "" {
		p, perr := strconv.Atoi(rawPort)
		if perr != nil || p < 1 || p > 65535 {
			return "", errors.New("VNC portu 1–65535 arasında olmalı")
		}
		port = p
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// DetectLocalVNC probes 127.0.0.1:5900 and 127.0.0.1:5901 with a fast timeout.
func DetectLocalVNC() []LocalEndpoint {
	ports := []int{5900, 5901}
	found := make([]bool, len(ports))
	var wg sync.WaitGroup
	for i, p := range ports {
		wg.Add(1)
		go func(idx, port int) {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), detectTimeout)
			if err == nil {
				_ = conn.Close()
				found[idx] = true
			}
		}(i, p)
	}
	wg.Wait()

	out := make([]LocalEndpoint, 0, len(ports))
	for i, ok := range found {
		if !ok {
			continue
		}
		p := ports[i]
		out = append(out, LocalEndpoint{
			ID:       fmt.Sprintf("local-%d", p),
			Name:     fmt.Sprintf("Bu Bilgisayar (Yerel Masaüstü :%d)", p),
			URL:      fmt.Sprintf("vnc://127.0.0.1:%d", p),
			Protocol: "vnc",
			Auto:     true,
		})
	}
	return out
}

// ServeProxy upgrades the HTTP request to an RFC 6455 WebSocket (negotiating
// the "binary" subprotocol when requested by noVNC) and bridges frames
// bidirectionally to the target VNC TCP endpoint.
func ServeProxy(w http.ResponseWriter, r *http.Request, tcpAddr string) {
	wsKey := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if wsKey == "" || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "WebSocket yükseltmesi gerekli", http.StatusUpgradeRequired)
		return
	}

	// Dial TCP before hijacking so connection failures return a clean HTTP status.
	tcpConn, err := net.DialTimeout("tcp", tcpAddr, dialTimeout)
	if err != nil {
		http.Error(w, fmt.Sprintf("VNC sunucusuna bağlanılamadı (%s): %v", tcpAddr, err), http.StatusBadGateway)
		return
	}

	subproto := ""
	if wantsBinarySubprotocol(r.Header.Values("Sec-WebSocket-Protocol")) {
		subproto = "binary"
	}

	wsConn, brw, err := ws.Hijack(w, wsKey, subproto)
	if err != nil {
		_ = tcpConn.Close()
		return
	}

	var closeOnce sync.Once
	closeBoth := func() {
		closeOnce.Do(func() {
			_ = tcpConn.Close()
			_ = wsConn.Close()
		})
	}
	defer closeBoth()

	var writeMu sync.Mutex
	sendFrame := func(opcode byte, payload []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return ws.WriteFrame(wsConn, opcode, payload)
	}

	// Keep idle WebSocket sessions alive through reverse proxies (NPM/nginx default
	// proxy_read_timeout is 60s). Browsers answer pings automatically.
	keepaliveDone := make(chan struct{})
	defer close(keepaliveDone)
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-keepaliveDone:
				return
			case <-ticker.C:
				if sendFrame(0x9, []byte("hc-keepalive")) != nil {
					return
				}
			}
		}
	}()

	var wg sync.WaitGroup
	wg.Add(2)

	// TCP -> WebSocket (32 KiB chunks, binary opcode 0x2)
	go func() {
		defer wg.Done()
		defer closeBoth()
		buf := make([]byte, tcpCopyBufBytes)
		for {
			n, rerr := tcpConn.Read(buf)
			if n > 0 {
				if sendFrame(0x2, buf[:n]) != nil {
					return
				}
			}
			if rerr != nil {
				_ = sendFrame(0x8, nil)
				return
			}
		}
	}()

	// WebSocket -> TCP (handles binary + fragmented continuation + ping/pong + close)
	go func() {
		defer wg.Done()
		defer closeBoth()
		var fragmentOpcode byte
		for {
			fin, op, payload, rerr := ws.ReadFrame(brw.Reader, maxWSFrameBytes, true)
			if rerr != nil {
				return
			}
			switch op {
			case 0x8: // close
				_ = sendFrame(0x8, payload)
				return
			case 0x9: // ping
				if sendFrame(0xA, payload) != nil {
					return
				}
			case 0xA: // pong
				continue
			case 0x2: // binary
				if fragmentOpcode != 0 {
					return
				}
				if len(payload) > 0 {
					if _, werr := tcpConn.Write(payload); werr != nil {
						return
					}
				}
				if !fin {
					fragmentOpcode = op
				}
			case 0x0: // continuation
				if fragmentOpcode == 0 {
					return
				}
				if fragmentOpcode == 0x2 {
					if len(payload) > 0 {
						if _, werr := tcpConn.Write(payload); werr != nil {
							return
						}
					}
				}
				if fin {
					fragmentOpcode = 0
				}
			case 0x1: // text (ignored for VNC stream; track fragmentation state)
				if fragmentOpcode != 0 {
					return
				}
				if !fin {
					fragmentOpcode = op
				}
			}
		}
	}()

	wg.Wait()
}

func wantsBinarySubprotocol(headers []string) bool {
	for _, h := range headers {
		for _, tok := range strings.Split(h, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), "binary") {
				return true
			}
		}
	}
	return false
}
