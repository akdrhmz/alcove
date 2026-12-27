package store

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/akdrhmz/alcove/internal/vnc"
)

const (
	pbkdf2Iterations     = 310000
	sessionTTL           = 7 * 24 * time.Hour
	activeSessionWindow  = 2 * time.Minute
	sessionTouchInterval = 5 * time.Minute
)

type AdminAccount struct {
	Username     string    `json:"username"`
	DisplayName  string    `json:"display_name,omitempty"`
	Avatar       string    `json:"avatar,omitempty"`
	PasswordSalt string    `json:"password_salt"`
	PasswordHash string    `json:"password_hash"`
	CreatedAt    time.Time `json:"created_at"`
}

// RecoveryCode is a salted SHA-256 digest of one 160-bit single-use recovery
// code. Codes are shown once in plaintext and never stored in plaintext.
type RecoveryCode struct {
	Salt string `json:"salt"`
	Hash string `json:"hash"`
}

var ErrRecoveryCodeInvalid = errors.New("kullanıcı adı veya kurtarma kodu hatalı")

const recoveryCodeCount = 8

type AppOverride struct {
	Name string `json:"name,omitempty"`
	URL  string `json:"url,omitempty"`
	Icon string `json:"icon,omitempty"`
	Tone string `json:"tone,omitempty"`
}

type Preferences struct {
	Theme              string                 `json:"theme"`         // system | dark | light
	Accent             string                 `json:"accent"`        // sky | emerald | violet | amber | rose
	Locale             string                 `json:"locale"`        // tr | en
	Wallpaper          string                 `json:"wallpaper"`     // aurora | midnight | nordic | sunset | forest | ocean | violet | sand | custom
	WallpaperURL       string                 `json:"wallpaper_url"` // optional custom image URL or /api/wallpaper
	GlassBlur          int                    `json:"glass_blur"`    // 6..30 px
	WallpaperDim       int                    `json:"wallpaper_dim"` // 0..80 %
	GlassOpacity       int                    `json:"glass_opacity"` // 40..92 %
	DockCompact        bool                   `json:"dock_compact"`
	DockPosition       string                 `json:"dock_position"` // bottom | left | right
	DockAutoHide       bool                   `json:"dock_autohide"`
	DockOrder          []string               `json:"dock_order,omitempty"` // desktop: full order; mobile: bar items
	DockHub            []string               `json:"dock_hub,omitempty"`   // mobile: overflow hub items
	ShowWidgets        bool                   `json:"show_widgets"`
	AutoLockMin        int                    `json:"auto_lock_min"`     // 0 = off, 1..240 minutes
	TermFontSize       int                    `json:"term_font_size"`    // 10..24 px, default 14
	UIFont             string                 `json:"ui_font,omitempty"` // system | mono | serif
	PublicURL          string                 `json:"public_url,omitempty"`
	WidgetOrder        []string               `json:"widget_order,omitempty"`
	HiddenWidgets      []string               `json:"hidden_widgets,omitempty"`
	AppOrder           []string               `json:"app_order,omitempty"`
	FavoriteApps       []string               `json:"favorite_apps,omitempty"`
	HiddenApps         []string               `json:"hidden_apps,omitempty"`
	PinnedFolders      []string               `json:"pinned_folders,omitempty"`
	HiddenPlaces       []string               `json:"hidden_places,omitempty"`
	PlacesOrder        []string               `json:"places_order,omitempty"`
	HideRecentFiles    bool                   `json:"hide_recent_files,omitempty"`
	DesktopIconSize    string                 `json:"desktop_icon_size,omitempty"`  // sm | md | lg
	FilesIconSize      int                    `json:"files_icon_size,omitempty"`    // 44..96 px, default 60
	FilesView          string                 `json:"files_view,omitempty"`         // grid | list, default grid
	FilesDoubleClick   bool                   `json:"files_double_click,omitempty"` // desktop: click selects, double-click opens
	WindowOpenMode     string                 `json:"window_open_mode,omitempty"`   // window | maximized | last
	HideAppPorts       bool                   `json:"hide_app_ports,omitempty"`
	AppOverrides       map[string]AppOverride `json:"app_overrides,omitempty"`
	OpenListCollapsed  bool                   `json:"openlist_collapsed,omitempty"`
	OpenListHidden     []string               `json:"openlist_hidden,omitempty"`
	StoreSources       []string               `json:"store_sources,omitempty"` // enabled community stores
	StoreCustomSources []StoreCustomSource    `json:"store_custom_sources,omitempty"`
}

// StoreCustomSource is a user-added catalog source (index.json, schema 1).
type StoreCustomSource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type FileShare struct {
	Token        string    `json:"token"`
	Owner        string    `json:"owner,omitempty"`  // empty = administrator
	Source       string    `json:"source,omitempty"` // empty/local = files.Manager root; cloud = rclone remote
	Remote       string    `json:"remote,omitempty"`
	Path         string    `json:"path"` // relative to source root
	Name         string    `json:"name"` // file or folder name
	IsDir        bool      `json:"is_dir,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	MaxDownloads int       `json:"max_downloads,omitempty"` // 0 = unlimited
	Downloads    int       `json:"downloads"`
	PassSalt     string    `json:"pass_salt,omitempty"`
	PassHash     string    `json:"pass_hash,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// FileShareInfo is the secret-stripped view returned to clients.
type FileShareInfo struct {
	Token        string    `json:"token"`
	Owner        string    `json:"owner,omitempty"`
	Source       string    `json:"source,omitempty"`
	Remote       string    `json:"remote,omitempty"`
	Path         string    `json:"path"`
	Name         string    `json:"name"`
	IsDir        bool      `json:"is_dir,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	MaxDownloads int       `json:"max_downloads,omitempty"`
	Downloads    int       `json:"downloads"`
	HasPassword  bool      `json:"has_password"`
	CreatedAt    time.Time `json:"created_at"`
}

type RemoteDesktop struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Protocol string `json:"protocol"` // vnc | webtop | novnc | kasmvnc | guacamole | custom
	Notes    string `json:"notes,omitempty"`
}

type SSHHost struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Notes    string `json:"notes,omitempty"`
}

type Bookmark struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Icon        string `json:"icon"`
	Tone        string `json:"tone"`
	Category    string `json:"category"`
	Description string `json:"description"`
}

type CustomWidget struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`                  // uptime_kuma | beszel | weather | adguard | jellyfin | qbittorrent | custom_json | notes
	Owner      string   `json:"owner,omitempty"`       // empty = administrator; otherwise the member who owns a personal widget
	SharedWith []string `json:"shared_with,omitempty"` // member usernames allowed to see an admin-owned widget
	Title      string   `json:"title"`
	URL        string   `json:"url,omitempty"`         // http:// veya https:// (notes hariç zorunlu)
	OpenURL    string   `json:"open_url,omitempty"`    // widget'a tıklayınca açılacak adres; boşsa URL kullanılır
	Container  string   `json:"container,omitempty"`   // Docker konteyner adı: iç ağ adresi otomatik çözülür
	City       string   `json:"city,omitempty"`        // weather: şehir / ilçe
	Slug       string   `json:"slug,omitempty"`        // uptime_kuma status page slug (varsayılan "default")
	Username   string   `json:"username,omitempty"`    // adguard / qbittorrent
	Secret     string   `json:"secret,omitempty"`      // password / API key / header token (asla istemciye plaintext dönülmez!)
	HeaderName string   `json:"header_name,omitempty"` // custom_json opsiyonel header adı (ör. Authorization)
	Fields     string   `json:"fields,omitempty"`      // custom_json: "Etiket=yol.alt, Diğer=a.0.b" (maks 4 alan)
	Notes      string   `json:"notes,omitempty"`       // notes widget metni (maks 2000 karakter)
}

// CustomWidgetInfo is the secret-stripped view returned to clients.
type CustomWidgetInfo struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Owner      string   `json:"owner,omitempty"`
	SharedWith []string `json:"shared_with,omitempty"`
	Title      string   `json:"title"`
	URL        string   `json:"url,omitempty"`
	OpenURL    string   `json:"open_url,omitempty"`
	Container  string   `json:"container,omitempty"`
	City       string   `json:"city,omitempty"`
	Slug       string   `json:"slug,omitempty"`
	Username   string   `json:"username,omitempty"`
	HasSecret  bool     `json:"has_secret"`
	HeaderName string   `json:"header_name,omitempty"`
	Fields     string   `json:"fields,omitempty"`
	Notes      string   `json:"notes,omitempty"`
}

type Session struct {
	Token      string    `json:"token"`
	Username   string    `json:"username"`
	CSRF       string    `json:"csrf"`
	ExpiresAt  time.Time `json:"expires_at"`
	LastSeenAt time.Time `json:"last_seen_at,omitempty"`
	Locked     bool      `json:"locked,omitempty"`
}

