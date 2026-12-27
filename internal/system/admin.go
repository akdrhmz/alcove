package system

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const maxAdminOutput = 64 << 10

// ErrSudoPasswordWrong is returned when sudo rejects the supplied password.
var ErrSudoPasswordWrong = errors.New("sudo parolası doğrulanamadı")

func sudoBinary() (string, error) {
	if p, err := exec.LookPath("sudo"); err == nil {
		return p, nil
	}
	return "", errors.New("sudo bulunamadı")
}

// RunSudo runs a command through sudo using the supplied password on stdin.
// The password is never placed in argv or returned in errors.
func RunSudo(ctx context.Context, password string, args ...string) (string, error) {
	if strings.TrimSpace(password) == "" {
		return "", errors.New("yönetici parolası gerekli")
	}
	if strings.ContainsAny(password, "\r\n\x00") || len(password) > 512 {
		return "", errors.New("geçersiz yönetici parolası")
	}
	sudo, err := sudoBinary()
	if err != nil {
		return "", err
	}
	cmdArgs := append([]string{"-S", "-p", ""}, args...)
	cmd := exec.CommandContext(ctx, sudo, cmdArgs...)
	// Run sudo in its own process group so a timeout or client cancel kills the
	// whole privileged package-manager tree, not only the sudo parent.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin = strings.NewReader(password + "\n")
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	out := buf.String()
	if len(out) > maxAdminOutput {
		out = out[len(out)-maxAdminOutput:]
	}
	if err != nil {
		if strings.Contains(out, "Sorry, try again") || strings.Contains(out, "incorrect password") {
			return out, ErrSudoPasswordWrong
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
