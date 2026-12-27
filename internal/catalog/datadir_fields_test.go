package catalog

import (
	"strings"
	"testing"
)

func TestApplyAppDataDirKnownApps(t *testing.T) {
	immich := "services:\n  immich:\n    volumes:\n      - immich_upload:/data\n      - immich_pg19:/var/lib/postgresql\n"
	got := ApplyAppDataDir(immich, "immich", "/srv/fotograflar")
	if !strings.Contains(got, `"/srv/fotograflar:/data"`) {
		t.Fatalf("immich mount not replaced: %s", got)
	}
	if !strings.Contains(got, "immich_pg19:/var/lib/postgresql") {
		t.Fatalf("database volume must stay untouched: %s", got)
	}
	nav := "services:\n  n:\n    volumes:\n      - navidrome_music:/music:ro\n"
	got = ApplyAppDataDir(nav, "navidrome", "/srv/muzik")
	if !strings.Contains(got, `"/srv/muzik:/music:ro"`) {
		t.Fatalf("read-only mode lost: %s", got)
	}
	// Empty directory and unknown app leave the YAML untouched.
	if ApplyAppDataDir(immich, "immich", "") != immich {
		t.Fatal("empty dir changed compose")
	}
	if ApplyAppDataDir(immich, "unknown", "/srv/x") != immich {
		t.Fatal("unknown app changed compose")
	}
	// An edited custom source is not overwritten by a mismatched mapping.
	custom := "services:\n  x:\n    volumes:\n      - /my/custom:/data\n"
	if ApplyAppDataDir(custom, "immich", "/srv/other") != custom {
		t.Fatal("custom source was rewritten")
	}
}

func TestDataDirFieldFor(t *testing.T) {
	for _, id := range []string{"jellyfin", "immich", "navidrome", "qbittorrent", "paperless-ngx", "homeassistant"} {
		if f, ok := DataDirFieldFor(id); !ok || f.LabelTR == "" || f.Target == "" {
			t.Errorf("%s: missing data dir field: %+v", id, f)
		}
	}
	if _, ok := DataDirFieldFor("does-not-exist"); ok {
		t.Fatal("unknown app returned data dir field")
	}
}
