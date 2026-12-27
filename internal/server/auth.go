package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/akdrhmz/alcove/internal/config"
	"github.com/akdrhmz/alcove/internal/store"
)

const loginMaxBuckets = 4096

type loginBucket struct {
	fails    int
	reserved int
	resetAt  time.Time
}

type loginLimiter struct {
	mu      sync.Mutex
	buckets map[string]loginBucket
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{buckets: make(map[string]loginBucket)}
}

func (l *loginLimiter) pruneAndCapLocked(now time.Time, keepIP string) {
	if len(l.buckets) > 1024 {
		for k, b := range l.buckets {
			if now.After(b.resetAt) {
				delete(l.buckets, k)
			}
		}
	}
	if _, exists := l.buckets[keepIP]; exists {
		return
	}
	for len(l.buckets) >= loginMaxBuckets {
		oldestKey := ""
		var oldestReset time.Time
		for k, b := range l.buckets {
			if oldestKey == "" || b.resetAt.Before(oldestReset) {
				oldestKey = k
				oldestReset = b.resetAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(l.buckets, oldestKey)
	}
}

func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.pruneAndCapLocked(now, ip)
	b, ok := l.buckets[ip]
	if !ok || now.After(b.resetAt) {
		b = loginBucket{resetAt: now.Add(loginWindow)}
	}
	if b.fails+b.reserved >= loginMaxFailures {
		return false
	}
	b.reserved++
	l.buckets[ip] = b
	return true
}

func (l *loginLimiter) recordFail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.pruneAndCapLocked(now, ip)
	b, ok := l.buckets[ip]
	if !ok || now.After(b.resetAt) {
		b = loginBucket{resetAt: now.Add(loginWindow)}
	}
	if b.reserved > 0 {
		b.reserved--
	}
	b.fails++
	l.buckets[ip] = b
}

func (l *loginLimiter) release(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[ip]
	if !ok {
		return
	}
	if b.reserved > 0 {
		b.reserved--
	}
	if b.fails == 0 && b.reserved == 0 {
		delete(l.buckets, ip)
		return
	}
	l.buckets[ip] = b
}

func (l *loginLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, ip)
}

type trustedProxySet []*net.IPNet

func defaultTrustedProxySet() trustedProxySet {
	set := make(trustedProxySet, 0, 2)
	for _, entry := range []string{"127.0.0.0/8", "::1/128"} {
		if _, network, err := net.ParseCIDR(entry); err == nil {
			set = append(set, network)
		}
	}
	return set
}

func parseTrustedProxySet(entries []string) trustedProxySet {
	if len(entries) == 0 {
		return defaultTrustedProxySet()
	}
	set := make(trustedProxySet, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if _, network, err := net.ParseCIDR(entry); err == nil {
				set = append(set, network)
			}
			continue
		}
		ip := net.ParseIP(entry)
		if ip == nil {
			continue
		}
		bits := 128
		if v4 := ip.To4(); v4 != nil {
			ip, bits = v4, 32
		}
		mask := net.CIDRMask(bits, bits)
		set = append(set, &net.IPNet{IP: ip.Mask(mask), Mask: mask})
	}
	if len(set) == 0 {
		return defaultTrustedProxySet()
	}
	return set
}

func (p trustedProxySet) contains(ip net.IP) bool {
	for _, network := range p {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func canonicalIP(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	host = strings.TrimSpace(host)
	peer := net.ParseIP(host)
	if peer == nil {
		return host
	}
	trusted := s.trustedProxies
	if len(trusted) == 0 {
		trusted = defaultTrustedProxySet()
	}
	candidate := canonicalIP(peer)
	if !trusted.contains(peer) {
		return candidate
	}
	// Walk the forwarded chain from the proxy side. The rightmost untrusted
	// address is the real client; a spoofed prefix cannot win.
	for _, raw := range reverseSplit(strings.Join(r.Header.Values("X-Forwarded-For"), ",")) {
		ip := net.ParseIP(strings.TrimSpace(raw))
		if ip == nil {
			break
		}
		candidate = canonicalIP(ip)
		if !trusted.contains(ip) {
			return candidate
		}
	}
	return candidate
}

func (s *Server) peerTrusted(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(strings.TrimSpace(host))
	if peer == nil {
		return false
	}
	trusted := s.trustedProxies
	if len(trusted) == 0 {
		trusted = defaultTrustedProxySet()
	}
	return trusted.contains(peer)
}

func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !s.peerTrusted(r) {
		return false
	}
	for _, raw := range reverseSplit(strings.Join(r.Header.Values("X-Forwarded-Proto"), ",")) {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		return strings.EqualFold(v, "https")
	}
	return false
}

func reverseSplit(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return parts
}

func (s *Server) withOriginCheck(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.sameOriginOK(r) {
			writeErr(w, http.StatusForbidden, "origin doğrulanamadı")
			return
		}
		next(w, r)
	}
}

