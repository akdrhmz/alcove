package store

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"
	"unicode"

	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
)

// FamilyUser is an optional non-administrator account. The single administrator
// keeps using the existing Admin account; family members are additive and can
// only see the folders and Alcove app tiles assigned to them.
type FamilyUser struct {
	Username           string         `json:"username"`
	DisplayName        string         `json:"display_name,omitempty"`
	Avatar             string         `json:"avatar,omitempty"`
	PasswordSalt       string         `json:"password_salt"`
	PasswordHash       string         `json:"password_hash"`
	CreatedAt          time.Time      `json:"created_at"`
	LastLoginAt        time.Time      `json:"last_login_at,omitempty"`
	Disabled           bool           `json:"disabled,omitempty"`
	MustChangePassword bool           `json:"must_change_password,omitempty"`
	RecoveryCodes      []RecoveryCode `json:"recovery_codes,omitempty"`
	RecoveryCodesAt    time.Time      `json:"recovery_codes_at,omitempty"`
	Folders            []string       `json:"folders,omitempty"`
	Apps               []string       `json:"apps,omitempty"`
}

// FamilyUserInfo is the secret-free view used by the admin UI.
type FamilyUserInfo struct {
	Username           string    `json:"username"`
	DisplayName        string    `json:"display_name,omitempty"`
	Avatar             string    `json:"avatar,omitempty"`
	Role               string    `json:"role"`
	CreatedAt          time.Time `json:"created_at"`
	LastLoginAt        time.Time `json:"last_login_at,omitempty"`
	Disabled           bool      `json:"disabled"`
	MustChangePassword bool      `json:"must_change_password,omitempty"`
	RecoveryCodesCount int       `json:"recovery_codes_count,omitempty"`
	Folders            []string  `json:"folders"`
	Apps               []string  `json:"apps"`
	Sessions           int       `json:"sessions_count"`
}

// UserAccess is the server-side authorization view of a session user.
type UserAccess struct {
	Username string   `json:"username"`
	IsAdmin  bool     `json:"is_admin"`
	Folders  []string `json:"folders,omitempty"`
	Apps     []string `json:"apps,omitempty"`
	Disabled bool     `json:"disabled,omitempty"`
}

func normalizeUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if len([]rune(username)) < 2 || len([]rune(username)) > 32 {
		return "", errors.New("kullanıcı adı 2–32 karakter olmalı")
	}
	if username == "." || username == ".." || strings.Trim(username, ".") == "" {
		return "", errors.New("kullanıcı adı yalnız noktalardan oluşamaz")
	}
	for _, r := range username {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' {
			continue
		}
		return "", errors.New("kullanıcı adı yalnız harf, rakam, nokta, tire ve alt çizgi içerebilir")
	}
	return username, nil
}

func normalizeMemberFolder(raw string) (string, error) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if s == "" {
		return "", errors.New("klasör yolu boş olamaz")
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return "", errors.New("geçersiz klasör yolu")
		}
	}
	clean := path.Clean("/" + s)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" {
		return ".", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", errors.New("geçersiz klasör yolu")
	}
	return clean, nil
}

func folderPathCovers(parent, child string) bool {
	if parent == "." {
		return true
	}
	return child == parent || strings.HasPrefix(child, parent+"/")
}

// normalizeMemberFolders canonicalizes member folder rules. A value beginning
// with "!" is an exclusion inside an included subtree (for example
// "Belgeler" + "!Belgeler/İzinler"); exclusions are kept only when nested under
// an include, are deduplicated, and never live in a separate API field so old
// state files stay readable.
func normalizeMemberFolders(items []string) ([]string, error) {
	includes := make([]string, 0, len(items))
	rawExcludes := make([]string, 0)
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if strings.HasPrefix(s, "!") {
			clean, err := normalizeMemberFolder(strings.TrimSpace(strings.TrimPrefix(s, "!")))
			if err != nil {
				return nil, err
			}
			if clean != "." {
				rawExcludes = append(rawExcludes, clean)
			}
			continue
		}
		clean, err := normalizeMemberFolder(raw)
		if err != nil {
			return nil, err
		}
		includes = append(includes, clean)
	}
	normIncludes := canonicalizeMemberFolders(includes)
	if len(normIncludes) == 0 {
		return []string{}, nil
	}
	out := append([]string{}, normIncludes...)
	for _, exclude := range canonicalizeMemberExclusions(normIncludes, rawExcludes) {
		out = append(out, "!"+exclude)
	}
	return out, nil
}