type diskState struct {
	Admin           *AdminAccount           `json:"admin,omitempty"`
	Users           []FamilyUser            `json:"users,omitempty"`
	UserPrefs       map[string]Preferences  `json:"user_prefs,omitempty"`
	UserMobilePrefs map[string]*Preferences `json:"user_mobile_prefs,omitempty"`
	RecoveryCodes   []RecoveryCode          `json:"recovery_codes,omitempty"`
	RecoveryCodesAt time.Time               `json:"recovery_codes_at,omitempty"`
	Prefs           Preferences             `json:"prefs,omitzero"`
	MobilePrefs     *Preferences            `json:"mobile_prefs,omitempty"`
	Bookmarks       []Bookmark              `json:"bookmarks"`
	Desktops        []RemoteDesktop         `json:"desktops,omitempty"`
	SSHHosts        []SSHHost               `json:"ssh_hosts,omitempty"`
	Widgets         []CustomWidget          `json:"widgets,omitempty"`
	Shares          []FileShare             `json:"shares,omitempty"`
	Sessions        []Session               `json:"sessions"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	dir   string
	state diskState
}

func DefaultPrefs() Preferences {
	return Preferences{
		Theme:           "dark",
		Accent:          "sky",
		Locale:          "tr",
		Wallpaper:       "aurora",
		WallpaperURL:    "",
		GlassBlur:       18,
		WallpaperDim:    32,
		GlassOpacity:    62,
		DockCompact:     false,
		DockPosition:    "bottom",
		DockAutoHide:    true,
		ShowWidgets:     true,
		AutoLockMin:     0,
		TermFontSize:    14,
		UIFont:          "system",
		DesktopIconSize: "md",
		FilesIconSize:   60,
		FilesView:       "grid",
		WindowOpenMode:  "last",
	}
}

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(dataDir, "state.json")
	s := &Store{
		path: p,
		dir:  dataDir,
		state: diskState{
			Prefs:     DefaultPrefs(),
			Bookmarks: []Bookmark{},
			Sessions:  []Session{},
		},
	}
	hasDockAutoHide := true
	if raw, err := os.ReadFile(p); err == nil && len(raw) > 0 {
		if uerr := json.Unmarshal(raw, &s.state); uerr != nil {
			return nil, fmt.Errorf("state.json okunamadı (bozuk JSON, veri koruması için başlatma durduruldu): %w", uerr)
		}
		var probe struct {
			Prefs map[string]json.RawMessage `json:"prefs"`
		}
		if json.Unmarshal(raw, &probe) == nil && probe.Prefs != nil {
			_, hasDockAutoHide = probe.Prefs["dock_autohide"]
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.state.Prefs.Theme == "" {
		s.state.Prefs = DefaultPrefs()
	} else {
		if !hasDockAutoHide {
			s.state.Prefs.DockAutoHide = true
		}
		if s.state.Prefs.GlassOpacity < 35 || s.state.Prefs.GlassOpacity > 95 {
			s.state.Prefs.GlassOpacity = 62
			s.state.Prefs.ShowWidgets = true
		}
		s.state.Prefs = normalizePrefs(s.state.Prefs)
	}
	if s.state.MobilePrefs != nil {
		mp := normalizePrefs(*s.state.MobilePrefs)
		s.state.MobilePrefs = &mp
	}
	for key, p := range s.state.UserPrefs {
		s.state.UserPrefs[key] = normalizePrefs(p)
	}
	for key, p := range s.state.UserMobilePrefs {
		if p == nil {
			delete(s.state.UserMobilePrefs, key)
			continue
		}
		mp := normalizePrefs(*p)
		s.state.UserMobilePrefs[key] = &mp
	}
	if s.state.Users == nil {
		s.state.Users = []FamilyUser{}
	}
	for i := range s.state.Users {
		if s.state.Users[i].Folders == nil {
			s.state.Users[i].Folders = []string{}
		}
		if s.state.Users[i].Apps == nil {
			s.state.Users[i].Apps = []string{}
		}
	}
	if s.state.Bookmarks == nil {
		s.state.Bookmarks = []Bookmark{}
	}
	if s.state.Desktops == nil {
		s.state.Desktops = []RemoteDesktop{}
	}
	if s.state.SSHHosts == nil {
		s.state.SSHHosts = []SSHHost{}
	}
	if s.state.Widgets == nil {
		s.state.Widgets = []CustomWidget{}
	}
	if s.state.Shares == nil {
		s.state.Shares = []FileShare{}
	}
	s.migrateSettingsKeys()
	if err := s.loadUserSettingsFiles(); err != nil {
		return nil, err
	}
	s.pruneSessionsLocked()
	s.pruneSharesLocked()
	return s, nil
}

func (s *Store) saveLocked() error {
	return s.writeState(s.state)
}

func (s *Store) writeState(state diskState) error {
	// Preferences live in data/users/<account>/settings.json; keep the legacy
	// copies out of state.json so the per-user folders are the single source.
	state.UserPrefs = nil
	state.UserMobilePrefs = nil
	state.Prefs = Preferences{}
	state.MobilePrefs = nil
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) pruneSessionsLocked() {
	now := time.Now()
	kept := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		if now.Before(sess.ExpiresAt) && sess.Token != "" && s.userActiveLocked(sess.Username) {
			kept = append(kept, sess)
		}
	}
	s.state.Sessions = kept
}

func (s *Store) NeedsSetup() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Admin == nil || s.state.Admin.Username == ""
}

func hashPassword(password string, salt []byte) (string, error) {
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, 32)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(dk), nil
}

// Timing equalization: unknown accounts and disabled accounts still pay one
// PBKDF2 computation so response latency cannot enumerate accounts.
var dummyPasswordSalt = []byte("hc-timing-salt-1")

const base62Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var shareAliasRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{2,31}$`)

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// randomBase62 generates n unbiased Base62 characters using crypto/rand rejection sampling.
func randomBase62(n int) string {
	if n <= 0 {
		return ""
	}
	const limit = 256 - (256 % len(base62Alphabet)) // 248
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			panic(err)
		}
		for _, v := range buf {
			if int(v) >= limit {
				continue
			}
			out = append(out, base62Alphabet[int(v)%len(base62Alphabet)])
			if len(out) == n {
				break
			}
		}
	}
	return string(out)
}

func normalizeRecoveryCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	var b strings.Builder
	for _, r := range code {
		if r == '-' || r == ' ' || r == '	' || r == '\r' || r == '\n' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func recoveryDigest(code string, salt []byte) []byte {
	h := sha256.New()
	_, _ = h.Write(salt)
	_, _ = h.Write([]byte(code))
	return h.Sum(nil)
}

func makeRecoveryCodes() ([]string, []RecoveryCode, error) {
	plain := make([]string, 0, recoveryCodeCount)
	stored := make([]RecoveryCode, 0, recoveryCodeCount)
	for i := 0; i < recoveryCodeCount; i++ {
		raw := make([]byte, 20) // 160-bit code, 32 base32 characters
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, err
		}
		norm := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
		var groups []string
		for j := 0; j < len(norm); j += 4 {
			end := j + 4
			if end > len(norm) {
				end = len(norm)
			}
			groups = append(groups, norm[j:end])
		}
		plain = append(plain, strings.Join(groups, "-"))
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, nil, err
		}
		stored = append(stored, RecoveryCode{Salt: hex.EncodeToString(salt), Hash: hex.EncodeToString(recoveryDigest(norm, salt))})
	}
	return plain, stored, nil
}

func recoveryCodeMatches(code string, stored []RecoveryCode) bool {
	norm := normalizeRecoveryCode(code)
	if len(norm) != 32 {
		return false
	}
	ok := 0
	for _, rc := range stored {
		salt, err1 := hex.DecodeString(rc.Salt)
		want, err2 := hex.DecodeString(rc.Hash)
		if err1 != nil || err2 != nil || len(want) != sha256.Size {
			continue
		}
		if subtle.ConstantTimeCompare(recoveryDigest(norm, salt), want) == 1 {
			ok = 1
		}
	}
	return ok == 1
}

func newSession(username string) Session {
	now := time.Now()
	return Session{
		Token:      randomHex(32),
		Username:   username,
		CSRF:       randomHex(24),
		ExpiresAt:  now.Add(sessionTTL),
		LastSeenAt: now,
	}
}

// SetupAdmin creates the initial administrator account when NeedsSetup() is true.
func (s *Store) SetupAdmin(username, password string) (Session, error) {
	sess, _, err := s.SetupAdminWithRecovery(username, password)
	return sess, err
}

