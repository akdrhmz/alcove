package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunSudoValidatesFreshWithoutPassingPasswordToCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("ALCOVE_SUDO_FIXTURE", dir)
	const fixture = `#!/bin/sh
set -eu
cd "$ALCOVE_SUDO_FIXTURE"
[ "$LC_ALL" = C ] && [ "$LANG" = C ] || exit 98
case "$*" in
  '-k') rm -f cached ;;
  '-S -p  -v')
    [ ! -e cached ] || exit 98
    IFS= read -r pw
    if [ "$pw" != 'fixture-password' ]; then
      printf '%s\n' 'Sorry, try again.' >&2
      exit 1
    fi
    if [ ! -e disable_cache ]; then touch cached; fi ;;
  '-n -- fixture-command'|'-n -- fixture-failed')
    if [ ! -e cached ]; then
      printf '%s\n' 'sudo: a password is required' >&2
      exit 1
    fi
    if IFS= read -r leaked; then exit 98; fi
    if [ "$3" = fixture-failed ]; then
      printf '%s\n' 'command output: incorrect password but not from sudo' >&2
      exit 2
    fi
    printf '%s\n' 'executed with EOF' ;;
  *) exit 98 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	out, err := RunSudo(t.Context(), "fixture-password", "fixture-command")
	if err != nil || out != "executed with EOF\n" {
		t.Fatalf("fresh validation: out=%q err=%v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cached")); !os.IsNotExist(err) {
		t.Fatalf("authorization timestamp was left behind: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cached"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := RunSudo(t.Context(), "wrong", "fixture-command"); !errors.Is(err, ErrSudoPasswordWrong) || strings.Contains(out, "executed") {
		t.Fatalf("wrong password with warm timestamp: out=%q err=%v", out, err)
	}
	if out, err := RunSudo(t.Context(), "fixture-password", "fixture-failed"); err == nil || errors.Is(err, ErrSudoPasswordWrong) {
		t.Fatalf("child error must not be interpreted as a wrong password: out=%q err=%v", out, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "disable_cache"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := RunSudo(t.Context(), "fixture-password", "fixture-command"); err == nil || errors.Is(err, ErrSudoPasswordWrong) || strings.Contains(out, "executed") {
		t.Fatalf("missing sudo ticket must fail closed without counting a password failure: out=%q err=%v", out, err)
	}
}

func TestRunSudoInDisposableGuest(t *testing.T) {
	if os.Getenv("ALCOVE_TEST_SUDO_GUEST") != "1" {
		t.Skip("requires tests/sudo-guest.sh and a disposable container")
	}
	if os.Geteuid() == 0 {
		t.Fatal("must run as the restricted fixture user")
	}
	const password = "alcove-fixture-only"
	if out, err := RunSudo(t.Context(), password, "/usr/local/bin/fixture-id"); err != nil || strings.TrimSpace(out) != "0/EOF" {
		t.Fatalf("fresh sudo authentication did not run harmless command: out=%q err=%v", out, err)
	}
	if _, err := RunSudo(t.Context(), "invalid-fixture-password", "/usr/local/bin/fixture-id"); !errors.Is(err, ErrSudoPasswordWrong) {
		t.Fatalf("incorrect password classification: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 1200*time.Millisecond)
	defer cancel()
	out, err := RunSudo(ctx, password, "/usr/local/bin/fixture-id", "wait")
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(out, "started") || !strings.Contains(out, "terminated") {
		t.Fatalf("sudo did not relay cancellation to its privileged child: out=%q err=%v", out, err)
	}
}
