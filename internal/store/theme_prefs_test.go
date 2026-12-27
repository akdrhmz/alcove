package store

import "testing"

func TestThemePrefsAllowNewAccentsAndWallpapers(t *testing.T) {
	accents := []string{"sky", "cyan", "blue", "indigo", "violet", "fuchsia", "rose", "red", "coral", "amber", "yellow", "lime", "green", "emerald", "teal", "slate"}
	if len(accents) != 16 {
		t.Fatalf("expected 16 accents, have %d", len(accents))
	}
	for _, accent := range accents {
		p := normalizePrefs(Preferences{Accent: accent, Theme: "dark", Locale: "tr", Wallpaper: "aurora"})
		if p.Accent != accent {
			t.Fatalf("accent %q reset to %q", accent, p.Accent)
		}
	}
	wallpapers := []string{"aurora", "midnight", "nordic", "sunset", "forest", "ocean", "violet", "sand", "meadow", "peach", "lavender", "dune", "lagoon", "ember", "plum", "pine"}
	if len(wallpapers) != 16 {
		t.Fatalf("expected 16 wallpapers, have %d", len(wallpapers))
	}
	for _, wp := range wallpapers {
		p := normalizePrefs(Preferences{Accent: "sky", Theme: "light", Locale: "tr", Wallpaper: wp})
		if p.Wallpaper != wp {
			t.Fatalf("wallpaper %q reset to %q", wp, p.Wallpaper)
		}
	}
	p := normalizePrefs(Preferences{Theme: "dark", Accent: "fuchsia", Locale: "tr", Wallpaper: "violet", GlassBlur: 24, WallpaperDim: 14, GlassOpacity: 64})
	if p.GlassBlur != 24 || p.WallpaperDim != 14 || p.GlassOpacity != 64 {
		t.Fatalf("glass values not preserved: blur=%d dim=%d opacity=%d", p.GlassBlur, p.WallpaperDim, p.GlassOpacity)
	}
	if got := normalizePrefs(Preferences{Accent: "bogus", Wallpaper: "bogus"}); got.Accent != "sky" || got.Wallpaper != "aurora" {
		t.Fatalf("invalid values not normalized to defaults: %q %q", got.Accent, got.Wallpaper)
	}
}
