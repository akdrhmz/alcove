package terminal

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/akdrhmz/alcove/internal/ws"
)

const (
	// Linux ioctl constants (x86_64 & arm64 identical)
	ioctlTIOCGPTN   = 0x80045430
	ioctlTIOCSPTLCK = 0x40045431
	ioctlTIOCSWINSZ = 0x5414

	maxPTYSessions     = 16
	ptyWriteTimeout    = 10 * time.Second
	ptyReadTimeout     = 90 * time.Second
	ptyPingInterval    = 20 * time.Second
	ptyScrollbackBytes = 256 << 10
	ptyIdleTTL         = 30 * time.Minute
)

var ptySessionIDRe = regexp.MustCompile(`^[a-f0-9]{32}$`)

func validSSHParam(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	for _, ch := range s {
		if ch <= 0x20 || ch == 0x7f {
			return false
		}
	}
	return true
}

type winsize struct {
	Rows uint16
	Cols uint16
	X    uint16
	Y    uint16
}

// openPTY opens a real Linux pseudo-terminal pair (/dev/ptmx + /dev/pts/<n>) using pure stdlib.
func openPTY(cols, rows uint16) (ptmx *os.File, pts *os.File, err error) {
	ptmx, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("PTY açılamadı: %w", err)
	}
	var unlock int32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); errno != 0 {
		_ = ptmx.Close()
		return nil, nil, fmt.Errorf("PTY kilidi açılamadı: %v", errno)
	}
	var n uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCGPTN, uintptr(unsafe.Pointer(&n))); errno != 0 {
		_ = ptmx.Close()
		return nil, nil, fmt.Errorf("PTY numarası alınamadı: %v", errno)
	}
	ptsPath := fmt.Sprintf("/dev/pts/%d", n)
	pts, err = os.OpenFile(ptsPath, os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = ptmx.Close()
		return nil, nil, fmt.Errorf("PTY slave (%s) açılamadı: %w", ptsPath, err)
	}
	if cols > 0 && rows > 0 {
		setPTYSize(ptmx, cols, rows)
	}
	return ptmx, pts, nil
}

func setPTYSize(ptmx *os.File, cols, rows uint16) {
	if cols < 20 {
		cols = 80
	}
	if rows < 5 {
		rows = 24
	}
	ws := winsize{Rows: rows, Cols: cols}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))
}

func buildPTYEnv(base []string) []string {
	out := make([]string, 0, len(base)+3)
	hasLang := false
	for _, entry := range base {
		switch {
		case strings.HasPrefix(entry, "TERM="), strings.HasPrefix(entry, "COLORTERM="):
			continue
		case strings.HasPrefix(entry, "LANG="):
			if strings.TrimPrefix(entry, "LANG=") != "" {
				hasLang = true
			}
			out = append(out, entry)
		default:
			out = append(out, entry)
		}
	}
	out = append(out, "TERM=xterm-256color", "COLORTERM=truecolor")
	if !hasLang {
		out = append(out, "LANG=C.UTF-8")
	}
	return out
}

// WSAuth links a PTY session to an authenticated browser session so a session
// id alone cannot take over another user's shell, and lock/logout still tears
// the shell down.
type WSAuth struct {
	Owner string
	Valid func() bool
}

type ptyConn struct {
	nc      net.Conn
	writeMu sync.Mutex
}

func (c *ptyConn) send(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := c.nc.SetWriteDeadline(time.Now().Add(ptyWriteTimeout)); err != nil {
		return err
	}
	return ws.WriteFrame(c.nc, opcode, payload)
}

// ptySession is a shell that outlives individual WebSocket connections. A
// detached session keeps its shell running and buffers recent output so a
// reconnecting browser resumes exactly where it left off.
type ptySession struct {
	id        string
	owner     string
	target    string
	ptmx      *os.File
	cmd       *exec.Cmd
	valid     func() bool
	runner    *Runner
	createdAt time.Time
	lastSeen  atomic.Int64
	waited    atomic.Bool
	ended     atomic.Bool

	mu     sync.Mutex
	conn   *ptyConn
	out    []byte
	closed bool
}

func newPTYSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// pushOut buffers PTY output (bounded scrollback) and forwards it to the
// attached client, if any.
func (s *ptySession) pushOut(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.out = append(s.out, chunk...)
	if len(s.out) > ptyScrollbackBytes {
		cut := len(s.out) - ptyScrollbackBytes
		s.out = append([]byte(nil), s.out[cut:]...)
	}
	if s.conn != nil {
		if err := s.conn.send(0x2, chunk); err != nil {
			_ = s.conn.nc.Close()
			s.conn = nil
			s.lastSeen.Store(time.Now().UnixNano())
		}
	}
}

