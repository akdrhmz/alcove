package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMemberPathAllowedSkipsEmptyRules(t *testing.T) {
	if MemberPathAllowed([]string{""}, "secret.txt") {
		t.Fatal("empty rule must not allow access")
	}
	if MemberPathAllowed([]string{"", "   "}, "anything/file.txt") {
		t.Fatal("whitespace-only rules must not allow access")
	}
	if !MemberPathAllowed([]string{".", ""}, "anything/file.txt") {
		t.Fatal("explicit dot root rule should still allow access")
	}
	if MemberPathAllowed([]string{"", "Belgeler"}, "Ozel/file.txt") {
		t.Fatal("empty rule alongside valid folder must not widen access")
	}
}

func TestNormalizeAppOverrides(t *testing.T) {
	in := map[string]AppOverride{
		"  ":                     {Name: "ignored"},
		strings.Repeat("k", 129): {Name: "too-long-key"},
		"app:empty-after-clean":  {Icon: "bad icon!", Tone: "neon", URL: "javascript:alert(1)"},
		"docker:jellyfin": {
			Name: "  " + strings.Repeat("ğ", 90) + "  ",
			Icon: "film_2-ok",
			Tone: "EMERALD",
			URL:  " https://media.example.com/web ",
		},
		"docker:badurl": {
			Name: "BadURL",
			Icon: "../evil",
			Tone: "unknown-color",
			URL:  "ftp://files.example.com",
		},
		"docker:longurl": {
			Name: "LongURL",
			URL:  "https://example.com/" + strings.Repeat("a", 500),
		},
	}
	for i := 0; i < 210; i++ {
		in[fmt.Sprintf("z-%03d", i)] = AppOverride{Name: fmt.Sprintf("App %d", i), Tone: "sky"}
	}

	got := normalizeAppOverrides(in)
	if len(got) != 200 {
		t.Fatalf("normalized AppOverrides len = %d, want 200", len(got))
	}
	if _, ok := got["app:empty-after-clean"]; ok {
		t.Fatal("empty sanitized override should be omitted")
	}
	jf, ok := got["docker:jellyfin"]
	if !ok {
		t.Fatal("valid override docker:jellyfin missing")
	}
	if len([]rune(jf.Name)) != 80 {
		t.Fatalf("name rune len = %d, want 80", len([]rune(jf.Name)))
	}
	if jf.Icon != "film_2-ok" || jf.Tone != "emerald" || jf.URL != "https://media.example.com/web" {
		t.Fatalf("unexpected docker:jellyfin override: %+v", jf)
	}
	bu, ok := got["docker:badurl"]
	if !ok || bu.Name != "BadURL" || bu.Icon != "" || bu.Tone != "" || bu.URL != "" {
		t.Fatalf("bad fields not cleared: %+v ok=%v", bu, ok)
	}
	lu, ok := got["docker:longurl"]
	if !ok || lu.URL != "" {
		t.Fatalf("overlong URL not cleared: %+v ok=%v", lu, ok)
	}
}

func TestDeleteFamilyUserNonASCIIClearsPrefs(t *testing.T) {
	st := newFamilyTestStore(t)
	if _, err := st.CreateFamilyUser("Ömer", "omer-pass-123", nil, nil); err != nil {
		t.Fatal(err)
	}
	p := DefaultPrefs()
	p.Wallpaper = "forest"
	if _, err := st.SavePrefsForUser("desktop", "Ömer", p); err != nil {
		t.Fatal(err)
	}
	mp := DefaultPrefs()
	mp.Wallpaper = "ocean"
	if _, err := st.SavePrefsForUser("mobile", "Ömer", mp); err != nil {
		t.Fatal(err)
	}
	key := settingsKey("Ömer")
	if !strings.HasPrefix(key, "u-") {
		t.Fatalf("expected hashed key for non-ASCII username, got %q", key)
	}
	if err := st.DeleteFamilyUser("Ömer"); err != nil {
		t.Fatal(err)
	}
	st.mu.Lock()
	_, hasDesktop := st.state.UserPrefs[key]
	_, hasMobile := st.state.UserMobilePrefs[key]
	st.mu.Unlock()
	if hasDesktop || hasMobile {
		t.Fatalf("non-ASCII user prefs leaked in memory: desktop=%v mobile=%v", hasDesktop, hasMobile)
	}
}

