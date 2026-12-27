package store

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testAvatarPNG(t *testing.T, size int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestProfileIdentityAndAvatarValidation(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetupAdminWithRecovery("Kadir", "parola-123"); err != nil {
		t.Fatal(err)
	}
	p, err := s.UpdateOwnProfile("Kadir", ProfileUpdate{
		Username:    "Kadir",
		DisplayName: "Kadir Hamza",
		Avatar:      "preset:aurora",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Username != "Kadir" || p.DisplayName != "Kadir Hamza" || p.Avatar != "preset:aurora" {
		t.Fatalf("unexpected profile: %+v", p)
	}
	// Display name and preset avatar save without a current password.
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.ProfileFor("kadir")
	if got.DisplayName != "Kadir Hamza" || got.Avatar != "preset:aurora" {
		t.Fatalf("profile not persisted: %+v", got)
	}

	upload := testAvatarPNG(t, 256)
	p, err = s.UpdateOwnProfile("Kadir", ProfileUpdate{Username: "Kadir", DisplayName: "Kadir", Avatar: upload})
	if err != nil {
		t.Fatalf("256px upload rejected: %v", err)
	}
	if p.Avatar != upload {
		t.Fatal("uploaded avatar not stored")
	}
	for _, bad := range []string{
		"preset:yok",
		"data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=",
		testAvatarPNG(t, 128),
		"data:image/png;base64,AAAA",
	} {
		if _, err := s.UpdateOwnProfile("Kadir", ProfileUpdate{Username: "Kadir", Avatar: bad}); err == nil {
			t.Fatalf("invalid avatar accepted: %.40q", bad)
		}
	}
	if _, err := s.UpdateOwnProfile("Kadir", ProfileUpdate{Username: "Kadir", DisplayName: string(make([]rune, 49)) + "\n"}); err == nil {
		t.Fatal("invalid display name accepted")
	}
	// Clearing the avatar falls back to initials.
	p, err = s.UpdateOwnProfile("Kadir", ProfileUpdate{Username: "Kadir", Avatar: ""})
	if err != nil || p.Avatar != "" {
		t.Fatalf("clear avatar: %+v %v", p, err)
	}
}

func TestProfilePartialNameRenameCascadesAndPersists(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	adminSess, _, err := s.SetupAdminWithRecovery("Kadir", "admin-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFamilyUser("ayse", "ayse-pass-123", []string{"family"}, []string{"jellyfin"}); err != nil {
		t.Fatal(err)
	}
	memberSess, err := s.Login("ayse", "ayse-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	prefs := DefaultPrefs()
	prefs.Theme, prefs.Accent, prefs.Wallpaper = "light", "emerald", "forest"
	if _, err := s.SavePrefsForUser("desktop", "ayse", prefs); err != nil {
		t.Fatal(err)
	}
	share, err := s.CreateShareItemFor("family/a.txt", "a.txt", false, time.Hour, 0, "", "", "ayse")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state.Widgets = append(s.state.Widgets,
		CustomWidget{ID: "own1", Kind: "notes", Owner: "ayse", Title: "Kişisel", Notes: "not"},
		CustomWidget{ID: "adm1", Kind: "notes", Owner: "kadir", Title: "Paylaşılan", Notes: "not", SharedWith: []string{"ayse", "baska"}},
	)
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	s.mu.Unlock()
	oldDir := filepath.Join(dir, "users", "ayse")
	newDir := filepath.Join(dir, "users", "ayse.yeni")
	if _, err := os.Stat(filepath.Join(oldDir, "settings.json")); err != nil {
		t.Fatalf("member settings file missing before rename: %v", err)
	}

	// Wrong or missing current password is rejected without touching state.
	for _, pass := range []string{"", "yanlis-parola"} {
		_, err = s.UpdateOwnProfile("ayse", ProfileUpdate{Username: "ayse.yeni", CurrentPassword: pass})
		if !errors.Is(err, ErrProfilePasswordWrong) {
			t.Fatalf("password %q: expected ErrProfilePasswordWrong, got %v", pass, err)
		}
	}
	// Renaming onto another account is rejected.
	if _, err := s.UpdateOwnProfile("ayse", ProfileUpdate{Username: "kadir", CurrentPassword: "ayse-pass-123"}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}

	updated, err := s.UpdateOwnProfile("ayse", ProfileUpdate{
		Username:        "ayse.yeni",
		DisplayName:     "Ayşe Yeni",
		Avatar:          "preset:forest",
		CurrentPassword: "ayse-pass-123",
	})
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if updated.Username != "ayse.yeni" || updated.DisplayName != "Ayşe Yeni" || updated.Avatar != "preset:forest" {
		t.Fatalf("unexpected updated profile: %+v", updated)
	}
	if _, err := s.Login("ayse", "ayse-pass-123"); err == nil {
		t.Fatal("old username still logs in")
	}
	if _, err := s.Login("ayse.yeni", "ayse-pass-123"); err != nil {
		t.Fatalf("new username cannot log in: %v", err)
	}
	if sess, ok := s.ValidateSession(memberSess.Token); !ok || sess.Username != "ayse.yeni" {
		t.Fatalf("member session not migrated: %+v ok=%v", sess, ok)
	}
	if sess, ok := s.ValidateSession(adminSess.Token); !ok || sess.Username != "Kadir" {
		t.Fatalf("admin session disturbed: %+v ok=%v", sess, ok)
	}
	if got, ok := s.GetShare(share.Token); !ok || got.Owner != "ayse.yeni" {
		t.Fatalf("share owner not migrated: %+v ok=%v", got, ok)
	}
	if got, ok := s.GetWidgetRaw("own1"); !ok || got.Owner != "ayse.yeni" {
		t.Fatalf("owned widget not migrated: %+v", got)
	}
	if got, ok := s.GetWidgetRaw("adm1"); !ok || len(got.SharedWith) != 2 || got.SharedWith[0] != "ayse.yeni" || got.SharedWith[1] != "baska" {
		t.Fatalf("shared widget not migrated: %+v", got)
	}
	if got := s.GetPrefsForUser("desktop", "ayse.yeni"); got.Theme != "light" || got.Accent != "emerald" || got.Wallpaper != "forest" {
		t.Fatalf("prefs not migrated: %+v", got)
	}
	if _, err := os.Stat(oldDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old settings dir still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(newDir, "settings.json")); err != nil {
		t.Fatalf("new settings dir missing: %v", err)
	}
	users := s.ListUsers()
	var found bool
	for _, u := range users {
		if u.Username == "ayse.yeni" {
			found = true
			if u.DisplayName != "Ayşe Yeni" || u.Avatar != "preset:forest" {
				t.Fatalf("ListUsers identity missing: %+v", u)
			}
		}
	}
	if !found {
		t.Fatalf("renamed member missing from ListUsers: %+v", users)
	}

	// Everything survives a restart.
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p := reopened.ProfileFor("ayse.yeni"); p.DisplayName != "Ayşe Yeni" || p.Avatar != "preset:forest" {
		t.Fatalf("profile lost after reopen: %+v", p)
	}
	if got := reopened.GetPrefsForUser("desktop", "ayse.yeni"); got.Theme != "light" || got.Wallpaper != "forest" {
		t.Fatalf("prefs lost after reopen: %+v", got)
	}
	if _, err := reopened.Login("ayse", "ayse-pass-123"); err == nil {
		t.Fatal("old username logs in after reopen")
	}
	if _, err := reopened.Login("ayse.yeni", "ayse-pass-123"); err != nil {
		t.Fatalf("new username login failed after reopen: %v", err)
	}
	if _, ok := reopened.ValidateSession(memberSess.Token); !ok {
		t.Fatal("member session lost after reopen")
	}
	if got, ok := reopened.GetShare(share.Token); !ok || got.Owner != "ayse.yeni" {
		t.Fatal("share owner lost after reopen")
	}
}

func TestProfileAdminRenameMovesSettingsAndKeepsAdmin(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := s.SetupAdminWithRecovery("Kadir", "admin-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	prefs := DefaultPrefs()
	prefs.Wallpaper, prefs.Accent = "sunset", "violet"
	if _, err := s.SavePrefsForUser("desktop", "Kadir", prefs); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFamilyUser("ayse", "ayse-pass-123", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateOwnProfile("Kadir", ProfileUpdate{Username: "ayse", CurrentPassword: "admin-pass-123"}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("expected conflict rename to member, got %v", err)
	}
	if _, err := s.UpdateOwnProfile("Kadir", ProfileUpdate{Username: "kadir.admin", DisplayName: "Kadir H.", CurrentPassword: "admin-pass-123"}); err != nil {
		t.Fatalf("admin rename: %v", err)
	}
	if _, err := s.Login("Kadir", "admin-pass-123"); err == nil {
		t.Fatal("old admin username logs in")
	}
	if _, ok := s.ValidateSession(sess.Token); !ok {
		t.Fatal("admin session lost")
	}
	if got := s.GetPrefsForUser("desktop", "kadir.admin"); got.Wallpaper != "sunset" || got.Accent != "violet" {
		t.Fatalf("admin prefs not preserved in memory: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "users", "kadir")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old admin settings dir still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "users", "kadir.admin", "settings.json")); err != nil {
		t.Fatalf("renamed admin settings dir missing: %v", err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.GetPrefsForUser("desktop", "kadir.admin"); got.Wallpaper != "sunset" || got.Accent != "violet" {
		t.Fatalf("admin prefs lost after reopen: %+v", got)
	}
	login, err := reopened.Login("kadir.admin", "admin-pass-123")
	if err != nil {
		t.Fatalf("renamed admin cannot log in after reopen: %v", err)
	}
	if !reopened.IsAdminUsername(login.Username) {
		t.Fatal("renamed admin is not admin anymore")
	}
	if p := reopened.ProfileFor("kadir.admin"); p.DisplayName != "Kadir H." {
		t.Fatalf("admin display name lost: %+v", p)
	}
}
