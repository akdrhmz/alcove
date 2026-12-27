package store

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func newFamilyTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetupAdminWithRecovery("admin", "admin-pass-123"); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestNormalizeUsernameRejectsDotOnlyNames(t *testing.T) {
	for _, raw := range []string{".", "..", "..."} {
		if got, err := normalizeUsername(raw); err == nil {
			t.Fatalf("normalizeUsername(%q) accepted as %q", raw, got)
		}
	}
	if got, err := normalizeUsername("a.b"); err != nil || got != "a.b" {
		t.Fatalf("normalizeUsername(a.b) = %q, %v", got, err)
	}
}

func TestFamilyUserLifecycleAndLogin(t *testing.T) {
	st := newFamilyTestStore(t)
	info, err := st.CreateFamilyUser("Pelin", "pelin-pass-1", []string{"family/photos", "family/photos", "shared"}, []string{"jellyfin", "Jellyfin"})
	if err != nil {
		t.Fatal(err)
	}
	if info.Username != "Pelin" || info.Role != "member" || len(info.Folders) != 2 || len(info.Apps) != 1 {
		t.Fatalf("unexpected info: %+v", info)
	}
	if _, err := st.CreateFamilyUser("pelin", "another-pass", nil, nil); err == nil {
		t.Fatal("duplicate case-insensitive username accepted")
	}
	if _, err := st.CreateFamilyUser("ADMIN", "another-pass", nil, nil); err == nil {
		t.Fatal("admin username accepted as member")
	}
	if _, err := st.CreateFamilyUser("omer", "another-pass", []string{"../private"}, nil); err == nil {
		t.Fatal("traversal folder accepted")
	}
	if _, err := st.CreateFamilyUser("gulce", "short", nil, nil); err == nil {
		t.Fatal("short password accepted")
	}

	sess, err := st.Login("pelin", "pelin-pass-1")
	if err != nil {
		t.Fatalf("member login failed: %v", err)
	}
	access, ok := st.UserAccessFor(sess.Username)
	if !ok || access.IsAdmin || len(access.Folders) != 2 || len(access.Apps) != 1 {
		t.Fatalf("unexpected access: %+v ok=%v", access, ok)
	}
	if _, err := st.Login("pelin", "wrong-pass"); err == nil {
		t.Fatal("wrong member password accepted")
	}

	if _, err := st.SetFamilyUserDisabled("pelin", true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Login("pelin", "pelin-pass-1"); err == nil {
		t.Fatal("disabled member logged in")
	}
	for _, s := range st.state.Sessions {
		if strings.EqualFold(s.Username, "pelin") {
			t.Fatal("disabled member session survived")
		}
	}
	if _, err := st.SetFamilyUserDisabled("pelin", false); err != nil {
		t.Fatal(err)
	}
	sess, err = st.Login("pelin", "pelin-pass-1")
	if err != nil {
		t.Fatalf("re-enabled login failed: %v", err)
	}
	if err := st.ResetFamilyUserPassword("pelin", "pelin-pass-2"); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.ValidateSession(sess.Token); ok {
		t.Fatal("session survived password reset")
	}
	if _, err := st.Login("pelin", "pelin-pass-1"); err == nil {
		t.Fatal("old password still works")
	}
	if _, err := st.Login("pelin", "pelin-pass-2"); err != nil {
		t.Fatalf("new password failed: %v", err)
	}
}

func TestNormalizeMemberFoldersCoverage(t *testing.T) {
	cases := []struct {
		in   []string
		want []string
	}{
		{[]string{"family/photos", "family"}, []string{"family"}},
		{[]string{"family", "family/photos", "shared/x"}, []string{"family", "shared/x"}},
		{[]string{"family/photos", "family/photos/2026"}, []string{"family/photos"}},
		{[]string{"family/photos", "."}, []string{"."}},
		{[]string{".", "family"}, []string{"."}},
		{[]string{"family/photos", "family/photos2"}, []string{"family/photos", "family/photos2"}},
		{[]string{"a//b", "a/b"}, []string{"a/b"}},
	}
	for _, tc := range cases {
		got, err := normalizeMemberFolders(tc.in)
		if err != nil {
			t.Fatalf("%v: %v", tc.in, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("%v: got %v, want %v", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%v: got %v, want %v", tc.in, got, tc.want)
			}
		}
	}
}

func TestMemberFolderExclusions(t *testing.T) {
	got, err := normalizeMemberFolders([]string{"Belgeler", "!Belgeler/İzinler", "!Belgeler/İzinler/alt", "!Belgeler/İzinler", "!Dışarı/X"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Belgeler", "!Belgeler/İzinler"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("normalized exclusions = %v, want %v", got, want)
	}
	if !MemberPathAllowed(got, "Belgeler") || !MemberPathAllowed(got, "Belgeler/Faturalar/a.pdf") {
		t.Fatal("included path rejected")
	}
	for _, denied := range []string{"Belgeler/İzinler", "Belgeler/İzinler/alt/a.pdf", "Dışarı/X", "private/a"} {
		if MemberPathAllowed(got, denied) {
			t.Fatalf("excluded/outside path allowed: %q", denied)
		}
	}
	if !IsMemberRoot(got, "Belgeler") || IsMemberRoot(got, "!Belgeler/İzinler") {
		t.Fatal("member root detection treated exclusion as a root")
	}

	rootRules, err := normalizeMemberFolders([]string{".", "!Belgeler/İzinler", "family"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rootRules) != 2 || rootRules[0] != "." || rootRules[1] != "!Belgeler/İzinler" {
		t.Fatalf("root exclusion rules = %v", rootRules)
	}
	if !MemberPathAllowed(rootRules, "Belgeler/Faturalar") || !MemberPathAllowed(rootRules, "Dışarı/X") {
		t.Fatal("root include with exclusion blocked unrelated path")
	}
	if MemberPathAllowed(rootRules, "Belgeler/İzinler/b.txt") {
		t.Fatal("root exclusion leaked")
	}
	if _, err := normalizeMemberFolders([]string{"!../x"}); err == nil {
		t.Fatal("invalid exclusion path accepted")
	}

	st := newFamilyTestStore(t)
	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-1", got, nil); err != nil {
		t.Fatalf("create with exclusions: %v", err)
	}
	access, ok := st.UserAccessFor("pelin")
	if !ok || len(access.Folders) != len(want) || access.Folders[1] != "!Belgeler/İzinler" {
		t.Fatalf("stored exclusion rules = %+v ok=%v", access, ok)
	}
}

func TestFamilyMemberPathAndShareOwnership(t *testing.T) {
	folders := []string{"family/photos", "shared"}
	if !MemberPathAllowed(folders, "family/photos") || !MemberPathAllowed(folders, "family/photos/2026/a.jpg") || !MemberPathAllowed(folders, "shared/x") {
		t.Fatal("assigned paths rejected")
	}
	for _, rel := range []string{"", "family", "family/private", "family/photos2", "sharedness", "private/x", "../shared/x"} {
		if MemberPathAllowed(folders, rel) {
			t.Fatalf("unexpected allowed path: %q", rel)
		}
	}
	if !MemberPathAllowed([]string{"."}, "anything/here") || !MemberPathAllowed(folders, "./family/photos/a") {
		t.Fatal("whole-root or clean relative path rejected")
	}
	if !IsMemberRoot(folders, "family/photos") || IsMemberRoot(folders, "family/photos/2026") {
		t.Fatal("member root detection wrong")
	}

	st := newFamilyTestStore(t)
	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-1", []string{"family/photos"}, nil); err != nil {
		t.Fatal(err)
	}
	pelinShare, err := st.CreateShareItemFor("family/photos/a.jpg", "a.jpg", false, 0, 0, "", "", "pelin")
	if err != nil {
		t.Fatal(err)
	}
	adminShare, err := st.CreateShareItemFor("private/secret.txt", "secret.txt", false, 0, 0, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	pelin := st.ListSharesFor("pelin", false)
	if len(pelin) != 1 || pelin[0].Token != pelinShare.Token || pelin[0].Owner != "pelin" {
		t.Fatalf("member share list leaked: %+v", pelin)
	}
	all := st.ListSharesFor("admin", true)
	if len(all) != 2 {
		t.Fatalf("admin share list = %d", len(all))
	}

	info, err := st.UpdateFamilyUserAccess("pelin", []string{"family/photos"}, []string{"jellyfin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Apps) != 1 || info.Apps[0] != "jellyfin" {
		t.Fatalf("access update failed: %+v", info)
	}
	if err := st.DeleteFamilyUser("pelin"); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.GetShare(pelinShare.Token); ok {
		t.Fatal("deleted member share survived")
	} else if shares := st.ListSharesFor("pelin", false); len(shares) != 0 {
		t.Fatal("deleted member share survived")
	}
	if _, ok := st.GetShare(adminShare.Token); !ok {
		t.Fatal("admin share removed with member")
	}
}

func TestFamilyPrefsAreIsolated(t *testing.T) {
	st := newFamilyTestStore(t)
	adminPrefs := DefaultPrefs()
	adminPrefs.Theme = "light"
	adminPrefs.Wallpaper = "sunset"
	adminPrefs.FavoriteApps = []string{"files"}
	if _, err := st.SavePrefs(adminPrefs); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-1", nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"desktop", "mobile"} {
		if got := st.GetPrefsForUser(profile, "pelin"); !reflect.DeepEqual(got, DefaultPrefs()) {
			t.Fatalf("fresh member %s inherited admin prefs: %+v", profile, got)
		}
	}
	memberPrefs := DefaultPrefs()
	memberPrefs.Theme = "dark"
	memberPrefs.Wallpaper = "forest"
	memberPrefs.FavoriteApps = []string{"newsapp"}
	if _, err := st.SavePrefsForUser("desktop", "pelin", memberPrefs); err != nil {
		t.Fatal(err)
	}
	if got := st.GetPrefsForUser("desktop", "pelin"); got.Theme != "dark" || got.Wallpaper != "forest" {
		t.Fatalf("member desktop prefs not saved: %+v", got)
	}
	if got := st.GetPrefsForUser("mobile", "pelin"); got.Wallpaper != "forest" {
		t.Fatalf("member mobile prefs did not fall back to own desktop prefs: %+v", got)
	}
	if got := st.GetPrefsForUser("desktop", "admin"); got.Wallpaper != "sunset" || len(got.FavoriteApps) != 1 || got.FavoriteApps[0] != "files" {
		t.Fatalf("admin prefs overwritten: %+v", got)
	}
}

func TestFamilyFirstPasswordAndRecoveryCodes(t *testing.T) {
	st := newFamilyTestStore(t)
	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-1", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !st.MustChangePasswordFor("pelin") {
		t.Fatal("new member should require first password change")
	}
	first, err := st.Login("pelin", "pelin-pass-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CompleteFirstPassword("pelin", first.Token, "wrong", "pelin-pass-2"); err == nil {
		t.Fatal("wrong current password accepted")
	}
	codes, err := st.CompleteFirstPassword("pelin", first.Token, "pelin-pass-1", "pelin-pass-2")
	if err != nil {
		t.Fatalf("complete first password: %v", err)
	}
	if len(codes) != recoveryCodeCount || st.MustChangePasswordFor("pelin") {
		t.Fatalf("unexpected first password result: codes=%d flag=%v", len(codes), st.MustChangePasswordFor("pelin"))
	}
	memberSessions := 0
	for _, sess := range st.state.Sessions {
		if strings.EqualFold(sess.Username, "pelin") {
			memberSessions++
			if sess.Token != first.Token {
				t.Fatalf("unexpected extra member session after first password: %+v", sess)
			}
		}
	}
	if memberSessions != 1 {
		t.Fatalf("expected only the kept session after first password, got %d", memberSessions)
	}
	if _, err := st.Login("pelin", "pelin-pass-1"); err == nil {
		t.Fatal("old password still works after first password change")
	}
	if _, err := st.Login("pelin", "pelin-pass-2"); err != nil {
		t.Fatalf("new password login failed: %v", err)
	}
	// Recovery uses the member's own code set, rotates it and keeps the admin session intact.
	adminSess, err := st.Login("admin", "admin-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	recovered, newCodes, err := st.RedeemRecoveryCode("pelin", codes[0], "pelin-pass-3")
	if err != nil {
		t.Fatalf("member recovery failed: %v", err)
	}
	if recovered.Username != "pelin" || len(newCodes) != recoveryCodeCount {
		t.Fatalf("unexpected recovery result: %+v codes=%d", recovered, len(newCodes))
	}
	if _, err := st.Login("pelin", "pelin-pass-2"); err == nil {
		t.Fatal("old password works after recovery")
	}
	if _, err := st.Login("pelin", "pelin-pass-3"); err != nil {
		t.Fatalf("recovered password login failed: %v", err)
	}
	if _, _, err := st.RedeemRecoveryCode("pelin", codes[0], "another-pass"); !errors.Is(err, ErrRecoveryCodeInvalid) {
		t.Fatalf("used member recovery code should fail, got %v", err)
	}
	stillAdmin := false
	for _, s := range st.state.Sessions {
		if s.Token == adminSess.Token {
			stillAdmin = true
		}
	}
	if !stillAdmin {
		t.Fatal("member recovery revoked admin session")
	}
}

func TestAdminTempPasswordResetRenewsCodesOnFirstLogin(t *testing.T) {
	st := newFamilyTestStore(t)
	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-1", nil, nil); err != nil {
		t.Fatal(err)
	}
	first, err := st.Login("pelin", "pelin-pass-1")
	if err != nil {
		t.Fatal(err)
	}
	oldCodes, err := st.CompleteFirstPassword("pelin", first.Token, "pelin-pass-1", "pelin-pass-2")
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.Login("pelin", "pelin-pass-2")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ResetFamilyUserPassword("pelin", "temp-pass-9"); err != nil {
		t.Fatalf("temp password reset: %v", err)
	}
	if !st.MustChangePasswordFor("pelin") {
		t.Fatal("temp password did not force a first-login password change")
	}
	if got := st.RecoveryCodeCountFor("pelin"); got != 0 {
		t.Fatalf("recovery codes survived temp reset: %d", got)
	}
	if _, ok := st.ValidateSession(first.Token); ok {
		t.Fatal("first session survived temp reset")
	}
	if _, ok := st.ValidateSession(second.Token); ok {
		t.Fatal("second session survived temp reset")
	}
	if _, err := st.Login("pelin", "pelin-pass-2"); err == nil {
		t.Fatal("old member password still works after temp reset")
	}
	tempSess, err := st.Login("pelin", "temp-pass-9")
	if err != nil {
		t.Fatalf("temp password login failed: %v", err)
	}
	if _, _, err := st.RedeemRecoveryCode("pelin", oldCodes[0], "pelin-pass-5"); !errors.Is(err, ErrRecoveryCodeInvalid) {
		t.Fatalf("old code survived temp reset: %v", err)
	}
	if _, err := st.CompleteFirstPassword("pelin", tempSess.Token, "temp-pass-9", "temp-pass-9"); err == nil {
		t.Fatal("first password accepted the temporary password itself")
	}
	newCodes, err := st.CompleteFirstPassword("pelin", tempSess.Token, "temp-pass-9", "pelin-final-1")
	if err != nil {
		t.Fatalf("first password after temp reset: %v", err)
	}
	if len(newCodes) != recoveryCodeCount || newCodes[0] == oldCodes[0] || st.MustChangePasswordFor("pelin") {
		t.Fatalf("codes/flag after temp reset: %d flag=%v", len(newCodes), st.MustChangePasswordFor("pelin"))
	}
	if _, _, err := st.RedeemRecoveryCode("pelin", oldCodes[0], "pelin-pass-5"); !errors.Is(err, ErrRecoveryCodeInvalid) {
		t.Fatalf("old code survived first login after temp reset: %v", err)
	}
	if _, _, err := st.RedeemRecoveryCode("pelin", newCodes[0], "pelin-pass-5"); err != nil {
		t.Fatalf("new code after temp reset rejected: %v", err)
	}
}

func TestFamilyUserAccessPartialUpdate(t *testing.T) {
	st := newFamilyTestStore(t)
	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-1", []string{"family/photos"}, []string{"jellyfin"}); err != nil {
		t.Fatal(err)
	}
	// Yalnız uygulama gönderimi klasörleri korur (Klasörler/Uygulamalar sekmeleri).
	info, err := st.UpdateFamilyUserAccess("pelin", nil, []string{"immich"})
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Folders) != 1 || info.Folders[0] != "family/photos" {
		t.Fatalf("apps-only update wiped folders: %+v", info)
	}
	if len(info.Apps) != 1 || info.Apps[0] != "immich" {
		t.Fatalf("apps not updated: %+v", info)
	}
	// Yalnız klasör gönderimi uygulamaları korur.
	info, err = st.UpdateFamilyUserAccess("pelin", []string{"shared"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Apps) != 1 || info.Apps[0] != "immich" {
		t.Fatalf("folders-only update wiped apps: %+v", info)
	}
	if len(info.Folders) != 1 || info.Folders[0] != "shared" {
		t.Fatalf("folders not updated: %+v", info)
	}
	// Boş ama nil olmayan liste izinleri temizler.
	info, err = st.UpdateFamilyUserAccess("pelin", []string{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Folders) != 0 || len(info.Apps) != 1 {
		t.Fatalf("explicit empty folders should clear only folders: %+v", info)
	}
}
