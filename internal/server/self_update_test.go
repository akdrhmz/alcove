package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPanelReleaseVerification(t *testing.T) {
	const name = "alcove-linux-amd64"
	const version = "0.1.54"
	const marker = "<!-- alcove-panel-update: patch-compatible -->"
	valid := panelAsset{Name: name, URL: assetURLBase + "v" + version + "/" + name, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("abc"))), Size: 3, State: "uploaded"}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		fail   bool
	}{
		{"valid", func(map[string]any) {}, false},
		{"unmarked", func(m map[string]any) { m["body"] = "no marker" }, true},
		{"draft", func(m map[string]any) { m["draft"] = true }, true},
		{"prerelease", func(m map[string]any) { m["prerelease"] = true }, true},
		{"wrong tag", func(m map[string]any) { m["tag_name"] = "v0.1.55" }, true},
		{"wrong source", func(m map[string]any) {
			a := valid
			a.URL = "https://example.invalid/file"
			m["assets"] = []panelAsset{a}
		}, true},
		{"no digest", func(m map[string]any) { a := valid; a.Digest = ""; m["assets"] = []panelAsset{a} }, true},
		{"duplicate", func(m map[string]any) { m["assets"] = []panelAsset{valid, valid} }, true},
		{"excess size", func(m map[string]any) { a := valid; a.Size = maxUpdateBytes + 1; m["assets"] = []panelAsset{a} }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := map[string]any{"tag_name": "v" + version, "body": marker, "assets": []panelAsset{valid}}
			tc.change(m)
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			a, err := selectPanelAsset(bytes.NewReader(b), version, name)
			if (err != nil) != tc.fail || err == nil && a != valid {
				t.Fatalf("asset=%+v err=%v", a, err)
			}
		})
	}
	for _, input := range []string{"ab", "abd", "abcd", "abc"} {
		err := copyVerifiedAsset(&bytes.Buffer{}, strings.NewReader(input), valid)
		if (err == nil) != (input == "abc") {
			t.Fatalf("payload %q: %v", input, err)
		}
	}
	for _, v := range []string{"0.1.53", "0.1.52", "0.2.0", "0.1.54-rc.1", "0.1.054", "0.1.54/"} {
		if eligiblePatch("0.1.53", v) {
			t.Fatalf("ineligible release allowed: %s", v)
		}
	}
	if !eligiblePatch("0.1.53", version) || updateAssetName("arm", "7,hardfloat") != "alcove-linux-armv7" || updateAssetName("arm", "6") != "" {
		t.Fatal("release/architecture selection failed")
	}
}

func TestPanelUpdateSwapAndRollback(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("failure=%v", fail), func(t *testing.T) {
			root := t.TempDir()
			target := filepath.Join(root, "alcove")
			candidate := filepath.Join(root, "candidate")
			backup := filepath.Join(root, "previous")
			for p, v := range map[string]string{target: "old", candidate: "new"} {
				if err := os.WriteFile(p, []byte(v), 0700); err != nil {
					t.Fatal(err)
				}
			}
			var calls []string
			err := swapAndCheck(target, candidate, backup, "0.1.53", "0.1.54", func(want string) error {
				calls = append(calls, want)
				b, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				if want == "0.1.54" {
					if string(b) != "new" {
						t.Fatal("new binary not installed")
					}
					if fail {
						return errors.New("unhealthy listener")
					}
				} else if string(b) != "old" {
					t.Fatal("old binary not restored")
				}
				return nil
			})
			if fail {
				if err == nil || !reflect.DeepEqual(calls, []string{"0.1.54", "0.1.53"}) {
					t.Fatalf("rollback: %v %v", calls, err)
				}
			} else if err != nil || !reflect.DeepEqual(calls, []string{"0.1.54"}) {
				t.Fatalf("update: %v %v", calls, err)
			}
		})
	}
}

func TestPanelUpdateRequiresAuthenticatedAdministrator(t *testing.T) {
	_, h := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/system/alcove-update", strings.NewReader(`{"version":"0.1.54","password":"fixture"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous call: %d", rec.Code)
	}
}