func (s *Server) withWebSocketOriginCheck(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(r.Header.Get("Origin")) == "" || !s.sameOriginOK(r) {
			writeErr(w, http.StatusForbidden, "origin doğrulanamadı")
			return
		}
		next(w, r)
	}
}

func (s *Server) sameOriginOK(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if s.isHTTPS(r) && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return u.Host != "" && strings.EqualFold(u.Host, r.Host)
}

type authedHandler func(w http.ResponseWriter, r *http.Request, sess store.Session)

// sessionCookieTokens returns every cookie named alcove_session. A browser
// can briefly hold both a stale host-only cookie and the shared .example.com
// cookie after the SSO domain migration; accept any valid one instead of only
// the first cookie header entry.
func sessionCookieTokens(r *http.Request) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range r.Cookies() {
		if c.Name != sessionCookieName || c.Value == "" || seen[c.Value] {
			continue
		}
		seen[c.Value] = true
		out = append(out, c.Value)
	}
	return out
}

func (s *Server) sessionFromCookies(r *http.Request) (store.Session, bool) {
	for _, token := range sessionCookieTokens(r) {
		if sess, ok := s.store.ValidateSession(token); ok {
			return sess, true
		}
	}
	return store.Session{}, false
}

func (s *Server) auth(requireCSRF bool, fn authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if requireCSRF && !s.sameOriginOK(r) {
			writeErr(w, http.StatusForbidden, "origin doğrulanamadı")
			return
		}
		tokens := sessionCookieTokens(r)
		if len(tokens) == 0 {
			writeErr(w, http.StatusUnauthorized, "oturum gerekli")
			return
		}
		sess, ok := s.sessionFromCookies(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "oturum süresi dolmuş")
			return
		}
		if requireCSRF {
			got := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
			if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(sess.CSRF)) != 1 {
				writeErr(w, http.StatusForbidden, "CSRF belirteci geçersiz")
				return
			}
		}
		if sess.Locked && r.URL.Path != "/api/auth/lock" && r.URL.Path != "/api/auth/logout" {
			writeErr(w, http.StatusLocked, "ekran kilitli")
			return
		}
		if r.URL.Path != "/api/auth/first-password" && r.URL.Path != "/api/auth/logout" &&
			!s.store.IsAdminUsername(sess.Username) && s.store.MustChangePasswordFor(sess.Username) {
			writeErr(w, http.StatusPreconditionRequired, "ilk girişte parola değiştirilmeli")
			return
		}
		fn(w, r, sess)
	}
}

// admin restricts a route to the primary administrator account.
func (s *Server) admin(requireCSRF bool, fn authedHandler) http.HandlerFunc {
	return s.auth(requireCSRF, func(w http.ResponseWriter, r *http.Request, sess store.Session) {
		if !s.store.IsAdminUsername(sess.Username) {
			writeErr(w, http.StatusForbidden, "bu işlem yalnız yöneticiye açık")
			return
		}
		fn(w, r, sess)
	})
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, sess store.Session) {
	secure := s.isHTTPS(r)
	// When a parent cookie scope is configured, drop any prior host-only copy
	// and emit one shared subdomain cookie so the forward-auth gate sees it.
	if s.cfg.CookieDomain != "" {
		// Drop any legacy parent-domain session cookie from older builds: the
		// session cookie is now always host-only.
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    "",
			Path:     "/",
			Domain:   s.cfg.CookieDomain,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure,
			MaxAge:   -1,
		})
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sess.Token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		Expires:  sess.ExpiresAt,
	})
	s.issueSSOCookie(w, secure, sess)
}

