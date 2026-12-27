package terminal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

	maxPTYSessions  = 16
	ptyWriteTimeout = 10 * time.Second
	ptyReadTimeout  = 90 * time.Second
	ptyPingInterval = 20 * time.Second
)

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

// ServeWS upgrades an authenticated HTTP request to RFC 6455 WebSocket and attaches a real PTY shell.
// valid (optional) is re-checked while the shell lives: when it starts returning
// false (session locked, logged out, revoked, expired), the PTY and socket are closed.
func (r *Runner) ServeWS(w http.ResponseWriter, req *http.Request, validFn ...func() bool) {
	var valid func() bool
	if len(validFn) > 0 {
		valid = validFn[0]
	}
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

	if r.ptySem != nil {
		select {
		case r.ptySem <- struct{}{}:
			defer func() { <-r.ptySem }()
		default:
			http.Error(w, "çok fazla eşzamanlı terminal oturumu", http.StatusTooManyRequests)
			return
		}
	}

	initCols, initRows := uint16(100), uint16(30)
	if v, err := strconv.Atoi(req.URL.Query().Get("cols")); err == nil && v >= 20 && v <= 500 {
		initCols = uint16(v)
	}
	if v, err := strconv.Atoi(req.URL.Query().Get("rows")); err == nil && v >= 5 && v <= 200 {
		initRows = uint16(v)
	}
	ptmx, pts, err := openPTY(initCols, initRows)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var cmd *exec.Cmd
	if isSSH {
		sshBin, lerr := exec.LookPath("ssh")
		if lerr != nil {
			_ = pts.Close()
			_ = ptmx.Close()
			http.Error(w, "ssh istemcisi bulunamadı", http.StatusBadRequest)
			return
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
				http.Error(w, "geçersiz known_hosts yolu", http.StatusInternalServerError)
				return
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
			http.Error(w, "docker veya podman CLI bulunamadı", http.StatusBadRequest)
			return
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
		http.Error(w, fmt.Sprintf("kabuk başlatılamadı: %v", err), http.StatusInternalServerError)
		return
	}
	_ = pts.Close() // child owns slave fd now

	conn, brw, err := ws.Hijack(w, wsKey, "")
	if err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		_ = ptmx.Close()
		return
	}

	var reaped atomic.Bool
	var closeOnce sync.Once
	cleanup := func() {
		closeOnce.Do(func() {
			_ = ptmx.Close()
			if cmd.Process != nil && !reaped.Load() {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			_ = conn.Close()
		})
	}
	defer cleanup()

	var writeMu sync.Mutex
	sendFrame := func(opcode byte, payload []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(ptyWriteTimeout))
		return ws.WriteFrame(conn, opcode, payload)
	}

	// PTY -> WebSocket
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cleanup()
		buf := make([]byte, 4096)
		for {
			n, rerr := ptmx.Read(buf)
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

	// Periodic ping keeps active connections alive and detects dead peers.
	go func() {
		ticker := time.NewTicker(ptyPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if sendFrame(0x9, []byte("hc-keepalive")) != nil {
					cleanup()
					return
				}
			}
		}
	}()

	// Watch the authorizing session for the lifetime of the shell: lock,
	// logout, revoke or expiry tears the PTY down instead of leaving it open.
	if valid != nil {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					if !valid() {
						cleanup()
						return
					}
				}
			}
		}()
	}

	// WebSocket -> PTY
	go func() {
		defer cleanup()
		var fragmented []byte
		var fragmentOpcode byte
		for {
			_ = conn.SetReadDeadline(time.Now().Add(ptyReadTimeout))
			fin, op, payload, rerr := ws.ReadFrame(brw.Reader, 64<<10, true)
			if rerr != nil {
				return
			}
			if valid != nil && !valid() {
				_ = sendFrame(0x8, nil)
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
				_ = sendFrame(0x8, nil)
				return
			case 0x9: // ping
				_ = sendFrame(0xA, payload)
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
							setPTYSize(ptmx, msg.Cols, msg.Rows)
						case "input":
							_, _ = ptmx.Write([]byte(msg.Data))
						case "ping":
							// Application-level keepalive from browser; read deadline already refreshed.
						}
						continue
					}
				}
				_, _ = ptmx.Write(payload)
			}
		}
	}()

	_ = cmd.Wait()
	reaped.Store(true)
	select {
	case <-done:
	case <-time.After(250 * time.Millisecond):
		_ = ptmx.Close()
		<-done
	}
}
