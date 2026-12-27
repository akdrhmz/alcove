package store

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	maxDisplayNameRunes = 48
	maxAvatarBytes      = 256 << 10
	avatarDimension     = 256
)

// AvatarPreset is one of the built-in profile pictures offered to every
// account. The client renders the icon on the matching gradient.
type AvatarPreset struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Icon  string `json:"icon"`
	Emoji string `json:"emoji,omitempty"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// AvatarPresets is the server-side allowlist for preset:<id> avatars.
var AvatarPresets = []AvatarPreset{
	{ID: "aurora", Label: "Kuzey Işığı", Icon: "star", From: "#0ea5e9", To: "#7c3aed"},
	{ID: "sky", Label: "Gökyüzü", Icon: "globe", From: "#0e7490", To: "#2563eb"},
	{ID: "ocean", Label: "Okyanus", Icon: "cloud", From: "#0369a1", To: "#1d4ed8"},
	{ID: "forest", Label: "Orman", Icon: "home", From: "#15803d", To: "#065f46"},
	{ID: "sunset", Label: "Gün Batımı", Icon: "globe", From: "#ea580c", To: "#be123c"},
	{ID: "violet", Label: "Menekşe", Icon: "bookmark", From: "#7c3aed", To: "#db2777"},
	{ID: "slate", Label: "Antrasit", Icon: "key", From: "#475569", To: "#1e293b"},
	{ID: "amber", Label: "Kehribar", Icon: "users", From: "#b45309", To: "#c2410c"},
	{ID: "fox", Label: "Tilki", Emoji: "🦊", From: "#f97316", To: "#be123c"},
	{ID: "cat", Label: "Kedi", Emoji: "🐱", From: "#f9a8d4", To: "#db2777"},
	{ID: "panda", Label: "Panda", Emoji: "🐼", From: "#cbd5e1", To: "#475569"},
	{ID: "koala", Label: "Koala", Emoji: "🐨", From: "#a7f3d0", To: "#0f766e"},
	{ID: "owl", Label: "Baykuş", Emoji: "🦉", From: "#c4b5fd", To: "#5b21b6"},
	{ID: "penguin", Label: "Penguen", Emoji: "🐧", From: "#93c5fd", To: "#1d4ed8"},
	{ID: "frog", Label: "Kurbağa", Emoji: "🐸", From: "#86efac", To: "#15803d"},
	{ID: "rabbit", Label: "Tavşan", Emoji: "🐰", From: "#fbcfe8", To: "#f472b6"},
	{ID: "hamster", Label: "Hamster", Emoji: "🐹", From: "#fde68a", To: "#d97706"},
	{ID: "octopus", Label: "Ahtapot", Emoji: "🐙", From: "#f0abfc", To: "#a21caf"},
	{ID: "sun", Label: "Gün Işığı", Icon: "sun", From: "#f59e0b", To: "#ea580c"},
	{ID: "moon", Label: "Ay Işığı", Icon: "moon", From: "#6366f1", To: "#1e1b4b"},
	{ID: "palette", Label: "Palet", Icon: "palette", From: "#ec4899", To: "#7c3aed"},
	{ID: "unicorn", Label: "Tekboynuz", Emoji: "🦄", From: "#f0abfc", To: "#2563eb"},
	{ID: "turtle", Label: "Kaplumbağa", Emoji: "🐢", From: "#86efac", To: "#0f766e"},
}

var avatarPresetSet = func() map[string]bool {
	out := make(map[string]bool, len(AvatarPresets))
	for _, p := range AvatarPresets {
		out[p.ID] = true
	}
	return out
}()

var (
	// ErrProfilePasswordWrong marks a failed current-password check when a
	// profile update would rename the account.
	ErrProfilePasswordWrong = errors.New("mevcut parola hatalı")
	// ErrUsernameTaken marks a rename target that belongs to another account.
	ErrUsernameTaken = errors.New("bu kullanıcı adı zaten kullanılıyor")
)

// Profile is the public identity of an account (no secrets).
type Profile struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Avatar      string `json:"avatar"`
}

// ProfileUpdate is the full replacement payload for PUT /api/auth/profile.
type ProfileUpdate struct {
	Username        string `json:"username"`
	DisplayName     string `json:"display_name"`
	Avatar          string `json:"avatar"`
	CurrentPassword string `json:"current_password"`
}

func normalizeDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if len([]rune(name)) > maxDisplayNameRunes {
		return "", fmt.Errorf("görünen ad en fazla %d karakter olabilir", maxDisplayNameRunes)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.New("görünen ad kontrol karakteri içeremez")
		}
	}
	return name, nil
}

func validateAvatar(raw string) (string, error) {
	avatar := strings.TrimSpace(raw)
	if avatar == "" {
		return "", nil
	}
	if strings.HasPrefix(avatar, "preset:") {
		id := strings.TrimPrefix(avatar, "preset:")
		if !avatarPresetSet[id] {
			return "", errors.New("geçersiz hazır profil resmi")
		}
		return avatar, nil
	}
	var wantFormat string
	switch {
	case strings.HasPrefix(avatar, "data:image/png;base64,"):
		wantFormat = "png"
		avatar = strings.TrimPrefix(avatar, "data:image/png;base64,")
	case strings.HasPrefix(avatar, "data:image/jpeg;base64,"):
		wantFormat = "jpeg"
		avatar = strings.TrimPrefix(avatar, "data:image/jpeg;base64,")
	default:
		return "", errors.New("profil resmi PNG veya JPEG olmalı")
	}
	if avatar == "" || strings.ContainsAny(avatar, " \t\r\n") {
		return "", errors.New("profil resmi verisi geçersiz")
	}
	rawBytes := base64.StdEncoding.DecodedLen(len(avatar))
	if rawBytes > maxAvatarBytes+3 {
		return "", fmt.Errorf("profil resmi en fazla %d KB olabilir", maxAvatarBytes>>10)
	}
	decoded, err := base64.StdEncoding.DecodeString(avatar)
	if err != nil || len(decoded) == 0 {
		return "", errors.New("profil resmi verisi geçersiz")
	}
	if len(decoded) > maxAvatarBytes {
		return "", fmt.Errorf("profil resmi en fazla %d KB olabilir", maxAvatarBytes>>10)
	}
	cfg, gotFormat, err := image.DecodeConfig(bytes.NewReader(decoded))
	if err != nil || gotFormat != wantFormat || cfg.Width != avatarDimension || cfg.Height != avatarDimension {
		return "", errors.New("profil resmi 256×256 PNG veya JPEG olmalı")
	}
	// Decode the full pixels too so truncated/corrupt payloads are rejected.
	if _, _, err := image.Decode(bytes.NewReader(decoded)); err != nil {
		return "", errors.New("profil resmi okunamadı")
	}
	if gotFormat == "png" {
		return "data:image/png;base64," + avatar, nil
	}
	return "data:image/jpeg;base64," + avatar, nil
}

// ProfileFor returns the current identity fields for username.
func (s *Store) ProfileFor(username string) Profile {
	username = strings.TrimSpace(username)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username) {
		return Profile{
			Username:    s.state.Admin.Username,
			DisplayName: s.state.Admin.DisplayName,
			Avatar:      s.state.Admin.Avatar,
		}
	}
	if i := s.memberIndexLocked(username); i >= 0 {
		u := s.state.Users[i]
		return Profile{Username: u.Username, DisplayName: u.DisplayName, Avatar: u.Avatar}
	}
	return Profile{Username: username}
}

func (s *Store) usernameConflictLocked(name string, isAdmin bool, memberIdx int) bool {
	if s.state.Admin != nil && s.state.Admin.Username != "" &&
		strings.EqualFold(s.state.Admin.Username, name) && !isAdmin {
		return true
	}
	if i := s.memberIndexLocked(name); i >= 0 && (isAdmin || i != memberIdx) {
		return true
	}
	return false
}

func cloneWidgetsForProfile(in []CustomWidget) []CustomWidget {
	out := make([]CustomWidget, len(in))
	for i, w := range in {
		out[i] = w
		out[i].SharedWith = append([]string(nil), w.SharedWith...)
	}
	return out
}

func clonePrefsMap(in map[string]Preferences) map[string]Preferences {
	if in == nil {
		return nil
	}
	out := make(map[string]Preferences, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneMobilePrefsMap(in map[string]*Preferences) map[string]*Preferences {
	if in == nil {
		return nil
	}
	out := make(map[string]*Preferences, len(in))
	for k, v := range in {
		out[k] = clonePrefsPtr(v)
	}
	return out
}

func removeSettingsDir(dir string) {
	_ = os.Remove(filepath.Join(dir, "settings.json"))
	_ = os.Remove(dir)
}

// UpdateOwnProfile updates an account's display name, avatar and optionally
// renames its username atomically. Renaming requires the current password and
// migrates sessions, shares, widgets, preference keys and the settings folder.
func (s *Store) UpdateOwnProfile(username string, in ProfileUpdate) (Profile, error) {
	username = strings.TrimSpace(username)
	displayName, err := normalizeDisplayName(in.DisplayName)
	if err != nil {
		return Profile{}, err
	}
	avatar, err := validateAvatar(in.Avatar)
	if err != nil {
		return Profile{}, err
	}

	// Snapshot credentials first so PBKDF2 for a rename runs outside the lock.
	s.mu.Lock()
	isAdmin := s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username)
	oldUsername := ""
	saltHex, hash := "", ""
	if isAdmin {
		oldUsername = s.state.Admin.Username
		saltHex, hash = s.state.Admin.PasswordSalt, s.state.Admin.PasswordHash
	} else if i := s.memberIndexLocked(username); i >= 0 {
		u := s.state.Users[i]
		oldUsername = u.Username
		saltHex, hash = u.PasswordSalt, u.PasswordHash
	}
	s.mu.Unlock()
	if oldUsername == "" {
		return Profile{}, errors.New("hesap bulunamadı")
	}

	requested := strings.TrimSpace(in.Username)
	if requested == "" {
		requested = oldUsername
	}
	newUsername, err := normalizeUsername(requested)
	if err != nil {
		return Profile{}, err
	}
	renaming := newUsername != oldUsername
	if renaming {
		salt, err := hex.DecodeString(saltHex)
		if err != nil {
			return Profile{}, errors.New("hesap doğrulama hatası")
		}
		if in.CurrentPassword == "" {
			return Profile{}, ErrProfilePasswordWrong
		}
		got, err := hashPassword(in.CurrentPassword, salt)
		if err != nil || subtle.ConstantTimeCompare([]byte(got), []byte(hash)) != 1 {
			return Profile{}, ErrProfilePasswordWrong
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// Re-resolve the account after the lock gap and verify credentials and
	// active status did not change while PBKDF2 ran outside the lock.
	idx := -1
	if isAdmin {
		if s.state.Admin == nil || s.state.Admin.Username != oldUsername ||
			s.state.Admin.PasswordSalt != saltHex || s.state.Admin.PasswordHash != hash {
			return Profile{}, errors.New("hesap değişti, tekrar deneyin")
		}
	} else {
		idx = s.memberIndexLocked(oldUsername)
		if idx < 0 || s.state.Users[idx].Username != oldUsername || s.state.Users[idx].Disabled ||
			s.state.Users[idx].PasswordSalt != saltHex || s.state.Users[idx].PasswordHash != hash {
			return Profile{}, errors.New("hesap değişti, tekrar deneyin")
		}
	}
	if renaming && s.usernameConflictLocked(newUsername, isAdmin, idx) {
		return Profile{}, ErrUsernameTaken
	}

	oldKey, newKey := settingsKey(oldUsername), settingsKey(newUsername)
	oldDir := filepath.Join(s.dir, "users", oldKey)
	newDir := filepath.Join(s.dir, "users", newKey)
	dirMoved, dirCreated := false, false
	if renaming && oldKey != newKey {
		if _, err := os.Stat(newDir); err == nil {
			return Profile{}, errors.New("bu kullanıcı adına ait eski bir ayar klasörü var")
		} else if !errors.Is(err, os.ErrNotExist) {
			return Profile{}, err
		}
		if _, err := os.Stat(oldDir); err == nil {
			if err := os.Rename(oldDir, newDir); err != nil {
				return Profile{}, fmt.Errorf("ayar klasörü taşınamadı: %w", err)
			}
			dirMoved = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return Profile{}, err
		}
	}

	// Snapshot mutable state for rollback if persistence fails.
	oldSessions := append([]Session(nil), s.state.Sessions...)
	oldShares := append([]FileShare(nil), s.state.Shares...)
	oldWidgets := cloneWidgetsForProfile(s.state.Widgets)
	oldUserPrefs := clonePrefsMap(s.state.UserPrefs)
	oldMobilePrefs := cloneMobilePrefsMap(s.state.UserMobilePrefs)
	oldDisplay, oldAvatar := "", ""
	if isAdmin {
		oldDisplay, oldAvatar = s.state.Admin.DisplayName, s.state.Admin.Avatar
	} else {
		oldDisplay, oldAvatar = s.state.Users[idx].DisplayName, s.state.Users[idx].Avatar
	}
	restore := func() {
		s.state.Sessions = oldSessions
		s.state.Shares = oldShares
		s.state.Widgets = oldWidgets
		s.state.UserPrefs = oldUserPrefs
		s.state.UserMobilePrefs = oldMobilePrefs
		if isAdmin {
			s.state.Admin.Username = oldUsername
			s.state.Admin.DisplayName, s.state.Admin.Avatar = oldDisplay, oldAvatar
		} else {
			s.state.Users[idx].Username = oldUsername
			s.state.Users[idx].DisplayName, s.state.Users[idx].Avatar = oldDisplay, oldAvatar
		}
		if dirMoved {
			_ = os.Rename(newDir, oldDir)
		} else if dirCreated {
			removeSettingsDir(newDir)
		}
	}

	if renaming {
		if isAdmin {
			s.state.Admin.Username = newUsername
		} else {
			s.state.Users[idx].Username = newUsername
		}
		for i := range s.state.Sessions {
			if strings.EqualFold(s.state.Sessions[i].Username, oldUsername) {
				s.state.Sessions[i].Username = newUsername
			}
		}
		for i := range s.state.Shares {
			if strings.EqualFold(s.state.Shares[i].Owner, oldUsername) {
				s.state.Shares[i].Owner = newUsername
			}
		}
		for i := range s.state.Widgets {
			if strings.EqualFold(s.state.Widgets[i].Owner, oldUsername) {
				s.state.Widgets[i].Owner = newUsername
			}
			for j := range s.state.Widgets[i].SharedWith {
				if strings.EqualFold(s.state.Widgets[i].SharedWith[j], oldUsername) {
					s.state.Widgets[i].SharedWith[j] = newUsername
				}
			}
		}
		if oldKey != newKey {
			if p, ok := s.state.UserPrefs[oldKey]; ok {
				delete(s.state.UserPrefs, oldKey)
				s.state.UserPrefs[newKey] = p
			}
			if p, ok := s.state.UserMobilePrefs[oldKey]; ok {
				pts := clonePrefsPtr(p)
				delete(s.state.UserMobilePrefs, oldKey)
				s.state.UserMobilePrefs[newKey] = pts
			}
		}
	}
	if isAdmin {
		s.state.Admin.DisplayName, s.state.Admin.Avatar = displayName, avatar
	} else {
		s.state.Users[idx].DisplayName, s.state.Users[idx].Avatar = displayName, avatar
	}

	if renaming && oldKey != newKey && !dirMoved {
		var writeErr error
		if isAdmin {
			writeErr = s.writeAdminSettings()
		} else {
			writeErr = s.writeMemberSettings(newUsername)
		}
		if writeErr != nil {
			restore()
			return Profile{}, fmt.Errorf("kullanıcı ayarları yazılamadı: %w", writeErr)
		}
		dirCreated = true
	}
	if err := s.saveLocked(); err != nil {
		restore()
		return Profile{}, err
	}

	return Profile{Username: newUsername, DisplayName: displayName, Avatar: avatar}, nil
}
