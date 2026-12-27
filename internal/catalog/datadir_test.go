package catalog

import (
	"strings"
	"testing"
)

func TestRenderDataDirAndValidation(t *testing.T) {
	tpl := AppTemplate{ID: "jellyfin", DefaultPort: 8096, Compose: `services:
  jellyfin:
    image: jellyfin/jellyfin:latest
    volumes:
      - jellyfin_config:/config
      - jellyfin_media:/media
volumes:
  jellyfin_config:
  jellyfin_media:
`}
	def := RenderCompose(tpl, 0, "")
	if !strings.Contains(def, "- jellyfin_media:/media") || !strings.Contains(def, "\n  jellyfin_media:") {
		t.Fatalf("default render changed: %s", def)
	}
	custom := RenderCompose(tpl, 0, "/srv/Medya Arşivi")
	if !strings.Contains(custom, `- "/srv/Medya Arşivi:/media"`) {
		t.Fatalf("custom media missing: %s", custom)
	}
	if strings.Contains(custom, "jellyfin_media") {
		t.Fatalf("unused media volume remained: %s", custom)
	}
	if !strings.Contains(custom, "\n  jellyfin_config:") {
		t.Fatalf("other volumes were removed: %s", custom)
	}

	placeholder := AppTemplate{DefaultPort: 8080, Compose: "services:\n  x:\n    volumes:\n      - \"{{DATA_DIR:data}}:/data\"\n"}
	if got := RenderCompose(placeholder, 0, ""); !strings.Contains(got, `"data:/data"`) {
		t.Fatalf("placeholder default: %s", got)
	}
	if got := RenderCompose(placeholder, 0, "/srv/data"); !strings.Contains(got, `"/srv/data:/data"`) {
		t.Fatalf("placeholder custom: %s", got)
	}

	for _, good := range []string{"", "/srv/media", "/srv/Medya Arşivi"} {
		if err := ValidateDataDir(good); err != nil {
			t.Errorf("good data dir %q rejected: %v", good, err)
		}
	}
	for _, bad := range []string{"relative/path", "/", "/srv/media/", "/srv/../media", "/srv/a:b", "/srv/a\"b", "/srv/a$b", "/srv/a\nb"} {
		if err := ValidateDataDir(bad); err == nil {
			t.Errorf("bad data dir %q accepted", bad)
		}
	}
}