// SetupAdminWithRecovery creates the first administrator and returns the
// one-time display set of recovery codes.
func (s *Store) SetupAdminWithRecovery(username, password string) (Session, []string, error) {
	username, err := normalizeUsername(username)
	if err != nil {
		return Session{}, nil, err
	}
	if len(password) < 6 {
		return Session{}, nil, errors.New("parola en az 6 karakter olmalı")
	}
	if len(password) > 256 {
		return Session{}, nil, errors.New("parola en fazla 256 karakter olabilir")
	}

	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	// Hash password outside mutex so slow PBKDF2 never stalls concurrent requests.
	h, err := hashPassword(password, salt)
	if err != nil {
		return Session{}, nil, err
	}
	plainCodes, storedCodes, err := makeRecoveryCodes()
	if err != nil {
		return Session{}, nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && s.state.Admin.Username != "" {
		return Session{}, nil, errors.New("kurulum zaten tamamlandı")
	}
	oldAdmin := s.state.Admin
	oldRecovery := s.state.RecoveryCodes
	oldRecoveryAt := s.state.RecoveryCodesAt
	oldSessions := append([]Session(nil), s.state.Sessions...)
	restore := func() {
		s.state.Admin = oldAdmin
		s.state.RecoveryCodes = oldRecovery
		s.state.RecoveryCodesAt = oldRecoveryAt
		s.state.Sessions = oldSessions
	}
	s.state.Admin = &AdminAccount{
		Username:     username,
		PasswordSalt: hex.EncodeToString(salt),
		PasswordHash: h,
		CreatedAt:    time.Now().UTC(),
	}
	s.state.RecoveryCodes = storedCodes
	s.state.RecoveryCodesAt = time.Now().UTC()
	sess := newSession(username)
	s.state.Sessions = append(s.state.Sessions, sess)
	if err := s.writeAdminSettings(); err != nil {
		restore()
		return Session{}, nil, err
	}
	if err := s.saveLocked(); err != nil {
		removeSettingsDir(filepath.Join(s.dir, "users", settingsKey(username)))
		restore()
		return Session{}, nil, err
	}
	_ = os.Remove(s.preSetupSettingsPath())
	return sess, plainCodes, nil
}

// Login validates administrator or family-member credentials and returns a
// fresh session. PBKDF2 runs outside the store lock for every account.
func (s *Store) Login(username, password string) (Session, error) {
	username = strings.TrimSpace(username)
	s.mu.Lock()
	if s.state.Admin == nil || s.state.Admin.Username == "" {
		s.mu.Unlock()
		return Session{}, errors.New("önce ilk kurulumu tamamlayın")
	}
	var canonical, saltHex, expectedHash string
	var memberIndex = -1
	disabled := false
	switch {
	case strings.EqualFold(s.state.Admin.Username, username):
		canonical = s.state.Admin.Username
		saltHex = s.state.Admin.PasswordSalt
		expectedHash = s.state.Admin.PasswordHash
	default:
		memberIndex = s.memberIndexLocked(username)
		if memberIndex >= 0 {
			u := s.state.Users[memberIndex]
			canonical = u.Username
			saltHex = u.PasswordSalt
			expectedHash = u.PasswordHash
			disabled = u.Disabled
		}
	}
	s.mu.Unlock()
	if canonical == "" {
		_, _ = hashPassword(password, dummyPasswordSalt)
		return Session{}, errors.New("kullanıcı adı veya parola hatalı")
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		_, _ = hashPassword(password, dummyPasswordSalt)
		return Session{}, errors.New("hesap doğrulama hatası")
	}
	// Run PBKDF2 outside lock, including for a suspended member, so password
	// correctness does not become a suspension oracle.
	got, err := hashPassword(password, salt)
	if err != nil || subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) != 1 || disabled {
		return Session{}, errors.New("kullanıcı adı veya parola hatalı")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneSessionsLocked()
	now := time.Now()
	if memberIndex >= 0 {
		i := s.memberIndexLocked(canonical)
		if i < 0 || s.state.Users[i].Disabled ||
			s.state.Users[i].PasswordSalt != saltHex || s.state.Users[i].PasswordHash != expectedHash {
			return Session{}, errors.New("kullanıcı adı veya parola hatalı")
		}
		s.state.Users[i].LastLoginAt = now.UTC()
	} else {
		if s.state.Admin == nil || !strings.EqualFold(s.state.Admin.Username, canonical) ||
			s.state.Admin.PasswordSalt != saltHex || s.state.Admin.PasswordHash != expectedHash {
			return Session{}, errors.New("kullanıcı adı veya parola hatalı")
		}
	}
	sess := Session{
		Token:      randomHex(32),
		Username:   canonical,
		CSRF:       randomHex(24),
		ExpiresAt:  now.Add(sessionTTL),
		LastSeenAt: now,
	}
	s.state.Sessions = append(s.state.Sessions, sess)
	if err := s.saveLocked(); err != nil {
		return Session{}, err
	}
	return sess, nil
}

// ChangePassword updates the admin password and revokes all sessions except keepToken.
func (s *Store) ChangePassword(keepToken, currentPass, newPass string) error {
	if len(newPass) < 6 {
		return errors.New("yeni parola en az 6 karakter olmalı")
	}
	if len(newPass) > 256 {
		return errors.New("yeni parola en fazla 256 karakter olabilir")
	}
	s.mu.Lock()
	if s.state.Admin == nil {
		s.mu.Unlock()
		return errors.New("yönetici hesabı yok")
	}
	saltHex := s.state.Admin.PasswordSalt
	expectedHash := s.state.Admin.PasswordHash
	s.mu.Unlock()

	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return err
	}
	got, err := hashPassword(currentPass, salt)
	if err != nil || subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) != 1 {
		return ErrProfilePasswordWrong
	}
	newSalt := make([]byte, 16)
	_, _ = rand.Read(newSalt)
	newHash, err := hashPassword(newPass, newSalt)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin == nil {
		return errors.New("yönetici hesabı yok")
	}
	if s.state.Admin.PasswordSalt != saltHex || s.state.Admin.PasswordHash != expectedHash {
		return errors.New("hesap değişti, tekrar deneyin")
	}
	s.state.Admin.PasswordSalt = hex.EncodeToString(newSalt)
	s.state.Admin.PasswordHash = newHash
	// Revoke all other sessions on password change.
	kept := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		if keepToken != "" && subtle.ConstantTimeCompare([]byte(sess.Token), []byte(keepToken)) == 1 {
			kept = append(kept, sess)
		}
	}
	s.state.Sessions = kept
	return s.saveLocked()
}

// RegenerateRecoveryCodes replaces all recovery codes after verifying the
// current administrator password. Old codes stop working immediately.
func (s *Store) RegenerateRecoveryCodes(currentPass string) ([]string, error) {
	if !s.VerifyAdminPassword(currentPass) {
		return nil, ErrProfilePasswordWrong
	}
	plain, stored, err := makeRecoveryCodes()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin == nil || s.state.Admin.Username == "" {
		return nil, errors.New("yönetici hesabı yok")
	}
	s.state.RecoveryCodes = stored
	s.state.RecoveryCodesAt = time.Now().UTC()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return plain, nil
}

// RegenerateRecoveryCodesForUser replaces the recovery code set of the given
// account (administrator or family member) after verifying that account's
// current password. Old codes stop working immediately; sessions stay open.
func (s *Store) RegenerateRecoveryCodesForUser(username, currentPass string) ([]string, error) {
	s.mu.Lock()
	var isAdmin bool
	var canonical, saltHex, expectedHash string
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, strings.TrimSpace(username)) {
		isAdmin = true
		canonical = s.state.Admin.Username
		saltHex = s.state.Admin.PasswordSalt
		expectedHash = s.state.Admin.PasswordHash
	} else if i := s.memberIndexLocked(username); i >= 0 {
		u := s.state.Users[i]
		if u.Disabled {
			s.mu.Unlock()
			return nil, errors.New("hesap devre dışı")
		}
		canonical = u.Username
		saltHex = u.PasswordSalt
		expectedHash = u.PasswordHash
	} else {
		s.mu.Unlock()
		return nil, errors.New("hesap bulunamadı")
	}
	s.mu.Unlock()

	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return nil, errors.New("hesap doğrulama hatası")
	}
	got, err := hashPassword(currentPass, salt)
	if err != nil || subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) != 1 {
		return nil, ErrProfilePasswordWrong
	}
	plain, stored, err := makeRecoveryCodes()
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if isAdmin {
		if s.state.Admin == nil || !strings.EqualFold(s.state.Admin.Username, canonical) ||
			s.state.Admin.PasswordSalt != saltHex || s.state.Admin.PasswordHash != expectedHash {
			return nil, errors.New("hesap değişti, tekrar deneyin")
		}
		s.state.RecoveryCodes = stored
		s.state.RecoveryCodesAt = time.Now().UTC()
	} else {
		i := s.memberIndexLocked(canonical)
		if i < 0 || s.state.Users[i].Disabled ||
			s.state.Users[i].PasswordSalt != saltHex || s.state.Users[i].PasswordHash != expectedHash {
			return nil, errors.New("hesap değişti, tekrar deneyin")
		}
		s.state.Users[i].RecoveryCodes = stored
		s.state.Users[i].RecoveryCodesAt = time.Now().UTC()
	}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return plain, nil
}

// RecoveryCodeCountFor returns the number of active recovery codes of one
// account (administrator or family member).
func (s *Store) RecoveryCodeCountFor(username string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, strings.TrimSpace(username)) {
		return len(s.state.RecoveryCodes)
	}
	if i := s.memberIndexLocked(username); i >= 0 {
		return len(s.state.Users[i].RecoveryCodes)
	}
	return 0
}