// attach sends the session control frame, replays buffered output, then binds
// the connection. An older attachment (another tab/window) is detached first.
func (s *ptySession) attach(conn *ptyConn, cols, rows uint16, resumed bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	if old := s.conn; old != nil && old != conn {
		_ = old.send(0x1, []byte(`{"type":"detached","reason":"replaced"}`))
		_ = old.nc.Close()
	}
	idMsg, _ := json.Marshal(map[string]any{"type": "session", "id": s.id, "target": s.target, "resumed": resumed})
	if err := conn.send(0x1, idMsg); err != nil {
		return false
	}
	if len(s.out) > 0 {
		if err := conn.send(0x2, append([]byte(nil), s.out...)); err != nil {
			return false
		}
	}
	s.conn = conn
	s.lastSeen.Store(time.Now().UnixNano())
	if cols >= 20 && rows >= 5 {
		setPTYSize(s.ptmx, cols, rows)
	}
	return true
}

func (s *ptySession) detach(conn *ptyConn) {
	s.mu.Lock()
	if s.conn == conn {
		s.conn = nil
		s.lastSeen.Store(time.Now().UnixNano())
	}
	s.mu.Unlock()
	_ = conn.nc.Close()
}

func (s *ptySession) close() {
	if !s.ended.CompareAndSwap(false, true) {
		return
	}
	s.mu.Lock()
	s.closed = true
	conn := s.conn
	s.conn = nil
	s.mu.Unlock()
	if conn != nil {
		_ = conn.send(0x8, nil)
		_ = conn.nc.Close()
	}
	_ = s.ptmx.Close()
	if s.cmd != nil && s.cmd.Process != nil && !s.waited.Load() {
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGHUP)
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	}
	s.runner.releaseSession(s.id)
}

func (s *ptySession) readLoop() {
	buf := make([]byte, 4096)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			s.pushOut(buf[:n])
		}
		if err != nil {
			s.close()
			return
		}
	}
}

func (s *ptySession) waitLoop() {
	_ = s.cmd.Wait()
	s.waited.Store(true)
	s.close()
}

// monitorLoop tears the shell down when the authorizing browser session ends
// (lock/logout/revoke/expiry) or when nobody reattached before the idle TTL.
func (s *ptySession) monitorLoop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		if s.ended.Load() {
			return
		}
		if s.valid != nil && !s.valid() {
			s.close()
			return
		}
		s.mu.Lock()
		attached := s.conn != nil
		last := s.lastSeen.Load()
		s.mu.Unlock()
		if !attached {
			ttl := s.runner.ptyIdleTTL
			if ttl <= 0 {
				ttl = ptyIdleTTL
			}
			if time.Since(time.Unix(0, last)) > ttl {
				s.close()
				return
			}
		}
	}
}

// ServeWS upgrades an authenticated HTTP request to RFC 6455 WebSocket and attaches a real PTY shell.
// valid (optional) is re-checked while the shell lives: when it starts returning
// false (session locked, logged out, revoked, expired), the PTY and socket are closed.
func (r *Runner) ServeWS(w http.ResponseWriter, req *http.Request, validFn ...func() bool) {
	var valid func() bool
	if len(validFn) > 0 {
		valid = validFn[0]
	}
	r.ServeWSWithAuth(w, req, WSAuth{Valid: valid})
}

