package server

import (
	"testing"

	"github.com/akdrhmz/alcove/internal/docker"
)

func TestDetectProxyContainersPriorityAndClassification(t *testing.T) {
	containers := []docker.Container{
		{ID: "a", Name: "adguard", Image: "adguard/adguardhome:latest", State: "running"},
		{ID: "n", Name: "nginx-web", Image: "nginx:1.27", State: "running", Ports: []docker.PortBinding{{PrivatePort: 80, PublicPort: 443}}},
		{ID: "st", Name: "statusd", Image: "nginx:alpine", State: "running", Ports: []docker.PortBinding{{PrivatePort: 80, PublicPort: 8099}}},
		{ID: "c", Name: "caddy", Image: "caddy:2.8", State: "running"},
		{ID: "t", Name: "traefik", Image: "traefik:v3.1", State: "running"},
		{ID: "p", Name: "nginx-proxy-manager", Image: "jc21/nginx-proxy-manager:latest", State: "running"},
		{ID: "s", Name: "stopped-traefik", Image: "traefik:v3", State: "exited"},
	}
	got := detectProxyContainers(containers)
	if len(got) != 4 {
		t.Fatalf("want 4 proxy containers, got %d: %+v", len(got), got)
	}
	want := []string{"npm", "traefik", "caddy", "nginx"}
	for i, typ := range want {
		if got[i].Type != typ {
			t.Errorf("detected[%d] type = %q, want %q", i, got[i].Type, typ)
		}
		if got[i].Label == "" || !got[i].Supported {
			t.Errorf("detection missing label/support: %+v", got[i])
		}
	}
	if got[0].Container != "nginx-proxy-manager" {
		t.Errorf("npm container = %q", got[0].Container)
	}
}

func TestChooseProxyEffectiveAutoAndManual(t *testing.T) {
	traefikOnly := []proxyDetection{{Type: "traefik"}}
	cases := []struct {
		name      string
		pref      string
		detected  []proxyDetection
		npmConfig bool
		want      string
	}{
		{"auto picks traefik", "auto", traefikOnly, false, "traefik"},
		{"manual overrides detection", "caddy", traefikOnly, false, "caddy"},
		{"invalid pref falls back to auto", "apache", traefikOnly, false, "traefik"},
		{"manual npm without credentials", "npm", traefikOnly, false, "npm"},
		{"unconfigured npm skipped for traefik", "auto", []proxyDetection{{Type: "traefik"}, {Type: "npm"}}, false, "traefik"},
		{"configured npm beats traefik", "auto", []proxyDetection{{Type: "npm"}, {Type: "traefik"}}, true, "npm"},
		{"configured npm with detection", "auto", []proxyDetection{{Type: "npm"}, {Type: "nginx"}}, true, "npm"},
		{"configured npm without containers", "auto", nil, true, "npm"},
		{"nothing detected", "auto", nil, false, ""},
	}
	for _, tc := range cases {
		if got := chooseProxyEffective(tc.pref, tc.detected, tc.npmConfig); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestParseTraefikLabels(t *testing.T) {
	labels := map[string]string{
		"traefik.enable":                                     "true",
		"traefik.http.routers.app.rule":                      "Host(`app.example.com`) || Host(`www.example.com`)",
		"traefik.http.routers.app.service":                   "app",
		"traefik.http.services.app.loadbalancer.server.port": "8080",
	}
	got := parseTraefikHosts(labels)
	if len(got) != 2 || got[0] != "app.example.com" || got[1] != "www.example.com" {
		t.Fatalf("hosts = %v", got)
	}
	labels["traefik.enable"] = "false"
	if got := parseTraefikHosts(labels); len(got) != 0 {
		t.Fatalf("disabled container returned hosts: %v", got)
	}
}

func TestParseCaddyLabelAndCaddyfile(t *testing.T) {
	labels := map[string]string{
		"caddy":   "blog.example.com {\n reverse_proxy 172.30.0.5:8080\n}",
		"caddy_1": "docs.example.com {\n reverse_proxy wiki:3000\n}",
	}
	hosts := parseCaddyLabelHosts(labels)
	if len(hosts) != 2 || hosts[0] != "blog.example.com" || hosts[1] != "docs.example.com" {
		t.Fatalf("caddy label hosts = %v", hosts)
	}
	content := `
(snippet) {
	encode gzip
}
app.example.com {
	reverse_proxy app:8080
}
static.example.com {
	root * /srv
	file_server
}
`
	routes := parseCaddyfile(content)
	if len(routes) != 1 {
		t.Fatalf("caddy routes = %+v", routes)
	}
	if routes[0].Domain != "app.example.com" || routes[0].Host != "app" || routes[0].Port != 8080 {
		t.Fatalf("unexpected caddy route: %+v", routes[0])
	}
}

func TestParseNginxConfigWithUpstream(t *testing.T) {
	cfg := `
upstream paperless {
	server 172.30.0.9:8000;
}
server {
	listen 80;
	server_name docs.example.com files.example.com;
	location / {
		proxy_pass http://paperless;
	}
}
`
	routes := parseNginxConfig(cfg)
	if len(routes) != 2 {
		t.Fatalf("nginx routes = %+v", routes)
	}
	for _, r := range routes {
		if r.Host != "172.30.0.9" || r.Port != 8000 {
			t.Fatalf("unexpected nginx target: %+v", r)
		}
	}
}

func TestProxyRoutesToMappingsByNameAndIP(t *testing.T) {
	containers := []docker.Container{
		{ID: "c1", Name: "/arcane", State: "running"},
		{ID: "c2", Name: "/filebrowser", State: "running"},
	}
	details := map[string]docker.ContainerDetail{
		"c1": {ID: "c1", Networks: []docker.NetworkEndpoint{{IPAddress: "172.30.0.40"}}},
	}
	routes := []proxyRoute{
		{Domain: "arcane.example.com", Host: "172.30.0.40", Port: 3552},
		{Domain: "files.example.com", Host: "filebrowser", Port: 80},
	}
	got := proxyRoutesToMappings(routes, containers, details)
	if len(got) != 2 {
		t.Fatalf("mappings = %+v", got)
	}
	byID := map[string]npmMapping{}
	for _, m := range got {
		byID[m.ContainerID] = m
	}
	if byID["c1"].Domain != "arcane.example.com" || byID["c2"].Domain != "files.example.com" {
		t.Fatalf("unexpected mappings: %+v", got)
	}
}
