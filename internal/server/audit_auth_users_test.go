package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/akdrhmz/alcove/internal/store"
)

func TestCanonicalOnDiskRelKeepsPrefixForNonExistentLeaf(t *testing.T) {
	srv, _ := newTestServer(t)
	root := srv.cfg.FilesRoot
	if err := os.MkdirAll(filepath.Join(root, "Belgeler", "İzinler"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, ok := canonicalOnDiskRel(root, filepath.Join(root, "belgeler", "izinler", "yeni-yukleme.txt"))
	if !ok {
		t.Fatal("canonicalOnDiskRel returned false for non-existent leaf")
	}
	if got != "Belgeler/İzinler/yeni-yukleme.txt" {
		t.Fatalf("canonicalOnDiskRel = %q, want %q", got, "Belgeler/İzinler/yeni-yukleme.txt")
	}

	folders := []string{"Belgeler", "!Belgeler/İzinler"}
	if srv.memberPathPolicyAllows(folders, "belgeler/izinler/yeni-yukleme.txt") {
		t.Fatal("mixed-case non-existent upload into excluded folder must be denied")
	}
}

func TestMemberPathPolicyAllowsFailsClosedOnResolveError(t *testing.T) {
	srv, _ := newTestServer(t)
	if srv.memberPathPolicyAllows([]string{"."}, "ok/bad\x00file") {
		t.Fatal("memberPathPolicyAllows must fail closed when files.Resolve returns error")
	}
}

func TestRequireFileTreeResolvesSymlinkAndCasing(t *testing.T) {
	srv, _ := newTestServer(t)
	root := srv.cfg.FilesRoot
	if err := os.MkdirAll(filepath.Join(root, "Belgeler", "İzinler"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "LinkDir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../Belgeler", filepath.Join(root, "LinkDir", "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(root, "LinkDir", "escape")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := srv.store.SetupAdminWithRecovery("admin", "admin-pass-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.CreateFamilyUser("pelin", "pelin-pass-123", []string{"Belgeler", "LinkDir", "!Belgeler/İzinler"}, nil); err != nil {
		t.Fatal(err)
	}
	sess := store.Session{Username: "pelin"}

	for _, rel := range []string{"Belgeler", "belgeler", "LinkDir/alias", "LinkDir/escape"} {
		rec := httptest.NewRecorder()
		if srv.requireFileTree(rec, sess, rel) {
			t.Errorf("requireFileTree(%q) allowed, want denied", rel)
		}
		if rec.Code != http.StatusForbidden {
			t.Errorf("requireFileTree(%q) status = %d, want 403", rel, rec.Code)
		}
	}
	// Allowed directory without exclusions passes.
	if err := os.MkdirAll(filepath.Join(root, "Belgeler", "Faturalar"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if !srv.requireFileTree(rec, sess, "Belgeler/Faturalar") {
		t.Fatalf("requireFileTree denied clean subfolder: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSetupTokenConcurrentAccess(t *testing.T) {
	srv, h := newTestServer(t)
	tok := srv.SetupToken()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 50 {
			_ = srv.SetupToken()
		}
	}()
	go func() {
		defer wg.Done()
		raw, _ := json.Marshal(map[string]string{
			"username": "admin", "password": "password123", "setup_token": tok,
		})
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/setup", bytes.NewReader(raw))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
	}()
	wg.Wait()
	if got := srv.SetupToken(); got != "" {
		t.Fatalf("setup token not cleared after setup: %q", got)
	}
}

func TestIssueSSOCookieDeduplicatesEvictsOldestAndRevokes(t *testing.T) {
	srv, h := newTestServer(t)
	now := time.Now()
	sess1 := store.Session{Token: "sess-1", Username: "admin", ExpiresAt: now.Add(time.Hour)}

	w1 := httptest.NewRecorder()
	srv.issueSSOCookie(w1, false, sess1)
	w2 := httptest.NewRecorder()
	srv.issueSSOCookie(w2, false, sess1)

	srv.ssoMu.Lock()
	if len(srv.ssoTokens) != 1 {
		srv.ssoMu.Unlock()
		t.Fatalf("duplicate SSO tokens for same session: len=%d, want 1", len(srv.ssoTokens))
	}
	// Fill to 512 entries with known timestamps so entry 0 is strictly oldest.
	srv.ssoTokens = map[string]ssoTokenEntry{}
	for i := 0; i < 512; i++ {
		srv.ssoTokens["tok-"+strconv.Itoa(i)] = ssoTokenEntry{
			sessionToken: "s-" + strconv.Itoa(i),
			username:     "u",
			createdAt:    now.Add(time.Duration(i) * time.Millisecond),
			expires:      now.Add(time.Hour),
		}
	}
	srv.ssoMu.Unlock()

	w3 := httptest.NewRecorder()
	srv.issueSSOCookie(w3, false, store.Session{Token: "s-new", Username: "u", ExpiresAt: now.Add(time.Hour)})

	srv.ssoMu.Lock()
	gotLen := len(srv.ssoTokens)
	_, hasOldest := srv.ssoTokens["tok-0"]
	_, hasSecond := srv.ssoTokens["tok-1"]
	srv.ssoMu.Unlock()
	if gotLen != 512 {
		t.Fatalf("SSO table len after eviction = %d, want 512 (must not wipe map)", gotLen)
	}
	if hasOldest {
		t.Fatal("oldest SSO token tok-0 should have been evicted")
	}
	if !hasSecond {
		t.Fatal("newer SSO token tok-1 should remain")
	}

	// Verify lock / logout / logout-all remove SSO token entries from s.ssoTokens.
	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var sr map[string]any
	_ = json.Unmarshal(raw, &sr)
	admin.csrf, _ = sr["csrf"].(string)
	ssoAfterSetup := admin.sso
	if ssoAfterSetup == "" {
		t.Fatal("expected SSO cookie on setup")
	}

	// Lock revokes SSO token.
	code, _ = admin.do(t, http.MethodPost, "/api/auth/lock", nil)
	if code != http.StatusOK {
		t.Fatalf("lock: %d", code)
	}
	srv.ssoMu.Lock()
	_, stillPresent := srv.ssoTokens[ssoAfterSetup]
	srv.ssoMu.Unlock()
	if stillPresent {
		t.Fatal("lock must delete matching SSO token")
	}

	// Fresh login then logout revokes SSO token.
	admin.login(t, "admin", "admin-pass-123")
	ssoAfterLogin := admin.sso
	code, _ = admin.do(t, http.MethodPost, "/api/auth/logout", nil)
	if code != http.StatusOK {
		t.Fatalf("logout: %d", code)
	}
	srv.ssoMu.Lock()
	_, stillPresent = srv.ssoTokens[ssoAfterLogin]
	srv.ssoMu.Unlock()
	if stillPresent {
		t.Fatal("logout must delete matching SSO token")
	}

	// Fresh login then logout-all clears SSO tokens.
	admin.login(t, "admin", "admin-pass-123")
	ssoBeforeLogoutAll := admin.sso
	code, _ = admin.do(t, http.MethodPost, "/api/auth/logout-all", nil)
	if code != http.StatusOK {
		t.Fatalf("logout-all: %d", code)
	}
	srv.ssoMu.Lock()
	_, stillPresent = srv.ssoTokens[ssoBeforeLogoutAll]
	srv.ssoMu.Unlock()
	if stillPresent {
		t.Fatal("logout-all must delete matching SSO tokens")
	}
}

func TestClientIPMultipleXForwardedForHeaders(t *testing.T) {
	s := &Server{trustedProxies: parseTrustedProxySet([]string{"127.0.0.1/32"})}
	req := httptest.NewRequest(http.MethodGet, "http://localhost/", nil)
	req.RemoteAddr = "127.0.0.1:4444"
	req.Header.Add("X-Forwarded-For", "1.2.3.4")
	req.Header.Add("X-Forwarded-For", "203.0.113.42, 127.0.0.1")
	if got := s.clientIP(req); got != "203.0.113.42" {
		t.Fatalf("clientIP with multiple XFF headers = %q, want 203.0.113.42", got)
	}
}

func TestIsHTTPSAndSameOriginHardening(t *testing.T) {
	s := &Server{trustedProxies: parseTrustedProxySet([]string{"127.0.0.1/32"})}

	// Untrusted peer spoofing X-Forwarded-Proto: https -> false
	r := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/login", nil)
	r.RemoteAddr = "198.51.100.5:1234"
	r.Header.Set("X-Forwarded-Proto", "https")
	if s.isHTTPS(r) {
		t.Fatal("untrusted peer X-Forwarded-Proto must not enable HTTPS")
	}

	// Trusted proxy with proxy-side https -> true
	r = httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/login", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Add("X-Forwarded-Proto", "http")
	r.Header.Add("X-Forwarded-Proto", "https")
	if !s.isHTTPS(r) {
		t.Fatal("trusted proxy rightmost X-Forwarded-Proto=https must be HTTPS")
	}

	// Trusted proxy with client-spoofed https then proxy http -> false
	r = httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/login", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-Forwarded-Proto", "https, http")
	if s.isHTTPS(r) {
		t.Fatal("rightmost X-Forwarded-Proto=http must override spoofed prefix")
	}

	// Direct TLS -> true
	rTLS := httptest.NewRequest(http.MethodPost, "https://localhost:8080/api/auth/login", nil)
	rTLS.TLS = &tls.ConnectionState{}
	if !s.isHTTPS(rTLS) {
		t.Fatal("direct TLS must be HTTPS")
	}

	// sameOriginOK checks
	badOrigins := []string{
		"null",
		"javascript://localhost:8080",
		"http://user@localhost:8080",
		"http://localhost:8080/",
		"http://localhost:8080/path",
		"http://localhost:8080?x=1",
		"http://localhost:8080#frag",
		"http://evil.example",
	}
	for _, orig := range badOrigins {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/login", nil)
		req.Header.Set("Origin", orig)
		if s.sameOriginOK(req) {
			t.Errorf("sameOriginOK accepted malformed/invalid origin %q", orig)
		}
	}

	// Downgrade from HTTPS request to http:// origin must be rejected.
	rTLS.Header.Set("Origin", "http://localhost:8080")
	if s.sameOriginOK(rTLS) {
		t.Fatal("sameOriginOK accepted http:// origin on HTTPS request")
	}
	rTLS.Header.Set("Origin", "https://localhost:8080")
	if !s.sameOriginOK(rTLS) {
		t.Fatal("sameOriginOK rejected matching https:// origin on HTTPS request")
	}

	// Matching http:// origin on plain HTTP request succeeds.
	rHTTP := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/login", nil)
	rHTTP.Header.Set("Origin", "http://localhost:8080")
	if !s.sameOriginOK(rHTTP) {
		t.Fatal("sameOriginOK rejected matching http:// origin on HTTP request")
	}
}

func TestConfirmRateLimitingOnPasswordEndpoints(t *testing.T) {
	_, h := newTestServer(t)
	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var sr map[string]any
	_ = json.Unmarshal(raw, &sr)
	admin.csrf, _ = sr["csrf"].(string)

	for i := 0; i < loginMaxFailures; i++ {
		code, _ = admin.do(t, http.MethodPost, "/api/auth/recovery-codes", map[string]string{"current_password": "wrong"})
		if code != http.StatusBadRequest {
			t.Fatalf("attempt %d: got %d, want 400", i+1, code)
		}
	}
	if code, _ = admin.do(t, http.MethodPost, "/api/auth/recovery-codes", map[string]string{"current_password": "admin-pass-123"}); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on /api/auth/recovery-codes, got %d", code)
	}
	if code, _ = admin.do(t, http.MethodPost, "/api/auth/password", map[string]string{"current_password": "admin-pass-123", "new_password": "new-pass-456"}); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on /api/auth/password, got %d", code)
	}
}

func TestLoginLimiterConcurrentBurstAndCap(t *testing.T) {
	l := newLoginLimiter()
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.allow("10.0.0.1") {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != loginMaxFailures {
		t.Fatalf("concurrent burst allowed %d, want %d", got, loginMaxFailures)
	}

	l2 := newLoginLimiter()
	for i := 0; i < loginMaxBuckets+500; i++ {
		l2.recordFail("192.0.2." + strconv.Itoa(i))
	}
	l2.mu.Lock()
	size := len(l2.buckets)
	l2.mu.Unlock()
	if size > loginMaxBuckets {
		t.Fatalf("buckets len = %d, exceeds cap %d", size, loginMaxBuckets)
	}
}

func TestUploadWallpaperAtomicAndSaveErrorCheck(t *testing.T) {
	srv, h := newTestServer(t)
	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var sr map[string]any
	_ = json.Unmarshal(raw, &sr)
	admin.csrf, _ = sr["csrf"].(string)

	// Minimal valid 1x1 PNG header + JPEG header recognized by http.DetectContentType.
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	jpgBytes := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00\xff\xd9")

	upload := func(data []byte, name string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write(data)
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/wallpaper", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Origin", "http://localhost:8080")
		req.Header.Set("X-CSRF-Token", admin.csrf)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: admin.cookie})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := upload(pngBytes, "w.png"); rec.Code != http.StatusOK {
		t.Fatalf("upload png: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.DataDir, "wallpaper.png")); err != nil {
		t.Fatalf("wallpaper.png missing: %v", err)
	}
	if rec := upload(jpgBytes, "w.jpg"); rec.Code != http.StatusOK {
		t.Fatalf("upload jpg: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.DataDir, "wallpaper.jpg")); err != nil {
		t.Fatalf("wallpaper.jpg missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.DataDir, "wallpaper.png")); !os.IsNotExist(err) {
		t.Fatalf("old wallpaper.png was not removed: %v", err)
	}

	// Simulate SavePrefsFor failure -> HTTP 500.
	block := filepath.Join(srv.cfg.DataDir, "users", "admin", "settings.json.tmp")
	if err := os.Mkdir(block, 0o700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(block)
	if rec := upload(jpgBytes, "w2.jpg"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when SavePrefsFor fails, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestCachedEngineInfoSkipsCanceledContext(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/system", nil).WithContext(ctx)
	_ = srv.cachedEngineInfo(req)
	srv.engineMu.Lock()
	cached := srv.engineCacheOK
	srv.engineMu.Unlock()
	if cached {
		t.Fatal("cachedEngineInfo must not cache when request context is canceled")
	}
}

func TestEnsureUserFolderRollsBackCreatedParentsOnFailure(t *testing.T) {
	root := t.TempDir()
	// Second segment exceeds Linux NAME_MAX (255), forcing Mkdir failure after NewParent is created.
	badRel := "NewParent/" + strings.Repeat("x", 300)
	if _, err := ensureUserFolder(root, badRel); err == nil {
		t.Fatal("expected ensureUserFolder to fail on overlong segment")
	}
	if _, err := os.Stat(filepath.Join(root, "NewParent")); !os.IsNotExist(err) {
		t.Fatalf("ensureUserFolder left orphaned NewParent directory behind: %v", err)
	}
}
