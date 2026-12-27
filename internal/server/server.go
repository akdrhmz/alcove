package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/akdrhmz/alcove/internal/catalog"
	"github.com/akdrhmz/alcove/internal/cloud"
	"github.com/akdrhmz/alcove/internal/config"
	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/store"
	"github.com/akdrhmz/alcove/internal/system"
	"github.com/akdrhmz/alcove/internal/terminal"
	"github.com/akdrhmz/alcove/internal/updater"
)

const (
	sessionCookieName = "alcove_session"
	loginMaxFailures  = 10
	loginWindow       = 5 * time.Minute
	sysUnlockDuration = 10 * time.Minute
)

type Server struct {
	cfg               config.Config
	store             *store.Store
	setupTokenMu      sync.Mutex
	setupToken        string
	docker            *docker.Client
	compose           *docker.ComposeManager
	sys               *system.Collector
	files             *files.Manager
	trash             *files.Manager
	cloud             *cloud.Manager
	term              *terminal.Runner
	community         *catalog.CommunityClient
	webFS             fs.FS
	mux               *http.ServeMux
	limiter           *loginLimiter
	profileLimit      *loginLimiter
	shareLimit        *loginLimiter
	confirmLimit      *loginLimiter
	forwardLimit      *loginLimiter
	forwardAuthMu     sync.Mutex
	forwardAuthMap    map[string]forwardAuthEntry
	ssoMu             sync.Mutex
	ssoTokens         map[string]ssoTokenEntry
	jobs              *JobManager
	widgetCache       *widgetCache
	updateMu          sync.Mutex
	updateCache       *updateCheckResult
	updateAt          time.Time
	updateURL         string
	scanMu            sync.Mutex
	scanCfg           updateScanConfig
	scanLastAt        time.Time
	scanNextAt        time.Time
	scanWake          chan struct{}
	engineMu          sync.Mutex
	engineCache       docker.EngineInfo
	engineCacheAt     time.Time
	engineCacheOK     bool
	pkgUpdateMu       sync.Mutex
	pkgUpdateCache    *system.UpdateStatus
	pkgUpdateAt       time.Time
	imgUpdCheckMu     sync.Mutex
	imgUpdMu          sync.Mutex
	imgUpdCache       *updater.Result
	imgUpdAt          time.Time
	imgUpdGen         uint64
	sysUnlockMu       sync.Mutex
	sysUnlocks        map[string]time.Time
	uploadMu          sync.Mutex
	cloudShareMu      sync.Mutex
	cloudShareCache   map[string]*cloudShareCacheEntry
	npmMu             sync.Mutex
	proxySyncMu       sync.Mutex
	proxyGen          uint64
	npmCfg            npmConfig
	npmConfigured     bool
	npmMappings       []npmMapping
	npmExternals      []npmExternal
	npmHostCount      int
	npmLastSync       time.Time
	npmLastAttempt    time.Time
	npmSyncing        bool
	npmLastErr        string
	proxyPref         string
	proxyDetected     []proxyDetection
	proxyEffective    string
	proxySource       string
	trustedProxies    trustedProxySet
	resticRestoreFn   func(context.Context, string, string, string, string, string) (string, error)
	gitMu             sync.Mutex
	backupSourcesMu   sync.Mutex
	restoreLogMu      sync.Mutex
	maintOvMu         sync.Mutex
	maintOv           *maintenanceOverviewSnapshot
	maintOvAt         time.Time
	maintOvRefreshing bool
	sysUpgradeMu      sync.Mutex
	sysUpgrading      bool
	secMu             sync.Mutex
	secLoaded         bool
	secReport         *securityCenterReport
	secScanning       bool
	secScanStage      string
	secScanProgress   int
	secScanDetail     string
	secScanErr        string
}

func New(cfg config.Config, st *store.Store, dc *docker.Client, cm *docker.ComposeManager, sc *system.Collector, fm *files.Manager, tr *terminal.Runner, webFS fs.FS) *Server {
	s := &Server{
		cfg:            cfg,
		store:          st,
		docker:         dc,
		compose:        cm,
		sys:            sc,
		files:          fm,
		cloud:          cloud.NewManager(cfg.DataDir),
		term:           tr,
		community:      catalog.NewCommunityClient(),
		webFS:          webFS,
		mux:            http.NewServeMux(),
		limiter:        newLoginLimiter(),
		profileLimit:   newLoginLimiter(),
		shareLimit:     newLoginLimiter(),
		confirmLimit:   newLoginLimiter(),
		forwardLimit:   newLoginLimiter(),
		forwardAuthMap: make(map[string]forwardAuthEntry),
		jobs:           NewJobManager(),
		widgetCache:    newWidgetCache(),
		sysUnlocks:     make(map[string]time.Time),
		trustedProxies: parseTrustedProxySet(cfg.TrustedProxies),
		scanWake:       make(chan struct{}, 1),
		setupToken:     newSetupToken(),
	}
	if trash, err := files.NewManager(filepath.Join(cfg.DataDir, "trash")); err == nil {
		s.trash = trash
	}
	if tr != nil {
		tr.SetSSHResolver(func(id string) (string, int, string, bool) {
			h, ok := st.GetSSHHost(id)
			if !ok {
				return "", 0, "", false
			}
			return h.Host, h.Port, h.Username, true
		})
		// Strict host-key checking for outbound SSH: keys must be present in
		// the pinned known_hosts file (unknown hosts are refused, not trusted).
		tr.SetSSHKnownHosts(filepath.Join(cfg.DataDir, "ssh_known_hosts"))
	}
	s.loadNPMConfig()
	s.loadProxyPref()
	s.loadUpdateScanConfig()
	s.routes()
	if s.cfg.BackrestURL != "" && !s.cfg.DemoMode {
		go s.warmMaintenanceOverview()
	}
	return s
}

