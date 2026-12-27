package updater

import "testing"

func TestParseRef(t *testing.T) {
	cases := []struct {
		raw, registry, repo, tag, digest string
	}{
		{"nginx:alpine", "registry-1.docker.io", "library/nginx", "alpine", ""},
		{"adguard/adguardhome:latest", "registry-1.docker.io", "adguard/adguardhome", "latest", ""},
		{"ghcr.io/getarcaneapp/manager:latest", "ghcr.io", "getarcaneapp/manager", "latest", ""},
		{"docker.io/library/redis:7-alpine", "registry-1.docker.io", "library/redis", "7-alpine", ""},
		{"lscr.io/linuxserver/syncthing", "lscr.io", "linuxserver/syncthing", "latest", ""},
		{"repo@sha256:abc123", "registry-1.docker.io", "library/repo", "latest", "sha256:abc123"},
	}
	for _, tc := range cases {
		got, err := ParseRef(tc.raw)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", tc.raw, err)
		}
		if got.Registry != tc.registry || got.Repository != tc.repo || got.Tag != tc.tag || got.Digest != tc.digest {
			t.Fatalf("%s: got %+v", tc.raw, got)
		}
	}
	if _, err := ParseRef("bad image!"); err == nil {
		t.Fatal("expected invalid image error")
	}
}

func TestDigestInLocal(t *testing.T) {
	locals := []string{"adguard/adguardhome@sha256:aaa", "docker.io/adguard/adguardhome@sha256:bbb"}
	if !digestInLocal("sha256:aaa", locals) || !digestInLocal("sha256:bbb", locals) {
		t.Fatal("expected digest match")
	}
	if digestInLocal("sha256:ccc", locals) {
		t.Fatal("unexpected digest match")
	}
	if got := localDigestLabel(nil); got != "" {
		t.Fatalf("want empty label, got %q", got)
	}
}

func TestFetchBearerTokenRejectsUnsafeRealm(t *testing.T) {
	for _, realm := range []string{
		"http://example.com/auth",
		"https://127.0.0.1/auth",
		"https://localhost/auth",
		"https://[::1]/auth",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.8/auth",
		"https://100.64.0.1/auth",
		"file:///etc/passwd",
	} {
		if _, err := fetchBearerToken(t.Context(), bearerChallenge{Realm: realm}); err == nil {
			t.Fatalf("unsafe token realm accepted: %s", realm)
		}
	}
}