func canonicalizeMemberFolders(items []string) []string {
	out := make([]string, 0, len(items))
	for _, clean := range items {
		if clean == "." {
			return []string{"."} // whole files root covers every other entry
		}
		covered := false
		for _, existing := range out {
			if folderPathCovers(existing, clean) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		// A newly selected parent replaces explicit child entries: the
		// allowlist is a minimal set of roots, never redundant coverage.
		kept := out[:0]
		for _, existing := range out {
			if !folderPathCovers(clean, existing) {
				kept = append(kept, existing)
			}
		}
		out = append(kept, clean)
	}
	return out
}

func canonicalizeMemberExclusions(includes, candidates []string) []string {
	out := make([]string, 0, len(candidates))
	for _, clean := range candidates {
		valid := false
		for _, inc := range includes {
			if inc == "." && clean != "." {
				valid = true
				break
			}
			if clean != inc && folderPathCovers(inc, clean) {
				valid = true
				break
			}
		}
		if !valid {
			continue
		}
		covered := false
		for _, existing := range out {
			if folderPathCovers(existing, clean) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		kept := out[:0]
		for _, existing := range out {
			if !folderPathCovers(clean, existing) {
				kept = append(kept, existing)
			}
		}
		out = append(kept, clean)
	}
	sort.Strings(out)
	return out
}

func normalizeUserApps(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]bool)
	for _, raw := range items {
		app := strings.TrimSpace(raw)
		if app == "" || len([]rune(app)) > 80 {
			continue
		}
		key := strings.ToLower(app)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, app)
		if len(out) >= 128 {
			break
		}
	}
	return out
}

func (s *Store) memberIndexLocked(username string) int {
	for i := range s.state.Users {
		if strings.EqualFold(s.state.Users[i].Username, strings.TrimSpace(username)) {
			return i
		}
	}
	return -1
}

func (s *Store) userActiveLocked(username string) bool {
	if s.state.Admin != nil && s.state.Admin.Username != "" && strings.EqualFold(s.state.Admin.Username, username) {
		return true
	}
	i := s.memberIndexLocked(username)
	return i >= 0 && !s.state.Users[i].Disabled
}

// IsAdminUsername reports whether username is the primary administrator.
func (s *Store) IsAdminUsername(username string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Admin != nil && s.state.Admin.Username != "" && strings.EqualFold(s.state.Admin.Username, strings.TrimSpace(username))
}

// UserAccessFor returns the authorization view for a session or login user.
func (s *Store) UserAccessFor(username string) (UserAccess, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	username = strings.TrimSpace(username)
	if s.state.Admin != nil && s.state.Admin.Username != "" && strings.EqualFold(s.state.Admin.Username, username) {
		return UserAccess{Username: s.state.Admin.Username, IsAdmin: true}, true
	}
	i := s.memberIndexLocked(username)
	if i < 0 {
		return UserAccess{}, false
	}
	u := s.state.Users[i]
	return UserAccess{
		Username: u.Username,
		IsAdmin:  false,
		Folders:  append([]string(nil), u.Folders...),
		Apps:     append([]string(nil), u.Apps...),
		Disabled: u.Disabled,
	}, true
}

// ListUsers returns the administrator plus all family members (secret-free).
func (s *Store) ListUsers() []FamilyUserInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]FamilyUserInfo, 0, 1+len(s.state.Users))
	if s.state.Admin != nil && s.state.Admin.Username != "" {
		out = append(out, FamilyUserInfo{
			Username:    s.state.Admin.Username,
			DisplayName: s.state.Admin.DisplayName,
			Avatar:      s.state.Admin.Avatar,
			Role:        "admin",
			CreatedAt:   s.state.Admin.CreatedAt,
			Folders:     []string{"."},
			Apps:        []string{},
			Sessions:    s.activeSessionCountLocked(""),
		})
	}
	for _, u := range s.state.Users {
		out = append(out, FamilyUserInfo{
			Username:           u.Username,
			DisplayName:        u.DisplayName,
			Avatar:             u.Avatar,
			Role:               "member",
			CreatedAt:          u.CreatedAt,
			LastLoginAt:        u.LastLoginAt,
			Disabled:           u.Disabled,
			MustChangePassword: u.MustChangePassword,
			RecoveryCodesCount: len(u.RecoveryCodes),
			Folders:            append([]string{}, u.Folders...),
			Apps:               append([]string{}, u.Apps...),
			Sessions:           s.activeSessionCountLocked(u.Username),
		})
	}
	return out
}