func (s *Server) Handler() http.Handler {
	return s.securityHeaders(s.mux)
}

func abortStream(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	log.Printf("alcove: yanıt akışı kesildi: %v", err)
	panic(http.ErrAbortHandler)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data: blob: https:; frame-src 'self' http: https:; connect-src 'self' ws: wss:")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)

	// Public auth routes
	s.mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("GET /api/auth/profile", s.auth(false, s.handleGetProfile))
	s.mux.HandleFunc("PUT /api/auth/profile", s.auth(true, s.handleUpdateProfile))
	s.mux.HandleFunc("POST /api/auth/setup", s.withOriginCheck(s.handleAuthSetup))
	s.mux.HandleFunc("POST /api/auth/login", s.withOriginCheck(s.handleAuthLogin))
	if s.cfg.ForwardAuth {
		s.mux.HandleFunc("GET /api/auth/forward-auth", s.handleForwardAuth)
	}
	s.mux.HandleFunc("POST /api/auth/recover", s.withOriginCheck(s.handleAuthRecover))

	// Authenticated routes
	s.mux.HandleFunc("POST /api/auth/lock", s.auth(true, s.handleAuthLock))
	s.mux.HandleFunc("POST /api/auth/logout", s.auth(true, s.handleAuthLogout))
	s.mux.HandleFunc("POST /api/auth/logout-all", s.auth(true, s.handleAuthLogoutAll))
	s.mux.HandleFunc("POST /api/auth/password", s.auth(true, s.handleChangePassword))
	s.mux.HandleFunc("POST /api/auth/first-password", s.auth(true, s.handleFirstPassword))
	s.mux.HandleFunc("POST /api/auth/recovery-codes", s.auth(true, s.handleRegenerateRecoveryCodes))

	// User management (administrator only)
	s.mux.HandleFunc("GET /api/users", s.admin(false, s.handleListUsers))
	s.mux.HandleFunc("POST /api/users", s.admin(true, s.handleCreateUser))
	s.mux.HandleFunc("PATCH /api/users/{username}", s.admin(true, s.handleUpdateUser))
	s.mux.HandleFunc("POST /api/users/{username}/suspend", s.admin(true, s.handleSuspendUser))
	s.mux.HandleFunc("POST /api/users/{username}/password", s.admin(true, s.handleResetUserPassword))
	s.mux.HandleFunc("POST /api/users/{username}/sessions/revoke", s.admin(true, s.handleRevokeUserSessions))
	s.mux.HandleFunc("DELETE /api/users/{username}", s.admin(true, s.handleDeleteUser))
	s.mux.HandleFunc("GET /api/users/disks", s.admin(false, s.handleUserDisks))
	s.mux.HandleFunc("POST /api/users/disks/mount", s.admin(true, s.handleUserDiskMount))

	s.mux.HandleFunc("GET /api/prefs", s.auth(false, s.handleGetPrefs))
	s.mux.HandleFunc("PUT /api/prefs", s.auth(true, s.handleSavePrefs))

	s.mux.HandleFunc("GET /api/bookmarks", s.admin(false, s.handleListBookmarks))
	s.mux.HandleFunc("POST /api/bookmarks", s.admin(true, s.handleUpsertBookmark))
	s.mux.HandleFunc("DELETE /api/bookmarks/{id}", s.admin(true, s.handleDeleteBookmark))

	s.mux.HandleFunc("GET /api/widgets", s.auth(false, s.handleListWidgets))
	s.mux.HandleFunc("POST /api/widgets", s.auth(true, s.handleUpsertWidget))
	s.mux.HandleFunc("DELETE /api/widgets/{id}", s.auth(true, s.handleDeleteWidget))
	s.mux.HandleFunc("GET /api/widgets/{id}/data", s.auth(false, s.handleWidgetData))
	s.mux.HandleFunc("GET /api/widgets/weather/places", s.auth(false, s.handleWeatherPlaces))

	s.mux.HandleFunc("GET /api/desktops", s.admin(false, s.handleListDesktops))
	s.mux.HandleFunc("POST /api/desktops", s.admin(true, s.handleUpsertDesktop))
	s.mux.HandleFunc("DELETE /api/desktops/{id}", s.admin(true, s.handleDeleteDesktop))
	s.mux.HandleFunc("GET /api/vnc/ws", s.withWebSocketOriginCheck(s.admin(false, s.handleVNCWS)))

	s.mux.HandleFunc("GET /api/ssh", s.admin(false, s.handleListSSHHosts))
	s.mux.HandleFunc("POST /api/ssh", s.admin(true, s.handleUpsertSSHHost))
	s.mux.HandleFunc("DELETE /api/ssh/{id}", s.admin(true, s.handleDeleteSSHHost))

	s.mux.HandleFunc("GET /api/terminal/status", s.admin(false, s.handleTerminalStatus))
	s.mux.HandleFunc("POST /api/terminal/exec", s.admin(true, s.handleTerminalExec))
	s.mux.HandleFunc("GET /api/terminal/ws", s.withWebSocketOriginCheck(s.admin(false, s.handleTerminalWS)))

	s.mux.HandleFunc("GET /api/system", s.auth(false, s.handleSystem))
	s.mux.HandleFunc("GET /api/system/update-check", s.admin(false, s.handleUpdateCheck))
	s.mux.HandleFunc("POST /api/system/alcove-update/permissions", s.admin(true, s.handleAlcoveUpdatePermissions))
	s.mux.HandleFunc("POST /api/system/alcove-update", s.admin(true, s.handleAlcoveUpdate))
	s.mux.HandleFunc("GET /api/system/updates", s.admin(false, s.handleServerUpdates))
	s.mux.HandleFunc("POST /api/system/upgrade", s.admin(true, s.handleSystemUpgrade))
	s.mux.HandleFunc("POST /api/system/reboot", s.admin(true, s.handleSystemReboot))
	s.mux.HandleFunc("GET /api/updates/images", s.admin(false, s.handleImageUpdates))
	s.mux.HandleFunc("GET /api/updates/scan-settings", s.admin(false, s.handleUpdateScanSettings))
	s.mux.HandleFunc("POST /api/updates/scan-settings", s.admin(true, s.handleSaveUpdateScanSettings))
	s.mux.HandleFunc("GET /api/maintenance/overview", s.admin(false, s.handleMaintenanceOverview))
	s.mux.HandleFunc("GET /api/maintenance/backup", s.admin(false, s.handleMaintenanceBackup))
	s.mux.HandleFunc("POST /api/maintenance/restore", s.admin(true, s.handleMaintenanceRestore))
	s.mux.HandleFunc("GET /api/maintenance/updates", s.admin(false, s.handleMaintenanceUpdates))
	s.mux.HandleFunc("GET /api/maintenance/security", s.admin(false, s.handleMaintenanceSecurity))
	s.mux.HandleFunc("GET /api/security/report", s.admin(false, s.handleSecurityReport))
	s.mux.HandleFunc("POST /api/security/scan", s.admin(true, s.handleSecurityScan))
	s.mux.HandleFunc("GET /api/maintenance/sources", s.admin(false, s.handleListBackupSources))
	s.mux.HandleFunc("POST /api/maintenance/sources", s.admin(true, s.handleSaveBackupSource))
	s.mux.HandleFunc("DELETE /api/maintenance/sources/{id}", s.admin(true, s.handleDeleteBackupSource))
	s.mux.HandleFunc("POST /api/maintenance/sources/test", s.admin(true, s.handleTestBackupSource))
	s.mux.HandleFunc("GET /api/stacks/{name}/git", s.admin(false, s.handleStackGitGet))
	s.mux.HandleFunc("PUT /api/stacks/{name}/git", s.admin(true, s.handleStackGitPut))
	s.mux.HandleFunc("DELETE /api/stacks/{name}/git", s.admin(true, s.handleStackGitDelete))
	s.mux.HandleFunc("POST /api/stacks/{name}/git/apply", s.admin(true, s.handleStackGitApply))
	s.mux.HandleFunc("POST /api/stacks/{name}/git/rollback", s.admin(true, s.handleStackGitRollback))

	s.mux.HandleFunc("GET /api/containers", s.auth(false, s.handleContainers))
	s.mux.HandleFunc("GET /api/integrations/npm", s.admin(false, s.handleNPMStatus))
	s.mux.HandleFunc("PUT /api/integrations/npm", s.admin(true, s.handleNPMSave))
	s.mux.HandleFunc("DELETE /api/integrations/npm", s.admin(true, s.handleNPMDelete))
	s.mux.HandleFunc("POST /api/integrations/npm/sync", s.admin(true, s.handleNPMSync))
	s.mux.HandleFunc("GET /api/integrations/proxy", s.admin(false, s.handleProxyStatus))
	s.mux.HandleFunc("PUT /api/integrations/proxy/preference", s.admin(true, s.handleProxySave))
	s.mux.HandleFunc("POST /api/integrations/proxy/sync", s.admin(true, s.handleProxySync))
	s.mux.HandleFunc("POST /api/containers/{id}/{action}", s.admin(true, s.handleContainerAction))
	s.mux.HandleFunc("GET /api/containers/{id}/inspect", s.auth(false, s.handleContainerInspect))
	s.mux.HandleFunc("GET /api/containers/{id}/logs", s.auth(false, s.handleContainerLogs))
	s.mux.HandleFunc("GET /api/containers/{id}/stats", s.auth(false, s.handleContainerStats))

	s.mux.HandleFunc("GET /api/stacks", s.auth(false, s.handleListStacks))
	s.mux.HandleFunc("GET /api/stacks/{name}", s.admin(false, s.handleReadStack))
	s.mux.HandleFunc("GET /api/stacks/{name}/verify", s.admin(false, s.handleStackVerify))
	s.mux.HandleFunc("PUT /api/stacks/{name}", s.admin(true, s.handleSaveStack))
	s.mux.HandleFunc("DELETE /api/stacks/{name}", s.admin(true, s.handleDeleteStack))
	s.mux.HandleFunc("POST /api/stacks/{name}/{action}", s.admin(true, s.handleStackAction))

	s.mux.HandleFunc("GET /api/catalog", s.auth(false, s.handleCatalog))
	s.mux.HandleFunc("POST /api/catalog/links", s.admin(true, s.handleProjectLink))
	s.mux.HandleFunc("DELETE /api/catalog/links", s.admin(true, s.handleProjectLink))
	s.mux.HandleFunc("POST /api/catalog/{id}/install", s.admin(true, s.handleCatalogInstall))
	s.mux.HandleFunc("GET /api/catalog/community", s.auth(false, s.handleCommunityList))
	s.mux.HandleFunc("GET /api/catalog/community/{source}/{id}", s.auth(false, s.handleCommunityDetail))
	s.mux.HandleFunc("GET /api/catalog/community/{source}/{id}/version", s.auth(false, s.handleCommunityVersion))
	s.mux.HandleFunc("GET /api/catalog/custom", s.auth(false, s.handleCustomCatalog))
	s.mux.HandleFunc("GET /api/catalog/custom/detail", s.auth(false, s.handleCustomDetail))
	s.mux.HandleFunc("POST /api/catalog/import-url", s.admin(true, s.handleImportComposeURL))

	s.mux.HandleFunc("GET /api/files", s.auth(false, s.handleFilesList))
	s.mux.HandleFunc("GET /api/files/places", s.auth(false, s.handleFilesPlaces))
	s.mux.HandleFunc("GET /api/files/find", s.auth(false, s.handleFilesFind))
	s.mux.HandleFunc("GET /api/files/download", s.auth(false, s.handleFilesDownload))
	s.mux.HandleFunc("GET /api/files/preview", s.auth(false, s.handleFilesPreview))
	s.mux.HandleFunc("GET /api/files/doc-preview", s.auth(false, s.handleFilesDocPreview))
	s.mux.HandleFunc("GET /api/files/sheet-preview", s.auth(false, s.handleFilesSheetPreview))
	s.mux.HandleFunc("PUT /api/files/content", s.auth(true, s.handleFilesWriteText))
	s.mux.HandleFunc("POST /api/files/mkdir", s.auth(true, s.handleFilesMkdir))
	s.mux.HandleFunc("POST /api/files/rename", s.auth(true, s.handleFilesRename))
	s.mux.HandleFunc("POST /api/files/copy", s.auth(true, s.handleFilesCopy))
	s.mux.HandleFunc("POST /api/files/move", s.auth(true, s.handleFilesMove))
	s.mux.HandleFunc("POST /api/files/extract", s.auth(true, s.handleFilesExtract))
	s.mux.HandleFunc("POST /api/files/upload/init", s.auth(true, s.handleFilesUploadInit))
	s.mux.HandleFunc("PUT /api/files/upload/chunk", s.auth(true, s.handleFilesUploadChunk))
	s.mux.HandleFunc("GET /api/files/upload/status", s.auth(false, s.handleFilesUploadStatus))
	s.mux.HandleFunc("POST /api/files/upload/complete", s.auth(true, s.handleFilesUploadComplete))
	s.mux.HandleFunc("DELETE /api/files/upload", s.auth(true, s.handleFilesUploadAbort))
	s.mux.HandleFunc("POST /api/files/zip-download", s.auth(true, s.handleFilesZipDownload))
	s.mux.HandleFunc("POST /api/files/zip-create", s.auth(true, s.handleFilesZipCreate))
	s.mux.HandleFunc("POST /api/files/sys-unlock", s.admin(true, s.handleFilesSysUnlock))
	s.mux.HandleFunc("POST /api/files/sys-lock", s.admin(true, s.handleFilesSysLock))
	s.mux.HandleFunc("GET /api/files/trash", s.auth(false, s.handleFilesTrashList))
	s.mux.HandleFunc("POST /api/files/trash/restore", s.auth(true, s.handleFilesTrashRestore))
	s.mux.HandleFunc("DELETE /api/files/trash", s.auth(true, s.handleFilesTrashDelete))
	s.mux.HandleFunc("DELETE /api/files", s.auth(true, s.handleFilesDelete))

	s.mux.HandleFunc("GET /api/cloud/status", s.admin(false, s.handleCloudStatus))
	s.mux.HandleFunc("POST /api/cloud/install-rclone", s.admin(true, s.handleCloudInstallRclone))
	s.mux.HandleFunc("POST /api/cloud/oauth/start", s.admin(true, s.handleCloudOAuthStart))
	s.mux.HandleFunc("POST /api/cloud/oauth/complete", s.admin(true, s.handleCloudOAuthComplete))
	s.mux.HandleFunc("DELETE /api/cloud/oauth/{id}", s.admin(true, s.handleCloudOAuthCancel))
	s.mux.HandleFunc("GET /api/cloud/remotes", s.admin(false, s.handleCloudListRemotes))
	s.mux.HandleFunc("POST /api/cloud/remotes", s.admin(true, s.handleCloudAddRemote))
	s.mux.HandleFunc("GET /api/cloud/remotes/{name}", s.admin(false, s.handleCloudGetRemote))
	s.mux.HandleFunc("PUT /api/cloud/remotes/{name}", s.admin(true, s.handleCloudUpdateRemote))
	s.mux.HandleFunc("DELETE /api/cloud/remotes/{name}", s.admin(true, s.handleCloudDeleteRemote))
	s.mux.HandleFunc("GET /api/cloud/list", s.admin(false, s.handleCloudList))
	s.mux.HandleFunc("GET /api/cloud/download", s.admin(false, s.handleCloudDownload))
	s.mux.HandleFunc("POST /api/cloud/upload/init", s.admin(true, s.handleCloudUploadInit))
	s.mux.HandleFunc("PUT /api/cloud/upload/chunk", s.admin(true, s.handleCloudUploadChunk))
	s.mux.HandleFunc("GET /api/cloud/upload/status", s.admin(false, s.handleCloudUploadStatus))
	s.mux.HandleFunc("POST /api/cloud/upload/complete", s.admin(true, s.handleCloudUploadComplete))
	s.mux.HandleFunc("DELETE /api/cloud/upload", s.admin(true, s.handleCloudUploadAbort))
	s.mux.HandleFunc("POST /api/cloud/mkdir", s.admin(true, s.handleCloudMkdir))
	s.mux.HandleFunc("DELETE /api/cloud/item", s.admin(true, s.handleCloudDeleteItem))
	s.mux.HandleFunc("POST /api/cloud/transfer", s.admin(true, s.handleCloudTransfer))

	s.mux.HandleFunc("GET /api/shares", s.auth(false, s.handleListShares))
	s.mux.HandleFunc("POST /api/shares", s.auth(true, s.handleCreateShare))
	s.mux.HandleFunc("DELETE /api/shares/{token}", s.auth(true, s.handleDeleteShare))

	// Public direct file share endpoints (no session required; IP rate-limited on POST)
	s.mux.HandleFunc("GET /s/{token}", s.handlePublicShareGet)
	s.mux.HandleFunc("GET /s/bg", s.handlePublicShareWallpaper)
	s.mux.HandleFunc("GET /s/{token}/bg", s.handlePublicShareBG)
	s.mux.HandleFunc("POST /s/{token}", s.handlePublicSharePost)

	s.mux.HandleFunc("GET /api/wallpaper", s.auth(false, s.handleGetWallpaper))
	s.mux.HandleFunc("POST /api/wallpaper", s.admin(true, s.handleUploadWallpaper))
	s.mux.HandleFunc("GET /api/backup/export", s.admin(false, s.handleBackupExport))
	s.mux.HandleFunc("POST /api/backup/import", s.admin(true, s.handleBackupImport))

	s.mux.HandleFunc("GET /api/images", s.admin(false, s.handleImages))
	s.mux.HandleFunc("DELETE /api/images/{id}", s.admin(true, s.handleRemoveImage))
	s.mux.HandleFunc("POST /api/images/prune", s.admin(true, s.handlePruneImages))

	s.mux.HandleFunc("GET /api/volumes", s.admin(false, s.handleVolumes))
	s.mux.HandleFunc("DELETE /api/volumes/{name}", s.admin(true, s.handleRemoveVolume))
	s.mux.HandleFunc("POST /api/volumes/prune", s.admin(true, s.handlePruneVolumes))
	s.mux.HandleFunc("GET /api/networks", s.admin(false, s.handleNetworks))

	s.mux.HandleFunc("GET /api/jobs", s.admin(false, s.handleListJobs))
	s.mux.HandleFunc("DELETE /api/jobs", s.admin(true, s.handleClearJobs))

	// Embedded SPA static files
	s.mux.HandleFunc("/", s.handleSPA)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("istek gövdesi boş")
		}
		return errors.New("geçersiz JSON verisi")
	}
	return nil
}

