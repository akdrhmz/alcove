package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAdminSetupLoginAndPersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !st.NeedsSetup() {
		t.Fatal("expected NeedsSetup=true on fresh dir")
	}

	sess, err := st.SetupAdmin("admin", "supersecret123")
	if err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}
	if sess.Token == "" || sess.CSRF == "" {
		t.Fatal("expected non-empty token and csrf")
	}
	if st.NeedsSetup() {
		t.Fatal("expected NeedsSetup=false after SetupAdmin")
	}
	if _, err := st.SetupAdmin("other", "123456"); err == nil {
		t.Fatal("second SetupAdmin should fail")
	}

	// Verify file permissions are 0600
	info, err := os.Stat(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("stat state.json: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
	}

	// Re-open from disk and validate login + session
	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	if _, ok := st2.ValidateSession(sess.Token); !ok {
		t.Fatal("session should survive restart")
	}
	if _, err := st2.Login("admin", "wrongpass"); err == nil {
		t.Fatal("wrong password should fail")
	}
	sess2, err := st2.Login("admin", "supersecret123")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if err := st2.ChangePassword(sess2.Token, "supersecret123", "newpass987"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	// Old session (sess) must be revoked while current session (sess2) stays active.
	if _, ok := st2.ValidateSession(sess.Token); ok {
		t.Fatal("other session should be revoked after ChangePassword")
	}
	if _, ok := st2.ValidateSession(sess2.Token); !ok {
		t.Fatal("current session should remain valid after ChangePassword")
	}
	if _, err := st2.Login("admin", "newpass987"); err != nil {
		t.Fatalf("Login with new password failed: %v", err)
	}
	st2.DeleteSession(sess2.Token)
	if _, ok := st2.ValidateSession(sess2.Token); ok {
		t.Fatal("deleted session should be invalid")
	}
}

func TestCorruptStateRefusesBoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("expected error on corrupt state.json instead of resetting NeedsSetup")
	}
}

func TestBookmarksAndPrefs(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.SavePrefs(Preferences{Theme: "light", Accent: "emerald", Locale: "en", DockPosition: "invalid", DockAutoHide: true})
	if err != nil || p.Theme != "light" || p.Accent != "emerald" || p.Locale != "en" || p.DockPosition != "bottom" || !p.DockAutoHide {
		t.Fatalf("unexpected prefs: %+v err=%v", p, err)
	}
	p2, err := st.SavePrefs(Preferences{Theme: "dark", Accent: "sky", Locale: "tr", DockPosition: "left", DockAutoHide: false})
	if err != nil || p2.DockPosition != "left" || p2.DockAutoHide {
		t.Fatalf("unexpected prefs p2: %+v err=%v", p2, err)
	}
	p3, err := st.SavePrefs(Preferences{
		PinnedFolders:   []string{"/Belgeler/", "Belgeler", "../secret", "a/../../b", "Projeler\\alcove", "", "."},
		DesktopIconSize: "lg",
		FilesIconSize:   84,
	})
	if err != nil {
		t.Fatalf("SavePrefs pinned: %v", err)
	}
	if !slices.Equal(p3.PinnedFolders, []string{"Belgeler", "Projeler/alcove"}) {
		t.Fatalf("unexpected normalized pinned_folders: %v", p3.PinnedFolders)
	}
	if p3.DesktopIconSize != "lg" || p3.FilesIconSize != 84 {
		t.Fatalf("unexpected icon sizes: desktop=%q files=%d", p3.DesktopIconSize, p3.FilesIconSize)
	}
	p4, err := st.SavePrefs(Preferences{DesktopIconSize: "huge", FilesIconSize: 999})
	if err != nil || p4.DesktopIconSize != "md" || p4.FilesIconSize != 96 || p4.WindowOpenMode != "last" {
		t.Fatalf("expected clamped/default icon sizes, got desktop=%q files=%d mode=%q err=%v", p4.DesktopIconSize, p4.FilesIconSize, p4.WindowOpenMode, err)
	}
	p5, err := st.SavePrefs(Preferences{FilesDoubleClick: true, WindowOpenMode: "maximized"})
	if err != nil || !p5.FilesDoubleClick || p5.WindowOpenMode != "maximized" {
		t.Fatalf("unexpected file/window prefs: %+v err=%v", p5, err)
	}
	p6, err := st.SavePrefs(Preferences{WindowOpenMode: "bogus"})
	if err != nil || p6.WindowOpenMode != "last" || p6.FilesDoubleClick {
		t.Fatalf("expected invalid window mode fallback, got %+v err=%v", p6, err)
	}
	if _, err := st.UpsertBookmark(Bookmark{Name: "Bad", URL: "javascript:alert(1)"}); err == nil {
		t.Fatal("non-http bookmark URL should be rejected")
	}
	bm, err := st.UpsertBookmark(Bookmark{Name: "Router", URL: "http://192.168.1.1"})
	if err != nil || bm.ID == "" {
		t.Fatalf("UpsertBookmark failed: %+v err=%v", bm, err)
	}
	if len(st.ListBookmarks()) != 1 {
		t.Fatalf("expected 1 bookmark")
	}
	if err := st.DeleteBookmark(bm.ID); err != nil {
		t.Fatal(err)
	}
	if len(st.ListBookmarks()) != 0 {
		t.Fatalf("expected 0 bookmarks after delete")
	}
}