// RevokeSessionsFor terminates every session of a family member without
// changing their password or disabled state.
func (s *Store) RevokeSessionsFor(username string) error {
	username = strings.TrimSpace(username)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.memberIndexLocked(username)
	if i < 0 {
		return errors.New("aile kullanıcısı bulunamadı")
	}
	target := s.state.Users[i].Username
	kept := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		if !strings.EqualFold(sess.Username, target) {
			kept = append(kept, sess)
		}
	}
	s.state.Sessions = kept
	return s.saveLocked()
}

// CreateFamilyUser adds a non-admin account. Optional folders/apps are applied
// atomically so the account never exists with an unintended default.
func (s *Store) CreateFamilyUser(username, password string, folders, apps []string) (FamilyUserInfo, error) {
	username, err := normalizeUsername(username)
	if err != nil {
		return FamilyUserInfo{}, err
	}
	if len(password) < 6 {
		return FamilyUserInfo{}, errors.New("parola en az 6 karakter olmalı")
	}
	if len(password) > 256 {
		return FamilyUserInfo{}, errors.New("parola en fazla 256 karakter olabilir")
	}
	normFolders, err := normalizeMemberFolders(folders)
	if err != nil {
		return FamilyUserInfo{}, err
	}
	normApps := normalizeUserApps(apps)
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return FamilyUserInfo{}, err
	}
	hash, err := hashPassword(password, salt)
	if err != nil {
		return FamilyUserInfo{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username) {
		return FamilyUserInfo{}, errors.New("bu kullanıcı adı yöneticiye ait")
	}
	if s.memberIndexLocked(username) >= 0 {
		return FamilyUserInfo{}, errors.New("bu kullanıcı adı zaten var")
	}
	now := time.Now().UTC()
	user := FamilyUser{
		Username:           username,
		PasswordSalt:       hex.EncodeToString(salt),
		PasswordHash:       hash,
		CreatedAt:          now,
		MustChangePassword: true,
		Folders:            normFolders,
		Apps:               normApps,
	}
	s.state.Users = append(s.state.Users, user)
	if err := s.saveLocked(); err != nil {
		s.state.Users = s.state.Users[:len(s.state.Users)-1]
		return FamilyUserInfo{}, err
	}
	_ = s.writeMemberSettings(username)
	return FamilyUserInfo{
		Username:           username,
		DisplayName:        user.DisplayName,
		Avatar:             user.Avatar,
		Role:               "member",
		CreatedAt:          now,
		MustChangePassword: true,
		Folders:            append([]string{}, normFolders...),
		Apps:               append([]string{}, normApps...),
	}, nil
}

