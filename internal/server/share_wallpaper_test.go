package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareErrorUsesConfiguredWallpaperAndFooter(t *testing.T) {
	srv, h := newTestServer(t)
	img := []byte("\xff\xd8\xff\xe0share-wallpaper-jpeg")
	if err := os.WriteFile(filepath.Join(srv.cfg.DataDir, "wallpaper.jpg"), img, 0o600); err != nil {
		t.Fatal(err)
	}
	prefs := srv.store.GetPrefs()
	prefs.Wallpaper = "custom"
	prefs.WallpaperURL = "/api/wallpaper?v=1"
	prefs.Accent = "emerald"
	prefs.WallpaperDim = 4
	if _, err := srv.store.SavePrefs(prefs); err != nil {
		t.Fatal(err)
	}

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	rec := get("/s/olmayan-paylasim")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing share status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`data-wallpaper="custom"`,
		`class="bg-custom-img" src="/s/bg"`,
		`Güvenli doğrudan paylaşım · Alcove`,
		`data-accent="emerald"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing share error HTML lacks %q", want)
		}
	}
	htmlOpen := shareHTMLTag(body)
	if !strings.Contains(htmlOpen, `data-wallpaper="custom"`) {
		t.Fatal("missing share error fell back to aurora instead of the configured custom wallpaper")
	}

	bg := get("/s/bg")
	if bg.Code != http.StatusOK {
		t.Fatalf("public share wallpaper status = %d: %s", bg.Code, bg.Body.String())
	}
	if !bytes.Equal(bg.Body.Bytes(), img) {
		t.Fatal("public share wallpaper bytes differ from the uploaded wallpaper")
	}
	if ct := bg.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("public share wallpaper content type = %q", ct)
	}

	prefs.Wallpaper = "aurora"
	prefs.WallpaperURL = ""
	if _, err := srv.store.SavePrefs(prefs); err != nil {
		t.Fatal(err)
	}
	if bg = get("/s/bg"); bg.Code != http.StatusNotFound {
		t.Fatalf("public wallpaper should be unavailable without custom wallpaper, got %d", bg.Code)
	}
	rec = get("/s/olmayan-paylasim")
	body = rec.Body.String()
	htmlOpen = shareHTMLTag(body)
	if strings.Contains(body, `<img class="bg-custom-img"`) || !strings.Contains(htmlOpen, `data-wallpaper="aurora"`) {
		t.Fatalf("non-custom share error should use aurora background: %s", htmlOpen)
	}
}

func shareHTMLTag(body string) string {
	start := strings.Index(body, "<html")
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], ">")
	if end < 0 {
		return ""
	}
	return body[start : start+end+1]
}