// RedeemRecoveryCode resets the administrator password with one unused recovery
// code, revokes every session, rotates the code set and returns a fresh session
// together with the new one-time code list.
func (s *Store) RedeemRecoveryCode(username, code, newPass string) (Session, []string, error) {
	if len(newPass) < 6 {
		return Session{}, nil, errors.New("yeni parola en az 6 karakter olmalı")
	}
	if len(newPass) > 256 {
		return Session{}, nil, errors.New("yeni parola en fazla 256 karakter olabilir")
	}
	username = strings.TrimSpace(username)
	newSalt := make([]byte, 16)
	_, _ = rand.Read(newSalt)
	newHash, err := hashPassword(newPass, newSalt)
	if err != nil {
		return Session{}, nil, err
	}
	plain, stored, err := makeRecoveryCodes()
	if err != nil {
		return Session{}, nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	isAdmin := s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username)
	memberIdx := -1
	if !isAdmin {
		memberIdx = s.memberIndexLocked(username)
	}
	matched := false
	switch {
	case isAdmin:
		matched = recoveryCodeMatches(code, s.state.RecoveryCodes)
	case memberIdx >= 0 && !s.state.Users[memberIdx].Disabled:
		matched = recoveryCodeMatches(code, s.state.Users[memberIdx].RecoveryCodes)
	}
	if !matched {
		return Session{}, nil, ErrRecoveryCodeInvalid
	}
	now := time.Now().UTC()
	if isAdmin {
		s.state.Admin.PasswordSalt = hex.EncodeToString(newSalt)
		s.state.Admin.PasswordHash = newHash
		s.state.RecoveryCodes = stored
		s.state.RecoveryCodesAt = now
		s.state.Sessions = []Session{}
		sess := newSession(s.state.Admin.Username)
		s.state.Sessions = append(s.state.Sessions, sess)
		if err := s.saveLocked(); err != nil {
			return Session{}, nil, err
		}
		return sess, plain, nil
	}
	u := &s.state.Users[memberIdx]
	u.PasswordSalt = hex.EncodeToString(newSalt)
	u.PasswordHash = newHash
	u.MustChangePassword = false
	u.RecoveryCodes = stored
	u.RecoveryCodesAt = now
	u.LastLoginAt = now
	kept := s.state.Sessions[:0]
	for _, old := range s.state.Sessions {
		if !strings.EqualFold(old.Username, u.Username) {
			kept = append(kept, old)
		}
	}
	s.state.Sessions = kept
	sess := newSession(u.Username)
	sess.LastSeenAt = time.Now()
	s.state.Sessions = append(s.state.Sessions, sess)
	if err := s.saveLocked(); err != nil {
		return Session{}, nil, err
	}
	return sess, plain, nil
}

// ResetAdminPasswordCLI resets the administrator password after local host
// access is proven by the caller (CLI data-directory lock), revokes all
// sessions and rotates recovery codes.
func (s *Store) ResetAdminPasswordCLI(username, newPass string) ([]string, error) {
	if len(newPass) < 6 {
		return nil, errors.New("yeni parola en az 6 karakter olmalı")
	}
	if len(newPass) > 256 {
		return nil, errors.New("yeni parola en fazla 256 karakter olabilir")
	}
	username = strings.TrimSpace(username)
	newSalt := make([]byte, 16)
	_, _ = rand.Read(newSalt)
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
	if s.state.Admin == nil || !strings.EqualFold(s.state.Admin.Username, username) {
		return nil, errors.New("kullanıcı adı yönetici hesabıyla eşleşmiyor")
	}
	s.state.Admin.PasswordSalt = hex.EncodeToString(newSalt)
	s.state.Admin.PasswordHash = newHash
	s.state.RecoveryCodes = stored
	s.state.RecoveryCodesAt = time.Now().UTC()
	s.state.Sessions = []Session{}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return plain, nil
}

// RecoveryCodeCount returns the number of active single-use recovery codes.
func (s *Store) RecoveryCodeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.state.RecoveryCodes)
}

// VerifyAdminPassword verifies the given password against the stored admin account
// using constant-time comparison with PBKDF2 executed outside the mutex.
func (s *Store) VerifyAdminPassword(password string) bool {
	if password == "" {
		return false
	}
	s.mu.Lock()
	if s.state.Admin == nil || s.state.Admin.Username == "" {
		s.mu.Unlock()
		return false
	}
	saltHex := s.state.Admin.PasswordSalt
	expectedHash := s.state.Admin.PasswordHash
	s.mu.Unlock()

	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return false
	}
	got, err := hashPassword(password, salt)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) == 1
}

func (s *Store) UserActive(username string) bool {
	username = strings.TrimSpace(username)
	if username == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && s.state.Admin.Username != "" && strings.EqualFold(s.state.Admin.Username, username) {
		return true
	}
	i := s.memberIndexLocked(username)
	return i >= 0 && !s.state.Users[i].Disabled
}

// UserCredentialStamp returns a change token for an account's password
// credential ("" when the account does not exist). Cached password checks
// compare this stamp so a password reset invalidates them immediately.
func (s *Store) UserCredentialStamp(username string) string {
	username = strings.TrimSpace(username)
	if username == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, username) {
		return s.state.Admin.PasswordSalt + ":" + s.state.Admin.PasswordHash
	}
	if i := s.memberIndexLocked(username); i >= 0 {
		u := s.state.Users[i]
		return u.PasswordSalt + ":" + u.PasswordHash
	}
	return ""
}

// VerifyUserPassword checks a username/password pair without creating a session.
// Used by the optional forward-auth gate for reverse proxies.
func (s *Store) VerifyUserPassword(username, password string) (string, bool) {
	canonical, _, ok := s.VerifyUserPasswordStamp(username, password)
	return canonical, ok
}

// VerifyUserPasswordStamp verifies a password and returns the credential stamp
// read from the same state snapshot, so callers can cache the result safely.
func (s *Store) VerifyUserPasswordStamp(username, password string) (string, string, bool) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return "", "", false
	}
	s.mu.Lock()
	if s.state.Admin == nil || s.state.Admin.Username == "" {
		s.mu.Unlock()
		return "", "", false
	}
	var canonical, saltHex, expectedHash string
	disabled := false
	switch {
	case strings.EqualFold(s.state.Admin.Username, username):
		canonical = s.state.Admin.Username
		saltHex = s.state.Admin.PasswordSalt
		expectedHash = s.state.Admin.PasswordHash
	default:
		if i := s.memberIndexLocked(username); i >= 0 {
			u := s.state.Users[i]
			canonical = u.Username
			saltHex = u.PasswordSalt
			expectedHash = u.PasswordHash
			disabled = u.Disabled
		}
	}
	s.mu.Unlock()
	if canonical == "" {
		_, _ = hashPassword(password, dummyPasswordSalt)
		return "", "", false
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		_, _ = hashPassword(password, dummyPasswordSalt)
		return "", "", false
	}
	// Hash before checking the disabled flag so a suspended account costs the
	// same PBKDF2 work as an active one.
	got, err := hashPassword(password, salt)
	if err != nil || disabled || subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) != 1 {
		return "", "", false
	}
	return canonical, saltHex + ":" + expectedHash, true
}

func (s *Store) ValidateSession(token string) (Session, bool) {
	if token == "" {
		return Session{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for i := range s.state.Sessions {
		sess := &s.state.Sessions[i]
		if now.Before(sess.ExpiresAt) && subtle.ConstantTimeCompare([]byte(sess.Token), []byte(token)) == 1 {
			if !s.userActiveLocked(sess.Username) {
				return Session{}, false
			}
			if sess.LastSeenAt.IsZero() || now.Sub(sess.LastSeenAt) >= sessionTouchInterval {
				sess.LastSeenAt = now
				_ = s.saveLocked()
			}
			return *sess, true
		}
	}
	return Session{}, false
}

// LockSession persists the screen lock for this session only.
func (s *Store) LockSession(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Sessions {
		sess := &s.state.Sessions[i]
		if sess.Token != token || token == "" || !time.Now().Before(sess.ExpiresAt) {
			continue
		}
		if sess.Locked {
			return nil
		}
		sess.Locked = true
		if err := s.saveLocked(); err != nil {
			sess.Locked = false
			return err
		}
		return nil
	}
	return errors.New("oturum süresi dolmuş")
}

func (s *Store) DeleteSession(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.state.Sessions[:0]
	for _, sess := range s.state.Sessions {
		if sess.Token != token {
			kept = append(kept, sess)
		}
	}
	s.state.Sessions = kept
	_ = s.saveLocked()
}

func (s *Store) ActiveSessionCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeSessionCountLocked("")
}

func (s *Store) LogoutAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Sessions = []Session{}
	return s.saveLocked()
}

func (s *Store) GetPrefs() Preferences {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Prefs
}

// GetPrefsFor returns the preference profile for the request device.
// The mobile profile falls back to the shared desktop profile until the
// first mobile-specific save.
func (s *Store) GetPrefsFor(profile string) Preferences {
	s.mu.Lock()
	defer s.mu.Unlock()
	if profile == "mobile" && s.state.MobilePrefs != nil {
		return *s.state.MobilePrefs
	}
	return s.state.Prefs
}