// UpdateFamilyUserAccess replaces the folder and app assignments of a member.
func (s *Store) UpdateFamilyUserAccess(username string, folders, apps []string) (FamilyUserInfo, error) {
	// nil alan "dokunma" demektir; boş ama nil olmayan liste izinleri temizler.
	var (
		normFolders []string
		normApps    []string
		err         error
	)
	if folders != nil {
		normFolders, err = normalizeMemberFolders(folders)
		if err != nil {
			return FamilyUserInfo{}, err
		}
	}
	if apps != nil {
		normApps = normalizeUserApps(apps)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.memberIndexLocked(username)
	if i < 0 {
		return FamilyUserInfo{}, errors.New("aile kullanıcısı bulunamadı")
	}
	if folders != nil {
		s.state.Users[i].Folders = normFolders
	}
	if apps != nil {
		s.state.Users[i].Apps = normApps
	}
	if err := s.saveLocked(); err != nil {
		return FamilyUserInfo{}, err
	}
	u := s.state.Users[i]
	return FamilyUserInfo{
		Username:           u.Username,
		DisplayName:        u.DisplayName,
		Avatar:             u.Avatar,
		Role:               "member",
		CreatedAt:          u.CreatedAt,
		LastLoginAt:        u.LastLoginAt,
		Disabled:           u.Disabled,
		MustChangePassword: u.MustChangePassword,
		RecoveryCodesCount: len(u.RecoveryCodes),
		Folders:            append([]string{}, u.Folders...),
		Apps:               append([]string{}, u.Apps...),
	}, nil
}

// SetFamilyUserDisabled suspends or re-enables a member. Suspending revokes
// that member's sessions immediately.
func (s *Store) SetFamilyUserDisabled(username string, disabled bool) (FamilyUserInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.memberIndexLocked(username)
	if i < 0 {
		return FamilyUserInfo{}, errors.New("aile kullanıcısı bulunamadı")
	}
	u := &s.state.Users[i]
	u.Disabled = disabled
	if disabled {
		kept := s.state.Sessions[:0]
		for _, sess := range s.state.Sessions {
			if !strings.EqualFold(sess.Username, u.Username) {
				kept = append(kept, sess)
			}
		}
		s.state.Sessions = kept
	}
	if err := s.saveLocked(); err != nil {
		return FamilyUserInfo{}, err
	}
	out := FamilyUserInfo{
		Username:           u.Username,
		DisplayName:        u.DisplayName,
		Avatar:             u.Avatar,
		Role:               "member",
		CreatedAt:          u.CreatedAt,
		LastLoginAt:        u.LastLoginAt,
		Disabled:           u.Disabled,
		MustChangePassword: u.MustChangePassword,
		RecoveryCodesCount: len(u.RecoveryCodes),
		Folders:            append([]string{}, u.Folders...),
		Apps:               append([]string{}, u.Apps...),
	}
	return out, nil
}

// ResetFamilyUserPassword sets a new member password and revokes all of that
// member's sessions. The administrator stays logged in.
func (s *Store) ResetFamilyUserPassword(username, newPass string) error {
	if len(newPass) < 6 {
		return errors.New("yeni parola en az 6 karakter olmalı")
	}
	if len(newPass) > 256 {
		return errors.New("yeni parola en fazla 256 karakter olabilir")
	}
	s.mu.Lock()
	i := s.memberIndexLocked(username)
	if i < 0 {
		s.mu.Unlock()
		return errors.New("aile kullanıcısı bulunamadı")
	}
	canonical := s.state.Users[i].Username
	s.mu.Unlock()
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	hash, err := hashPassword(newPass, salt)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i = s.memberIndexLocked(canonical)
	if i < 0 {
		return errors.New("aile kullanıcısı bulunamadı")
	}
	s.state.Users[i].PasswordSalt = hex.EncodeToString(salt)
	s.state.Users[i].PasswordHash = hash
	s.state.Users[i].MustChangePassword = true
	s.state.Users[i].RecoveryCodes = nil
	s.state.Users[i].RecoveryCodesAt = time.Time{}
	kept := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		if !strings.EqualFold(sess.Username, canonical) {
			kept = append(kept, sess)
		}
	}
	s.state.Sessions = kept
	return s.saveLocked()
}

// DeleteFamilyUser removes a member, revokes their sessions and deletes share
// links they created. Other users' shares are untouched.
func (s *Store) DeleteFamilyUser(username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.memberIndexLocked(username)
	if i < 0 {
		return errors.New("aile kullanıcısı bulunamadı")
	}
	canonical := s.state.Users[i].Username
	s.state.Users = append(s.state.Users[:i], s.state.Users[i+1:]...)
	keptSessions := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		if !strings.EqualFold(sess.Username, canonical) {
			keptSessions = append(keptSessions, sess)
		}
	}
	s.state.Sessions = keptSessions
	keptShares := s.state.Shares[:0]
	for _, sh := range s.state.Shares {
		if sh.Owner == "" || !strings.EqualFold(sh.Owner, canonical) {
			keptShares = append(keptShares, sh)
		}
	}
	s.state.Shares = keptShares
	// Drop the member's own personal widgets and remove them from sharing lists.
	keptWidgets := s.state.Widgets[:0]
	for _, w := range s.state.Widgets {
		if strings.EqualFold(w.Owner, canonical) {
			continue
		}
		if len(w.SharedWith) > 0 {
			filtered := w.SharedWith[:0]
			for _, u := range w.SharedWith {
				if !strings.EqualFold(u, canonical) {
					filtered = append(filtered, u)
				}
			}
			w.SharedWith = filtered
		}
		keptWidgets = append(keptWidgets, w)
	}
	s.state.Widgets = keptWidgets
	// Drop any per-user preference rows for the removed member.
	key := settingsKey(canonical)
	if s.state.UserPrefs != nil {
		delete(s.state.UserPrefs, key)
		for k := range s.state.UserPrefs {
			if strings.EqualFold(k, canonical) {
				delete(s.state.UserPrefs, k)
			}
		}
	}
	if s.state.UserMobilePrefs != nil {
		delete(s.state.UserMobilePrefs, key)
		for k := range s.state.UserMobilePrefs {
			if strings.EqualFold(k, canonical) {
				delete(s.state.UserMobilePrefs, k)
			}
		}
	}
	if err := s.saveLocked(); err != nil {
		return err
	}
	s.removeMemberSettings(canonical)
	return nil
}