// ---- Handlers ----

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": config.Version,
		"demo":    s.cfg.DemoMode,
	})
}

func (s *Server) handleGetPrefs(w http.ResponseWriter, r *http.Request, sess store.Session) {
	writeJSON(w, http.StatusOK, s.store.GetPrefsForUser(explicitPrefsProfile(r), sess.Username))
}

func (s *Server) handleSavePrefs(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var p store.Preferences
	if err := decodeJSON(w, r, &p, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.SavePrefsForUser(explicitPrefsProfile(r), sess.Username, p)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleListBookmarks(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, map[string]any{"items": s.store.ListBookmarks()})
}

func (s *Server) handleUpsertBookmark(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var b store.Bookmark
	if err := decodeJSON(w, r, &b, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.UpsertBookmark(b)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteBookmark(w http.ResponseWriter, r *http.Request, _ store.Session) {
	id := r.PathValue("id")
	if err := s.store.DeleteBookmark(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if !s.isAdminSession(sess) {
		snap := s.sys.Snapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"host": map[string]any{
				"hostname":   "Alcove",
				"os":         snap.OS,
				"uptime_sec": snap.UptimeSec,
			},
			"engine":  map[string]any{"available": false},
			"version": config.Version,
			"demo":    s.cfg.DemoMode,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"host":    s.sys.Snapshot(),
		"engine":  s.cachedEngineInfo(r),
		"version": config.Version,
		"demo":    s.cfg.DemoMode,
	})
}

// Engine info is shown beside host telemetry; keep it on the same short shared
// window so two open dashboards do not report different container totals.
func (s *Server) cachedEngineInfo(r *http.Request) docker.EngineInfo {
	s.engineMu.Lock()
	if s.engineCacheOK && time.Since(s.engineCacheAt) < 5*time.Second {
		info := s.engineCache
		s.engineMu.Unlock()
		return info
	}
	s.engineMu.Unlock()
	info := s.docker.Info(r.Context())
	if info.Available && s.compose != nil {
		info.ComposeAvailable, info.ComposeVersion = s.compose.ComposeStatus(r.Context())
	}
	if r.Context().Err() == nil {
		s.engineMu.Lock()
		s.engineCache = info
		s.engineCacheAt = time.Now()
		s.engineCacheOK = true
		s.engineMu.Unlock()
	}
	return info
}

const (
	defaultUpdateAPIURL = "https://api.github.com/repos/akdrhmz/alcove/releases/latest"
	updateCacheTTL      = 10 * time.Minute
)

type updateCheckResult struct {
	Current            string `json:"current"`
	Latest             string `json:"latest"`
	UpdateAvailable    bool   `json:"update_available"`
	PanelUpdate        bool   `json:"panel_update,omitempty"`
	PanelUpdateBlock   string `json:"panel_update_block,omitempty"`
	PanelUpdateDetail  string `json:"panel_update_detail,omitempty"`
	PanelUpdateFixable bool   `json:"panel_update_fixable,omitempty"`
	ReleaseURL         string `json:"release_url,omitempty"`
	Error              string `json:"error,omitempty"`
	CheckedAt          string `json:"checked_at,omitempty"`
}

func parseSemver(raw string) (nums []int, pre string, ok bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}
	if s == "" {
		return nil, "", false
	}
	parts := strings.Split(s, ".")
	nums = make([]int, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			return nil, "", false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, "", false
		}
		nums = append(nums, n)
	}
	return nums, pre, true
}

func isNewerVersion(latest, current string) bool {
	lNums, lPre, lOK := parseSemver(latest)
	cNums, cPre, cOK := parseSemver(current)
	if !lOK || !cOK {
		return false
	}
	maxLen := len(lNums)
	if len(cNums) > maxLen {
		maxLen = len(cNums)
	}
	for i := range maxLen {
		lv, cv := 0, 0
		if i < len(lNums) {
			lv = lNums[i]
		}
		if i < len(cNums) {
			cv = cNums[i]
		}
		if lv != cv {
			return lv > cv
		}
	}
	// Stable release is newer than a prerelease of the same version.
	return lPre == "" && cPre != ""
}

const serverUpdatesCacheTTL = 30 * time.Minute

const imageUpdatesCacheTTL = 6 * time.Hour

func (s *Server) handleImageUpdates(w http.ResponseWriter, r *http.Request, _ store.Session) {
	res := s.refreshImageUpdates(r.Context(), r.URL.Query().Get("refresh") == "1")
	writeJSON(w, http.StatusOK, res)
}

// invalidateImageUpdates drops the cached image check so the next status read
// rescans after a stack update or a newly installed image.
func (s *Server) invalidateImageUpdates() {
	s.imgUpdMu.Lock()
	s.imgUpdCache = nil
	s.imgUpdAt = time.Time{}
	s.imgUpdGen++
	s.imgUpdMu.Unlock()
}

func (s *Server) refreshImageUpdates(ctx context.Context, force bool) updater.Result {
	s.imgUpdMu.Lock()
	if !force && s.imgUpdCache != nil {
		ttl := imageUpdatesCacheTTL
		if s.imgUpdCache.Error != "" {
			ttl = 5 * time.Minute
		}
		if time.Since(s.imgUpdAt) < ttl {
			res := *s.imgUpdCache
			s.imgUpdMu.Unlock()
			return res
		}
	}
	s.imgUpdMu.Unlock()

	s.imgUpdCheckMu.Lock()
	defer s.imgUpdCheckMu.Unlock()

	s.imgUpdMu.Lock()
	if !force && s.imgUpdCache != nil {
		ttl := imageUpdatesCacheTTL
		if s.imgUpdCache.Error != "" {
			ttl = 5 * time.Minute
		}
		if time.Since(s.imgUpdAt) < ttl {
			res := *s.imgUpdCache
			s.imgUpdMu.Unlock()
			return res
		}
	}
	s.imgUpdMu.Unlock()

	s.imgUpdMu.Lock()
	gen := s.imgUpdGen
	s.imgUpdMu.Unlock()
	res := s.scanImages(ctx)
	s.imgUpdMu.Lock()
	if s.imgUpdGen == gen {
		s.imgUpdCache = &res
		s.imgUpdAt = time.Now()
	}
	s.imgUpdMu.Unlock()
	return res
}

func (s *Server) scanImages(ctx context.Context) updater.Result {
	now := time.Now().UTC().Format(time.RFC3339)
	containers, err := s.docker.Containers(ctx)
	if err != nil {
		return updater.Result{CheckedAt: now, Items: []updater.ImageCheck{}, Error: "konteyner listesi okunamadı: " + err.Error()}
	}
	seen := map[string]bool{}
	refs := make([]string, 0)
	for _, c := range containers {
		ref := strings.TrimSpace(c.Image)
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	targets := make([]updater.Target, 0, len(refs))
	for _, ref := range refs {
		t := updater.Target{Image: ref}
		digests, err := s.docker.ImageDigests(ctx, ref)
		if err != nil {
			t.LocalError = err.Error()
		} else {
			t.LocalDigests = digests
		}
		targets = append(targets, t)
	}
	return updater.CheckAll(ctx, targets)
}

func (s *Server) handleServerUpdates(w http.ResponseWriter, r *http.Request, _ store.Session) {
	refresh := r.URL.Query().Get("refresh") == "1"
	s.pkgUpdateMu.Lock()
	if !refresh && s.pkgUpdateCache != nil && time.Since(s.pkgUpdateAt) < serverUpdatesCacheTTL {
		cached := *s.pkgUpdateCache
		s.pkgUpdateMu.Unlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}
	s.pkgUpdateMu.Unlock()

	res := system.CheckUpdates(r.Context())
	if r.Context().Err() == nil && res.Error == "" {
		s.pkgUpdateMu.Lock()
		s.pkgUpdateCache = &res
		s.pkgUpdateAt = time.Now()
		s.pkgUpdateMu.Unlock()
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, s.refreshUpdateCheck(r.Context(), r.URL.Query().Get("refresh") == "1"))
}

// refreshUpdateCheck fetches the latest GitHub release tag unless a cached
// result is fresh enough. Successful results are cached; errors are returned
// without caching, matching the historical HTTP handler behaviour.
func (s *Server) refreshUpdateCheck(ctx context.Context, force bool) updateCheckResult {
	s.updateMu.Lock()
	if !force && s.updateCache != nil && time.Since(s.updateAt) < updateCacheTTL {
		cached := *s.updateCache
		s.updateMu.Unlock()
		return cached
	}
	apiURL := s.updateURL
	s.updateMu.Unlock()

	if apiURL == "" {
		apiURL = defaultUpdateAPIURL
	}
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return updateCheckResult{Current: config.Version, Error: "güncelleme isteği oluşturulamadı"}
	}
	req.Header.Set("User-Agent", "Alcove/"+config.Version)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return updateCheckResult{Current: config.Version, Error: "güncelleme sunucusuna ulaşılamadı"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return updateCheckResult{Current: config.Version, Error: "sürüm bilgisi alınamadı (HTTP " + strconv.Itoa(resp.StatusCode) + ")"}
	}
	var gh struct {
		TagName    string `json:"tag_name"`
		HTMLURL    string `json:"html_url"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&gh); err != nil {
		return updateCheckResult{Current: config.Version, Error: "sürüm yanıtı ayrıştırılamadı"}
	}
	latest := strings.TrimSpace(gh.TagName)
	latest = strings.TrimPrefix(latest, "v")
	latest = strings.TrimPrefix(latest, "V")
	if latest == "" {
		return updateCheckResult{Current: config.Version, Error: "yayınlanmış sürüm etiketi bulunamadı"}
	}
	releaseURL := strings.TrimSpace(gh.HTMLURL)
	if releaseURL != "" && !strings.HasPrefix(releaseURL, "https://") {
		releaseURL = ""
	}
	marked := !gh.Draft && !gh.Prerelease && gh.TagName == "v"+latest && panelReleaseMarked(gh.Body)
	pst := s.panelUpdateState(latest)
	res := updateCheckResult{
		Current:         config.Version,
		Latest:          latest,
		UpdateAvailable: isNewerVersion(latest, config.Version),
		PanelUpdate:     marked && pst.OK,
		ReleaseURL:      releaseURL,
		CheckedAt:       time.Now().UTC().Format(time.RFC3339),
	}
	if !marked {
		res.PanelUpdateBlock = "release"
	} else if !pst.OK {
		res.PanelUpdateBlock = pst.Block
		res.PanelUpdateDetail = pst.Detail
		res.PanelUpdateFixable = pst.Fixable
	}
	s.updateMu.Lock()
	s.updateCache = &res
	s.updateAt = time.Now()
	s.updateMu.Unlock()
	return res
}

func (s *Server) handleListJobs(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, map[string]any{"items": s.jobs.List()})
}

func (s *Server) handleClearJobs(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	s.jobs.ClearFinished()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- Custom Wallpaper Upload & Serve ----

func (s *Server) wallpaperPath() string {
	for _, ext := range []string{".jpg", ".png", ".webp"} {
		p := filepath.Join(s.cfg.DataDir, "wallpaper"+ext)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (s *Server) handleGetWallpaper(w http.ResponseWriter, r *http.Request, _ store.Session) {
	p := s.wallpaperPath()
	if p == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, p)
}

func (s *Server) handleUploadWallpaper(w http.ResponseWriter, r *http.Request, _ store.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20) // 10 MB max wallpaper
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "duvar kağıdı yüklenemedi (maks 10 MB)")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "dosya seçilmedi")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 10<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ct := http.DetectContentType(data)
	var ext string
	switch ct {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		writeErr(w, http.StatusBadRequest, "yalnızca JPG, PNG veya WebP görselleri desteklenir")
		return
	}
	dst := filepath.Join(s.cfg.DataDir, "wallpaper"+ext)
	tmp, err := os.CreateTemp(s.cfg.DataDir, "wallpaper-*.tmp")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() { _ = os.Remove(tmpPath) }
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		cleanupTmp()
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		cleanupTmp()
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, old := range []string{".jpg", ".png", ".webp"} {
		if old != ext {
			_ = os.Remove(filepath.Join(s.cfg.DataDir, "wallpaper"+old))
		}
	}
	profile := requestPrefsProfile(r)
	prefs := s.store.GetPrefsFor(profile)
	prefs.Wallpaper = "custom"
	prefs.WallpaperURL = "/api/wallpaper?v=" + strconv.FormatInt(time.Now().Unix(), 10)
	saved, err := s.store.SavePrefsFor(profile, prefs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleBackupExport exports non-secret Alcove dashboard preferences, bookmarks, VNC profiles and SSH hosts.
func (s *Server) handleBackupExport(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	w.Header().Set("Content-Disposition", `attachment; filename="alcove-config-backup.json"`)
	writeJSON(w, http.StatusOK, map[string]any{
		"version":     config.Version,
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"prefs":       s.store.GetPrefs(),
		"bookmarks":   s.store.ListBookmarks(),
		"desktops":    s.store.ListDesktops(),
		"ssh_hosts":   s.store.ListSSHHosts(),
	})
}

// handleBackupImport restores non-secret preferences, bookmarks, VNC profiles and SSH hosts from a backup JSON.
func (s *Server) handleBackupImport(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var payload struct {
		Prefs     *store.Preferences    `json:"prefs"`
		Bookmarks []store.Bookmark      `json:"bookmarks"`
		Desktops  []store.RemoteDesktop `json:"desktops"`
		SSHHosts  []store.SSHHost       `json:"ssh_hosts"`
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeErr(w, http.StatusRequestEntityTooLarge, "yedek 256 KiB sınırını aşıyor; değişiklik yapılmadı")
		return
	}
	if err != nil || json.Unmarshal(data, &payload) != nil {
		writeErr(w, http.StatusBadRequest, "geçersiz yedek JSON verisi")
		return
	}
	if err := s.store.Restore(payload.Prefs, payload.Bookmarks, payload.Desktops, payload.SSHHosts); err != nil {
		if errors.Is(err, store.ErrInvalidBackup) {
			writeErr(w, http.StatusBadRequest, err.Error())
		} else {
			writeErr(w, http.StatusInternalServerError, "yedek diske yazılamadı; değişiklik yapılmadı")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"prefs":     s.store.GetPrefs(),
		"bookmarks": len(payload.Bookmarks),
		"desktops":  len(payload.Desktops),
		"ssh_hosts": len(payload.SSHHosts),
	})
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeErr(w, http.StatusNotFound, "uç nokta bulunamadı")
		return
	}
	clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	if f, err := s.webFS.Open(clean); err == nil {
		info, statErr := f.Stat()
		_ = f.Close()
		if statErr == nil && !info.IsDir() {
			if clean == "index.html" {
				w.Header().Set("Cache-Control", "no-store")
			} else if clean == "sw.js" {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
			} else if clean == "manifest.webmanifest" {
				w.Header().Set("Content-Type", "application/manifest+json")
				w.Header().Set("Cache-Control", "no-cache")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}
			http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
			return
		}
	}
	// Fallback to SPA index.html
	raw, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		http.Error(w, "arayüz yüklenemedi", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}