const (
	ssoCookieName = "alcove_sso"
	ssoCookieTTL  = 12 * time.Hour
)

type ssoTokenEntry struct {
	sessionToken string
	username     string
	createdAt    time.Time
	expires      time.Time
}

func (s *Server) revokeSSOTokensForSession(sessionToken string) {
	if sessionToken == "" {
		return
	}
	s.ssoMu.Lock()
	for k, e := range s.ssoTokens {
		if e.sessionToken == sessionToken {
			delete(s.ssoTokens, k)
		}
	}
	s.ssoMu.Unlock()
}

func (s *Server) revokeSSOTokensForUser(username, sessionToken string) {
	s.ssoMu.Lock()
	for k, e := range s.ssoTokens {
		if (sessionToken != "" && e.sessionToken == sessionToken) ||
			(username != "" && strings.EqualFold(e.username, username)) {
			delete(s.ssoTokens, k)
		}
	}
	s.ssoMu.Unlock()
}

func (s *Server) clearAllSSOTokens() {
	s.ssoMu.Lock()
	s.ssoTokens = map[string]ssoTokenEntry{}
	s.ssoMu.Unlock()
}

func (s *Server) ssoCookieSession(r *http.Request) (string, bool) {
	now := time.Now()
	s.ssoMu.Lock()
	defer s.ssoMu.Unlock()
	for _, c := range r.Cookies() {
		if c.Name != ssoCookieName || c.Value == "" {
			continue
		}
		if e, ok := s.ssoTokens[c.Value]; ok && now.Before(e.expires) {
			return e.sessionToken, true
		}
	}
	return "", false
}

func (s *Server) hasValidSSORefresh(r *http.Request, sessionToken string) bool {
	tok, ok := s.ssoCookieSession(r)
	return ok && tok == sessionToken
}

// issueSSOCookie sets the dedicated forward-auth assertion cookie. It carries
// a separate random token mapped to the session token (not the session token
// itself) so sibling subdomains never see the Alcove session credential and
// the assertion dies as soon as the session is revoked or expires.
func (s *Server) issueSSOCookie(w http.ResponseWriter, secure bool, sess store.Session) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return
	}
	token := hex.EncodeToString(raw)
	now := time.Now()
	exp := now.Add(ssoCookieTTL)
	if sess.ExpiresAt.Before(exp) {
		exp = sess.ExpiresAt
	}
	s.ssoMu.Lock()
	if s.ssoTokens == nil {
		s.ssoTokens = map[string]ssoTokenEntry{}
	}
	for k, e := range s.ssoTokens {
		if now.After(e.expires) || e.sessionToken == sess.Token {
			delete(s.ssoTokens, k)
		}
	}
	for len(s.ssoTokens) >= 512 {
		oldestKey := ""
		var oldestTime time.Time
		for k, e := range s.ssoTokens {
			t := e.createdAt
			if t.IsZero() {
				t = e.expires
			}
			if oldestKey == "" || t.Before(oldestTime) {
				oldestKey = k
				oldestTime = t
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.ssoTokens, oldestKey)
	}
	s.ssoTokens[token] = ssoTokenEntry{
		sessionToken: sess.Token,
		username:     sess.Username,
		createdAt:    now,
		expires:      exp,
	}
	s.ssoMu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name:     ssoCookieName,
		Value:    token,
		Path:     "/",
		Domain:   s.cfg.CookieDomain,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		Expires:  exp,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	secure := s.isHTTPS(r)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   -1,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     ssoCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   -1,
	})
	if s.cfg.CookieDomain != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    "",
			Path:     "/",
			Domain:   s.cfg.CookieDomain,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure,
			MaxAge:   -1,
		})
		http.SetCookie(w, &http.Cookie{
			Name:     ssoCookieName,
			Value:    "",
			Path:     "/",
			Domain:   s.cfg.CookieDomain,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure,
			MaxAge:   -1,
		})
	}
}

