package catalog

import (
	"context"
	"net"
	"strings"
	"testing"
)

func TestSanitizeCasaOSCompose(t *testing.T) {
	raw := `name: jellyfin
services:
  jellyfin:
    image: linuxserver/jellyfin:latest
    environment:
      PUID: $PUID
      PGID: $PGID
      TZ: $TZ
    ports:
      - target: 8096
        published: "8097"
        protocol: tcp
    volumes:
      - type: bind
        source: /DATA/AppData/$AppID/config
        target: /config
    x-casaos:
      envs:
        - container: TZ
x-casaos:
  tagline:
    en_US: Media server
    tr_TR: Kişisel medya sunucusu
`
	clean := sanitizeCasaOSCompose(raw, "jellyfin")
	if strings.Contains(clean, "x-casaos") {
		t.Fatalf("x-casaos block should be stripped:\n%s", clean)
	}
	if strings.Contains(clean, "$PUID") || strings.Contains(clean, "$TZ") || strings.Contains(clean, "$AppID") {
		t.Fatalf("placeholders should be replaced:\n%s", clean)
	}
	if p := extractFirstPort(clean); p != 8097 {
		t.Fatalf("expected port 8097, got %d", p)
	}
	if d := extractCasaOSDesc(raw); d != "Kişisel medya sunucusu" {
		t.Fatalf("expected TR description, got %q", d)
	}
}

func TestSanitizeUmbrelCompose(t *testing.T) {
	raw := `version: "3.7"

services:
  app_proxy:
    environment:
      APP_HOST: obsidian_server_1
      APP_PORT: 3000

  server:
    image: linuxserver/obsidian:1.15.1@sha256:abc
    restart: on-failure
`
	out := sanitizeUmbrelCompose(raw, "obsidian", 3435)
	if strings.Contains(out, "app_proxy") || strings.Contains(out, "APP_HOST") {
		t.Fatalf("app_proxy block should be stripped:\n%s", out)
	}
	if strings.Contains(out, "version:") {
		t.Fatalf("obsolete version key should be stripped:\n%s", out)
	}
	if !strings.Contains(out, "  server:\n    ports:\n      - \"3435:3000\"\n") {
		t.Fatalf("expected published app port on target service:\n%s", out)
	}
	withPorts := `services:
  app_proxy:
    environment:
      APP_HOST: x_server_1
      APP_PORT: 8096
  server:
    image: example/x
    ports:
      - "8096:8096"
`
	if got := sanitizeUmbrelCompose(withPorts, "x", 8096); strings.Count(got, "ports:") != 1 {
		t.Fatalf("existing ports must not be duplicated:\n%s", got)
	}
	noProxy := `services:
  app:
    image: example/y
`
	if got := sanitizeUmbrelCompose(noProxy, "y", 0); got != noProxy {
		t.Fatalf("compose without app_proxy should stay unchanged, got:\n%s", got)
	}
}

func TestSanitizeRuntipiCompose(t *testing.T) {
	raw := `version: '3.7'
services:
  app:
    image: example/app
    networks:
      - tipi_main_network
    ports:
      - 8091:8096
  db:
    image: postgres
    networks:
      - tipi_main_network
`
	out := sanitizeRuntipiCompose(raw, "app")
	if strings.Contains(out, "tipi_main_network") || strings.Contains(out, "networks:") {
		t.Fatalf("runtipi network reference should be stripped:\n%s", out)
	}
	if strings.Contains(out, "version:") {
		t.Fatalf("obsolete version key should be stripped:\n%s", out)
	}
	if !strings.Contains(out, "  app:\n    image: example/app\n    ports:") {
		t.Fatalf("unexpected service output:\n%s", out)
	}
	if !strings.Contains(out, "  db:\n    image: postgres\n") {
		t.Fatalf("db service should stay:\n%s", out)
	}
}

func TestNormalizeGitHubRawAndSSRFGuard(t *testing.T) {
	got, err := normalizeGitHubRawURL("https://github.com/user/repo/blob/main/docker-compose.yml")
	if err != nil || got != "https://raw.githubusercontent.com/user/repo/main/docker-compose.yml" {
		t.Fatalf("unexpected raw URL: %q err=%v", got, err)
	}
	if err := validatePublicHTTPS(context.Background(), "https://127.0.0.1/docker-compose.yml"); err == nil {
		t.Fatal("loopback IP must be blocked")
	}
	if err := validatePublicHTTPS(context.Background(), "https://192.168.1.1/docker-compose.yml"); err == nil {
		t.Fatal("private IP must be blocked")
	}
	if _, err := normalizeGitHubRawURL("http://example.com/compose.yml"); err == nil {
		t.Fatal("non-https URL must be rejected")
	}
	for _, raw := range []string{"100.64.0.1", "100.100.100.100", "169.254.1.1", "::1", "fe80::1", "fd00::1"} {
		if isPublicIP(net.ParseIP(raw)) {
			t.Errorf("%s must not be treated as public", raw)
		}
	}
	for _, raw := range []string{"1.1.1.1", "93.184.216.34", "2606:4700:4700::1111"} {
		if !isPublicIP(net.ParseIP(raw)) {
			t.Errorf("%s should be public", raw)
		}
	}
}

