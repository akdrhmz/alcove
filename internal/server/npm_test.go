package server

import (
	"testing"

	"github.com/akdrhmz/alcove/internal/docker"
)

func TestMatchNPMHostsByNameIPHostAndPort(t *testing.T) {
	containers := []docker.Container{
		{ID: "c1", Name: "filebrowser", State: "running"},
		{ID: "c2", Name: "arcane", State: "running"},
		{ID: "c3", Name: "adguard", State: "running"},
		{ID: "c4", Name: "paperless-webserver", State: "running", Ports: []docker.PortBinding{{PrivatePort: 8000, PublicPort: 8000}}},
		{ID: "c5", Name: "freshrss", State: "running", ComposeService: "freshrss"},
	}
	details := map[string]docker.ContainerDetail{
		"c2": {ID: "c2", Name: "arcane", Networks: []docker.NetworkEndpoint{{Name: "net", IPAddress: "172.30.0.40"}}},
		"c3": {ID: "c3", Name: "adguard", NetworkMode: "host", ExposedPorts: []int{3000, 80, 53}},
	}
	hosts := []npmProxyHost{
		{ID: 1, DomainNames: []string{"files.example.com"}, ForwardHost: "filebrowser", ForwardPort: 80, Enabled: true},
		{ID: 2, DomainNames: []string{"arcane.example.com"}, ForwardHost: "172.30.0.40", ForwardPort: 3552, Enabled: true},
		{ID: 3, DomainNames: []string{"adguard.example.com"}, ForwardHost: "172.30.0.1", ForwardPort: 3000, Enabled: true},
		{ID: 4, DomainNames: []string{"paperless.example.com"}, ForwardHost: "172.30.0.1", ForwardPort: 8000, Enabled: true},
		{ID: 5, DomainNames: []string{"feed.example.com"}, ForwardHost: "freshrss", ForwardPort: 80, Enabled: true},
		{ID: 6, DomainNames: []string{"off.example.com"}, ForwardHost: "adguard", ForwardPort: 80, Enabled: false},
		{ID: 7, DomainNames: []string{"unknown.example.com"}, ForwardHost: "nowhere", ForwardPort: 1234, Enabled: true},
		{ID: 8, DomainNames: []string{"dup.example.com"}, ForwardHost: "filebrowser", ForwardPort: 80, Enabled: true},
	}
	got := matchNPMHosts(hosts, containers, details)
	if len(got) != 5 {
		t.Fatalf("want 5 mappings, got %d: %+v", len(got), got)
	}
	want := map[string]string{"c1": "files.example.com", "c2": "arcane.example.com", "c3": "adguard.example.com", "c4": "paperless.example.com", "c5": "feed.example.com"}
	for _, m := range got {
		if want[m.ContainerID] != m.Domain {
			t.Errorf("container %s mapped to %q, want %q", m.ContainerID, m.Domain, want[m.ContainerID])
		}
	}
}

func TestCollectNPMExternalsSkipsMappedAndSelf(t *testing.T) {
	hosts := []npmProxyHost{
		{ID: 1, DomainNames: []string{"files.example.com"}, ForwardHost: "filebrowser", ForwardPort: 80, Enabled: true},
		{ID: 2, DomainNames: []string{"alcove.example.com"}, ForwardHost: "172.30.0.1", ForwardPort: 18080, Enabled: true},
		{ID: 3, DomainNames: []string{"cockpit.example.com"}, ForwardHost: "172.30.0.1", ForwardPort: 9090, Enabled: true},
		{ID: 4, DomainNames: []string{"s.example.com"}, ForwardHost: "172.30.0.1", ForwardPort: 8137, Enabled: true},
		{ID: 5, DomainNames: []string{"off.example.com"}, ForwardHost: "172.30.0.1", ForwardPort: 9999, Enabled: false},
	}
	mappings := []npmMapping{{ContainerID: "c1", ContainerName: "filebrowser", Domain: "files.example.com"}}
	got := collectNPMExternals(hosts, mappings, 18080)
	if len(got) != 2 {
		t.Fatalf("want 2 externals, got %d: %+v", len(got), got)
	}
	if got[0].Name != "Cockpit" || got[0].Domain != "cockpit.example.com" {
		t.Errorf("unexpected first external: %+v", got[0])
	}
	if got[1].Name != "Kısa Link" || got[1].Domain != "s.example.com" {
		t.Errorf("unexpected second external: %+v", got[1])
	}
}
