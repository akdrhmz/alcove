package catalog

import "testing"

func TestBundledTemplatesCarryReleaseVersions(t *testing.T) {
	items := All()
	if len(items) != len(bundledVersions) {
		t.Fatalf("bundled templates=%d versions=%d", len(items), len(bundledVersions))
	}
	for _, it := range items {
		if it.Version == "" || versionValue.FindString(it.Version) != it.Version {
			t.Errorf("%s: missing or invalid version %q", it.ID, it.Version)
		}
	}
}
