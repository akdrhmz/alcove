package updater

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestManifestHeadAndGetBearerFallback(t *testing.T) {
	type exchange struct {
		method, token string
		status        int
		digest        string
	}
	const digest = "sha256:fixture"
	for _, tc := range []struct {
		name      string
		steps     []exchange
		wantCalls int
		wantError bool
	}{
		{"head only", []exchange{{"HEAD", "", 200, digest}}, 0, false},
		{"head bearer", []exchange{{"HEAD", "", 401, ""}, {"HEAD", "Bearer fixture", 200, digest}}, 1, false},
		{"get bearer after 405", []exchange{{"HEAD", "", 405, ""}, {"GET", "", 401, ""}, {"GET", "Bearer fixture", 200, digest}}, 1, false},
		{"get bearer after no digest", []exchange{{"HEAD", "", 200, ""}, {"GET", "", 401, ""}, {"GET", "Bearer fixture", 200, digest}}, 1, false},
		{"get reuses token", []exchange{{"HEAD", "", 401, ""}, {"HEAD", "Bearer fixture", 405, ""}, {"GET", "Bearer fixture", 200, digest}}, 1, false},
		{"no retry loop", []exchange{{"HEAD", "", 405, ""}, {"GET", "", 401, ""}, {"GET", "Bearer fixture", 401, ""}}, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var got []string
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				i := len(got)
				got = append(got, r.Method+"/"+r.Header.Get("Authorization"))
				mu.Unlock()
				if i >= len(tc.steps) || r.URL.Path != "/v2/org/image/manifests/latest" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				step := tc.steps[i]
				if step.status == 401 {
					w.Header().Set("WWW-Authenticate", `Bearer realm="https://registry.example/token",service="registry"`)
				}
				w.Header().Set("Docker-Content-Digest", step.digest)
				w.WriteHeader(step.status)
			}))
			defer srv.Close()
			calls := 0
			actual, err := fetchManifestDigest(t.Context(), srv.Client(), ImageRef{
				Registry: strings.TrimPrefix(srv.URL, "https://"), Repository: "org/image", Tag: "latest",
			}, func(_ context.Context, ch bearerChallenge) (string, error) {
				calls++
				if ch.Realm != "https://registry.example/token" || ch.Service != "registry" || ch.Scope != "repository:org/image:pull" {
					t.Fatalf("unexpected challenge: %+v", ch)
				}
				return "fixture", nil
			})
			var want []string
			for _, step := range tc.steps {
				want = append(want, step.method+"/"+step.token)
			}
			mu.Lock()
			defer mu.Unlock()
			if !reflect.DeepEqual(got, want) || calls != tc.wantCalls {
				t.Fatalf("requests=%v, token calls=%d; want %v, %d", got, calls, want, tc.wantCalls)
			}
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "401") {
					t.Fatalf("want bounded 401 failure, got digest=%q, err=%v", actual, err)
				}
			} else if err != nil || actual != digest {
				t.Fatalf("digest=%q, err=%v", actual, err)
			}
		})
	}
}
