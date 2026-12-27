package system

import (
	"context"
	"errors"
	"os/exec"
	"testing"
)

func TestParseAptUpgradable(t *testing.T) {
	out := "Listing...\n" +
		"adguardhome/stable 0.107.59 amd64 [upgradable from: 0.107.58]\n" +
		"libc6/stable-updates 2.41-12 amd64 [upgradable from: 2.41-11]\n" +
		"not-a-package line\n"
	got := parseAptUpgradable(out)
	if len(got) != 2 {
		t.Fatalf("want 2 packages, got %d: %+v", len(got), got)
	}
	if got[0].Name != "adguardhome" || got[0].Repo != "stable" || got[0].NewVersion != "0.107.59" || got[0].OldVersion != "0.107.58" || got[0].Arch != "amd64" {
		t.Fatalf("unexpected first package: %+v", got[0])
	}
	if got[1].Name != "libc6" || got[1].Repo != "stable-updates" || got[1].OldVersion != "2.41-11" {
		t.Fatalf("unexpected second package: %+v", got[1])
	}
}

func TestOsFamiliesAndDetection(t *testing.T) {
	has := func(fn func(string) (string, error), name string) func(string) (string, error) {
		return func(s string) (string, error) {
			if s == name {
				return "/usr/bin/" + s, nil
			}
			return "", &execNotFound{s}
		}
	}
	cases := []struct {
		name, osRelease, want string
		bin                   string
	}{
		{"debian", "ID=debian\nID_LIKE=\"debian\"\n", "apt", "apt"},
		{"mint", "ID=linuxmint\nID_LIKE=\"ubuntu debian\"\n", "apt", "apt"},
		{"fedora", "ID=fedora\n", "dnf", "dnf"},
		{"rocky", "ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n", "dnf", "dnf"},
		{"centos-yum", "ID=\"centos\"\n", "yum", "yum"},
		{"arch", "ID=arch\n", "pacman", "pacman"},
		{"manjaro", "ID=manjaro\nID_LIKE=arch\n", "pacman", "pacman"},
		{"tumbleweed", "ID=opensuse-tumbleweed\nID_LIKE=\"opensuse suse\"\n", "zypper", "zypper"},
		{"alpine", "ID=alpine\n", "apk", "apk"},
		{"unknown-fallback", "ID=custom\n", "dnf", "dnf"},
	}
	for _, tc := range cases {
		got := detectPackageManagerIn(tc.osRelease, has(nil, tc.bin))
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
	// Unknown os-release falls back to any installed manager.
	got := detectPackageManagerIn("ID=custom\n", func(s string) (string, error) {
		if s == "zypper" {
			return "/usr/bin/zypper", nil
		}
		return "", &execNotFound{s}
	})
	if got != "zypper" {
		t.Errorf("fallback: got %q want zypper", got)
	}
	if got := detectPackageManagerIn("ID=custom\n", func(string) (string, error) { return "", &execNotFound{"none"} }); got != "" {
		t.Errorf("no manager: got %q", got)
	}
	if got := PackageManagerLabel("pacman"); got != "Pacman" {
		t.Errorf("label: %q", got)
	}
	if dir := listsDirForManager("apk"); dir != "/var/cache/apk" {
		t.Errorf("apk lists dir: %q", dir)
	}
}

type execNotFound struct{ name string }

func (e *execNotFound) Error() string { return "exec: " + e.name + ": not found" }

func TestParseDnfUpdates(t *testing.T) {
	out := "Last metadata expiration check: 0:12:00 ago on Wed Dec 24.\n" +
		"bash.x86_64                     5.2.26-1.fc43          updates\n" +
		"glibc.i686                      2.41-5.fc43            updates\n" +
		"vim-enhanced.noarch             9.1.100-1.fc43         updates\n" +
		"Obsoleting packages\n" +
		"oldpkg.x86_64                   1.0-1                  updates\n"
	got := parseDnfUpdates(out)
	if len(got) != 3 {
		t.Fatalf("want 3 packages, got %d: %+v", len(got), got)
	}
	if got[0].Name != "bash" || got[0].Arch != "x86_64" || got[0].NewVersion != "5.2.26-1.fc43" || got[0].Repo != "updates" {
		t.Fatalf("unexpected first: %+v", got[0])
	}
	if got[1].Name != "glibc" || got[1].Arch != "i686" || got[2].Name != "vim-enhanced" || got[2].Arch != "noarch" {
		t.Fatalf("unexpected rest: %+v", got)
	}
}

func TestParsePacmanUpdates(t *testing.T) {
	out := "firefox 120.0-1 -> 121.0-1\nlinux 6.6.0.arch1-1 -> 6.7.0.arch1-1\nnot an update line\n"
	got := parsePacmanUpdates(out)
	if len(got) != 2 || got[0].Name != "firefox" || got[0].OldVersion != "120.0-1" || got[0].NewVersion != "121.0-1" || got[1].Name != "linux" {
		t.Fatalf("unexpected: %+v", got)
	}
}

func TestParseZypperUpdates(t *testing.T) {
	out := "Loading repository data...\nReading installed packages...\n" +
		"S | Repository             | Name       | Current Version | Available Version | Arch\n" +
		"--+------------------------+------------+-----------------+-------------------+-------\n" +
		"v | Main Update Repository | ImageMagick | 7.0.7.34-lp152 | 7.0.7.35-lp152    | x86_64\n" +
		"v | Main Update Repository | bash       | 4.4-lp152.11   | 4.4-lp152.12      | noarch\n"
	got := parseZypperUpdates(out)
	if len(got) != 2 || got[0].Name != "ImageMagick" || got[0].Repo != "Main Update Repository" ||
		got[0].OldVersion != "7.0.7.34-lp152" || got[0].NewVersion != "7.0.7.35-lp152" || got[0].Arch != "x86_64" ||
		got[1].Name != "bash" || got[1].Arch != "noarch" {
		t.Fatalf("unexpected: %+v", got)
	}
}

func TestParseApkUpgradable(t *testing.T) {
	out := "acl-2.3.1-r0 x86_64 {acl} (LGPL-2.1-or-later) [upgradable from: acl-2.2.53-r0]\n" +
		"py3-flask-3.1.0-r1 noarch {py3-flask} (BSD-3-Clause) [upgradable from: py3-flask-3.0.3-r0]\n" +
		"wget-1.24.5-r0 x86_64 {wget} (GPL-3.0-or-later)\n"
	got := parseApkUpgradable(out)
	if len(got) != 2 {
		t.Fatalf("want 2 packages, got %d: %+v", len(got), got)
	}
	if got[0].Name != "acl" || got[0].NewVersion != "2.3.1-r0" || got[0].OldVersion != "2.2.53-r0" || got[0].Arch != "x86_64" {
		t.Fatalf("unexpected first: %+v", got[0])
	}
	if got[1].Name != "py3-flask" || got[1].NewVersion != "3.1.0-r1" || got[1].OldVersion != "3.0.3-r0" {
		t.Fatalf("unexpected second: %+v", got[1])
	}
}

func TestRunPkgCmdPreservesExitError(t *testing.T) {
	_, err := runPkgCmd(context.Background(), false, "sh", "-c", "echo boom >&2; exit 1")
	if err == nil {
		t.Fatal("expected error")
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 {
		t.Fatalf("expected wrapped *exec.ExitError with code 1, got %T (%v)", err, err)
	}
}