func TestSetupAdminNormalizationMaxPassAndRollback(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, badUser := range []string{"a", "..", "bad name", "bad/name", strings.Repeat("a", 33)} {
		if _, _, err := st.SetupAdminWithRecovery(badUser, "validpass123"); err == nil {
			t.Errorf("SetupAdminWithRecovery accepted invalid username %q", badUser)
		}
	}
	longPass := strings.Repeat("x", 257)
	if _, _, err := st.SetupAdminWithRecovery("admin", longPass); err == nil {
		t.Fatal("SetupAdminWithRecovery accepted >256 byte password")
	}

	// Simulate state.json persistence failure -> SetupAdminWithRecovery must roll back.
	tmpBlock := filepath.Join(dir, "state.json.tmp")
	if err := os.Mkdir(tmpBlock, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetupAdminWithRecovery("admin", "validpass123"); err == nil {
		t.Fatal("expected SetupAdminWithRecovery to fail when state.json.tmp is blocked")
	}
	if !st.NeedsSetup() {
		t.Fatal("SetupAdminWithRecovery did not roll back Admin on save failure")
	}
	if st.ActiveSessionCount() != 0 {
		t.Fatal("SetupAdminWithRecovery did not roll back Sessions on save failure")
	}
	if err := os.Remove(tmpBlock); err != nil {
		t.Fatal(err)
	}

	// Now succeed, then verify 256-byte password limit on ChangePassword,
	// RedeemRecoveryCode, and ResetAdminPasswordCLI.
	sess, codes, err := st.SetupAdminWithRecovery("admin", "validpass123")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ChangePassword(sess.Token, "validpass123", longPass); err == nil {
		t.Fatal("ChangePassword accepted >256 byte password")
	}
	if _, _, err := st.RedeemRecoveryCode("admin", codes[0], longPass); err == nil {
		t.Fatal("RedeemRecoveryCode accepted >256 byte password")
	}
	if _, err := st.ResetAdminPasswordCLI("admin", longPass); err == nil {
		t.Fatal("ResetAdminPasswordCLI accepted >256 byte password")
	}
}

func TestWidgetsPerOwnerLimitHiddenCleanupAndRollback(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetupAdminWithRecovery("admin", "admin-pass-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-123", nil, nil); err != nil {
		t.Fatal(err)
	}

	// Admin creates maxCustomWidgets (20) widgets.
	for i := 0; i < maxCustomWidgets; i++ {
		if _, err := st.UpsertWidget(CustomWidget{
			ID:    fmt.Sprintf("adm%02d", i),
			Kind:  "notes",
			Title: fmt.Sprintf("Admin %d", i),
		}, true); err != nil {
			t.Fatalf("admin widget %d: %v", i, err)
		}
	}
	if _, err := st.UpsertWidget(CustomWidget{Kind: "notes", Title: "Admin Over"}, true); err == nil {
		t.Fatal("admin 21st widget should be rejected")
	}

	// Member still gets her own full quota of 20 widgets.
	memberWID := "mem00"
	key := "cw:" + memberWID
	mp := DefaultPrefs()
	mp.HiddenWidgets = []string{key}
	if _, err := st.SavePrefsForUser("desktop", "pelin", mp); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SavePrefsForUser("mobile", "pelin", mp); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxCustomWidgets; i++ {
		if _, err := st.UpsertWidget(CustomWidget{
			ID:    fmt.Sprintf("mem%02d", i),
			Kind:  "notes",
			Owner: "pelin",
			Title: fmt.Sprintf("Pelin %d", i),
		}, true); err != nil {
			t.Fatalf("member widget %d: %v", i, err)
		}
	}
	if _, err := st.UpsertWidget(CustomWidget{Kind: "notes", Owner: "pelin", Title: "Pelin Over"}, true); err == nil {
		t.Fatal("member 21st widget should be rejected")
	}
	// Creating mem00 should have unhidden cw:mem00 in pelin's desktop and mobile prefs.
	if slices.Contains(st.GetPrefsForUser("desktop", "pelin").HiddenWidgets, key) ||
		slices.Contains(st.GetPrefsForUser("mobile", "pelin").HiddenWidgets, key) {
		t.Fatal("UpsertWidget did not clean HiddenWidgets in member owner's prefs")
	}

	// Hide an admin widget in BOTH admin's and pelin's prefs, then delete it.
	delID := "adm00"
	delKey := "cw:" + delID
	ap := st.GetPrefsForUser("desktop", "admin")
	ap.HiddenWidgets = []string{delKey}
	if _, err := st.SavePrefsForUser("desktop", "admin", ap); err != nil {
		t.Fatal(err)
	}
	pp := st.GetPrefsForUser("desktop", "pelin")
	pp.HiddenWidgets = []string{delKey}
	if _, err := st.SavePrefsForUser("desktop", "pelin", pp); err != nil {
		t.Fatal(err)
	}

	// Simulate save failure on DeleteWidget -> must roll back in-memory state.
	tmpBlock := filepath.Join(dir, "state.json.tmp")
	if err := os.Mkdir(tmpBlock, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteWidget(delID); err == nil {
		t.Fatal("DeleteWidget should fail when state.json.tmp is blocked")
	}
	if _, ok := st.GetWidgetRaw(delID); !ok {
		t.Fatal("DeleteWidget did not roll back widget deletion on save error")
	}
	if !slices.Contains(st.GetPrefsForUser("pelin", "pelin").HiddenWidgets, delKey) &&
		!slices.Contains(st.GetPrefsForUser("desktop", "pelin").HiddenWidgets, delKey) {
		t.Fatal("DeleteWidget did not roll back member HiddenWidgets on save error")
	}
	if err := os.Remove(tmpBlock); err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteWidget(delID); err != nil {
		t.Fatalf("DeleteWidget: %v", err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(reopened.GetPrefsForUser("desktop", "admin").HiddenWidgets, delKey) {
		t.Fatal("admin HiddenWidgets retained deleted widget")
	}
	if slices.Contains(reopened.GetPrefsForUser("desktop", "pelin").HiddenWidgets, delKey) {
		t.Fatal("member HiddenWidgets retained deleted widget")
	}
}

func TestConsumeShareDownloadRollbackOnSaveFailure(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	sh, err := st.CreateShare("a.txt", "a.txt", 0, 1, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tmpBlock := filepath.Join(dir, "state.json.tmp")
	if err := os.Mkdir(tmpBlock, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.ConsumeShareDownload(sh.Token); ok {
		t.Fatal("ConsumeShareDownload should fail when save fails")
	}
	if err := os.Remove(tmpBlock); err != nil {
		t.Fatal(err)
	}
	got, ok := st.GetShare(sh.Token)
	if !ok || got.Downloads != 0 {
		t.Fatalf("ConsumeShareDownload did not roll back: ok=%v downloads=%d", ok, got.Downloads)
	}
}

func TestSavePrefsForUserRejectsUnknownAndSkipsStateWrite(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetupAdminWithRecovery("admin", "admin-pass-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SavePrefsForUser("desktop", "nonexistent", DefaultPrefs()); err == nil {
		t.Fatal("SavePrefsForUser accepted unknown member")
	}
	if _, err := os.Stat(filepath.Join(dir, "users", "nonexistent")); !os.IsNotExist(err) {
		t.Fatalf("unknown user created settings dir: %v", err)
	}

	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-123", nil, nil); err != nil {
		t.Fatal(err)
	}
	// Block state.json.tmp to verify SavePrefsForUser does not needlessly rewrite state.json.
	stateBlock := filepath.Join(dir, "state.json.tmp")
	if err := os.Mkdir(stateBlock, 0o700); err != nil {
		t.Fatal(err)
	}
	p := DefaultPrefs()
	p.Wallpaper = "forest"
	if _, err := st.SavePrefsForUser("desktop", "pelin", p); err != nil {
		t.Fatalf("SavePrefsForUser should not depend on state.json write: %v", err)
	}
	if _, err := st.SavePrefsFor("desktop", p); err != nil {
		t.Fatalf("SavePrefsFor should not depend on state.json write: %v", err)
	}
	_ = os.Remove(stateBlock)

	// Block member settings.json.tmp -> SavePrefsForUser must fail without mutating memory.
	memberTmpBlock := filepath.Join(dir, "users", "pelin", "settings.json.tmp")
	if err := os.Mkdir(memberTmpBlock, 0o700); err != nil {
		t.Fatal(err)
	}
	p2 := DefaultPrefs()
	p2.Wallpaper = "ocean"
	if _, err := st.SavePrefsForUser("desktop", "pelin", p2); err == nil {
		t.Fatal("expected SavePrefsForUser to fail when settings.json.tmp is blocked")
	}
	if got := st.GetPrefsForUser("desktop", "pelin"); got.Wallpaper != "forest" {
		t.Fatalf("failed SavePrefsForUser mutated in-memory prefs: %+v", got)
	}
}