// ServeWSWithAuth is ServeWS with session ownership: a reconnect with
// ?session=<id> only reattaches if the same login session owns the shell.
func (r *Runner) ServeWSWithAuth(w http.ResponseWriter, req *http.Request, auth WSAuth) {
	valid, owner := auth.Valid, auth.Owner
	if !r.enabled {
		http.Error(w, "terminal devre dışı", http.StatusForbidden)
		return
	}
	if valid != nil && !valid() {
		http.Error(w, "oturum süresi dolmuş", http.StatusUnauthorized)
		return
	}
	target := strings.TrimSpace(req.URL.Query().Get("target"))
	if target == "" {
		target = "host"
	}
	isSSH := strings.HasPrefix(target, "ssh:")
	var sshHost, sshUser string
	var sshPort int
	if isSSH {
		sshID := strings.TrimPrefix(target, "ssh:")
		if sshID == "" {
			http.Error(w, "geçersiz SSH hedefi", http.StatusBadRequest)
			return
		}
		h, p, u, ok := r.resolveSSH(sshID)
		if !ok {
			http.Error(w, "kayıtlı SSH sunucusu bulunamadı", http.StatusNotFound)
			return
		}
		if !validSSHParam(h) || !validSSHParam(u) || p < 1 || p > 65535 {
			http.Error(w, "geçersiz SSH hedef yapılandırması", http.StatusBadRequest)
			return
		}
		sshHost, sshPort, sshUser = h, p, u
	} else if target != "host" && !containerRefRe.MatchString(target) {
		http.Error(w, "geçersiz konteyner adı", http.StatusBadRequest)
		return
	}
	cwd := strings.TrimSpace(req.URL.Query().Get("cwd"))
	if cwd == "" {
		cwd = r.defaultCwd
	}
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		cwd = r.defaultCwd
	}

	wsKey := strings.TrimSpace(req.Header.Get("Sec-WebSocket-Key"))
	if wsKey == "" || !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "WebSocket yükseltmesi gerekli", http.StatusUpgradeRequired)
		return
	}

	initCols, initRows := uint16(100), uint16(30)
	if v, err := strconv.Atoi(req.URL.Query().Get("cols")); err == nil && v >= 20 && v <= 500 {
		initCols = uint16(v)
	}
	if v, err := strconv.Atoi(req.URL.Query().Get("rows")); err == nil && v >= 5 && v <= 200 {
		initRows = uint16(v)
	}

	// Mevcut oturuma yeniden bağlanma: sahiplik, hedef ve geçerlilik eşleşmeli.
	resumeID := strings.TrimSpace(req.URL.Query().Get("session"))
	var existing *ptySession
	if ptySessionIDRe.MatchString(resumeID) {
		r.sessMu.Lock()
		cand := r.ptySessions[resumeID]
		r.sessMu.Unlock()
		if cand != nil {
			cand.mu.Lock()
			closed := cand.closed
			cand.mu.Unlock()
			if !closed && cand.target == target && (owner == "" || cand.owner == owner) && (cand.valid == nil || cand.valid()) {
				existing = cand
			}
		}
	}

	var pending *ptySession
	if existing == nil {
		select {
		case r.ptySem <- struct{}{}:
		default:
			http.Error(w, "çok fazla eşzamanlı terminal oturumu", http.StatusTooManyRequests)
			return
		}
		s, err := r.startPTYSession(owner, target, cwd, initCols, initRows, sshHost, sshUser, sshPort, valid)
		if err != nil {
			<-r.ptySem
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		pending = s
	}

	conn, brw, err := ws.Hijack(w, wsKey, "")
	if err != nil {
		if pending != nil {
			pending.close()
		}
		return
	}

	session := existing
	resumed := existing != nil
	if pending != nil {
		session = pending
	}
	pc := &ptyConn{nc: conn}
	if !session.attach(pc, initCols, initRows, resumed) {
		_ = conn.Close()
		if pending != nil {
			pending.close()
		}
		return
	}
	defer session.detach(pc)

	// Periodic ping keeps the attachment alive and detects dead peers; the
	// shell itself stays alive after the attachment is gone.
	stopPing := make(chan struct{})
	defer close(stopPing)
	go func() {
		ticker := time.NewTicker(ptyPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopPing:
				return
			case <-ticker.C:
				if err := pc.send(0x9, []byte("hc-keepalive")); err != nil {
					_ = pc.nc.Close()
					return
				}
			}
		}
	}()

	// WebSocket -> PTY
	var fragmented []byte
	var fragmentOpcode byte
	for {
		_ = conn.SetReadDeadline(time.Now().Add(ptyReadTimeout))
		fin, op, payload, rerr := ws.ReadFrame(brw.Reader, 64<<10, true)
		if rerr != nil {
			return
		}
		if valid != nil && !valid() {
			_ = pc.send(0x8, nil)
			return
		}
		if op == 0 {
			if fragmentOpcode == 0 || len(fragmented)+len(payload) > 64<<10 {
				return
			}
			fragmented = append(fragmented, payload...)
			if !fin {
				continue
			}
			op, payload = fragmentOpcode, fragmented
			fragmentOpcode, fragmented = 0, nil
		} else if op == 1 || op == 2 {
			if fragmentOpcode != 0 {
				return
			}
			if !fin {
				fragmentOpcode, fragmented = op, payload
				continue
			}
		}
		switch op {
		case 0x8: // close
			_ = pc.send(0x8, nil)
			return
		case 0x9: // ping
			_ = pc.send(0xA, payload)
		case 0xA: // pong
			continue
		case 0x1, 0x2: // text / binary
			// Control message: {"type":"resize","cols":100,"rows":30} or {"type":"input","data":"..."}
			if len(payload) > 0 && payload[0] == '{' {
				var msg struct {
					Type string `json:"type"`
					Data string `json:"data"`
					Cols uint16 `json:"cols"`
					Rows uint16 `json:"rows"`
				}
				if json.Unmarshal(payload, &msg) == nil && msg.Type != "" {
					switch msg.Type {
					case "resize":
						setPTYSize(session.ptmx, msg.Cols, msg.Rows)
					case "input":
						_, _ = session.ptmx.Write([]byte(msg.Data))
					case "ping":
						// Application-level keepalive from browser; read deadline already refreshed.
					}
					continue
				}
			}
			_, _ = session.ptmx.Write(payload)
		}
	}
}