func TestResolveComposeVars(t *testing.T) {
	in := `services:
  web:
    environment:
      - APP_PASSWORD=${APP_PASSWORD:?Missing app password}
      - KEEP=${FOO:-keep}
      - ESC=$${SHELL}
      - PLAIN=$APP_PASSWORD
      - NET=${APP_BITCOIN_NETWORK}
      - DIR=${APP_LIGHTNING_NODE_DATA_DIR}:/lnd:ro
`
	out := resolveComposeVars(in, "node-red-standalone")
	if strings.Contains(out, "${APP_PASSWORD") || strings.Contains(out, "=:?") {
		t.Fatalf("required variable left unresolved:\n%s", out)
	}
	if !strings.Contains(out, "KEEP=keep") {
		t.Fatalf("explicit default must win:\n%s", out)
	}
	if !strings.Contains(out, "ESC=$${SHELL}") {
		t.Fatalf("$$ escape must stay untouched:\n%s", out)
	}
	if !strings.Contains(out, "NET=mainnet") || !strings.Contains(out, "DIR=./data:/lnd:ro") {
		t.Fatalf("type defaults not applied:\n%s", out)
	}
	// Secrets are random per installation (never derived from the public
	// slug/name), while repeated uses of one variable in a file match.
	first := resolveComposeVars(in, "node-red-standalone")
	if first == out {
		t.Fatal("secret placeholder must not be deterministic across installations")
	}
	val := ""
	for _, line := range strings.Split(out, "\n") {
		if idx := strings.Index(line, "APP_PASSWORD="); idx >= 0 {
			val = strings.TrimSpace(line[idx+len("APP_PASSWORD="):])
		}
	}
	if len(val) < 20 || !strings.HasPrefix(val, "hc") {
		t.Fatalf("unexpected generated secret: %q\n%s", val, out)
	}
}

func TestSanitizeUmbrelOddIndentAndEnvFile(t *testing.T) {
	raw := `services:
   app_proxy:
      environment:
         APP_HOST: minio_web_1
         APP_PORT: 9011

   web:
      image: quay.io/minio/minio:test
      env_file:
         - ./data/settings.env
      environment:
         MINIO_ROOT_PASSWORD: "$APP_PASSWORD"
`
	out := sanitizeUmbrelCompose(raw, "minio", 9010)
	if strings.Contains(out, "app_proxy") || strings.Contains(out, "APP_HOST") {
		t.Fatalf("indented app_proxy block must be stripped:\n%s", out)
	}
	if strings.Contains(out, "env_file") || strings.Contains(out, "settings.env") {
		t.Fatalf("missing env_file reference must be dropped:\n%s", out)
	}
	if strings.Contains(out, "$APP_PASSWORD") {
		t.Fatalf("plain variable must be resolved:\n%s", out)
	}
	if !strings.Contains(out, `"9010:9011"`) {
		t.Fatalf("app port should be published at the template's own indentation:\n%s", out)
	}
}

func TestSanitizeRuntipiEnvListAndTypo(t *testing.T) {
	raw := `services:
  app:
    image: example/app
    network-mode: host
    environment:
      - HOMEPAGE_ALLOWED_HOSTS: localhost,localhost
      - TZ: Europe/Istanbul
`
	out := sanitizeRuntipiCompose(raw, "homepage")
	if !strings.Contains(out, "- HOMEPAGE_ALLOWED_HOSTS=localhost,localhost") {
		t.Fatalf("list-of-maps environment must become KEY=value:\n%s", out)
	}
	if !strings.Contains(out, "network_mode: host") || strings.Contains(out, "network-mode") {
		t.Fatalf("network-mode typo must be repaired:\n%s", out)
	}
}

func TestRuntipiDependsRepairAndYAMLDefaults(t *testing.T) {
	raw := `services:
  app:
    image: example/app
    depends_on:
      - db
    environment:
      - A=${X:-[]}
  app-db:
    image: postgres
`
	out := sanitizeRuntipiCompose(raw, "app")
	if !strings.Contains(out, "- app-db") {
		t.Fatalf("depends_on should point at the closest real service:\n%s", out)
	}
	if strings.Contains(out, "- db\n") {
		t.Fatalf("undefined dependency must not remain:\n%s", out)
	}
	if !strings.Contains(out, `A="[]"`) {
		t.Fatalf("list-looking defaults must be quoted:\n%s", out)
	}
}

func TestResetDetailsClearsCache(t *testing.T) {
	c := NewCommunityClient()
	key := [2]string{"casaos", "app"}
	c.details[key] = detailCache{detail: CommunityDetail{Version: "1.0"}}
	c.ResetDetails()
	c.mu.Lock()
	n := len(c.details)
	c.mu.Unlock()
	if n != 0 {
		t.Fatalf("ResetDetails left %d cached details", n)
	}
}