// ChangePasswordFor updates the signed-in account's password and revokes its
// other sessions. For the administrator the historical behavior (revoke every
// other session) is preserved.
func (s *Store) ChangePasswordFor(username, keepToken, currentPass, newPass string) error {
	if len(newPass) < 6 {
		return errors.New("yeni parola en az 6 karakter olmalı")
	}
	if len(newPass) > 256 {
		return errors.New("yeni parola en fazla 256 karakter olabilir")
	}
	s.mu.Lock()
	var isAdmin bool
	var saltHex, expectedHash, canonical string
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username) {
		isAdmin = true
		canonical = s.state.Admin.Username
		saltHex = s.state.Admin.PasswordSalt
		expectedHash = s.state.Admin.PasswordHash
	} else if i := s.memberIndexLocked(username); i >= 0 {
		u := s.state.Users[i]
		canonical = u.Username
		saltHex = u.PasswordSalt
		expectedHash = u.PasswordHash
	} else {
		s.mu.Unlock()
		return errors.New("hesap bulunamadı")
	}
	s.mu.Unlock()

	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return errors.New("hesap doğrulama hatası")
	}
	got, err := hashPassword(currentPass, salt)
	if err != nil || subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) != 1 {
		return ErrProfilePasswordWrong
	}
	newSalt := make([]byte, 16)
	if _, err := rand.Read(newSalt); err != nil {
		return err
	}
	newHash, err := hashPassword(newPass, newSalt)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if isAdmin {
		if s.state.Admin == nil || !strings.EqualFold(s.state.Admin.Username, canonical) ||
			s.state.Admin.PasswordSalt != saltHex || s.state.Admin.PasswordHash != expectedHash {
			return errors.New("hesap değişti, tekrar deneyin")
		}
		s.state.Admin.PasswordSalt = hex.EncodeToString(newSalt)
		s.state.Admin.PasswordHash = newHash
	} else {
		i := s.memberIndexLocked(canonical)
		if i < 0 || s.state.Users[i].Disabled ||
			s.state.Users[i].PasswordSalt != saltHex || s.state.Users[i].PasswordHash != expectedHash {
			return errors.New("hesap değişti, tekrar deneyin")
		}
		s.state.Users[i].PasswordSalt = hex.EncodeToString(newSalt)
		s.state.Users[i].PasswordHash = newHash
		s.state.Users[i].MustChangePassword = false
	}
	kept := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		keep := keepToken != "" && subtle.ConstantTimeCompare([]byte(sess.Token), []byte(keepToken)) == 1
		if isAdmin {
			if keep {
				kept = append(kept, sess)
			}
			continue
		}
		if strings.EqualFold(sess.Username, canonical) && !keep {
			continue
		}
		kept = append(kept, sess)
	}
	s.state.Sessions = kept
	return s.saveLocked()
}

// LogoutAllFor revokes every session of the given account. The administrator
// retains the legacy global logout behavior (all Alcove sessions).
func (s *Store) LogoutAllFor(username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username) {
		s.state.Sessions = []Session{}
		return s.saveLocked()
	}
	kept := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		if !strings.EqualFold(sess.Username, username) {
			kept = append(kept, sess)
		}
	}
	s.state.Sessions = kept
	return s.saveLocked()
}

// ActiveSessionCountFor counts recently active, unlocked sessions of one user.
// Administrators keep the global count for the dashboard.
func (s *Store) ActiveSessionCountFor(username string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username) {
		return s.activeSessionCountLocked("")
	}
	i := s.memberIndexLocked(username)
	if i < 0 {
		return 0
	}
	return s.activeSessionCountLocked(s.state.Users[i].Username)
}