func (r *Runner) startPTYSession(owner, target, cwd string, cols, rows uint16, sshHost, sshUser string, sshPort int, valid func() bool) (*ptySession, error) {
	ptmx, pts, err := openPTY(cols, rows)
	if err != nil {
		return nil, err
	}
	var cmd *exec.Cmd
	if sshHost != "" {
		sshBin, lerr := exec.LookPath("ssh")
		if lerr != nil {
			_ = pts.Close()
			_ = ptmx.Close()
			return nil, fmt.Errorf("ssh istemcisi bulunamadı")
		}
		sshArgs := []string{
			"-p", strconv.Itoa(sshPort),
			"-o", "StrictHostKeyChecking=yes",
			"-o", "BatchMode=no",
			"-o", "ServerAliveInterval=30",
			"-o", "ServerAliveCountMax=3",
		}
		if kh := r.knownHostsPath(); kh != "" {
			if strings.ContainsAny(kh, "\"\r\n\x00") {
				_ = pts.Close()
				_ = ptmx.Close()
				return nil, fmt.Errorf("geçersiz known_hosts yolu")
			}
			// Strict host-key checking against a pinned known_hosts file:
			// teach ssh to store and verify keys there, and ignore system files.
			_ = os.MkdirAll(filepath.Dir(kh), 0o700)
			if _, serr := os.Stat(kh); os.IsNotExist(serr) {
				_ = os.WriteFile(kh, nil, 0o600)
			}
			sshArgs = append(sshArgs, "-o", `UserKnownHostsFile="`+kh+`"`, "-o", "GlobalKnownHostsFile=/dev/null")
		}
		sshArgs = append(sshArgs, "--", fmt.Sprintf("%s@%s", sshUser, sshHost))
		cmd = exec.Command(sshBin, sshArgs...)
		cmd.Dir = cwd
		cmd.Env = buildPTYEnv(os.Environ())
	} else if target == "host" {
		shell := "/bin/bash"
		if _, err := os.Stat(shell); err != nil {
			shell = "/bin/sh"
		}
		cmd = exec.Command(shell)
		cmd.Dir = cwd
		cmd.Env = buildPTYEnv(os.Environ())
	} else {
		bin := ""
		if p, err := exec.LookPath("docker"); err == nil {
			bin = p
		} else if p, err := exec.LookPath("podman"); err == nil {
			bin = p
		} else {
			_ = pts.Close()
			_ = ptmx.Close()
			return nil, fmt.Errorf("docker veya podman CLI bulunamadı")
		}
		cmd = exec.Command(bin, "exec", "-it", "-e", "TERM=xterm-256color", "-e", "COLORTERM=truecolor", target, "sh", "-c", "command -v bash >/dev/null && exec bash || exec sh")
		cmd.Env = buildPTYEnv(os.Environ())
	}

	cmd.Stdin = pts
	cmd.Stdout = pts
	cmd.Stderr = pts
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}

	if err := cmd.Start(); err != nil {
		_ = pts.Close()
		_ = ptmx.Close()
		return nil, fmt.Errorf("kabuk başlatılamadı: %v", err)
	}
	_ = pts.Close() // child owns slave fd now

	id, err := newPTYSessionID()
	if err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		_ = ptmx.Close()
		return nil, fmt.Errorf("oturum kimliği üretilemedi")
	}
	s := &ptySession{
		id:        id,
		owner:     owner,
		target:    target,
		ptmx:      ptmx,
		cmd:       cmd,
		valid:     valid,
		runner:    r,
		createdAt: time.Now(),
	}
	s.lastSeen.Store(time.Now().UnixNano())
	r.sessMu.Lock()
	if r.ptySessions == nil {
		r.ptySessions = map[string]*ptySession{}
	}
	r.ptySessions[id] = s
	r.sessMu.Unlock()
	go s.readLoop()
	go s.waitLoop()
	go s.monitorLoop()
	return s, nil
}

func (r *Runner) releaseSession(id string) {
	r.sessMu.Lock()
	_, ok := r.ptySessions[id]
	if ok {
		delete(r.ptySessions, id)
	}
	r.sessMu.Unlock()
	if ok {
		select {
		case <-r.ptySem:
		default:
		}
	}
}