// requestPrefsProfile chooses the preference profile from the client hint,
// falling back to the user agent for direct requests.
func requestPrefsProfile(r *http.Request) string {
	if p := strings.ToLower(strings.TrimSpace(r.Header.Get("X-HC-Profile"))); p == "mobile" || p == "desktop" {
		return p
	}
	ua := strings.ToLower(r.UserAgent())
	if strings.Contains(ua, "android") || strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad") || strings.Contains(ua, "ipod") || strings.Contains(ua, "mobile") {
		return "mobile"
	}
	return "desktop"
}

// explicitPrefsProfile accepts an optional ?profile= override for authenticated
// cross-device settings sync; otherwise it follows the request's device.
func explicitPrefsProfile(r *http.Request) string {
	if p := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("profile"))); p == "mobile" || p == "desktop" {
		return p
	}
	return requestPrefsProfile(r)
}

func (s *Server) putIdentity(resp map[string]any, username string) {
	p := s.store.ProfileFor(username)
	resp["username"] = p.Username
	resp["display_name"] = p.DisplayName
	resp["avatar"] = p.Avatar
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	needsSetup := s.store.NeedsSetup()
	resp := map[string]any{
		"needs_setup":   needsSetup,
		"authenticated": false,
		"prefs":         store.DefaultPrefs(),
		"version":       config.Version,
		"demo":          s.cfg.DemoMode,
		"cookie_domain": s.cfg.CookieDomain,
	}
	if !needsSetup {
		if sess, ok := s.sessionFromCookies(r); ok {
			// Forward-auth assertions live in memory and vanish on restart while
			// the session cookie survives. Re-mint the shared assertion whenever
			// the browser comes back without a usable one, otherwise NPM's login
			// redirect lands on an already signed-in Alcove and loops back to
			// the app without ever getting a fresh cookie.
			if !sess.Locked && !s.store.MustChangePasswordFor(sess.Username) && !s.hasValidSSORefresh(r, sess.Token) {
				s.issueSSOCookie(w, s.isHTTPS(r), sess)
			}
			resp["authenticated"] = true
			resp["locked"] = sess.Locked
			s.putIdentity(resp, sess.Username)
			resp["csrf"] = sess.CSRF
			resp["sessions_count"] = s.store.ActiveSessionCountFor(sess.Username)
			resp["prefs"] = s.store.GetPrefsForUser(requestPrefsProfile(r), sess.Username)
			if s.store.IsAdminUsername(sess.Username) {
				resp["role"] = "admin"
				resp["is_admin"] = true
				resp["recovery_codes_remaining"] = s.store.RecoveryCodeCount()
			} else {
				resp["role"] = "member"
				resp["is_admin"] = false
				resp["recovery_codes_remaining"] = s.store.RecoveryCodeCountFor(sess.Username)
				resp["must_change_password"] = s.store.MustChangePasswordFor(sess.Username)
				if access, ok := s.store.UserAccessFor(sess.Username); ok {
					resp["folders"] = access.Folders
					resp["apps"] = access.Apps
				}
			}
			if until, unlocked := s.isSysUnlocked(sess.Token); unlocked {
				resp["sys_unlocked_until"] = until.UTC().Format(time.RFC3339)
			} else {
				resp["sys_unlocked_until"] = ""
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// SetupToken returns the one-time first-run setup secret. It is printed on the
// host console at startup and required by POST /api/auth/setup, so a network
// peer cannot claim the administrator account before the owner completes setup.
func (s *Server) SetupToken() string {
	s.setupTokenMu.Lock()
	defer s.setupTokenMu.Unlock()
	return s.setupToken
}

func newSetupToken() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	h := hex.EncodeToString(raw)
	return h
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if !s.store.NeedsSetup() {
		writeErr(w, http.StatusConflict, "kurulum zaten tamamlandı")
		return
	}
	var body struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		SetupToken string `json:"setup_token"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	got := strings.TrimSpace(body.SetupToken)
	s.setupTokenMu.Lock()
	expected := s.setupToken
	s.setupTokenMu.Unlock()
	if expected == "" || subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
		writeErr(w, http.StatusForbidden, "kurulum anahtarı gerekli — sunucu konsolunda yazar")
		return
	}
	sess, recoveryCodes, err := s.store.SetupAdminWithRecovery(body.Username, body.Password)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.setupTokenMu.Lock()
	s.setupToken = ""
	s.setupTokenMu.Unlock()
	s.setSessionCookie(w, r, sess)
	resp := map[string]any{
		"authenticated":  true,
		"username":       sess.Username,
		"csrf":           sess.CSRF,
		"role":           "admin",
		"is_admin":       true,
		"prefs":          s.store.GetPrefsForUser(requestPrefsProfile(r), sess.Username),
		"recovery_codes": recoveryCodes,
	}
	s.putIdentity(resp, sess.Username)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAuthRecover(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.limiter.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız deneme — birkaç dakika bekleyin")
		return
	}
	var body struct {
		Username    string `json:"username"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		s.limiter.release(ip)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(body.NewPassword) < 6 {
		s.limiter.release(ip)
		writeErr(w, http.StatusBadRequest, "yeni parola en az 6 karakter olmalı")
		return
	}
	sess, recoveryCodes, err := s.store.RedeemRecoveryCode(body.Username, body.Code, body.NewPassword)
	if err != nil {
		if errors.Is(err, store.ErrRecoveryCodeInvalid) {
			s.limiter.recordFail(ip)
			writeErr(w, http.StatusUnauthorized, err.Error())
			return
		}
		s.limiter.release(ip)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.limiter.reset(ip)
	if s.store.IsAdminUsername(sess.Username) {
		s.clearAllSysUnlocks()
		s.clearAllSSOTokens()
	} else {
		s.clearSysUnlock(sess.Token)
		s.revokeSSOTokensForUser(sess.Username, sess.Token)
	}
	s.setSessionCookie(w, r, sess)
	resp := map[string]any{
		"authenticated":  true,
		"username":       sess.Username,
		"csrf":           sess.CSRF,
		"sessions_count": s.store.ActiveSessionCountFor(sess.Username),
		"prefs":          s.store.GetPrefsForUser(requestPrefsProfile(r), sess.Username),
		"recovery_codes": recoveryCodes,
	}
	s.putIdentity(resp, sess.Username)
	if s.store.IsAdminUsername(sess.Username) {
		resp["role"] = "admin"
		resp["is_admin"] = true
		resp["recovery_codes_remaining"] = s.store.RecoveryCodeCount()
	} else {
		resp["role"] = "member"
		resp["is_admin"] = false
		resp["must_change_password"] = false
		resp["recovery_codes_remaining"] = len(recoveryCodes)
		if access, ok := s.store.UserAccessFor(sess.Username); ok {
			resp["folders"] = access.Folders
			resp["apps"] = access.Apps
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRegenerateRecoveryCodes(w http.ResponseWriter, r *http.Request, sess store.Session) {
	ip := s.clientIP(r)
	if !s.confirmLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız deneme — birkaç dakika bekleyin")
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		s.confirmLimit.release(ip)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	codes, err := s.store.RegenerateRecoveryCodesForUser(sess.Username, body.CurrentPassword)
	if err != nil {
		if errors.Is(err, store.ErrProfilePasswordWrong) {
			s.confirmLimit.recordFail(ip)
		} else {
			s.confirmLimit.release(ip)
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.confirmLimit.reset(ip)
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes, "recovery_codes_remaining": len(codes)})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.limiter.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız giriş denemesi — birkaç dakika bekleyin")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		s.limiter.release(ip)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// A successful unlock replaces the old, locked session with a fresh one.
	var lockedToken string
	for _, token := range sessionCookieTokens(r) {
		if old, ok := s.store.ValidateSession(token); ok && old.Locked {
			lockedToken = old.Token
			break
		}
	}
	sess, err := s.store.Login(body.Username, body.Password)
	if err != nil {
		s.limiter.recordFail(ip)
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.limiter.reset(ip)
	if lockedToken != "" {
		s.store.DeleteSession(lockedToken)
		s.clearSysUnlock(lockedToken)
		s.revokeSSOTokensForSession(lockedToken)
	}
	s.setSessionCookie(w, r, sess)
	isAdmin := s.store.IsAdminUsername(sess.Username)
	resp := map[string]any{
		"authenticated":  true,
		"username":       sess.Username,
		"csrf":           sess.CSRF,
		"sessions_count": s.store.ActiveSessionCountFor(sess.Username),
		"prefs":          s.store.GetPrefsForUser(requestPrefsProfile(r), sess.Username),
	}
	s.putIdentity(resp, sess.Username)
	if isAdmin {
		resp["role"] = "admin"
		resp["is_admin"] = true
		resp["recovery_codes_remaining"] = s.store.RecoveryCodeCount()
	} else {
		resp["role"] = "member"
		resp["is_admin"] = false
		resp["recovery_codes_remaining"] = s.store.RecoveryCodeCountFor(sess.Username)
		resp["must_change_password"] = s.store.MustChangePasswordFor(sess.Username)
		if access, ok := s.store.UserAccessFor(sess.Username); ok {
			resp["folders"] = access.Folders
			resp["apps"] = access.Apps
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAuthLock(w http.ResponseWriter, _ *http.Request, sess store.Session) {
	if err := s.store.LockSession(sess.Token); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.clearSysUnlock(sess.Token)
	s.revokeSSOTokensForSession(sess.Token)
	writeJSON(w, http.StatusOK, map[string]bool{"locked": true})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request, sess store.Session) {
	s.clearSysUnlock(sess.Token)
	s.revokeSSOTokensForSession(sess.Token)
	s.store.DeleteSession(sess.Token)
	s.clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAuthLogoutAll(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if err := s.store.LogoutAllFor(sess.Username); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.store.IsAdminUsername(sess.Username) {
		s.clearAllSysUnlocks()
		s.clearAllSSOTokens()
	} else {
		s.clearSysUnlock(sess.Token)
		s.revokeSSOTokensForUser(sess.Username, sess.Token)
	}
	s.clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFirstPassword(w http.ResponseWriter, r *http.Request, sess store.Session) {
	ip := s.clientIP(r)
	if !s.confirmLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız deneme — birkaç dakika bekleyin")
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		s.confirmLimit.release(ip)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	codes, err := s.store.CompleteFirstPassword(sess.Username, sess.Token, body.CurrentPassword, body.NewPassword)
	if err != nil {
		if errors.Is(err, store.ErrProfilePasswordWrong) {
			s.confirmLimit.recordFail(ip)
		} else {
			s.confirmLimit.release(ip)
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.confirmLimit.reset(ip)
	if s.store.IsAdminUsername(sess.Username) {
		s.clearAllSysUnlocks()
	} else {
		s.clearSysUnlock(sess.Token)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                       true,
		"must_change_password":     false,
		"recovery_codes":           codes,
		"recovery_codes_remaining": len(codes),
	})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, sess store.Session) {
	ip := s.clientIP(r)
	if !s.confirmLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız deneme — birkaç dakika bekleyin")
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		s.confirmLimit.release(ip)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.ChangePasswordFor(sess.Username, sess.Token, body.CurrentPassword, body.NewPassword); err != nil {
		if errors.Is(err, store.ErrProfilePasswordWrong) {
			s.confirmLimit.recordFail(ip)
		} else {
			s.confirmLimit.release(ip)
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.confirmLimit.reset(ip)
	if s.store.IsAdminUsername(sess.Username) {
		s.clearAllSysUnlocks()
	} else {
		s.clearSysUnlock(sess.Token)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetProfile(w http.ResponseWriter, _ *http.Request, sess store.Session) {
	writeJSON(w, http.StatusOK, s.store.ProfileFor(sess.Username))
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body store.ProfileUpdate
	if err := decodeJSON(w, r, &body, 768<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ip := s.clientIP(r)
	passwordAttempt := strings.TrimSpace(body.CurrentPassword) != ""
	if passwordAttempt && !s.profileLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız deneme — birkaç dakika bekleyin")
		return
	}
	profile, err := s.store.UpdateOwnProfile(sess.Username, body)
	if err != nil {
		if passwordAttempt {
			if errors.Is(err, store.ErrProfilePasswordWrong) {
				s.profileLimit.recordFail(ip)
			} else {
				s.profileLimit.release(ip)
			}
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if passwordAttempt {
		s.profileLimit.reset(ip)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"username":     profile.Username,
		"display_name": profile.DisplayName,
		"avatar":       profile.Avatar,
	})
}
