package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	maxCommandLen = 2048
	maxOutputSize = 256 << 10 // 256 KB
	cmdTimeout    = 30 * time.Second
)

type ExecRequest struct {
	Target  string `json:"target"`  // "host" or container ID/name
	Cwd     string `json:"cwd"`     // current working directory (host mode)
	Command string `json:"command"` // shell command to run
}

type ExecResult struct {
	Target     string `json:"target"`
	Cwd        string `json:"cwd"`
	Output     string `json:"output"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
}

type SSHResolver func(id string) (host string, port int, user string, ok bool)

type Runner struct {
	enabled       bool
	defaultCwd    string
	ptySem        chan struct{}
	mu            sync.RWMutex
	sshResolver   SSHResolver
	sshKnownHosts string

	sessMu      sync.Mutex
	ptySessions map[string]*ptySession
	ptyIdleTTL  time.Duration
}

// SetSSHKnownHosts pins the known_hosts file used for outbound SSH sessions.
// With a pinned file, unknown host keys are rejected instead of trusted on
// first use, so an intercepting proxy cannot capture the session.
func (r *Runner) SetSSHKnownHosts(path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sshKnownHosts = path
}

func (r *Runner) knownHostsPath() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.sshKnownHosts
}

func (r *Runner) SetSSHResolver(fn SSHResolver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sshResolver = fn
}

func (r *Runner) resolveSSH(id string) (host string, port int, user string, ok bool) {
	r.mu.RLock()
	fn := r.sshResolver
	r.mu.RUnlock()
	if fn == nil {
		return "", 0, "", false
	}
	return fn(id)
}

func NewRunner(enabled bool, defaultCwd string) *Runner {
	if defaultCwd == "" {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			defaultCwd = h
		} else {
			defaultCwd = "/"
		}
	}
	return &Runner{
		enabled:     enabled,
		defaultCwd:  defaultCwd,
		ptySem:      make(chan struct{}, maxPTYSessions),
		ptySessions: map[string]*ptySession{},
		ptyIdleTTL:  ptyIdleTTL,
	}
}

func (r *Runner) Enabled() bool      { return r.enabled }
func (r *Runner) DefaultCwd() string { return r.defaultCwd }

var containerRefRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func (r *Runner) Run(ctx context.Context, req ExecRequest) (ExecResult, error) {
	if !r.enabled {
		return ExecResult{}, errors.New("terminal erişimi ALCOVE_ENABLE_TERMINAL=false ile kapatılmış")
	}
	cmdStr := strings.TrimSpace(req.Command)
	if cmdStr == "" {
		return ExecResult{}, errors.New("komut boş olamaz")
	}
	if len(cmdStr) > maxCommandLen {
		return ExecResult{}, errors.New("komut çok uzun (maks 2048 karakter)")
	}
	target := strings.TrimSpace(req.Target)
	if target == "" || target == "host" {
		return r.runHost(ctx, req.Cwd, cmdStr)
	}
	return r.runContainer(ctx, target, cmdStr)
}

func (r *Runner) runHost(ctx context.Context, cwd, cmdStr string) (ExecResult, error) {
	if cwd == "" {
		cwd = r.defaultCwd
	}
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		cwd = r.defaultCwd
	}

	// Handle pure "cd <dir>" cleanly so the web terminal preserves working directory across commands.
	if cmdStr == "cd" || strings.HasPrefix(cmdStr, "cd ") && !strings.ContainsAny(cmdStr, ";&|\n") {
		dest := strings.TrimSpace(strings.TrimPrefix(cmdStr, "cd"))
		if dest == "" || dest == "~" {
			dest = r.defaultCwd
		} else if strings.HasPrefix(dest, "~/") {
			dest = filepath.Join(r.defaultCwd, dest[2:])
		} else if !filepath.IsAbs(dest) {
			dest = filepath.Join(cwd, dest)
		}
		dest = filepath.Clean(dest)
		fi, err := os.Stat(dest)
		if err != nil || !fi.IsDir() {
			return ExecResult{Target: "host", Cwd: cwd, Output: fmt.Sprintf("cd: %s: dizin bulunamadı\n", dest), ExitCode: 1}, nil
		}
		return ExecResult{Target: "host", Cwd: dest, Output: "", ExitCode: 0}, nil
	}

	shell := "/bin/bash"
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}

	tctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()

	// Append pwd marker on success when command contains cd (e.g. "cd /tmp && ls")
	wrapped := cmdStr + "\n__hc_rc=$?\nprintf '\\n__ALCOVE_PWD__:%s\\n' \"$PWD\"\nexit $__hc_rc"
	cmd := exec.CommandContext(tctx, shell, "-c", wrapped)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "CLICOLOR=0", "NO_COLOR=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second

	var buf limitedBuffer
	buf.max = maxOutputSize
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	start := time.Now()
	err := cmd.Run()
	dur := time.Since(start).Milliseconds()

	exitCode := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.Is(tctx.Err(), context.DeadlineExceeded) {
			return ExecResult{
				Target:     "host",
				Cwd:        cwd,
				Output:     buf.String() + "\n[zaman aşımı: 30s sınırı aşıldı]\n",
				ExitCode:   124,
				DurationMs: dur,
			}, nil
		} else if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		} else {
			return ExecResult{}, err
		}
	}

	outStr := buf.String()
	nextCwd := cwd
	if idx := strings.LastIndex(outStr, "\n__ALCOVE_PWD__:"); idx >= 0 {
		markerLine := strings.TrimSpace(outStr[idx+len("\n__ALCOVE_PWD__:"):])
		if nl := strings.IndexByte(markerLine, '\n'); nl >= 0 {
			markerLine = markerLine[:nl]
		}
		if markerLine != "" {
			if st, serr := os.Stat(markerLine); serr == nil && st.IsDir() {
				nextCwd = markerLine
			}
		}
		outStr = outStr[:idx]
		if outStr != "" && !strings.HasSuffix(outStr, "\n") {
			outStr += "\n"
		}
	}

	return ExecResult{
		Target:     "host",
		Cwd:        nextCwd,
		Output:     outStr,
		ExitCode:   exitCode,
		DurationMs: dur,
	}, nil
}

func (r *Runner) runContainer(ctx context.Context, containerID, cmdStr string) (ExecResult, error) {
	if !containerRefRe.MatchString(containerID) {
		return ExecResult{}, errors.New("geçersiz konteyner adı/kimliği")
	}
	bin := ""
	if p, err := exec.LookPath("docker"); err == nil {
		bin = p
	} else if p, err := exec.LookPath("podman"); err == nil {
		bin = p
	} else {
		return ExecResult{}, errors.New("docker veya podman CLI bulunamadı")
	}

	tctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()

	cmd := exec.CommandContext(tctx, bin, "exec", containerID, "sh", "-c", cmdStr)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
	var buf limitedBuffer
	buf.max = maxOutputSize
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	start := time.Now()
	err := cmd.Run()
	dur := time.Since(start).Milliseconds()

	exitCode := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.Is(tctx.Err(), context.DeadlineExceeded) {
			return ExecResult{Target: containerID, Output: buf.String() + "\n[zaman aşımı: 30s]\n", ExitCode: 124, DurationMs: dur}, nil
		} else if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		} else {
			return ExecResult{}, err
		}
	}
	return ExecResult{
		Target:     containerID,
		Output:     buf.String(),
		ExitCode:   exitCode,
		DurationMs: dur,
	}, nil
}

type limitedBuffer struct {
	mu        sync.Mutex
	b         bytes.Buffer
	max       int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.b.Len() >= l.max {
		l.truncated = true
		return len(p), nil
	}
	rem := l.max - l.b.Len()
	if len(p) > rem {
		l.b.Write(p[:rem])
		l.truncated = true
		return len(p), nil
	}
	return l.b.Write(p)
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.truncated {
		return l.b.String() + "\n[... çıktı 256 KB sınırında kısaltıldı ...]\n"
	}
	return l.b.String()
}
