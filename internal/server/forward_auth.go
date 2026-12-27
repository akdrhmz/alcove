package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"
)

type forwardAuthEntry struct {
	username string
	stamp    string
	expires  time.Time
}

const forwardAuthCacheTTL = 2 * time.Minute

// handleForwardAuth is the optional Alcove forward-auth gate for Nginx
// auth_request. A browser that already signed in at Alcove carries the
// shared session cookie; API clients may still use HTTP Basic credentials
// against local accounts. It never creates a web session and never emits a
// Basic challenge, so browsers are redirected to the Alcove login UI by NPM.
func (s *Server) handleForwardAuth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if user, ok := s.forwardAuthCookieUser(r); ok {
		s.writeForwardAuthOK(w, user)
		return
	}
	user, pass, hasBasic := r.BasicAuth()
	if !hasBasic {
		http.Error(w, "Alcove girişi gerekli", http.StatusUnauthorized)
		return
	}
	ip := s.clientIP(r)
	if !s.forwardLimit.allow(ip) {
		http.Error(w, "çok fazla deneme; biraz sonra tekrar deneyin", http.StatusTooManyRequests)
		return
	}
	if user == "" || pass == "" || len(pass) > 256 {
		http.Error(w, "Alcove girişi gerekli", http.StatusUnauthorized)
		return
	}
	canonical, ok := s.verifyForwardAuth(user, pass)
	if !ok {
		s.forwardLimit.recordFail(ip)
		http.Error(w, "kullanıcı adı veya parola hatalı", http.StatusUnauthorized)
		return
	}
	s.forwardLimit.reset(ip)
	s.writeForwardAuthOK(w, canonical)
}

func (s *Server) writeForwardAuthOK(w http.ResponseWriter, user string) {
	w.Header().Set("X-Forwarded-User", user)
	w.Header().Set("X-Authenticated-User", user)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) forwardAuthCookieUser(r *http.Request) (string, bool) {
	for _, c := range r.Cookies() {
		if c.Name != ssoCookieName || c.Value == "" {
			continue
		}
		s.ssoMu.Lock()
		e, ok := s.ssoTokens[c.Value]
		s.ssoMu.Unlock()
		if !ok || time.Now().After(e.expires) {
			continue
		}
		// The assertion is bound to the session: revoking or locking the
		// session, or a forced password change, invalidates it immediately.
		sess, ok := s.store.ValidateSession(e.sessionToken)
		if !ok || sess.Locked || s.store.MustChangePasswordFor(sess.Username) {
			continue
		}
		return sess.Username, true
	}
	return "", false
}

func (s *Server) verifyForwardAuth(user, pass string) (string, bool) {
	sum := sha256.Sum256([]byte(user + "\x00" + pass))
	key := hex.EncodeToString(sum[:])
	now := time.Now()
	s.forwardAuthMu.Lock()
	if e, ok := s.forwardAuthMap[key]; ok {
		if now.Before(e.expires) && e.stamp != "" && s.store.UserActive(e.username) &&
			!s.store.MustChangePasswordFor(e.username) &&
			s.store.UserCredentialStamp(e.username) == e.stamp {
			user := e.username
			s.forwardAuthMu.Unlock()
			return user, true
		}
		delete(s.forwardAuthMap, key)
	}
	s.forwardAuthMu.Unlock()

	canonical, stamp, ok := s.store.VerifyUserPasswordStamp(user, pass)
	if !ok || s.store.MustChangePasswordFor(canonical) {
		return "", false
	}
	s.forwardAuthMu.Lock()
	if len(s.forwardAuthMap) >= 256 {
		for k, e := range s.forwardAuthMap {
			if now.After(e.expires) {
				delete(s.forwardAuthMap, k)
			}
		}
		if len(s.forwardAuthMap) >= 256 {
			s.forwardAuthMap = make(map[string]forwardAuthEntry)
		}
	}
	s.forwardAuthMap[key] = forwardAuthEntry{username: canonical, stamp: stamp, expires: now.Add(forwardAuthCacheTTL)}
	s.forwardAuthMu.Unlock()
	return canonical, true
}