func (s *Store) SavePrefsFor(profile string, p Preferences) (Preferences, error) {
	p = normalizePrefs(p)
	s.mu.Lock()
	defer s.mu.Unlock()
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

var customStoreSourceIDRe = regexp.MustCompile(`^c-[a-z0-9]{4,16}$`)

const maxCustomSourceURLLen = 500

// normalizeStoreCustomSources keeps at most eight well-formed custom sources;
// the catalog URL itself is fetched through the public-HTTPS guard later.
func normalizeStoreCustomSources(in []StoreCustomSource) []StoreCustomSource {
	if len(in) == 0 {
		return nil
	}
	out := make([]StoreCustomSource, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, src := range in {
		id := strings.TrimSpace(src.ID)
		if !customStoreSourceIDRe.MatchString(id) || seen[id] {
			continue
		}
		rawURL := strings.TrimSpace(src.URL)
		if rawURL == "" || len(rawURL) > maxCustomSourceURLLen {
			continue
		}
		u, err := url.Parse(rawURL)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
			continue
		}
		name := strings.TrimSpace(src.Name)
		if name == "" {
			name = u.Host
		}
		if rs := []rune(name); len(rs) > 48 {
			name = string(rs[:48])
		}
		seen[id] = true
		out = append(out, StoreCustomSource{ID: id, Name: name, URL: rawURL})
		if len(out) == 8 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizePrefs(p Preferences) Preferences {
	switch p.Theme {
	case "system", "dark", "light":
	default:
		p.Theme = "dark"
	}
	switch p.Accent {
	case "sky", "cyan", "blue", "indigo", "violet", "fuchsia", "rose", "red", "coral", "amber", "yellow", "lime", "green", "emerald", "teal", "slate":
	default:
		p.Accent = "sky"
	}
	switch p.Locale {
	case "tr", "en":
	default:
		p.Locale = "tr"
	}
	switch p.Wallpaper {
	case "aurora", "midnight", "nordic", "sunset", "forest", "ocean", "violet", "sand",
		"meadow", "peach", "lavender", "dune", "lagoon", "ember", "plum", "pine", "custom":
	default:
		p.Wallpaper = "aurora"
	}
	p.WallpaperURL = strings.TrimSpace(p.WallpaperURL)
	if p.WallpaperURL != "" && !strings.HasPrefix(p.WallpaperURL, "https://") && !strings.HasPrefix(p.WallpaperURL, "/api/wallpaper") {
		p.WallpaperURL = ""
	}
	if p.GlassBlur < 6 || p.GlassBlur > 32 {
		p.GlassBlur = 18
	}
	if p.WallpaperDim < 0 || p.WallpaperDim > 80 {
		p.WallpaperDim = 32
	}
	if p.GlassOpacity < 35 || p.GlassOpacity > 95 {
		p.GlassOpacity = 62
	}
	switch p.DockPosition {
	case "bottom", "left", "right":
	default:
		p.DockPosition = "bottom"
	}
	if p.AutoLockMin < 0 {
		p.AutoLockMin = 0
	} else if p.AutoLockMin > 240 {
		p.AutoLockMin = 240
	}
	if p.TermFontSize == 0 {
		p.TermFontSize = 14
	} else if p.TermFontSize < 10 {
		p.TermFontSize = 10
	} else if p.TermFontSize > 24 {
		p.TermFontSize = 24
	}
	p.PublicURL = strings.TrimRight(strings.TrimSpace(p.PublicURL), "/")
	if p.PublicURL != "" {
		low := strings.ToLower(p.PublicURL)
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
			p.PublicURL = ""
		} else if u, err := url.Parse(p.PublicURL); err != nil || u.Host == "" {
			p.PublicURL = ""
		}
	}
	p.WidgetOrder = normalizeWidgetIDs(p.WidgetOrder)
	p.HiddenWidgets = normalizeWidgetIDs(p.HiddenWidgets)
	p.AppOrder = normalizeAppOrder(p.AppOrder)
	p.FavoriteApps = normalizeAppOrder(p.FavoriteApps)
	p.HiddenApps = normalizeAppOrder(p.HiddenApps)
	p.DockOrder = normalizeDockItems(p.DockOrder)
	p.DockHub = normalizeDockItems(p.DockHub)
	p.PinnedFolders = normalizePinnedFolders(p.PinnedFolders)
	p.HiddenPlaces = normalizePlacesList(p.HiddenPlaces, 30)
	p.PlacesOrder = normalizePlacesList(p.PlacesOrder, 40)
	p.OpenListHidden = normalizePlacesList(p.OpenListHidden, 50)
	p.AppOverrides = normalizeAppOverrides(p.AppOverrides)
	p.StoreCustomSources = normalizeStoreCustomSources(p.StoreCustomSources)
	if p.StoreSources != nil {
		allowed := map[string]bool{"casaos": true, "umbrel": true, "runtipi": true}
		for _, src := range p.StoreCustomSources {
			allowed[src.ID] = true
		}
		seen := map[string]bool{}
		out := make([]string, 0, len(p.StoreSources))
		for _, id := range p.StoreSources {
			if allowed[id] && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		p.StoreSources = out
	}
	switch p.UIFont {
	case "system", "mono", "serif":
	default:
		p.UIFont = "system"
	}
	switch p.DesktopIconSize {
	case "sm", "md", "lg":
	default:
		p.DesktopIconSize = "md"
	}
	if p.FilesIconSize == 0 {
		p.FilesIconSize = 60
	} else if p.FilesIconSize < 44 {
		p.FilesIconSize = 44
	} else if p.FilesIconSize > 96 {
		p.FilesIconSize = 96
	}
	if p.FilesView != "list" {
		p.FilesView = "grid"
	}
	switch p.WindowOpenMode {
	case "window", "maximized", "last":
	default:
		p.WindowOpenMode = "last"
	}
	return p
}

func normalizePinnedFolders(in []string) []string {
	return normalizePlacesList(in, 20)
}

func normalizeDockItems(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	allowed := map[string]bool{
		"desktop": true, "store": true, "files": true, "security": true,
		"terminal": true, "vnc": true, "docker": true, "system": true, "settings": true,
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if !allowed[id] || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= 16 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizePlacesList(in []string, maxItems int) []string {
	if len(in) == 0 || maxItems <= 0 {
		return nil
	}
	seen := make(map[string]bool, min(len(in), maxItems))
	out := make([]string, 0, min(len(in), maxItems))
	for _, raw := range in {
		if strings.ContainsRune(raw, 0) {
			continue
		}
		s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
		hasTraversal := false
		for _, seg := range strings.Split(s, "/") {
			if seg == ".." {
				hasTraversal = true
				break
			}
		}
		if hasTraversal {
			continue
		}
		s = strings.Trim(s, "/")
		if s == "" || s == "." || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if len(out) >= maxItems {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var allowedWidgetIDs = map[string]bool{
	"cpu":     true,
	"memory":  true,
	"storage": true,
	"network": true,
}

var (
	customWidgetOrderRe = regexp.MustCompile(`^cw:[a-z0-9_-]{1,37}$`)
	widgetContainerRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,79}$`)
	customWidgetIDRe    = regexp.MustCompile(`^[a-z0-9_-]{1,36}$`)
	widgetSlugRe        = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
)

const (
	maxWidgetOrderItems = 24
	maxCustomWidgets    = 20
	maxWidgetNotesRunes = 2000
)

func isAllowedWidgetID(id string) bool {
	if allowedWidgetIDs[id] {
		return true
	}
	return len(id) >= 4 && len(id) <= 40 && customWidgetOrderRe.MatchString(id)
}

func normalizeWidgetIDs(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, min(len(in), maxWidgetOrderItems))
	out := make([]string, 0, min(len(in), maxWidgetOrderItems))
	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if !isAllowedWidgetID(id) || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= maxWidgetOrderItems {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeAppOrder(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	const (
		maxItems = 200
		maxLen   = 120
	)
	seen := make(map[string]bool, min(len(in), maxItems))
	out := make([]string, 0, min(len(in), maxItems))
	for _, raw := range in {
		k := strings.TrimSpace(raw)
		if k == "" || len(k) > maxLen || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
		if len(out) >= maxItems {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var (
	appOverrideIconRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	appOverrideTones  = map[string]bool{
		"sky": true, "blue": true, "indigo": true, "violet": true, "purple": true,
		"fuchsia": true, "pink": true, "rose": true, "red": true, "orange": true,
		"amber": true, "yellow": true, "lime": true, "green": true, "emerald": true,
		"teal": true, "cyan": true, "slate": true,
	}
)

func normalizeAppOverrides(in map[string]AppOverride) map[string]AppOverride {
	if len(in) == 0 {
		return nil
	}
	const (
		maxEntries = 200
		maxKeyLen  = 128
		maxURLLen  = 500
	)
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]AppOverride, min(len(keys), maxEntries))
	for _, rawKey := range keys {
		k := strings.TrimSpace(rawKey)
		if k == "" || len(k) > maxKeyLen || strings.ContainsRune(k, 0) {
			continue
		}
		if _, dup := out[k]; dup {
			continue
		}
		ov := in[rawKey]
		clean := AppOverride{
			Name: trimRunes(strings.TrimSpace(ov.Name), 80),
		}
		icon := strings.TrimSpace(ov.Icon)
		if appOverrideIconRe.MatchString(icon) {
			clean.Icon = icon
		}
		tone := strings.ToLower(strings.TrimSpace(ov.Tone))
		if appOverrideTones[tone] {
			clean.Tone = tone
		}
		rawURL := strings.TrimSpace(ov.URL)
		if rawURL != "" && len(rawURL) <= maxURLLen {
			if u, err := url.Parse(rawURL); err == nil &&
				(strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) &&
				u.Host != "" {
				clean.URL = rawURL
			}
		}
		if clean.Name == "" && clean.URL == "" && clean.Icon == "" && clean.Tone == "" {
			continue
		}
		out[k] = clean
		if len(out) >= maxEntries {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Store) SavePrefs(p Preferences) (Preferences, error) {
	return s.SavePrefsFor("desktop", p)
}

func (s *Store) ListBookmarks() []Bookmark {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Bookmark, len(s.state.Bookmarks))
	copy(out, s.state.Bookmarks)
	return out
}

func normalizeBookmark(b Bookmark) (Bookmark, error) {
	b.Name = strings.TrimSpace(b.Name)
	b.URL = strings.TrimSpace(b.URL)
	if b.Name == "" || b.URL == "" {
		return Bookmark{}, errors.New("ad ve URL zorunlu")
	}
	if !strings.HasPrefix(b.URL, "http://") && !strings.HasPrefix(b.URL, "https://") {
		return Bookmark{}, fmt.Errorf("URL http:// veya https:// ile başlamalı")
	}
	if b.Icon == "" {
		b.Icon = "globe"
	}
	if b.Tone == "" {
		b.Tone = "sky"
	}
	if b.ID == "" {
		b.ID = randomHex(6)
	}
	return b, nil
}

func (s *Store) UpsertBookmark(b Bookmark) (Bookmark, error) {
	b, err := normalizeBookmark(b)
	if err != nil {
		return Bookmark{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Bookmarks {
		if s.state.Bookmarks[i].ID == b.ID {
			s.state.Bookmarks[i] = b
			return b, s.saveLocked()
		}
	}
	s.state.Bookmarks = append(s.state.Bookmarks, b)
	return b, s.saveLocked()
}

func (s *Store) DeleteBookmark(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.state.Bookmarks[:0]
	for _, b := range s.state.Bookmarks {
		if b.ID != id {
			kept = append(kept, b)
		}
	}
	s.state.Bookmarks = kept
	return s.saveLocked()
}

func (s *Store) ListDesktops() []RemoteDesktop {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RemoteDesktop, len(s.state.Desktops))
	copy(out, s.state.Desktops)
	return out
}

func normalizeDesktop(d RemoteDesktop) (RemoteDesktop, error) {
	d.Name = strings.TrimSpace(d.Name)
	d.URL = strings.TrimSpace(d.URL)
	if d.Name == "" || d.URL == "" {
		return RemoteDesktop{}, errors.New("ad ve URL zorunlu")
	}
	low := strings.ToLower(d.URL)
	switch {
	case strings.HasPrefix(low, "vnc://"):
		if _, err := vnc.ParseVNCAddr(d.URL); err != nil {
			return RemoteDesktop{}, err
		}
		if d.Protocol == "" {
			d.Protocol = "vnc"
		}
	case strings.HasPrefix(low, "http://"), strings.HasPrefix(low, "https://"):
		if d.Protocol == "" {
			d.Protocol = "novnc"
		}
	default:
		return RemoteDesktop{}, errors.New("URL vnc://, http:// veya https:// ile başlamalı")
	}
	if d.ID == "" {
		d.ID = randomHex(6)
	}
	return d, nil
}

func (s *Store) UpsertDesktop(d RemoteDesktop) (RemoteDesktop, error) {
	d, err := normalizeDesktop(d)
	if err != nil {
		return RemoteDesktop{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Desktops {
		if s.state.Desktops[i].ID == d.ID {
			s.state.Desktops[i] = d
			return d, s.saveLocked()
		}
	}
	s.state.Desktops = append(s.state.Desktops, d)
	return d, s.saveLocked()
}

func (s *Store) DeleteDesktop(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.state.Desktops[:0]
	for _, d := range s.state.Desktops {
		if d.ID != id {
			kept = append(kept, d)
		}
	}
	s.state.Desktops = kept
	return s.saveLocked()
}

var (
	sshUserRe = regexp.MustCompile(`^[a-zA-Z0-9._][a-zA-Z0-9._-]{0,63}$`)
	sshHostRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,252}$`)
)

func normalizeSSHHost(h SSHHost) (SSHHost, error) {
	h.Name = strings.TrimSpace(h.Name)
	h.Host = strings.TrimSpace(h.Host)
	h.Username = strings.TrimSpace(h.Username)
	h.Notes = strings.TrimSpace(h.Notes)
	if h.Name == "" || h.Host == "" || h.Username == "" {
		return SSHHost{}, errors.New("ad, host ve kullanıcı adı zorunlu")
	}
	if strings.HasPrefix(h.Host, "-") {
		return SSHHost{}, errors.New("host '-' ile başlayamaz")
	}
	if strings.HasPrefix(h.Username, "-") {
		return SSHHost{}, errors.New("kullanıcı adı '-' ile başlayamaz")
	}
	if strings.Contains(h.Host, ":") {
		if ip := net.ParseIP(h.Host); ip == nil || ip.To4() != nil {
			return SSHHost{}, errors.New("geçersiz SSH host adresi")
		}
	} else if !sshHostRe.MatchString(h.Host) {
		return SSHHost{}, errors.New("geçersiz SSH host adresi")
	}
	if !sshUserRe.MatchString(h.Username) {
		return SSHHost{}, errors.New("geçersiz SSH kullanıcı adı")
	}
	if h.Port <= 0 {
		h.Port = 22
	}
	if h.Port > 65535 {
		return SSHHost{}, errors.New("SSH portu 1–65535 arasında olmalı")
	}
	if h.ID == "" {
		h.ID = randomHex(6)
	}
	return h, nil
}

func (s *Store) ListSSHHosts() []SSHHost {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SSHHost, len(s.state.SSHHosts))
	copy(out, s.state.SSHHosts)
	return out
}

func (s *Store) GetSSHHost(id string) (SSHHost, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.state.SSHHosts {
		if h.ID == id {
			return h, true
		}
	}
	return SSHHost{}, false
}

func (s *Store) UpsertSSHHost(h SSHHost) (SSHHost, error) {
	h, err := normalizeSSHHost(h)
	if err != nil {
		return SSHHost{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.SSHHosts {
		if s.state.SSHHosts[i].ID == h.ID {
			s.state.SSHHosts[i] = h
			return h, s.saveLocked()
		}
	}
	s.state.SSHHosts = append(s.state.SSHHosts, h)
	return h, s.saveLocked()
}

func (s *Store) DeleteSSHHost(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.state.SSHHosts[:0]
	for _, h := range s.state.SSHHosts {
		if h.ID != id {
			kept = append(kept, h)
		}
	}
	s.state.SSHHosts = kept
	return s.saveLocked()
}

// ---- Direct File Shares ----

func shareActive(sh FileShare, now time.Time) bool {
	if sh.Token == "" {
		return false
	}
	if !sh.ExpiresAt.IsZero() && !now.Before(sh.ExpiresAt) {
		return false
	}
	if sh.MaxDownloads > 0 && sh.Downloads >= sh.MaxDownloads {
		return false
	}
	return true
}

func toShareInfo(sh FileShare) FileShareInfo {
	return FileShareInfo{
		Token:        sh.Token,
		Owner:        sh.Owner,
		Source:       sh.Source,
		Remote:       sh.Remote,
		Path:         sh.Path,
		Name:         sh.Name,
		IsDir:        sh.IsDir,
		ExpiresAt:    sh.ExpiresAt,
		MaxDownloads: sh.MaxDownloads,
		Downloads:    sh.Downloads,
		HasPassword:  sh.PassHash != "",
		CreatedAt:    sh.CreatedAt,
	}
}

func (s *Store) pruneSharesLocked() {
	now := time.Now()
	kept := s.state.Shares[:0]
	for _, sh := range s.state.Shares {
		if shareActive(sh, now) {
			kept = append(kept, sh)
		}
	}
	s.state.Shares = kept
}

func (s *Store) CreateShare(relPath, name string, ttl time.Duration, maxDownloads int, password, customAlias string) (FileShareInfo, error) {
	return s.CreateShareItem(relPath, name, false, ttl, maxDownloads, password, customAlias)
}

func (s *Store) CreateShareItem(relPath, name string, isDir bool, ttl time.Duration, maxDownloads int, password, customAlias string) (FileShareInfo, error) {
	return s.CreateShareItemFor(relPath, name, isDir, ttl, maxDownloads, password, customAlias, "")
}

// CreateShareItemFor creates a local filesystem share link attributed to owner ("" = admin).
func (s *Store) CreateShareItemFor(relPath, name string, isDir bool, ttl time.Duration, maxDownloads int, password, customAlias, owner string) (FileShareInfo, error) {
	return s.createShareItem(relPath, name, isDir, ttl, maxDownloads, password, customAlias, owner, "", "")
}

// CreateCloudShareItemFor creates a share link backed by an rclone remote path.
func (s *Store) CreateCloudShareItemFor(remote, relPath, name string, isDir bool, ttl time.Duration, maxDownloads int, password, customAlias, owner string) (FileShareInfo, error) {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return FileShareInfo{}, errors.New("bulut uzak depolama adı zorunlu")
	}
	return s.createShareItem(relPath, name, isDir, ttl, maxDownloads, password, customAlias, owner, "cloud", remote)
}

func (s *Store) createShareItem(relPath, name string, isDir bool, ttl time.Duration, maxDownloads int, password, customAlias, owner, source, remote string) (FileShareInfo, error) {
	relPath = strings.TrimSpace(relPath)
	name = strings.TrimSpace(name)
	customAlias = strings.TrimSpace(customAlias)
	if relPath == "" || name == "" {
		return FileShareInfo{}, errors.New("paylaşım dosya yolu ve adı zorunlu")
	}
	if maxDownloads < 0 || maxDownloads > 10000 {
		return FileShareInfo{}, errors.New("indirme limiti 0–10000 arasında olmalı")
	}
	if customAlias != "" && !shareAliasRe.MatchString(customAlias) {
		return FileShareInfo{}, errors.New("özel kısa ad 3–32 karakter olmalı ve yalnızca harf, rakam, - veya _ içermeli")
	}
	var saltHex, hashHex string
	if password != "" {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return FileShareInfo{}, err
		}
		// Run slow PBKDF2 outside mutex.
		h, err := hashPassword(password, salt)
		if err != nil {
			return FileShareInfo{}, err
		}
		saltHex = hex.EncodeToString(salt)
		hashHex = h
	}
	now := time.Now().UTC()
	sh := FileShare{
		Owner:        strings.TrimSpace(owner),
		Source:       source,
		Remote:       remote,
		Path:         relPath,
		Name:         name,
		IsDir:        isDir,
		MaxDownloads: maxDownloads,
		PassSalt:     saltHex,
		PassHash:     hashHex,
		CreatedAt:    now,
	}
	if ttl > 0 {
		sh.ExpiresAt = now.Add(ttl)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneSharesLocked()
	exists := func(tok string) bool {
		for _, cur := range s.state.Shares {
			if cur.Token == tok {
				return true
			}
		}
		return false
	}
	if customAlias != "" {
		if exists(customAlias) {
			return FileShareInfo{}, errors.New("bu kısa ad zaten kullanımda")
		}
		sh.Token = customAlias
	} else {
		for range 16 {
			tok := randomBase62(10)
			if !exists(tok) {
				sh.Token = tok
				break
			}
		}
		if sh.Token == "" {
			return FileShareInfo{}, errors.New("benzersiz kısa paylaşım kodu üretilemedi")
		}
	}
	s.state.Shares = append(s.state.Shares, sh)
	if err := s.saveLocked(); err != nil {
		return FileShareInfo{}, err
	}
	return toShareInfo(sh), nil
}

func (s *Store) ListShares() []FileShareInfo {
	return s.ListSharesFor("", true)
}

// ListSharesFor lists active shares. Administrators see every share (including
// shares with an empty owner); family members see only the shares they created.
func (s *Store) ListSharesFor(username string, admin bool) []FileShareInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	username = strings.TrimSpace(username)
	out := make([]FileShareInfo, 0, len(s.state.Shares))
	for i := len(s.state.Shares) - 1; i >= 0; i-- {
		sh := s.state.Shares[i]
		if !shareActive(sh, now) {
			continue
		}
		if !admin && (username == "" || sh.Owner != username) {
			continue
		}
		out = append(out, toShareInfo(sh))
	}
	return out
}

func (s *Store) GetShare(token string) (FileShare, bool) {
	if token == "" {
		return FileShare{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, sh := range s.state.Shares {
		if subtle.ConstantTimeCompare([]byte(sh.Token), []byte(token)) == 1 && shareActive(sh, now) {
			return sh, true
		}
	}
	return FileShare{}, false
}

func (s *Store) VerifySharePassword(token, password string) bool {
	if token == "" {
		return false
	}
	s.mu.Lock()
	now := time.Now()
	var saltHex, expectedHash string
	found := false
	for _, sh := range s.state.Shares {
		if subtle.ConstantTimeCompare([]byte(sh.Token), []byte(token)) == 1 && shareActive(sh, now) {
			saltHex = sh.PassSalt
			expectedHash = sh.PassHash
			found = true
			break
		}
	}
	s.mu.Unlock()
	if !found {
		return false
	}
	if expectedHash == "" {
		return true
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return false
	}
	got, err := hashPassword(password, salt)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expectedHash)) == 1
}

// ConsumeShareDownload atomically verifies the share is still active, increments
// its download counter, persists state, and returns a snapshot of the share.
func (s *Store) ConsumeShareDownload(token string) (FileShare, bool) {
	if token == "" {
		return FileShare{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for i := range s.state.Shares {
		if subtle.ConstantTimeCompare([]byte(s.state.Shares[i].Token), []byte(token)) == 1 {
			if !shareActive(s.state.Shares[i], now) {
				oldShares := append([]FileShare(nil), s.state.Shares...)
				s.pruneSharesLocked()
				if err := s.saveLocked(); err != nil {
					s.state.Shares = oldShares
				}
				return FileShare{}, false
			}
			oldShares := append([]FileShare(nil), s.state.Shares...)
			s.state.Shares[i].Downloads++
			consumed := s.state.Shares[i]
			s.pruneSharesLocked()
			if err := s.saveLocked(); err != nil {
				s.state.Shares = oldShares
				return FileShare{}, false
			}
			return consumed, true
		}
	}
	return FileShare{}, false
}

func (s *Store) DeleteShare(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.state.Shares[:0]
	for _, sh := range s.state.Shares {
		if sh.Token != token {
			kept = append(kept, sh)
		}
	}
	s.state.Shares = kept
	return s.saveLocked()
}

// ---- Custom Widgets ----

func toWidgetInfo(w CustomWidget) CustomWidgetInfo {
	var shared []string
	if len(w.SharedWith) > 0 {
		shared = append([]string(nil), w.SharedWith...)
	}
	return CustomWidgetInfo{
		ID:         w.ID,
		Kind:       w.Kind,
		Owner:      w.Owner,
		SharedWith: shared,
		Title:      w.Title,
		URL:        w.URL,
		OpenURL:    w.OpenURL,
		Container:  w.Container,
		City:       w.City,
		Slug:       w.Slug,
		Username:   w.Username,
		HasSecret:  w.Secret != "",
		HeaderName: w.HeaderName,
		Fields:     w.Fields,
		Notes:      w.Notes,
	}
}

func trimRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// IsPersonalWidgetKind reports whether a widget kind belongs to a single user
// (each member keeps their own weather/notes card; it is never shared).
func IsPersonalWidgetKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "weather", "notes":
		return true
	}
	return false
}

// normalizeSharedUsernames lowercases, trims, dedupes and sorts the sharing list.
func normalizeSharedUsernames(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		u := strings.ToLower(strings.TrimSpace(raw))
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

// WidgetVisible reports whether the session user may see the widget.
func WidgetVisible(w CustomWidget, username string, isAdmin bool) bool {
	u := strings.ToLower(strings.TrimSpace(username))
	// Personal widgets belong to exactly one account (weather/notes). A
	// member-owned personal widget is invisible to the administrator too.
	if IsPersonalWidgetKind(w.Kind) {
		if strings.TrimSpace(w.Owner) != "" {
			return u != "" && strings.EqualFold(w.Owner, u)
		}
		// Ownerless personal widgets are the administrator's own.
		return isAdmin
	}
	if isAdmin {
		return true
	}
	if u == "" {
		return false
	}
	if strings.EqualFold(w.Owner, u) {
		return true
	}
	for _, s := range w.SharedWith {
		if strings.EqualFold(s, u) {
			return true
		}
	}
	return false
}

func normalizeWidget(w CustomWidget) (CustomWidget, error) {
	w.ID = strings.ToLower(strings.TrimSpace(w.ID))
	w.Kind = strings.ToLower(strings.TrimSpace(w.Kind))
	w.Owner = strings.TrimSpace(w.Owner)
	w.SharedWith = normalizeSharedUsernames(w.SharedWith)
	w.Title = strings.TrimSpace(w.Title)
	w.URL = strings.TrimRight(strings.TrimSpace(w.URL), "/")
	w.OpenURL = strings.TrimRight(strings.TrimSpace(w.OpenURL), "/")
	w.Container = strings.TrimSpace(w.Container)
	w.City = strings.TrimSpace(w.City)
	w.Slug = strings.TrimSpace(w.Slug)
	w.Username = strings.TrimSpace(w.Username)
	w.HeaderName = strings.TrimSpace(w.HeaderName)
	w.Fields = strings.TrimSpace(w.Fields)
	w.Notes = strings.TrimSpace(w.Notes)

	switch w.Kind {
	case "uptime_kuma", "beszel", "weather", "adguard", "jellyfin", "qbittorrent", "custom_json", "notes":
	default:
		return CustomWidget{}, errors.New("desteklenmeyen widget türü")
	}
	if w.Title == "" {
		return CustomWidget{}, errors.New("widget başlığı zorunlu")
	}
	w.Title = trimRunes(w.Title, 80)

	if w.ID != "" && !customWidgetIDRe.MatchString(w.ID) {
		return CustomWidget{}, errors.New("geçersiz widget kimliği")
	}
	if w.ID == "" {
		w.ID = randomHex(6)
	}

	if w.Kind == "notes" {
		w.URL = ""
		w.OpenURL = ""
		w.Container = ""
		w.City = ""
		w.Slug = ""
		w.Username = ""
		w.Secret = ""
		w.HeaderName = ""
		w.Fields = ""
		w.SharedWith = nil // kişisel widget paylaşılmaz
		w.Notes = trimRunes(w.Notes, maxWidgetNotesRunes)
		return w, nil
	}
	if w.Kind == "weather" {
		if w.City == "" {
			return CustomWidget{}, errors.New("hava durumu için şehir zorunlu")
		}
		w.City = trimRunes(w.City, 80)
		w.URL = ""
		w.OpenURL = ""
		w.Container = ""
		w.Slug = ""
		w.Username = ""
		w.Secret = ""
		w.HeaderName = ""
		w.Fields = ""
		w.SharedWith = nil // kişisel widget paylaşılmaz
		w.Notes = ""
		return w, nil
	}

	w.City = ""
	if w.Container != "" {
		if w.Kind == "custom_json" {
			return CustomWidget{}, errors.New("özel JSON widget'ı konteyner adresini kullanamaz")
		}
		if !widgetContainerRe.MatchString(w.Container) {
			return CustomWidget{}, errors.New("geçersiz konteyner adı")
		}
	}
	if w.URL == "" && w.Container == "" {
		return CustomWidget{}, errors.New("URL veya konteyner adı zorunlu")
	}
	if w.URL != "" {
		if _, err := validWidgetURL(w.URL); err != nil {
			return CustomWidget{}, err
		}
	}
	if w.OpenURL != "" {
		if _, err := validWidgetURL(w.OpenURL); err != nil {
			return CustomWidget{}, errors.New("açılacak adres http:// veya https:// ile başlamalı")
		}
	}

	w.Notes = ""
	if w.Kind == "uptime_kuma" {
		if w.Slug == "" {
			w.Slug = "default"
		}
		if !widgetSlugRe.MatchString(w.Slug) {
			return CustomWidget{}, errors.New("geçersiz status page slug")
		}
	} else {
		w.Slug = ""
	}
	if w.Kind == "custom_json" {
		if strings.ContainsAny(w.HeaderName, "\r\n:") {
			return CustomWidget{}, errors.New("geçersiz header adı")
		}
		w.HeaderName = trimRunes(w.HeaderName, 64)
		w.Fields = trimRunes(w.Fields, 512)
	} else {
		w.HeaderName = ""
		w.Fields = ""
	}
	return w, nil
}

func validWidgetURL(raw string) (string, error) {
	lowURL := strings.ToLower(raw)
	if !strings.HasPrefix(lowURL, "http://") && !strings.HasPrefix(lowURL, "https://") {
		return "", errors.New("URL http:// veya https:// ile başlamalı")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "", errors.New("geçersiz URL")
	}
	return raw, nil
}

func (s *Store) ListWidgets() []CustomWidgetInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CustomWidgetInfo, 0, len(s.state.Widgets))
	for _, w := range s.state.Widgets {
		out = append(out, toWidgetInfo(w))
	}
	return out
}

// ListWidgetsFor returns only the widgets visible to the session user: the
// administrator sees everything, a member sees personal widgets they own plus
// administrator widgets explicitly shared with them.
func (s *Store) ListWidgetsFor(username string, isAdmin bool) []CustomWidgetInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CustomWidgetInfo, 0, len(s.state.Widgets))
	for _, w := range s.state.Widgets {
		if WidgetVisible(w, username, isAdmin) {
			out = append(out, toWidgetInfo(w))
		}
	}
	return out
}

// HasFamilyUser reports whether a non-administrator family account exists.
func (s *Store) HasFamilyUser(username string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memberIndexLocked(strings.ToLower(strings.TrimSpace(username))) >= 0
}

func (s *Store) GetWidgetRaw(id string) (CustomWidget, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return CustomWidget{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.state.Widgets {
		if w.ID == id {
			return w, true
		}
	}
	return CustomWidget{}, false
}

func (s *Store) UpsertWidget(w CustomWidget, keepSecretIfEmpty bool) (CustomWidgetInfo, error) {
	w, err := normalizeWidget(w)
	if err != nil {
		return CustomWidgetInfo{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Widgets {
		if s.state.Widgets[i].ID == w.ID {
			old := s.state.Widgets[i]
			if keepSecretIfEmpty && w.Secret == "" && w.Kind != "notes" {
				w.Secret = old.Secret
			}
			s.state.Widgets[i] = w
			if err := s.saveLocked(); err != nil {
				s.state.Widgets[i] = old
				return CustomWidgetInfo{}, err
			}
			return toWidgetInfo(w), nil
		}
	}
	ownerCount := 0
	for _, existing := range s.state.Widgets {
		if strings.EqualFold(existing.Owner, w.Owner) {
			ownerCount++
		}
	}
	if ownerCount >= maxCustomWidgets {
		return CustomWidgetInfo{}, fmt.Errorf("en fazla %d özel widget eklenebilir", maxCustomWidgets)
	}

	oldWidgets := cloneWidgetsForProfile(s.state.Widgets)
	oldPrefs := s.state.Prefs
	oldMobile := clonePrefsPtr(s.state.MobilePrefs)
	oldUserPrefs := clonePrefsMap(s.state.UserPrefs)
	oldUserMobile := cloneMobilePrefsMap(s.state.UserMobilePrefs)
	restore := func() {
		s.state.Widgets = oldWidgets
		s.state.Prefs = oldPrefs
		s.state.MobilePrefs = oldMobile
		s.state.UserPrefs = oldUserPrefs
		s.state.UserMobilePrefs = oldUserMobile
	}

	s.state.Widgets = append(s.state.Widgets, w)
	// Yeni widget sahip kullanıcının her iki cihaz profilinde de görünür olsun;
	// eski gizleme kaydı varsa temizle.
	key := "cw:" + w.ID
	isAdminOwner := w.Owner == "" || (s.state.Admin != nil && strings.EqualFold(s.state.Admin.Username, w.Owner))
	prefsChanged := false
	if isAdminOwner {
		if next, changed := withoutString(s.state.Prefs.HiddenWidgets, key); changed {
			s.state.Prefs.HiddenWidgets = next
			prefsChanged = true
		}
		if s.state.MobilePrefs != nil {
			if next, changed := withoutString(s.state.MobilePrefs.HiddenWidgets, key); changed {
				cp := *s.state.MobilePrefs
				cp.HiddenWidgets = next
				s.state.MobilePrefs = &cp
				prefsChanged = true
			}
		}
	} else {
		mKey := settingsKey(w.Owner)
		if p, ok := s.state.UserPrefs[mKey]; ok {
			if next, changed := withoutString(p.HiddenWidgets, key); changed {
				p.HiddenWidgets = next
				s.state.UserPrefs[mKey] = p
				prefsChanged = true
			}
		}
		if mp := s.state.UserMobilePrefs[mKey]; mp != nil {
			if next, changed := withoutString(mp.HiddenWidgets, key); changed {
				cp := *mp
				cp.HiddenWidgets = next
				s.state.UserMobilePrefs[mKey] = &cp
				prefsChanged = true
			}
		}
	}
	if err := s.saveLocked(); err != nil {
		restore()
		return CustomWidgetInfo{}, err
	}
	if prefsChanged {
		var werr error
		if isAdminOwner {
			werr = s.writeAdminSettings()
		} else if i := s.memberIndexLocked(w.Owner); i >= 0 {
			werr = s.writeMemberSettings(s.state.Users[i].Username)
		}
		if werr != nil {
			restore()
			_ = s.saveLocked()
			return CustomWidgetInfo{}, werr
		}
	}
	return toWidgetInfo(w), nil
}

func withoutString(list []string, target string) ([]string, bool) {
	found := false
	for _, s := range list {
		if s == target {
			found = true
			break
		}
	}
	if !found {
		return list, false
	}
	out := make([]string, 0, len(list)-1)
	for _, s := range list {
		if s != target {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, true
	}
	return out, true
}

func (s *Store) DeleteWidget(id string) error {
	id = strings.ToLower(strings.TrimSpace(id))
	s.mu.Lock()
	defer s.mu.Unlock()
	oldWidgets := cloneWidgetsForProfile(s.state.Widgets)
	oldPrefs := s.state.Prefs
	oldMobile := clonePrefsPtr(s.state.MobilePrefs)
	oldUserPrefs := clonePrefsMap(s.state.UserPrefs)
	oldUserMobile := cloneMobilePrefsMap(s.state.UserMobilePrefs)
	restore := func() {
		s.state.Widgets = oldWidgets
		s.state.Prefs = oldPrefs
		s.state.MobilePrefs = oldMobile
		s.state.UserPrefs = oldUserPrefs
		s.state.UserMobilePrefs = oldUserMobile
	}

	kept := make([]CustomWidget, 0, len(s.state.Widgets))
	for _, w := range s.state.Widgets {
		if w.ID != id {
			kept = append(kept, w)
		}
	}
	s.state.Widgets = kept
	key := "cw:" + id
	adminChanged := false
	if next, changed := withoutString(s.state.Prefs.HiddenWidgets, key); changed {
		s.state.Prefs.HiddenWidgets = next
		adminChanged = true
	}
	if s.state.MobilePrefs != nil {
		if next, changed := withoutString(s.state.MobilePrefs.HiddenWidgets, key); changed {
			cp := *s.state.MobilePrefs
			cp.HiddenWidgets = next
			s.state.MobilePrefs = &cp
			adminChanged = true
		}
	}
	changedMemberKeys := map[string]bool{}
	for mKey, p := range s.state.UserPrefs {
		if next, changed := withoutString(p.HiddenWidgets, key); changed {
			p.HiddenWidgets = next
			s.state.UserPrefs[mKey] = p
			changedMemberKeys[mKey] = true
		}
	}
	for mKey, mp := range s.state.UserMobilePrefs {
		if mp == nil {
			continue
		}
		if next, changed := withoutString(mp.HiddenWidgets, key); changed {
			cp := *mp
			cp.HiddenWidgets = next
			s.state.UserMobilePrefs[mKey] = &cp
			changedMemberKeys[mKey] = true
		}
	}
	if err := s.saveLocked(); err != nil {
		restore()
		return err
	}
	if adminChanged {
		if err := s.writeAdminSettings(); err != nil {
			restore()
			_ = s.saveLocked()
			return err
		}
	}
	if len(changedMemberKeys) > 0 {
		for _, u := range s.state.Users {
			if changedMemberKeys[settingsKey(u.Username)] {
				if err := s.writeMemberSettings(u.Username); err != nil {
					restore()
					_ = s.saveLocked()
					if adminChanged {
						_ = s.writeAdminSettings()
					}
					return err
				}
			}
		}
	}
	return nil
}
