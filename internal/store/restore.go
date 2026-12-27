package store

import (
	"errors"
	"fmt"
	"os"
	"slices"
)

var ErrInvalidBackup = errors.New("geçersiz yedek")

// Restore merges by ID without mutating the live slices until the single
// state-file replacement succeeds. Credentials and sessions stay local.
func (s *Store) Restore(prefs *Preferences, bookmarks []Bookmark, desktops []RemoteDesktop, sshHosts ...[]SSHHost) error {
	var incomingSSH []SSHHost
	if len(sshHosts) > 0 {
		incomingSSH = sshHosts[0]
	}
	if prefs == nil && len(bookmarks) == 0 && len(desktops) == 0 && len(incomingSSH) == 0 {
		return fmt.Errorf("%w: geri yüklenecek veri yok", ErrInvalidBackup)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	if prefs != nil {
		next.Prefs = normalizePrefs(*prefs)
	}
	var err error
	next.Bookmarks, err = mergeRecords(next.Bookmarks, bookmarks, normalizeBookmark, func(b Bookmark) string { return b.ID })
	if err != nil {
		return fmt.Errorf("%w: kısayol %w", ErrInvalidBackup, err)
	}
	next.Desktops, err = mergeRecords(next.Desktops, desktops, normalizeDesktop, func(d RemoteDesktop) string { return d.ID })
	if err != nil {
		return fmt.Errorf("%w: masaüstü %w", ErrInvalidBackup, err)
	}
	next.SSHHosts, err = mergeRecords(next.SSHHosts, incomingSSH, normalizeSSHHost, func(h SSHHost) string { return h.ID })
	if err != nil {
		return fmt.Errorf("%w: SSH sunucusu %w", ErrInvalidBackup, err)
	}
	// Prepare and write the per-account settings before state.json is
	// replaced, and roll the settings back if the state write fails, so a
	// failure never leaves the two files out of sync.
	adminPath := s.preSetupSettingsPath()
	if next.Admin != nil && next.Admin.Username != "" {
		adminPath = s.userSettingsPath(next.Admin.Username)
	}
	adminFile := userSettingsFile{Desktop: next.Prefs, Mobile: clonePrefsPtr(next.MobilePrefs)}
	prevSettings, prevErr := os.ReadFile(adminPath)
	hadSettings := prevErr == nil
	if err := writeUserSettings(adminPath, adminFile); err != nil {
		return fmt.Errorf("kullanıcı ayarları yazılamadı: %w", err)
	}
	if err := s.writeState(next); err != nil {
		if hadSettings {
			_ = os.WriteFile(adminPath, prevSettings, 0o600)
		} else {
			_ = os.Remove(adminPath)
		}
		return err
	}
	s.state = next
	return nil
}

func mergeRecords[T any](current, incoming []T, normalize func(T) (T, error), id func(T) string) ([]T, error) {
	if len(incoming) == 0 {
		return current, nil
	}
	out := slices.Clone(current)
	index := make(map[string]int, len(current))
	for i, item := range current {
		index[id(item)] = i
	}
	seen := make(map[string]bool, len(incoming))
	for i, raw := range incoming {
		item, err := normalize(raw)
		if err != nil {
			return nil, fmt.Errorf("%d: %w", i+1, err)
		}
		key := id(item)
		if seen[key] {
			return nil, fmt.Errorf("%d: yinelenen kimlik", i+1)
		}
		seen[key] = true
		if pos, exists := index[key]; exists {
			out[pos] = item
		} else {
			out = append(out, item)
		}
	}
	return out, nil
}
