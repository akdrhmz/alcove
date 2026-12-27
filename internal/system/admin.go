package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

const maxAdminOutput = 64 << 10

// ErrSudoPasswordWrong is returned when sudo rejects the supplied password.
var ErrSudoPasswordWrong = errors.New("sudo parolası doğrulanamadı")

type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.max <= 0 {
		return len(p), nil
	}
	if len(p) >= t.max {
		t.buf = append(t.buf[:0], p[len(p)-t.max:]...)
		return len(p), nil
	}
	if len(t.buf)+len(p) > t.max {
		drop := len(t.buf) + len(p) - t.max
		copy(t.buf, t.buf[drop:])
		t.buf = t.buf[:len(t.buf)-drop]
	}
	t.buf = append(t.buf, p...)
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

func sudoBinary() (string, error) {
	if p, err := exec.LookPath("sudo"); err == nil {
		return p, nil
	}
	return "", errors.New("sudo bulunamadı")
}

// Serialize the timestamp lifecycle: sudo's default non-TTY cache is shared
// by subprocesses with the same parent PID (including simultaneous requests).
var sudoGate = make(chan struct{}, 1)

// RunSudo authenticates with a fresh password, then runs the command with no
// password on its stdin. This requires a sudo policy that caches validation.
func RunSudo(ctx context.Context, password string, args ...string) (string, error) {
	if strings.TrimSpace(password) == "" {
		return "", errors.New("yönetici parolası gerekli")
	}
	if strings.ContainsAny(password, "\r\n\x00") || len(password) > 512 {
		return "", errors.New("geçersiz yönetici parolası")
	}
	if len(args) == 0 {
		return "", errors.New("çalıştırılacak komut belirtilmedi")
	}
	sudo, err := sudoBinary()
	if err != nil {
		return "", err
	}
	env := append(os.Environ(), "LC_ALL=C", "LANG=C")
	select {
	case sudoGate <- struct{}{}:
		defer func() { <-sudoGate }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	// -k must be standalone: combined with -v it also prevents sudo from
	// creating the timestamp needed by the following sudo -n.
	invalidate := func(ctx context.Context) error {
		cmd := exec.CommandContext(ctx, sudo, "-k")
		cmd.Env = env
		return cmd.Run()
	}
	if err := invalidate(ctx); err != nil {
		return "", fmt.Errorf("sudo yetki kaydı sıfırlanamadı: %w", err)
	}

	defer func() {
		kctx, kcancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer kcancel()
		_ = invalidate(kctx)
	}()

	authCmd := exec.CommandContext(ctx, sudo, "-S", "-p", "", "-v")
	authCmd.Env = env
	authCmd.WaitDelay = 5 * time.Second
	authCmd.Stdin = strings.NewReader(password + "\n")
	authBuf := &tailBuffer{max: maxAdminOutput}
	authCmd.Stdout = authBuf
	authCmd.Stderr = authBuf
	if err := authCmd.Run(); err != nil {
		out := authBuf.String()
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if strings.Contains(out, "Sorry, try again") || strings.Contains(out, "incorrect password") ||
			strings.Contains(out, "Authentication failure") {
			return out, ErrSudoPasswordWrong
		}
		return out, fmt.Errorf("sudo doğrulaması başarısız: %w", err)
	}

	// Step 2: run the actual command non-interactively with nil stdin.
	cmdArgs := append([]string{"-n", "--"}, args...)
	cmd := exec.CommandContext(ctx, sudo, cmdArgs...)
	cmd.Env = env
	// Let sudo relay termination to its elevated command. An unprivileged
	// Alcove cannot reliably SIGKILL privileged descendants itself.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return cmd.Process.Signal(syscall.SIGTERM)
	}
	cmd.WaitDelay = 5 * time.Second
	buf := &tailBuffer{max: maxAdminOutput}
	cmd.Stdout = buf
	cmd.Stderr = buf
	err = cmd.Run()
	out := buf.String()
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, fmt.Errorf("komut başarısız: %w", err)
	}
	return out, nil
}

func lookupBinary(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s komutu bulunamadı", name)
	}
	return p, nil
}

// UpgradePackages updates the host through whichever package manager the
// distribution uses. It returns the combined command output.
func UpgradePackages(ctx context.Context, password string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	mgr := detectPackageManager()
	switch mgr {
	case "apt":
		envBin, err := lookupBinary("env")
		if err != nil {
			return "", err
		}
		aptGet, err := lookupBinary("apt-get")
		if err != nil {
			return "", err
		}
		envArgs := []string{envBin, "DEBIAN_FRONTEND=noninteractive", "APT_LISTCHANGES_FRONTEND=none", "NEEDRESTART_MODE=a"}
		updateCmd := append(append([]string{}, envArgs...), aptGet, "update")
		out1, err := RunSudo(ctx, password, updateCmd...)
		if err != nil {
			return out1, err
		}
		upgradeCmd := append(append([]string{}, envArgs...), aptGet, "-y",
			"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "upgrade")
		out2, err := RunSudo(ctx, password, upgradeCmd...)
		return out1 + out2, err
	case "dnf":
		bin, err := lookupBinary("dnf")
		if err != nil {
			return "", err
		}
		return RunSudo(ctx, password, bin, "-y", "upgrade", "--refresh")
	case "yum":
		bin, err := lookupBinary("yum")
		if err != nil {
			return "", err
		}
		return RunSudo(ctx, password, bin, "-y", "update")
	case "pacman":
		bin, err := lookupBinary("pacman")
		if err != nil {
			return "", err
		}
		return RunSudo(ctx, password, bin, "-Syu", "--noconfirm")
	case "zypper":
		bin, err := lookupBinary("zypper")
		if err != nil {
			return "", err
		}
		return RunSudo(ctx, password, bin, "--non-interactive", "update")
	case "apk":
		bin, err := lookupBinary("apk")
		if err != nil {
			return "", err
		}
		out1, err := RunSudo(ctx, password, bin, "update")
		if err != nil {
			return out1, err
		}
		out2, err := RunSudo(ctx, password, bin, "upgrade")
		return out1 + out2, err
	default:
		return "", errors.New("desteklenen paket yöneticisi bulunamadı (apt, dnf, yum, pacman, zypper, apk)")
	}
}

// RebootHost schedules an immediate reboot without waiting for the host to go down.
func RebootHost(ctx context.Context, password string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for _, c := range []struct {
		bin  string
		args []string
	}{
		{"systemctl", []string{"--no-block", "reboot"}},
		{"shutdown", []string{"-r", "now"}},
		{"reboot", nil},
	} {
		bin, err := exec.LookPath(c.bin)
		if err != nil {
			continue
		}
		_, err = RunSudo(ctx, password, append([]string{bin}, c.args...)...)
		return err
	}
	return errors.New("yeniden başlatma aracı bulunamadı (systemctl, shutdown, reboot)")
}
