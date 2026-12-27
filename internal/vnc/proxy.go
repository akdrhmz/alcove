package vnc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/akdrhmz/alcove/internal/netguard"
	"github.com/akdrhmz/alcove/internal/ws"
)

const (
	maxWSFrameBytes  = 16 << 20 // 16 MiB safety cap for incoming frames
	tcpCopyBufBytes  = 32 << 10 // 32 KiB TCP -> WS chunk size
	dialTimeout      = 5 * time.Second
	rfbBannerTimeout = 5 * time.Second
	rfbBannerLen     = 12
	detectTimeout    = 150 * time.Millisecond
	wsWriteTimeout   = 10 * time.Second
	wsReadTimeout    = 90 * time.Second
	maxVNCSessions   = 8
)

var (
	vncSem           = make(chan struct{}, maxVNCSessions)
	errBlockedTarget = errors.New("bağlantı-yerel (link-local) IP adresi engellendi")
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

func dialVNC(ctx context.Context, tcpAddr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(tcpAddr)
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	if parsed := net.ParseIP(host); parsed != nil {
		ips = []net.IP{parsed}
	} else {
		addrs, lerr := net.DefaultResolver.LookupIPAddr(ctx, host)
		if lerr != nil {
			return nil, lerr
		}
		if len(addrs) == 0 {
			return nil, errors.New("alan adı çözümlenemedi")
		}
		ips = make([]net.IP, 0, len(addrs))
		for _, a := range addrs {
			if a.Zone != "" {
				return nil, errBlockedTarget
			}
			ips = append(ips, a.IP)
		}
	}
	for _, ip := range ips {
		if netguard.IsLinkLocalIP(ip) {
			return nil, errBlockedTarget
		}
	}
	dialer := net.Dialer{Timeout: dialTimeout}
	var lastErr error
	for _, ip := range ips {
		conn, derr := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	if lastErr == nil {
		lastErr = errors.New("bağlantı kurulamadı")
	}
	return nil, lastErr
}

// ServeProxy upgrades the HTTP request to an RFC 6455 WebSocket (negotiating
// the "binary" subprotocol when requested by noVNC) and bridges frames
// bidirectionally to the target VNC TCP endpoint.
// validFn (optional) is re-checked while the session lives; when it returns
// false (session locked, logged out, revoked, expired), the proxy closes immediately.
func ServeProxy(w http.ResponseWriter, r *http.Request, tcpAddr string, validFn ...func() bool) {
	var valid func() bool
	if len(validFn) > 0 {
		valid = validFn[0]
	}
	if valid != nil && !valid() {
		http.Error(w, "oturum süresi dolmuş", http.StatusUnauthorized)
		return
	}
	wsKey := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if wsKey == "" || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "WebSocket yükseltmesi gerekli", http.StatusUpgradeRequired)
		return
	}

	select {
	case vncSem <- struct{}{}:
		defer func() { <-vncSem }()
	default:
		http.Error(w, "çok fazla eşzamanlı VNC oturumu", http.StatusTooManyRequests)
		return
	}

	// Dial TCP before hijacking so connection failures return a clean HTTP status.
	dialCtx, dialCancel := context.WithTimeout(r.Context(), dialTimeout)
	tcpConn, err := dialVNC(dialCtx, tcpAddr)
	dialCancel()
	if err != nil {
		if errors.Is(err, errBlockedTarget) {
			http.Error(w, "hedef IP adresi engellendi", http.StatusForbidden)
			return
		}
		http.Error(w, "VNC sunucusuna bağlanılamadı", http.StatusBadGateway)
		return
	}

	// Verify the target actually speaks RFB before upgrading or bridging any client frames.
	var banner [rfbBannerLen]byte
	_ = tcpConn.SetReadDeadline(time.Now().Add(rfbBannerTimeout))
	if _, err := io.ReadFull(tcpConn, banner[:]); err != nil || !bytes.HasPrefix(banner[:], []byte("RFB ")) {
		_ = tcpConn.Close()
		http.Error(w, "hedef geçerli bir VNC (RFB) sunucusu değil", http.StatusBadGateway)
		return
	}
	_ = tcpConn.SetReadDeadline(time.Time{})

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
		_ = wsConn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
		return ws.WriteFrame(wsConn, opcode, payload)
	}

	// Forward the verified 12-byte RFB server banner to the client before bridging.
	if err := sendFrame(0x2, banner[:]); err != nil {
		return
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
					closeBoth()
					return
				}
			}
		}
	}()

	// Re-check session validity every second while the VNC session is open.
	if valid != nil {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-keepaliveDone:
					return
				case <-ticker.C:
					if !valid() {
						_ = sendFrame(0x8, nil)
						closeBoth()
						return
					}
				}
			}
		}()
	}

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
			_ = wsConn.SetReadDeadline(time.Now().Add(wsReadTimeout))
			fin, op, payload, rerr := ws.ReadFrame(brw.Reader, maxWSFrameBytes, true)
			if rerr != nil {
				return
			}
			if valid != nil && !valid() {
				_ = sendFrame(0x8, nil)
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