func TestPrefsProfilesAreSeparateAndPersist(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	desktop := st.GetPrefsFor("desktop")
	desktop.Theme = "dark"
	desktop.OpenListCollapsed = true
	if _, err := st.SavePrefsFor("desktop", desktop); err != nil {
		t.Fatalf("SavePrefsFor desktop: %v", err)
	}
	mobile := st.GetPrefsFor("mobile")
	if mobile.Theme != "dark" || !mobile.OpenListCollapsed {
		t.Fatalf("mobile should fall back to desktop prefs before first save: %+v", mobile)
	}
	mobile.Theme = "light"
	mobile.OpenListCollapsed = false
	mobile.OpenListHidden = []string{"mega", "/../", "mega", "yandex"}
	if _, err := st.SavePrefsFor("mobile", mobile); err != nil {
		t.Fatalf("SavePrefsFor mobile: %v", err)
	}
	if got := st.GetPrefsFor("desktop"); got.Theme != "dark" || !got.OpenListCollapsed || len(got.OpenListHidden) != 0 {
		t.Fatalf("desktop profile changed by mobile save: %+v", got)
	}
	gotMobile := st.GetPrefsFor("mobile")
	if gotMobile.Theme != "light" || gotMobile.OpenListCollapsed || !slices.Equal(gotMobile.OpenListHidden, []string{"mega", "yandex"}) {
		t.Fatalf("mobile profile mismatch: %+v", gotMobile)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := reopened.GetPrefsFor("mobile"); got.Theme != "light" || !slices.Equal(got.OpenListHidden, []string{"mega", "yandex"}) {
		t.Fatalf("mobile profile did not persist: %+v", got)
	}
	if got := reopened.GetPrefsFor("desktop"); got.Theme != "dark" || !got.OpenListCollapsed {
		t.Fatalf("desktop profile did not persist: %+v", got)
	}
}

func TestLegacyPrefsMigrationAndRestore(t *testing.T) {
	dir := t.TempDir()
	// Legacy state.json without dock_position / dock_autohide keys should default to bottom + autohide=true.
	legacy := `{"prefs":{"theme":"dark","accent":"sky","locale":"tr","wallpaper":"aurora","glass_blur":18,"wallpaper_dim":32,"glass_opacity":62,"dock_compact":false,"show_widgets":true},"bookmarks":[],"sessions":[]}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open legacy: %v", err)
	}
	p := st.GetPrefs()
	if p.DockPosition != "bottom" || !p.DockAutoHide {
		t.Fatalf("expected legacy defaults bottom/true, got %+v", p)
	}

	// Explicit false survives reopen.
	if _, err := st.SavePrefs(Preferences{Theme: "dark", Accent: "sky", Locale: "tr", DockPosition: "right", DockAutoHide: false}); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	p2 := st2.GetPrefs()
	if p2.DockPosition != "right" || p2.DockAutoHide {
		t.Fatalf("expected persisted right/false, got %+v", p2)
	}

	// Restore normalizes invalid dock_position to bottom and preserves explicit DockAutoHide.
	rp := Preferences{Theme: "light", Accent: "amber", Locale: "tr", DockPosition: "top", DockAutoHide: true}
	if err := st2.Restore(&rp, nil, nil); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	p3 := st2.GetPrefs()
	if p3.DockPosition != "bottom" || !p3.DockAutoHide || p3.Theme != "light" {
		t.Fatalf("unexpected restored prefs: %+v", p3)
	}
}

func TestDesktopLayoutPrefsNormalizationAndPersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	tooManyApps := make([]string, 0, 220)
	tooManyApps = append(tooManyApps, "", "   ", strings.Repeat("x", 121), " os:store ", "os:store")
	for i := 0; i < 210; i++ {
		tooManyApps = append(tooManyApps, fmt.Sprintf("docker:app-%d", i))
	}

	saved, err := st.SavePrefs(Preferences{
		Theme:         "dark",
		WidgetOrder:   []string{"network", "bogus", " cpu ", "network", "memory", "storage", "extra"},
		HiddenWidgets: []string{"storage", "invalid", "storage", " cpu "},
		AppOrder:      tooManyApps,
		FavoriteApps:  []string{"", " docker:app-0 ", "os:files", "docker:app-0", strings.Repeat("x", 121)},
		HiddenApps:    []string{"", " docker:paperless ", "bm:2", "docker:paperless", strings.Repeat("x", 121)},
	})
	if err != nil {
		t.Fatalf("SavePrefs: %v", err)
	}

	wantOrder := []string{"network", "cpu", "memory", "storage"}
	if !slices.Equal(saved.WidgetOrder, wantOrder) {
		t.Fatalf("WidgetOrder = %v, want %v", saved.WidgetOrder, wantOrder)
	}
	wantHidden := []string{"storage", "cpu"}
	if !slices.Equal(saved.HiddenWidgets, wantHidden) {
		t.Fatalf("HiddenWidgets = %v, want %v", saved.HiddenWidgets, wantHidden)
	}
	if len(saved.AppOrder) != 200 {
		t.Fatalf("AppOrder len = %d, want 200", len(saved.AppOrder))
	}
	if saved.AppOrder[0] != "os:store" || saved.AppOrder[1] != "docker:app-0" {
		t.Fatalf("unexpected AppOrder prefix: %v", saved.AppOrder[:4])
	}
	if !slices.Equal(saved.FavoriteApps, []string{"docker:app-0", "os:files"}) {
		t.Fatalf("FavoriteApps = %v, want [docker:app-0 os:files]", saved.FavoriteApps)
	}
	if !slices.Equal(saved.HiddenApps, []string{"docker:paperless", "bm:2"}) {
		t.Fatalf("HiddenApps = %v, want [docker:paperless bm:2]", saved.HiddenApps)
	}

	// Re-open from disk and confirm persistence.
	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	loaded := st2.GetPrefs()
	if !slices.Equal(loaded.WidgetOrder, wantOrder) || !slices.Equal(loaded.HiddenWidgets, wantHidden) || len(loaded.AppOrder) != 200 || !slices.Equal(loaded.FavoriteApps, []string{"docker:app-0", "os:files"}) || !slices.Equal(loaded.HiddenApps, []string{"docker:paperless", "bm:2"}) {
		t.Fatalf("layout prefs did not persist across reopen: %+v", loaded)
	}

	// Restore normalizes layout slices as well.
	rp := Preferences{
		Theme:         "light",
		WidgetOrder:   []string{"unknown", "memory", "memory"},
		HiddenWidgets: []string{"nope"},
		AppOrder:      []string{"", "bm:1", "bm:1", "os:files"},
	}
	if err := st2.Restore(&rp, nil, nil); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	restored := st2.GetPrefs()
	if !slices.Equal(restored.WidgetOrder, []string{"memory"}) {
		t.Fatalf("restored WidgetOrder = %v, want [memory]", restored.WidgetOrder)
	}
	if restored.HiddenWidgets != nil {
		t.Fatalf("restored HiddenWidgets = %v, want nil", restored.HiddenWidgets)
	}
	if !slices.Equal(restored.AppOrder, []string{"bm:1", "os:files"}) {
		t.Fatalf("restored AppOrder = %v, want [bm:1 os:files]", restored.AppOrder)
	}
}

func TestVNCDesktopAndSSHHosts(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Valid vnc:// desktops (default protocol becomes "vnc")
	d, err := st.UpsertDesktop(RemoteDesktop{Name: "Ev Masaüstü", URL: "vnc://100.64.0.10:5900"})
	if err != nil {
		t.Fatalf("UpsertDesktop vnc:// failed: %v", err)
	}
	if d.Protocol != "vnc" || d.ID == "" {
		t.Fatalf("unexpected vnc desktop: %+v", d)
	}
	if _, err := st.UpsertDesktop(RemoteDesktop{Name: "IPv6", URL: "vnc://[::1]:5901"}); err != nil {
		t.Fatalf("UpsertDesktop IPv6 failed: %v", err)
	}
	for _, badURL := range []string{"ftp://host", "vnc://", "vnc://host:99999", "vnc://user@host:5900", "javascript:alert(1)"} {
		if _, err := st.UpsertDesktop(RemoteDesktop{Name: "Bad", URL: badURL}); err == nil {
			t.Errorf("expected desktop URL %q to be rejected", badURL)
		}
	}

	// Valid SSH hosts (default port 22)
	h, err := st.UpsertSSHHost(SSHHost{Name: "Test Sunucusu", Host: "100.64.0.10", Username: "admin", Notes: "Tailscale"})
	if err != nil {
		t.Fatalf("UpsertSSHHost failed: %v", err)
	}
	if h.Port != 22 || h.ID == "" {
		t.Fatalf("unexpected ssh host: %+v", h)
	}
	if _, err := st.UpsertSSHHost(SSHHost{Name: "IPv6 SSH", Host: "fe80::1", Port: 2222, Username: "root"}); err != nil {
		t.Fatalf("UpsertSSHHost IPv6 failed: %v", err)
	}
	if got, ok := st.GetSSHHost(h.ID); !ok || got.Host != "100.64.0.10" {
		t.Fatalf("GetSSHHost(%q) failed: ok=%v got=%+v", h.ID, ok, got)
	}

	// Reject option injection and metacharacters
	badHosts := []SSHHost{
		{Name: "OptHost", Host: "-oProxyCommand=id", Username: "admin"},
		{Name: "OptUser", Host: "10.0.0.1", Username: "-root"},
		{Name: "SpaceHost", Host: "10.0.0.1;id", Username: "admin"},
		{Name: "ShellHost", Host: "$(whoami)", Username: "admin"},
		{Name: "SpaceUser", Host: "10.0.0.1", Username: "ka dir"},
		{Name: "PortHigh", Host: "10.0.0.1", Port: 70000, Username: "admin"},
		{Name: "Missing", Host: "", Username: "admin"},
	}
	for _, bh := range badHosts {
		if _, err := st.UpsertSSHHost(bh); err == nil {
			t.Errorf("expected bad SSH host %+v to be rejected", bh)
		}
	}

	// Persistence + Restore backward compatibility
	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st2.ListSSHHosts()) != 2 {
		t.Fatalf("expected 2 persisted SSH hosts, got %d", len(st2.ListSSHHosts()))
	}
	if err := st2.Restore(nil, nil, nil, []SSHHost{{ID: "s1", Name: "Restored", Host: "192.168.1.10", Username: "pi"}}); err != nil {
		t.Fatalf("Restore ssh_hosts failed: %v", err)
	}
	if got, ok := st2.GetSSHHost("s1"); !ok || got.Port != 22 {
		t.Fatalf("restored ssh host unexpected: ok=%v got=%+v", ok, got)
	}
	if err := st2.DeleteSSHHost(h.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := st2.GetSSHHost(h.ID); ok {
		t.Fatalf("deleted ssh host still present")
	}
}

func TestFileShares(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Passwordless single-download share (auto 10-char Base62 short token)
	info, err := st.CreateShare("docs/report.pdf", "report.pdf", time.Hour, 1, "", "")
	if err != nil {
		t.Fatalf("CreateShare: %v", err)
	}
	if len(info.Token) != 10 || info.HasPassword {
		t.Fatalf("unexpected share info: %+v", info)
	}
	for _, ch := range info.Token {
		if !strings.ContainsRune(base62Alphabet, ch) {
			t.Fatalf("token %q contains non-base62 char %q", info.Token, ch)
		}
	}
	if _, ok := st.GetShare(info.Token); !ok {
		t.Fatal("expected active share from GetShare")
	}

	// Consume once -> succeeds; second consume -> fails (single download limit)
	consumed, ok := st.ConsumeShareDownload(info.Token)
	if !ok || consumed.Downloads != 1 {
		t.Fatalf("first ConsumeShareDownload failed: ok=%v got=%+v", ok, consumed)
	}
	if _, ok := st.ConsumeShareDownload(info.Token); ok {
		t.Fatal("second ConsumeShareDownload should fail after max_downloads=1")
	}
	if _, ok := st.GetShare(info.Token); ok {
		t.Fatal("exhausted share should not be active")
	}

	// Password-protected share with custom alias
	pwInfo, err := st.CreateShare("secret.zip", "secret.zip", 24*time.Hour, 2, "gizli-parola", "  sunum_2026  ")
	if err != nil {
		t.Fatalf("CreateShare password+alias: %v", err)
	}
	if !pwInfo.HasPassword || pwInfo.Token != "sunum_2026" {
		t.Fatalf("expected HasPassword=true and token=sunum_2026, got %+v", pwInfo)
	}
	if _, err := st.CreateShare("other.txt", "other.txt", time.Hour, 0, "", "sunum_2026"); err == nil || !strings.Contains(err.Error(), "kullanımda") {
		t.Fatalf("expected duplicate alias error, got %v", err)
	}
	for _, badAlias := range []string{"ab", "-bad", "_bad", "bad alias", "bad/alias", strings.Repeat("a", 33)} {
		if _, err := st.CreateShare("other.txt", "other.txt", time.Hour, 0, "", badAlias); err == nil {
			t.Errorf("expected invalid alias %q to be rejected", badAlias)
		}
	}
	if st.VerifySharePassword(pwInfo.Token, "yanlis") {
		t.Fatal("wrong share password should fail")
	}
	if !st.VerifySharePassword(pwInfo.Token, "gizli-parola") {
		t.Fatal("correct share password should succeed")
	}

	// Persistence across reopen
	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	list := st2.ListShares()
	if len(list) != 1 || list[0].Token != pwInfo.Token || !list[0].HasPassword {
		t.Fatalf("unexpected persisted shares: %+v", list)
	}

	// Expired share is filtered out and pruned
	st2.mu.Lock()
	st2.state.Shares = append(st2.state.Shares, FileShare{
		Token:     "00112233445566778899aabbccddeeff",
		Path:      "old.txt",
		Name:      "old.txt",
		ExpiresAt: time.Now().Add(-time.Minute),
		CreatedAt: time.Now().Add(-2 * time.Hour),
	})
	st2.mu.Unlock()
	if _, ok := st2.GetShare("00112233445566778899aabbccddeeff"); ok {
		t.Fatal("expired share should not be returned")
	}
	if len(st2.ListShares()) != 1 {
		t.Fatalf("expired share should be excluded from ListShares, got %d", len(st2.ListShares()))
	}

	// Folder share persists IsDir flag across reopen
	dirInfo, err := st2.CreateShareItem("fotograflar", "fotograflar", true, 2*time.Hour, 5, "", "")
	if err != nil {
		t.Fatalf("CreateShareItem folder: %v", err)
	}
	if !dirInfo.IsDir {
		t.Fatalf("expected IsDir=true, got %+v", dirInfo)
	}
	st3, err := Open(dir)
	if err != nil {
		t.Fatalf("re-Open 3: %v", err)
	}
	gotDir, ok := st3.GetShare(dirInfo.Token)
	if !ok || !gotDir.IsDir {
		t.Fatalf("expected persisted folder share with IsDir=true, got ok=%v %+v", ok, gotDir)
	}
	if err := st3.DeleteShare(dirInfo.Token); err != nil {
		t.Fatalf("DeleteShare dir: %v", err)
	}

	// Delete share
	if err := st3.DeleteShare(pwInfo.Token); err != nil {
		t.Fatalf("DeleteShare: %v", err)
	}
	if len(st3.ListShares()) != 0 {
		t.Fatalf("expected 0 shares after DeleteShare, got %d", len(st3.ListShares()))
	}
}

func TestSessionsLogoutAllAndLockTermPrefs(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s1, err := st.SetupAdmin("admin", "supersecret123")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := st.Login("admin", "supersecret123")
	if err != nil {
		t.Fatal(err)
	}
	if got := st.ActiveSessionCount(); got != 2 {
		t.Fatalf("ActiveSessionCount = %d, want 2", got)
	}
	if err := st.LogoutAll(); err != nil {
		t.Fatalf("LogoutAll: %v", err)
	}
	if got := st.ActiveSessionCount(); got != 0 {
		t.Fatalf("ActiveSessionCount after LogoutAll = %d, want 0", got)
	}
	if _, ok := st.ValidateSession(s1.Token); ok {
		t.Fatal("s1 should be revoked after LogoutAll")
	}
	if _, ok := st.ValidateSession(s2.Token); ok {
		t.Fatal("s2 should be revoked after LogoutAll")
	}

	// AutoLockMin, TermFontSize & PublicURL normalization and persistence
	saved, err := st.SavePrefs(Preferences{Theme: "dark", AutoLockMin: 30, TermFontSize: 16, PublicURL: "  https://home.example.com///  "})
	if err != nil || saved.AutoLockMin != 30 || saved.TermFontSize != 16 || saved.PublicURL != "https://home.example.com" {
		t.Fatalf("unexpected saved prefs: %+v err=%v", saved, err)
	}
	for _, badURL := range []string{"ftp://home.example.com", "javascript:alert(1)", "https://", "home.example.com"} {
		norm, err := st.SavePrefs(Preferences{Theme: "dark", PublicURL: badURL})
		if err != nil || norm.PublicURL != "" {
			t.Fatalf("expected invalid public_url %q to be cleared, got %q err=%v", badURL, norm.PublicURL, err)
		}
	}
	clamped, err := st.SavePrefs(Preferences{Theme: "dark", AutoLockMin: 999, TermFontSize: 40, PublicURL: "http://100.64.0.1:8080/"})
	if err != nil || clamped.AutoLockMin != 240 || clamped.TermFontSize != 24 || clamped.PublicURL != "http://100.64.0.1:8080" {
		t.Fatalf("expected clamped 240/24 and trimmed public_url, got %+v err=%v", clamped, err)
	}
	defFont, err := st.SavePrefs(Preferences{Theme: "dark", AutoLockMin: -5, TermFontSize: 0})
	if err != nil || defFont.AutoLockMin != 0 || defFont.TermFontSize != 14 {
		t.Fatalf("expected clamped 0/14, got %+v err=%v", defFont, err)
	}

	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st2.ActiveSessionCount() != 0 {
		t.Fatalf("expected 0 sessions after reopen following LogoutAll")
	}
	loaded := st2.GetPrefs()
	if loaded.AutoLockMin != 0 || loaded.TermFontSize != 14 {
		t.Fatalf("unexpected reopened prefs: %+v", loaded)
	}
}

func TestPlacesPrefsAndVerifyAdminPassword(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.VerifyAdminPassword("anything") {
		t.Fatal("VerifyAdminPassword should fail before setup")
	}
	if _, err := st.SetupAdmin("admin", "correct-horse-99"); err != nil {
		t.Fatal(err)
	}
	if st.VerifyAdminPassword("") || st.VerifyAdminPassword("wrong-pass") {
		t.Fatal("VerifyAdminPassword should reject empty/wrong password")
	}
	if !st.VerifyAdminPassword("correct-horse-99") {
		t.Fatal("VerifyAdminPassword should accept valid password")
	}

	hiddenIn := make([]string, 0, 40)
	hiddenIn = append(hiddenIn, "/Pictures/", "Pictures", "../etc", "a/../../b", "Projeler\\test", "", ".", "a\x00b")
	for i := 0; i < 35; i++ {
		hiddenIn = append(hiddenIn, fmt.Sprintf("H%d", i))
	}
	orderIn := make([]string, 0, 50)
	orderIn = append(orderIn, "/Belgeler/", "Belgeler", "../secret", "Masaüstü")
	for i := 0; i < 45; i++ {
		orderIn = append(orderIn, fmt.Sprintf("O%d", i))
	}
	saved, err := st.SavePrefs(Preferences{
		Theme:           "dark",
		HiddenPlaces:    hiddenIn,
		PlacesOrder:     orderIn,
		HideRecentFiles: true,
	})
	if err != nil {
		t.Fatalf("SavePrefs: %v", err)
	}
	if len(saved.HiddenPlaces) != 30 {
		t.Fatalf("HiddenPlaces len = %d, want 30", len(saved.HiddenPlaces))
	}
	if !slices.Equal(saved.HiddenPlaces[:2], []string{"Pictures", "Projeler/test"}) {
		t.Fatalf("unexpected HiddenPlaces prefix: %v", saved.HiddenPlaces[:4])
	}
	if len(saved.PlacesOrder) != 40 {
		t.Fatalf("PlacesOrder len = %d, want 40", len(saved.PlacesOrder))
	}
	if !slices.Equal(saved.PlacesOrder[:2], []string{"Belgeler", "Masaüstü"}) {
		t.Fatalf("unexpected PlacesOrder prefix: %v", saved.PlacesOrder[:4])
	}
	if !saved.HideRecentFiles {
		t.Fatal("expected HideRecentFiles=true")
	}

	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := st2.GetPrefs()
	if !got.HideRecentFiles || len(got.HiddenPlaces) != 30 || len(got.PlacesOrder) != 40 {
		t.Fatalf("places prefs did not persist across reopen: %+v", got)
	}

	// Legacy state.json without new fields must still open cleanly with defaults.
	legacyDir := t.TempDir()
	legacy := `{"prefs":{"theme":"dark","accent":"sky","locale":"tr"},"bookmarks":[],"sessions":[]}`
	if err := os.WriteFile(filepath.Join(legacyDir, "state.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	lst, err := Open(legacyDir)
	if err != nil {
		t.Fatalf("Open legacy: %v", err)
	}
	lp := lst.GetPrefs()
	if lp.HideRecentFiles || lp.HiddenPlaces != nil || lp.PlacesOrder != nil {
		t.Fatalf("unexpected legacy defaults: %+v", lp)
	}
}

func TestSessionLockPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	one, err := st.SetupAdmin("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	two, err := st.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LockSession(one.Token); err != nil {
		t.Fatal(err)
	}
	if err := st.LockSession(one.Token); err != nil {
		t.Fatal(err)
	}
	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := st.ValidateSession(one.Token); !ok || !got.Locked {
		t.Fatal("lock did not survive store reopen")
	}
	if got, ok := st.ValidateSession(two.Token); !ok || got.Locked {
		t.Fatal("another session was locked")
	}
}

func TestUpsertWidgetUnhidesOnBothProfiles(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := "a1b2c3d4e5f6"
	key := "cw:" + id
	for _, profile := range []string{"desktop", "mobile"} {
		if _, err := st.SavePrefsFor(profile, Preferences{HiddenWidgets: []string{key}}); err != nil {
			t.Fatal(err)
		}
	}
	w, err := st.UpsertWidget(CustomWidget{ID: id, Kind: "weather", Title: "Hava", City: "Test"}, true)
	if err != nil || w.ID != id {
		t.Fatalf("widget = %+v err=%v", w, err)
	}
	for _, profile := range []string{"desktop", "mobile"} {
		for _, hidden := range st.GetPrefsFor(profile).HiddenWidgets {
			if hidden == key {
				t.Fatalf("%s still hides new widget", profile)
			}
		}
	}
}