func (s *Store) activeSessionCountLocked(username string) int {
	now := time.Now()
	n := 0
	for _, sess := range s.state.Sessions {
		if username != "" && !strings.EqualFold(sess.Username, username) {
			continue
		}
		if now.Before(sess.ExpiresAt) && sess.Token != "" && !sess.Locked &&
			!sess.LastSeenAt.IsZero() && now.Sub(sess.LastSeenAt) <= activeSessionWindow {
			n++
		}
	}
	return n
}

// MustChangePasswordFor reports whether a family member is still using the
// administrator-assigned initial password.
func (s *Store) MustChangePasswordFor(username string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, strings.TrimSpace(username)) {
		return false
	}
	i := s.memberIndexLocked(username)
	return i >= 0 && s.state.Users[i].MustChangePassword
}

// CompleteFirstPassword lets a member replace the temporary password chosen by
// the administrator. It clears the flag, generates a fresh one-time recovery
// code set, keeps the current session and revokes the member's other sessions.
func (s *Store) CompleteFirstPassword(username, keepToken, currentPass, newPass string) ([]string, error) {
	if len(newPass) < 6 {
		return nil, errors.New("yeni parola en az 6 karakter olmalı")
	}
	if len(newPass) > 256 {
		return nil, errors.New("yeni parola en fazla 256 karakter olabilir")
	}
	if newPass == currentPass {
		return nil, errors.New("yeni parola geçici paroladan farklı olmalı")
	}
	s.mu.Lock()
	i := s.memberIndexLocked(username)
	if i < 0 {
		s.mu.Unlock()
		return nil, errors.New("hesap bulunamadı")
	}
	u := s.state.Users[i]
	if !u.MustChangePassword {
		s.mu.Unlock()
		return nil, errors.New("ilk giriş parola değişikliği gerekli değil")
	}
	canonical, saltHex, expectedHash := u.Username, u.PasswordSalt, u.PasswordHash
	s.mu.Unlock()

	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return nil, errors.New("hesap doğrulama hatası")
	}
	got, err := hashPassword(currentPass, salt)
	if err != nil || subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) != 1 {
		return nil, ErrProfilePasswordWrong
	}
	newSalt := make([]byte, 16)
	if _, err := rand.Read(newSalt); err != nil {
		return nil, err
	}
	newHash, err := hashPassword(newPass, newSalt)
	if err != nil {
		return nil, err
	}
	plain, stored, err := makeRecoveryCodes()
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	i = s.memberIndexLocked(canonical)
	if i < 0 || s.state.Users[i].Disabled || !s.state.Users[i].MustChangePassword ||
		s.state.Users[i].PasswordSalt != saltHex || s.state.Users[i].PasswordHash != expectedHash {
		return nil, errors.New("ilk giriş parola değişikliği zaten tamamlandı")
	}
	member := &s.state.Users[i]
	member.PasswordSalt = hex.EncodeToString(newSalt)
	member.PasswordHash = newHash
	member.MustChangePassword = false
	member.RecoveryCodes = stored
	member.RecoveryCodesAt = time.Now().UTC()
	kept := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		keep := strings.EqualFold(sess.Username, canonical) &&
			keepToken != "" && subtle.ConstantTimeCompare([]byte(sess.Token), []byte(keepToken)) == 1
		if strings.EqualFold(sess.Username, canonical) && !keep {
			continue
		}
		kept = append(kept, sess)
	}
	s.state.Sessions = kept
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return plain, nil
}

// MemberPathAllowed reports whether rel is inside one of the member's assigned
// folder subtrees and not inside a "!excluded" subtree.
func MemberPathAllowed(folders []string, rel string) bool {
	raw := strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return false
		}
	}
	clean := strings.TrimPrefix(path.Clean("/"+raw), "/")
	if clean == "." {
		clean = ""
	}
	allowed := false
	for _, rawFolder := range folders {
		f := strings.TrimSpace(rawFolder)
		if strings.HasPrefix(f, "!") {
			continue
		}
		f = strings.ReplaceAll(f, "\\", "/")
		if f == "" {
			continue
		}
		if f == "." {
			allowed = true
			continue
		}
		f = strings.TrimPrefix(path.Clean("/"+f), "/")
		if f == "" {
			continue
		}
		if clean == f || strings.HasPrefix(clean, f+"/") {
			allowed = true
		}
	}
	if !allowed {
		return false
	}
	for _, rawFolder := range folders {
		f := strings.TrimSpace(rawFolder)
		if !strings.HasPrefix(f, "!") {
			continue
		}
		f = strings.TrimSpace(strings.TrimPrefix(f, "!"))
		f = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f, "\\", "/")), "/")
		if f == "" || f == "." {
			continue
		}
		if clean == f || strings.HasPrefix(clean, f+"/") {
			return false
		}
	}
	return true
}

