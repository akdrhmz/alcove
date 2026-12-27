package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// userSettingsFile is the on-disk shape of one account's appearance settings.
// Each account gets its own data/users/<username>/settings.json directory.
type userSettingsFile struct {
	Desktop Preferences  `json:"desktop"`
	Mobile  *Preferences `json:"mobile,omitempty"`
}

// settingsKey maps an account name to its settings directory / preference key.
// ASCII names stay readable lowercase. Other names are hashed from a canonical
// Unicode case-fold so two names that account lookup treats as distinct can
// never share a directory (strings.ToLower collapses some EqualFold-distinct
// pairs, e.g. Turkish İ vs i).
func settingsKey(username string) string {
	name := strings.TrimSpace(username)
	ascii := name != ""
	for _, r := range name {
		if r > 127 {
			ascii = false
			break
		}
	}
	if ascii {
		key := strings.ToLower(name)
		if key != "" && key != "." && key != ".." && !strings.ContainsAny(key, `/\`) {
			return key
		}
	}
	sum := sha256.Sum256([]byte(foldCanonical(name)))
	return "u-" + hex.EncodeToString(sum[:16])
}

// legacySettingsKey is the previous (lowercase-only) key scheme, kept for the
// one-time directory migration in migrateSettingsKeys.
func legacySettingsKey(username string) string {
	key := strings.ToLower(strings.TrimSpace(username))
	if key == "" || key == "." || key == ".." || strings.ContainsAny(key, `/\`) {
		sum := sha256.Sum256([]byte(key))
		return "u-" + hex.EncodeToString(sum[:8])
	}
	return key
}

// foldCanonical returns a string whose equality matches strings.EqualFold:
// each rune is replaced by the smallest rune in its simple case-folding orbit.
func foldCanonical(s string) string {
	var b strings.Builder
	for _, r := range s {
		min := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < min {
				min = f
			}
		}
		b.WriteRune(min)
	}
	return b.String()
}

// migrateSettingsKeys renames legacy lowercase settings directories to the
// current key scheme so existing preferences survive the key change.
func (s *Store) migrateSettingsKeys() {
	names := []string{}
	if s.state.Admin != nil && s.state.Admin.Username != "" {
		names = append(names, s.state.Admin.Username)
	}
	for _, u := range s.state.Users {
		if u.Username != "" {
			names = append(names, u.Username)
		}
	}
	for _, name := range names {
		oldKey, newKey := legacySettingsKey(name), settingsKey(name)
		if oldKey == newKey {
			continue
		}
		oldDir := filepath.Join(s.dir, "users", oldKey)
		newDir := filepath.Join(s.dir, "users", newKey)
		if _, err := os.Stat(newDir); err == nil {
			continue
		}
		if _, err := os.Stat(oldDir); err != nil {
			continue
		}
		_ = os.Rename(oldDir, newDir)
	}
}

func (s *Store) userSettingsPath(username string) string {
	return filepath.Join(s.dir, "users", settingsKey(username), "settings.json")
}

func (s *Store) preSetupSettingsPath() string {
	return filepath.Join(s.dir, "settings.json")
}

func clonePrefsPtr(p *Preferences) *Preferences {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

func (s *Store) adminSettings() userSettingsFile {
	return userSettingsFile{Desktop: s.state.Prefs, Mobile: clonePrefsPtr(s.state.MobilePrefs)}
}

func (s *Store) memberSettings(key string) userSettingsFile {
	desktop := DefaultPrefs()
	if p, ok := s.state.UserPrefs[key]; ok {
		desktop = p
	}
	return userSettingsFile{Desktop: desktop, Mobile: clonePrefsPtr(s.state.UserMobilePrefs[key])}
}

func readUserSettings(path string) (userSettingsFile, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return userSettingsFile{}, false, nil
	}
	if err != nil {
		return userSettingsFile{}, false, err
	}
	var f userSettingsFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return userSettingsFile{}, false, fmt.Errorf("kullanıcı ayarları okunamadı (%s): %w", path, err)
	}
	f.Desktop = normalizePrefs(f.Desktop)
	if f.Mobile != nil {
		mp := normalizePrefs(*f.Mobile)
		f.Mobile = &mp
	}
	return f, true, nil
}

func writeUserSettings(path string, f userSettingsFile) error {
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// writeAdminSettings persists the administrator's settings into the
// per-account settings folder (or the pre-setup settings.json before setup).
func (s *Store) writeAdminSettings() error {
	if s.state.Admin == nil || s.state.Admin.Username == "" {
		return writeUserSettings(s.preSetupSettingsPath(), s.adminSettings())
	}
	return writeUserSettings(s.userSettingsPath(s.state.Admin.Username), s.adminSettings())
}

func (s *Store) writeMemberSettings(username string) error {
	key := settingsKey(username)
	return writeUserSettings(s.userSettingsPath(username), s.memberSettings(key))
}

// removeMemberSettings drops a deleted member's settings folder; unknown
// extra files are left alone (only our settings.json and an empty directory
// are removed).
func (s *Store) removeMemberSettings(username string) {
	dir := filepath.Join(s.dir, "users", settingsKey(username))
	_ = os.Remove(filepath.Join(dir, "settings.json"))
	_ = os.Remove(dir)
}

// loadUserSettingsFiles loads per-account settings files and migrates legacy
// preferences kept inside state.json. Missing account folders are created so
// every account has a settings directory.
func (s *Store) loadUserSettingsFiles() error {
	loaded := map[string]userSettingsFile{}
	usersDir := filepath.Join(s.dir, "users")
	entries, err := os.ReadDir(usersDir)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			f, ok, readErr := readUserSettings(filepath.Join(usersDir, entry.Name(), "settings.json"))
			if readErr != nil {
				return readErr
			}
			if ok {
				loaded[entry.Name()] = f
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if s.state.Admin != nil && s.state.Admin.Username != "" {
		key := settingsKey(s.state.Admin.Username)
		if f, ok := loaded[key]; ok {
			s.state.Prefs = f.Desktop
			s.state.MobilePrefs = f.Mobile
			delete(loaded, key)
		} else if err := s.writeAdminSettings(); err != nil {
			return err
		}
	} else if f, ok, readErr := readUserSettings(s.preSetupSettingsPath()); readErr != nil {
		return readErr
	} else if ok {
		s.state.Prefs = f.Desktop
		s.state.MobilePrefs = f.Mobile
	} else if err := s.writeAdminSettings(); err != nil {
		return err
	}

	for i := range s.state.Users {
		username := s.state.Users[i].Username
		if username == "" {
			continue
		}
		key := settingsKey(username)
		if f, ok := loaded[key]; ok {
			if s.state.UserPrefs == nil {
				s.state.UserPrefs = map[string]Preferences{}
			}
			s.state.UserPrefs[key] = f.Desktop
			if f.Mobile != nil {
				if s.state.UserMobilePrefs == nil {
					s.state.UserMobilePrefs = map[string]*Preferences{}
				}
				mp := *f.Mobile
				s.state.UserMobilePrefs[key] = &mp
			} else if s.state.UserMobilePrefs != nil {
				delete(s.state.UserMobilePrefs, key)
			}
			delete(loaded, key)
			continue
		}
		if s.state.UserPrefs == nil {
			s.state.UserPrefs = map[string]Preferences{}
		}
		s.state.UserPrefs[key] = s.memberSettings(key).Desktop
		if err := s.writeMemberSettings(username); err != nil {
			return err
		}
	}
	return nil
}
