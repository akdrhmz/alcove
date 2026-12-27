package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPerUserSettingsFiles(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetupAdminWithRecovery("admin", "admin-pass-123"); err != nil {
		t.Fatal(err)
	}
	adminPath := filepath.Join(dir, "users", "admin", "settings.json")
	if _, err := os.Stat(adminPath); err != nil {
		t.Fatalf("admin settings file not created: %v", err)
	}
	if _, err := st.CreateFamilyUser("Pelin", "pelin-pass-1", nil, nil); err != nil {
		t.Fatal(err)
	}
	memberPath := filepath.Join(dir, "users", "pelin", "settings.json")
	info, err := os.Stat(memberPath)
	if err != nil {
		t.Fatalf("member settings file not created: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("member settings mode=%o, want 600", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Join(dir, "users", "pelin"))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("member settings dir mode=%o, want 700", dirInfo.Mode().Perm())
	}

	adminPrefs := DefaultPrefs()
	adminPrefs.Theme = "light"
	adminPrefs.Wallpaper = "sunset"
	if _, err := st.SavePrefsForUser("desktop", "admin", adminPrefs); err != nil {
		t.Fatal(err)
	}
	memberDesktop := DefaultPrefs()
	memberDesktop.Theme = "light"
	memberDesktop.Wallpaper = "forest"
	if _, err := st.SavePrefsForUser("desktop", "PELIN", memberDesktop); err != nil {
		t.Fatal(err)
	}
	memberMobile := DefaultPrefs()
	memberMobile.Wallpaper = "ocean"
	if _, err := st.SavePrefsForUser("mobile", "Pelin", memberMobile); err != nil {
		t.Fatal(err)
	}

	adminFile, ok, err := readUserSettings(adminPath)
	if err != nil || !ok || adminFile.Desktop.Theme != "light" || adminFile.Desktop.Wallpaper != "sunset" {
		t.Fatalf("admin settings file: %+v ok=%v err=%v", adminFile, ok, err)
	}
	memberFile, ok, err := readUserSettings(memberPath)
	if err != nil || !ok || memberFile.Desktop.Wallpaper != "forest" || memberFile.Mobile == nil || memberFile.Mobile.Wallpaper != "ocean" {
		t.Fatalf("member settings file: %+v ok=%v err=%v", memberFile, ok, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "user_prefs") || strings.Contains(string(raw), "forest") || strings.Contains(string(raw), "user_mobile_prefs") {
		t.Fatalf("legacy prefs leaked into state.json: %s", raw)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.GetPrefsForUser("desktop", "Pelin"); got.Theme != "light" || got.Wallpaper != "forest" {
		t.Fatalf("member desktop after reopen: %+v", got)
	}
	if got := reopened.GetPrefsForUser("mobile", "pelin"); got.Wallpaper != "ocean" {
		t.Fatalf("member mobile after reopen: %+v", got)
	}
	if got := reopened.GetPrefsForUser("desktop", "admin"); got.Theme != "light" || got.Wallpaper != "sunset" {
		t.Fatalf("admin desktop after reopen: %+v", got)
	}
	if err := reopened.DeleteFamilyUser("Pelin"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(memberPath); !os.IsNotExist(err) {
		t.Fatalf("deleted member settings file still exists: %v", err)
	}
}

func TestLegacyUserPrefsMigrateToSettingsFiles(t *testing.T) {
	dir := t.TempDir()
	legacy := `{
  "admin": {"username":"admin","password_salt":"00","password_hash":"00"},
  "users": [{"username":"pelin","password_salt":"00","password_hash":"00"}],
  "user_prefs": {"pelin": {"theme":"light","wallpaper":"forest"}},
  "user_mobile_prefs": {"pelin": {"theme":"dark","wallpaper":"ocean"}},
  "bookmarks": [], "sessions": []
}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.GetPrefsForUser("desktop", "pelin"); got.Theme != "light" || got.Wallpaper != "forest" {
		t.Fatalf("legacy desktop prefs not migrated: %+v", got)
	}
	if got := st.GetPrefsForUser("mobile", "pelin"); got.Wallpaper != "ocean" {
		t.Fatalf("legacy mobile prefs not migrated: %+v", got)
	}
	memberPath := filepath.Join(dir, "users", "pelin", "settings.json")
	if f, ok, err := readUserSettings(memberPath); err != nil || !ok || f.Desktop.Wallpaper != "forest" || f.Mobile == nil || f.Mobile.Wallpaper != "ocean" {
		t.Fatalf("migrated settings file: %+v ok=%v err=%v", f, ok, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "users", "admin", "settings.json")); err != nil {
		t.Fatalf("admin settings file not created on legacy open: %v", err)
	}
}