// cleanMemberRel normalizes a member-relative path to a forward-slash path
// without a leading slash ("" for the root).
func cleanMemberRel(raw string) string {
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")), "/")
	if clean == "." {
		return ""
	}
	return clean
}

// MemberSubtreeExcluded reports whether any of the member's "!exclusion"
// rules falls at or below rel, so a recursive operation on rel (move, rename,
// copy, zip, share, extract, delete) would touch files the member is denied.
func MemberSubtreeExcluded(folders []string, rel string) bool {
	clean := cleanMemberRel(rel)
	for _, rawFolder := range folders {
		f := strings.TrimSpace(rawFolder)
		if !strings.HasPrefix(f, "!") {
			continue
		}
		ex := cleanMemberRel(strings.TrimPrefix(f, "!"))
		if ex == "" {
			continue
		}
		if clean == "" || ex == clean || strings.HasPrefix(ex, clean+"/") {
			return true
		}
	}
	return false
}

// IsMemberRoot reports whether rel is exactly one of the assigned folders;
// used to build a synthetic root and safe parent links.
func IsMemberRoot(folders []string, rel string) bool {
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")), "/")
	if clean == "." {
		clean = ""
	}
	for _, rawFolder := range folders {
		if strings.HasPrefix(strings.TrimSpace(rawFolder), "!") {
			continue
		}
		f := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(strings.TrimSpace(rawFolder), "\\", "/")), "/")
		if f == "." {
			f = ""
		}
		if clean == f {
			return true
		}
	}
	return false
}

// ---- Per-user preferences (members keep their own appearance prefs) ----

func (s *Store) GetPrefsForUser(profile, username string) Preferences {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username) {
		return s.getPrefsLocked(profile)
	}
	key := settingsKey(username)
	if key != "" {
		if profile == "mobile" {
			if p := s.state.UserMobilePrefs[key]; p != nil {
				return *p
			}
		}
		if p, ok := s.state.UserPrefs[key]; ok {
			return p
		}
	}
	return DefaultPrefs()
}

func (s *Store) getPrefsLocked(profile string) Preferences {
	if profile == "mobile" && s.state.MobilePrefs != nil {
		return *s.state.MobilePrefs
	}
	return s.state.Prefs
}

func (s *Store) SavePrefsForUser(profile, username string, p Preferences) (Preferences, error) {
	p = normalizePrefs(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username) {
		oldPrefs := s.state.Prefs
		oldMobile := clonePrefsPtr(s.state.MobilePrefs)
		if profile == "mobile" {
			cp := p
			s.state.MobilePrefs = &cp
		} else {
			s.state.Prefs = p
		}
		if err := s.writeAdminSettings(); err != nil {
			s.state.Prefs = oldPrefs
			s.state.MobilePrefs = oldMobile
			return p, err
		}
		return p, nil
	}
	i := s.memberIndexLocked(username)
	if i < 0 {
		return p, fmt.Errorf("kullanıcı bulunamadı")
	}
	canonical := s.state.Users[i].Username
	key := settingsKey(canonical)
	settings := s.memberSettings(key)
	if profile == "mobile" {
		cp := p
		settings.Mobile = &cp
	} else {
		settings.Desktop = p
	}
	if err := writeUserSettings(s.userSettingsPath(canonical), settings); err != nil {
		return p, err
	}
	if s.state.UserPrefs == nil {
		s.state.UserPrefs = map[string]Preferences{}
	}
	if profile == "mobile" {
		if s.state.UserMobilePrefs == nil {
			s.state.UserMobilePrefs = map[string]*Preferences{}
		}
		cp := p
		s.state.UserMobilePrefs[key] = &cp
	} else {
		s.state.UserPrefs[key] = p
	}
	return p, nil
}
