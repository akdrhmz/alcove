package catalog

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type listTransport func(*http.Request) (*http.Response, error)

func (f listTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestLastSuccessfulCatalog(t *testing.T) {
	c := NewCommunityClient()
	calls := 0
	c.http.Transport = listTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 {
			return nil, errors.New("offline")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`[{"name":"media","type":"dir"}]`))}, nil
	})
	a, at, err := c.List(t.Context(), "umbrel", false)
	if err != nil || len(a) != 1 || at.IsZero() || !c.HasPackage("umbrel", "media") || c.HasPackage("casaos", "media") {
		t.Fatal(a, at, err)
	}
	if _, ts, err := c.List(t.Context(), "umbrel", false); ts != at || err != nil || calls != 1 {
		t.Fatal(ts, err, calls)
	}
	if b, ts, err := c.List(t.Context(), "umbrel", true); ts != at || err == nil || len(b) != 1 || calls != 2 {
		t.Fatal(ts, err, calls)
	}
	if b, ts, err := c.List(t.Context(), "umbrel", false); err == nil || ts != at || len(b) != 1 || calls != 2 {
		t.Fatal("cache lost failed refresh state")
	}
	if b, _, err := c.List(t.Context(), "invalid", true); err == nil || len(b) > 0 || calls != 2 {
		t.Fatal("source fallback")
	}
}

func TestPreviewVersion(t *testing.T) {
	c := NewCommunityClient()
	c.http.Transport = listTransport(func(r *http.Request) (*http.Response, error) {
		body := "services: {}\n"
		switch {
		case strings.HasSuffix(r.URL.Path, "umbrel-app.yml"):
			body = "version: 1.2.3\n"
		case strings.HasSuffix(r.URL.Path, "config.json"):
			body = `{"version":"1.2.3"}`
		case strings.Contains(r.URL.Path, "CasaOS-AppStore"):
			body += "x-casaos:\n  version: 1.2.3\n"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, src := range []string{"umbrel", "casaos", "runtipi"} {
		d, err := c.FetchDetail(t.Context(), src, "video")
		if err != nil || d.Version != "1.2.3" || c.PreviewVersion(src, "video", d.Compose) != d.Version {
			t.Fatal(src, err, d.Version)
		}
		if c.PreviewVersion(src, "video", d.Compose+"# edited") != "" || c.PreviewVersion(src, "other", d.Compose) != "" {
			t.Fatal("attributed an unrelated template")
		}
	}
}
