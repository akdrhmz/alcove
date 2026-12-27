package system

import "testing"

func TestParseAptSimulatedSecurity(t *testing.T) {
	out := `Inst libssl3t64 [3.5.1-1] (3.5.4-1~deb13u1 Debian-Security:13/trixie-security [amd64])
Inst curl [8.10.0-1] (8.10.1-1 Debian:13/trixie [amd64])
Inst openssl [3.5.1-1] (3.5.4-1~deb13u1 Debian-Security:13/trixie-security [amd64])`
	got := parseAptSimulatedSecurity(out)
	if len(got) != 2 {
		t.Fatalf("security updates = %+v, want 2", got)
	}
	if got[0].Name != "libssl3t64" || got[0].OldVersion != "3.5.1-1" || got[0].NewVersion != "3.5.4-1~deb13u1" || got[0].Repo != "Debian-Security:13/trixie-security" {
		t.Fatalf("first = %+v", got[0])
	}
	if got[1].Name != "openssl" {
		t.Fatalf("second = %+v", got[1])
	}
}

func TestParseAptSimulatedSecurityIgnoresNonSecurityArchive(t *testing.T) {
	got := parseAptSimulatedSecurity("Inst curl [1] (2 Debian:13/trixie [amd64])")
	if len(got) != 0 {
		t.Fatalf("non-security archive counted: %+v", got)
	}
}

func TestParseAptSimulatedSecurityMultiArchive(t *testing.T) {
	out := `Inst openssl [3.5.1-1] (3.5.4-1~deb13u1 Debian:13.8/stable, Debian-Security:13/stable-security [amd64])
Inst ca-certificates (20250419 Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security [all])`
	got := parseAptSimulatedSecurity(out)
	if len(got) != 2 {
		t.Fatalf("multi-archive security updates = %+v, want 2", got)
	}
	if got[0].Name != "openssl" || got[0].Repo != "Debian:13.8/stable, Debian-Security:13/stable-security" {
		t.Fatalf("first = %+v", got[0])
	}
	if got[1].Name != "ca-certificates" || got[1].Repo != "Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security" {
		t.Fatalf("second = %+v", got[1])
	}
}

func TestParseOSRelease(t *testing.T) {
	name, ver, codename := parseOSRelease("PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nVERSION_ID=\"13\"\nVERSION_CODENAME=trixie\n")
	if name != "Debian GNU/Linux 13 (trixie)" || ver != "13" || codename != "trixie" {
		t.Fatalf("got %q %q %q", name, ver, codename)
	}
}
