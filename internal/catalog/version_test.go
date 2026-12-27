package catalog

import (
	"os"
	"testing"
)

func TestPackageVersion(t *testing.T) {
	for _, tc := range []struct{ source, body, want string }{
		{"casaos", "version: '3.8'\nservices:\n  db:\n    image: postgres:17\nx-casaos:\n  version: \"2.10.0\" # app", "2.10.0"},
		{"casaos", "version: '3.8'\nx-casaos:\n  title:\n    version: 7.0\nother:\n  version: 9.0", ""},
		{"umbrel", "name: Demo\nversion: '1.3.4'", "1.3.4"},
		{"umbrel", "description: |\n  version: 9.0", ""},
		{"runtipi", `{"tipi_version":451,"version":"v2.1.0"}`, "v2.1.0"},
		{"runtipi", `{"version":"<bad>"}`, ""},
	} {
		if got := packageVersion(tc.source, tc.body); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.source, got, tc.want)
		}
	}
}

func TestVersionRejectsInvalidPackageBeforeFetch(t *testing.T) {
	client := &CommunityClient{}
	for _, pair := range [][2]string{{"other", "app"}, {"umbrel", ""}, {"casaos", "../app"}, {"casaos", "foo..bar"}, {"runtipi", "a/b"}} {
		if _, err := client.Version(t.Context(), pair[0], pair[1]); err == nil {
			t.Errorf("invalid package accepted by Version: %v", pair)
		}
		if _, err := client.FetchDetail(t.Context(), pair[0], pair[1]); err == nil {
			t.Errorf("invalid package accepted by FetchDetail: %v", pair)
		}
	}
	// Dotted IDs like "draw.io" must pass ID validation consistently (not fail with "geçersiz uygulama kimliği").
	if _, err := client.FetchDetail(t.Context(), "other", "draw.io"); err == nil || err.Error() == "geçersiz uygulama kimliği" {
		t.Errorf("dotted ID rejected as invalid ID: %v", err)
	}
}

func TestLiveStoreVersions(t *testing.T) {
	if os.Getenv("ALCOVE_TEST_PUBLIC_CATALOG") != "1" {
		t.Skip("optional public metadata read")
	}
	client := NewCommunityClient()
	for _, pair := range [][2]string{{"casaos", "Jellyfin"}, {"umbrel", "jellyfin"}, {"runtipi", "jellyfin"}, {"runtipi", "immich"}} {
		v, err := client.Version(t.Context(), pair[0], pair[1])
		if err != nil || v == "" {
			t.Errorf("%v: %v (version %q)", pair, err, v)
		} else {
			t.Log(pair, v)
		}
	}
}
