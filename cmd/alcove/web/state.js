import { icon } from "/icons.js?v=pkg233";

const loadedIconURLs = new Set();

const failedIconURLs = new Set();

const WALLPAPERS = [
  { id: 'aurora',   name: 'Aurora',   bg: 'linear-gradient(135deg,#0ea5e9,#6366f1,#10b981)' },
  { id: 'midnight', name: 'Midnight', bg: 'linear-gradient(135deg,#04070f,#1e3a8a,#312e81)' },
  { id: 'nordic',   name: 'Nordic',   bg: 'linear-gradient(135deg,#334155,#64748b,#0284c7)' },
  { id: 'sunset',   name: 'Sunset',   bg: 'linear-gradient(135deg,#f97316,#e11d48,#6d28d9)' },
  { id: 'forest',   name: 'Forest',   bg: 'linear-gradient(135deg,#064e3b,#0f766e,#10b981)' },
  { id: 'ocean',    name: 'Ocean',    bg: 'linear-gradient(135deg,#0c4a6e,#0284c7,#06b6d4)' },
  { id: 'violet',   name: 'Nebula',   bg: 'linear-gradient(135deg,#2e1065,#9333ea,#ec4899)' },
  { id: 'sand',     name: 'Sand',     bg: 'linear-gradient(135deg,#292524,#b45309,#f59e0b)' },
  { id: 'meadow',   name: 'Meadow',   bg: 'linear-gradient(135deg,#ecfdf5,#a7f3d0,#34d399)' },
  { id: 'peach',    name: 'Peach',    bg: 'linear-gradient(135deg,#fff7ed,#fecdd3,#fb923c)' },
  { id: 'lavender', name: 'Lavender', bg: 'linear-gradient(135deg,#f5f3ff,#ddd6fe,#a78bfa)' },
  { id: 'dune',     name: 'Dune',     bg: 'linear-gradient(135deg,#fefce8,#fde68a,#f59e0b)' },
  { id: 'lagoon',   name: 'Lagoon',   bg: 'linear-gradient(135deg,#ecfeff,#a5f3fc,#22d3ee)' },
  { id: 'ember',    name: 'Ember',    bg: 'linear-gradient(135deg,#1c0a05,#7c2d12,#f97316)' },
  { id: 'plum',     name: 'Plum',     bg: 'linear-gradient(135deg,#1f0a1c,#831843,#d946ef)' },
  { id: 'pine',     name: 'Pine',     bg: 'linear-gradient(135deg,#04120f,#115e59,#14b8a6)' },
];

const THEME_PRESETS = [
  { id: 'midnight',  name: 'Midnight Aurora', desc: 'Koyu cam · Aurora · Sky',       bg: 'linear-gradient(135deg,#07111e,#0ea5e9,#6366f1)',  patch: { theme: 'dark',  accent: 'sky',     wallpaper: 'aurora',   glass_blur: 20, wallpaper_dim: 30, glass_opacity: 60 } },
  { id: 'frost',     name: 'Pure Frost',      desc: 'Açık buzlu cam · Ocean',        bg: 'linear-gradient(135deg,#e0f2fe,#38bdf8,#0284c7)',  patch: { theme: 'light', accent: 'sky',     wallpaper: 'ocean',    glass_blur: 22, wallpaper_dim: 12, glass_opacity: 68 } },
  { id: 'nordic',    name: 'Nordic Frost',    desc: 'Buzlu cam · Nordic · Sky',      bg: 'linear-gradient(135deg,#1e293b,#64748b,#38bdf8)',  patch: { theme: 'dark',  accent: 'sky',     wallpaper: 'nordic',   glass_blur: 22, wallpaper_dim: 24, glass_opacity: 58 } },
  { id: 'morning',   name: 'Morning Mist',    desc: 'Açık cam · Meadow · Emerald',   bg: 'linear-gradient(135deg,#ecfdf5,#a7f3d0,#10b981)',  patch: { theme: 'light', accent: 'emerald', wallpaper: 'meadow',   glass_blur: 22, wallpaper_dim: 10, glass_opacity: 68 } },
  { id: 'emerald',   name: 'Emerald Forest',  desc: 'Orman camı · Forest · Yeşil',   bg: 'linear-gradient(135deg,#051614,#0f766e,#10b981)',  patch: { theme: 'dark',  accent: 'emerald', wallpaper: 'forest',   glass_blur: 18, wallpaper_dim: 30, glass_opacity: 62 } },
  { id: 'lavender',  name: 'Lavender Day',    desc: 'Açık cam · Lavender · Violet',  bg: 'linear-gradient(135deg,#f5f3ff,#ddd6fe,#a78bfa)',  patch: { theme: 'light', accent: 'violet',  wallpaper: 'lavender', glass_blur: 24, wallpaper_dim: 8,  glass_opacity: 66 } },
  { id: 'sunset',    name: 'Sunset Lounge',   desc: 'Sıcak akşam · Sunset · Rose',   bg: 'linear-gradient(135deg,#1a1026,#e11d48,#f97316)',  patch: { theme: 'dark',  accent: 'rose',    wallpaper: 'sunset',   glass_blur: 20, wallpaper_dim: 28, glass_opacity: 60 } },
  { id: 'peach',     name: 'Peach Bloom',     desc: 'Açık cam · Peach · Rose',       bg: 'linear-gradient(135deg,#fff7ed,#fecdd3,#fb923c)',  patch: { theme: 'light', accent: 'rose',    wallpaper: 'peach',    glass_blur: 24, wallpaper_dim: 8,  glass_opacity: 66 } },
  { id: 'oled',      name: 'OLED Stealth',    desc: 'Derin siyah · Yüksek kontrast', bg: 'linear-gradient(135deg,#02040a,#0c1324,#1e3a8a)',  patch: { theme: 'dark',  accent: 'violet',  wallpaper: 'midnight', glass_blur: 12, wallpaper_dim: 55, glass_opacity: 78 } },
  { id: 'dune',      name: 'Sunlit Dune',     desc: 'Açık cam · Dune · Amber',       bg: 'linear-gradient(135deg,#fefce8,#fde68a,#f59e0b)',  patch: { theme: 'light', accent: 'amber',   wallpaper: 'dune',     glass_blur: 20, wallpaper_dim: 10, glass_opacity: 70 } },
  { id: 'dusk',      name: 'Violet Dusk',     desc: 'Koyu cam · Plum · Indigo',      bg: 'linear-gradient(135deg,#1f0a1c,#831843,#6366f1)',  patch: { theme: 'dark',  accent: 'indigo',  wallpaper: 'plum',     glass_blur: 22, wallpaper_dim: 30, glass_opacity: 62 } },
  { id: 'sea',       name: 'Sea Glass',       desc: 'Açık cam · Lagoon · Teal',      bg: 'linear-gradient(135deg,#ecfeff,#a5f3fc,#22d3ee)',  patch: { theme: 'light', accent: 'teal',    wallpaper: 'lagoon',   glass_blur: 26, wallpaper_dim: 6,  glass_opacity: 64 } },
  { id: 'ember',     name: 'Ember Glow',      desc: 'Koyu cam · Ember · Coral',      bg: 'linear-gradient(135deg,#1c0a05,#b45309,#fb923c)',  patch: { theme: 'dark',  accent: 'coral',   wallpaper: 'ember',    glass_blur: 20, wallpaper_dim: 28, glass_opacity: 62 } },
  { id: 'orchid',    name: 'Orchid Mist',     desc: 'Açık cam · Nebula · Fuchsia',   bg: 'linear-gradient(135deg,#f5f3ff,#e879f9,#7c3aed)',  patch: { theme: 'light', accent: 'fuchsia', wallpaper: 'violet',   glass_blur: 24, wallpaper_dim: 14, glass_opacity: 64 } },
  { id: 'pine',      name: 'Pine Hollow',     desc: 'Koyu cam · Pine · Lime',        bg: 'linear-gradient(135deg,#04120f,#0f766e,#a3e635)',  patch: { theme: 'dark',  accent: 'lime',    wallpaper: 'pine',     glass_blur: 20, wallpaper_dim: 30, glass_opacity: 62 } },
  { id: 'desert',    name: 'Desert Sky',      desc: 'Açık cam · Sand · Blue',        bg: 'linear-gradient(135deg,#fefce8,#fbbf24,#60a5fa)',  patch: { theme: 'light', accent: 'blue',    wallpaper: 'sand',     glass_blur: 20, wallpaper_dim: 12, glass_opacity: 68 } },
];

const I18N = {
  tr: {
    subtitle: 'Ev Sunucusu Masaüstü',
    searchDesktop: 'Uygulama, konteyner, mağaza veya dosya ara...',
    dockDesktop: 'Masaüstü',
    dockStore: 'Uygulama Mağazası',
    dockFiles: 'Dosyalar',
    dockSecurity: 'Güvenlik',
    dockTerminal: 'Terminal',
    dockVnc: 'Uzak Masaüstü',
    dockDocker: 'Docker Studio',
    dockSystem: 'Sistem & Diskler',
    dockSettings: 'Ayarlar',
    dockMore: 'Diğer araçlar',
    setupTitle: 'Alcove Kurulumu',
    setupSub: 'Ev sunucunu korumak için ilk yönetici hesabını oluştur. Kurulum anahtarı sunucu konsolunda yazar.',
    setupToken: 'Kurulum Anahtarı',
    setupTokenPlaceholder: 'Konsoldaki kurulum anahtarı',
    loginTitle: 'Alcove’a Giriş Yap',
    loginSub: 'Sunucun, dosyaların ve uygulamaların tek masaüstünde.',
    username: 'Kullanıcı Adı',
    password: 'Parola',
    passwordConfirm: 'Parola (Tekrar)',
    createAdmin: 'Hesabı Oluştur ve Başla',
    signIn: 'Giriş Yap',
    passMismatch: 'Parolalar eşleşmiyor',
    logout: 'Çıkış',
    cpu: 'İşlemci',
    memory: 'Bellek',
    storage: 'Depolama',
    network: 'Ağ & Servisler',
    appsTitle: 'Uygulamalarım',
    shortcutsTitle: 'Özel Kısayollar',
    addShortcut: 'Kısayol Ekle',
    open: 'Aç',
    install: 'Kur',
    installing: 'Kuruluyor...',
    logs: 'Loglar',
    inspect: 'İncele',
    start: 'Başlat',
    stop: 'Durdur',
    restart: 'Yeniden Başlat',
    remove: 'Sil',
    edit: 'Düzenle',
    close: 'Kapat',
    cancel: 'İptal',
    copy: 'Kopyala',
    copied: 'Kopyalandı',
    newFolder: 'Yeni Klasör',
    uploadFile: 'Dosya Yükle',
    rename: 'Ad Değiştir',
    download: 'İndir',
    dropHint: 'Dosyaları buraya sürükleyip bırakarak anında sunucuya yükleyebilirsin',
    today: 'Bugün',
    queries: 'sorgu',
    blocked: 'engellendi',
    cached: 'önbellek',
    instDownloading: 'İndiriliyor',
    instStarting: 'Başlatılıyor',
    instVerifying: 'Doğrulanıyor',
    instReady: 'Hazır',
    instNeedsSetup: 'İlk ayar gerekli',
    instProblem: 'Sorun var',
    instUnverified: 'Hazır olduğu doğrulanamadı',
    instLogs: 'Günlükler',
    instRecheck: 'Yeniden doğrula',
    instRetry: 'Yeniden dene',
    instRollback: 'Kurulumu geri al',
    instRollbackConfirm: 'Bu proje ve konteynerleri silinsin mi? Kurulum geri alınacak.',
    instRolledBack: 'Kurulum geri alındı',
    instPendingNote: 'Kurulum ve yerel doğrulama sürüyor; bu pencereyi kapatma.',
    forgotPassword: 'Parolamı unuttum',
    recoverTitle: 'Kurtarma koduyla sıfırla',
    recoverSub: 'Tek kullanımlık kurtarma kodunla yeni bir parola belirle.',
    recoveryCode: 'Kurtarma kodu',
    newPassword: 'Yeni parola',
    recoverSubmit: 'Parolayı sıfırla',
    backToLogin: 'Girişe dön',
    recoveryCodesTitle: 'Kurtarma kodları',
    recoveryCodesNote: 'Bu kodlar bir daha gösterilmez. Her kod tek kullanımlıktır; güvenli bir yere kaydet.',
    recoverySaved: 'Kaydettim, devam et',
    recoveryCopy: 'Kopyala',
    recoveryCopied: 'Kodlar kopyalandı',
    recoveryRegenTitle: 'Kurtarma kodları',
    recoveryRegenNote: 'Parolanı unutursan tek kullanımlık kodlarla sıfırlarsın. Parola değiştirmek bu kodları sıfırlamaz; yenilemek eski kodları geçersiz kılar ve yeni kodlar bir kez gösterilir.',
    recoveryRegenBtn: 'Kodları yenile',
    recoveryPasswordPrompt: 'Mevcut parola',
    recoveryRegenDone: 'Kurtarma kodları yenilendi',
    recoveryRemaining: 'etkin kod',
    recoveryNone: 'Henüz kurtarma kodu yok',
  },
  en: {
    subtitle: 'Home Server Desktop',
    searchDesktop: 'Search apps, containers, store or files...',
    dockDesktop: 'Desktop',
    dockStore: 'App Store',
    dockFiles: 'Files',
    dockSecurity: 'Security',
    dockTerminal: 'Terminal',
    dockVnc: 'Remote Desktop',
    dockDocker: 'Docker Studio',
    dockSystem: 'System & Disks',
    dockSettings: 'Settings',
    dockMore: 'More tools',
    setupTitle: 'Welcome to Alcove',
    setupSub: 'Create an administrator account to secure your home server. The setup key is printed on the server console.',
    setupToken: 'Setup Key',
    setupTokenPlaceholder: 'Setup key from the server console',
    loginTitle: 'Sign in to Alcove',
    loginSub: 'Your apps, files and server telemetry on one glass desktop.',
    username: 'Username',
    password: 'Password',
    passwordConfirm: 'Confirm Password',
    createAdmin: 'Create Account & Start',
    signIn: 'Sign In',
    passMismatch: 'Passwords do not match',
    logout: 'Sign out',
    cpu: 'Processor',
    memory: 'Memory',
    storage: 'Storage',
    network: 'Network & Apps',
    appsTitle: 'My Apps',
    shortcutsTitle: 'Pinned Shortcuts',
    addShortcut: 'Add Shortcut',
    open: 'Open',
    install: 'Install',
    installing: 'Installing...',
    logs: 'Logs',
    inspect: 'Inspect',
    start: 'Start',
    stop: 'Stop',
    restart: 'Restart',
    remove: 'Remove',
    edit: 'Edit',
    close: 'Close',
    cancel: 'Cancel',
    copy: 'Copy',
    copied: 'Copied',
    newFolder: 'New Folder',
    uploadFile: 'Upload',
    rename: 'Rename',
    download: 'Download',
    dropHint: 'Drag and drop files here to upload directly to your server',
    today: 'Today',
    queries: 'queries',
    blocked: 'blocked',
    cached: 'cached',
    instDownloading: 'Downloading',
    instStarting: 'Starting',
    instVerifying: 'Verifying',
    instReady: 'Ready',
    instNeedsSetup: 'Initial setup required',
    instProblem: 'Problem',
    instUnverified: 'Could not verify readiness',
    instLogs: 'Logs',
    instRecheck: 'Verify again',
    instRetry: 'Retry',
    instRollback: 'Roll back install',
    instRollbackConfirm: 'Delete this project and its containers? The install will be rolled back.',
    instRolledBack: 'Install rolled back',
    instPendingNote: 'Install and local verification are running; keep this window open.',
    forgotPassword: 'Forgot password',
    recoverTitle: 'Reset with a recovery code',
    recoverSub: 'Use a single-use recovery code to set a new password.',
    recoveryCode: 'Recovery code',
    newPassword: 'New password',
    recoverSubmit: 'Reset password',
    backToLogin: 'Back to sign in',
    recoveryCodesTitle: 'Recovery codes',
    recoveryCodesNote: 'These codes are shown only once. Each code is single-use; store them somewhere safe.',
    recoverySaved: 'Saved, continue',
    recoveryCopy: 'Copy',
    recoveryCopied: 'Codes copied',
    recoveryRegenTitle: 'Recovery codes',
    recoveryRegenNote: 'Use single-use codes to reset a forgotten password. Changing the password does not reset these codes; regenerating invalidates old codes and shows the new set once.',
    recoveryRegenBtn: 'Regenerate codes',
    recoveryPasswordPrompt: 'Current password',
    recoveryRegenDone: 'Recovery codes regenerated',
    recoveryRemaining: 'active codes',
    recoveryNone: 'No recovery codes yet',
  },
};

const DEFAULT_WIDGET_ORDER = ['cpu', 'memory', 'storage', 'network'];

const WIDGET_DETAIL_WIN = { cpu: 'system', memory: 'system', storage: 'files', network: 'docker' };

const CUSTOM_WIDGET_ID_RE = /^cw:[a-z0-9_-]{1,37}$/;

const MAX_WIDGET_ORDER = 24;

const WIDGET_KINDS = [
  { id: 'uptime_kuma', label: 'Uptime Kuma', icon: 'activity', urlHint: 'http://sunucu-ip:3001', desc: 'Status page heartbeat ve kesinti alarmı' },
  { id: 'beszel', label: 'Beszel', icon: 'activity', urlHint: 'http://sunucu-ip:8090', desc: 'CPU, RAM, disk ve çevrimiçi sistem özeti — API anahtarı gerekir' },
  { id: 'weather', label: 'Hava Durumu', icon: 'cloud', urlHint: '', desc: 'Seçilen şehrin anlık sıcaklığı, hissedilen ve rüzgarı' },
  { id: 'adguard', label: 'AdGuard Home', icon: 'shield', urlHint: 'http://sunucu-ip:3000', desc: 'Toplam sorgu, engelleme oranı ve yanıt süresi' },
  { id: 'jellyfin', label: 'Jellyfin', icon: 'play', urlHint: 'http://sunucu-ip:8096', desc: 'Aktif akış, film ve dizi sayıları' },
  { id: 'qbittorrent', label: 'qBittorrent', icon: 'download', urlHint: 'http://sunucu-ip:8080', desc: 'İndirme / yükleme hızı ve bağlantı durumu' },
  { id: 'custom_json', label: 'Özel JSON API', icon: 'globe', urlHint: 'http://sunucu-ip:8000/api/stats', desc: 'İstediğin JSON uç noktasından 4 canlı metrik' },
  { id: 'notes', label: 'Hızlı Notlar', icon: 'file', urlHint: '', desc: 'Masaüstünde sabit kısa not / hatırlatıcı' },
];

function widgetKindMeta(kind) {
  return WIDGET_KINDS.find((k) => k.id === kind) || WIDGET_KINDS.find((k) => k.id === 'custom_json') || WIDGET_KINDS[0];
}

const state = {
  ready: false,
  deviceProfile: 'desktop',
  needsSetup: false,
  authenticated: false,
  locked: false,
  sessionsCount: 1,
  recoveryCodesRemaining: 0,
  username: '',
  displayName: '',
  avatar: '',
  role: '', // 'admin' | 'member'
  isAdmin: false,
  mustChangePassword: false,
  folders: [], // member assigned folders (relative paths)
  apps: [], // member assigned app / stack names
  csrf: '',
  cookieDomain: '',
  version: '2.3.0',
  demo: false,
  prefs: { theme: 'dark', accent: 'sky', locale: 'tr', wallpaper: 'aurora', wallpaper_url: '', glass_blur: 18, wallpaper_dim: 32, glass_opacity: 62, dock_compact: false, dock_position: 'bottom', dock_autohide: true, show_widgets: true, auto_lock_min: 0, term_font_size: 14, ui_font: 'system', public_url: '', widget_order: [], hidden_widgets: [], app_order: [], favorite_apps: [], hidden_apps: [], pinned_folders: [], hidden_places: [], places_order: [], hide_recent_files: false, desktop_icon_size: 'md', files_icon_size: 60, files_view: 'grid', files_double_click: false, window_open_mode: 'last', hide_app_ports: false, app_overrides: {}, openlist_collapsed: false, openlist_hidden: [], store_sources: [], store_custom_sources: [], dock_order: [], dock_hub: [] },

  // Active OS window: null (Desktop) | 'store' | 'files' | 'terminal' | 'vnc' | 'docker' | 'system' | 'settings'
  win: null,
  winMax: false,
  winSnap: null,   // null | 'left' | 'right'
  splitWin: null,  // secondary window id (always !== state.win)
  splitRatio: 0.5, // left pane share of a split view (0.25–0.75)
  winPos: null,    // free-drag position { x, y } or null (centered)
  minimized: {},
  desktopEdit: false,
  dockEditOpen: false,
  ccOpen: false,
  appMenuOpen: false,
  notifOpen: false,
  jobsOpen: false,
  clockOpen: false,
  calYear: new Date().getFullYear(),
  calMonth: new Date().getMonth(),
  settingsTab: 'themes', // themes | desktop | network | connections | remote | security | users | about
  users: [],
  usersLoaded: false,
  usersLoading: false,
  usersErr: '',
  usersSearch: '',
  usersSelection: '',
  usersMobileDetail: false,
  userDetailTab: 'general', // general | folders | apps | sessions
  userFolderOptions: [],
  userAppOptions: [],
  userDraftFolders: [],
  userDraftExcludedFolders: [],
  userDraftApps: [],
  userFolderCollapsed: null,
  updateCheck: null,
  updateChecking: false,
  updateCenter: null,
  updateCenterLoading: false,
  updateCenterError: '',
  updateCenterSection: 'alcove',
  updateCenterAction: '',
  updateScan: null,
  updateScanSaving: false,
  maintenance: null,
  maintenanceLoading: false,
  maintenanceError: '',
  maintenanceTab: 'backup', // backup | git | sources
  maintenanceSources: null,
  maintenanceSourcesLoading: false,
  maintenanceSourcesError: '',
  maintenanceGit: null,
  maintenanceGitLoading: false,
  maintenanceGitStack: '',
  security: null,
  securityLoaded: false,
  securityLoading: false,
  securityError: '',
  securityTab: 'overview', // overview | findings | images | ports | system
  securitySeverity: 'ALL',
  securitySource: 'all',
  securityImageFilter: '',
  securityQuery: '',
  securityPortFilter: 'any',
  securityFixableOnly: false,
  securityLimit: 40,
  serverUpdates: null,
  imageUpdates: null,
  imageUpdatesChecking: false,
  imageUpdatesPending: false,
  widgetsExpanded: (() => { try { return localStorage.getItem('hc-widgets-expanded') === '1'; } catch { return false; } })(),
  appQuery: '',
  hiddenAppsOpen: false,
  appAlphaSort: (() => { try { return localStorage.getItem('hc-apps-alpha') === '1'; } catch { return false; } })(),

  // Live jobs (server + local XHR uploads)
  jobs: [],
  localJobs: [],
  activeJobRequests: 0,

  // Live server data
  system: null,
  engine: null,
  containers: [],
  containersErr: '',
  apiOffline: false,
  stacks: [],
  stacksDir: '',
  catalog: [],
  bookmarks: [],
  desktops: [],
  localVnc: [],
  sshHosts: [],
  widgets: [],
  widgetData: {}, // widgetId -> WidgetData
  widgetLoading: {}, // widgetId -> bool
  shares: [],
  images: [],
  volumes: [],
  networks: [],

  // Terminal state
  termEnabled: true,
  termTarget: 'host',
  termCwd: '~',

  // Remote Desktop (VNC/Webtop) state
  vncActive: null, // { id, name, url, protocol }

  // Activity log for Notification Center
  activity: [],

  // App Store state
  storeSource: 'all', // all | curated | casaos | umbrel | runtipi | url
  storeCategory: 'all',
  storeSearch: '',
  storeInstalledOnly: false,
  communityCache: { casaos: null, umbrel: null, runtipi: null },
  communityLoading: {},
  communityErr: {},
  storePage: 0,

  // Files state
  filesSource: { type: 'local', remote: '', remoteType: '', mount: '', mountLabel: '' },
  filesPlaces: [],
  filesDisks: [],
  filesRoot: '',
  filesRecent: [], // up to 5: { label, sourceType, remote, remoteType, path }
  cloudStatus: { available: false, version: '', binary: '', config_path: '', managed: false, supported_arch: true },
  cloudOAuthSessionId: null,
  cloudRemotes: [],
  cloudOpenlistLists: new Map(),
  fileClipboard: null, // { mode: 'copy'|'cut', sourceType: 'local'|'cloud', remote: '', items: [{ path, name, is_dir }] }
  filesSidebarOpen: false,
  filesDrawerOpen: false,
  filesSidebarCollapsed: (() => {
    try {
      const raw = JSON.parse(localStorage.getItem('hc_files_sb_collapsed') || '{}');
      return {
        places: !!raw.places,
        recent: !!raw.recent,
        cloud: !!raw.cloud,
        devices: !!raw.devices,
      };
    } catch {
      return { places: false, recent: false, cloud: false, devices: false };
    }
  })(),
  sysUnlockedUntil: 0,
  filesPath: '',
  filesListing: null,
  filesLoading: false,
  filesOpeningPath: '', // path of the folder/file currently being opened
  filesErr: '',
  filesView: 'grid', // grid | list
  filesFilter: '',
  filesShowHidden: false,
  filesSort: 'name', // name | size | date
  filesSelected: [],
  filesPreviewOpen: (() => {
    try {
      const v = localStorage.getItem('hc_files_preview_open');
      return v === null ? (typeof window === 'undefined' ? true : window.innerWidth > 980) : v === '1';
    } catch {
      return typeof window === 'undefined' ? true : window.innerWidth > 980;
    }
  })(),
  filesPreviewItem: null, // { path, name, kind, ext, size, mod_time, is_dir, sourceType, remote }
  filesPreviewText: '',
  filesPreviewSheet: null, // { name, sheets: [{ name, rows }], truncated }
  filesPreviewSheetIdx: 0,
  filesPreviewTruncated: false,
  filesPreviewLoading: false,
  filesPreviewErr: '',
  deleting: false,

  // Docker Studio state
  dockerTab: 'containers', // containers | stacks | images | volumes | networks
  containerFilter: 'all',
  containerSearch: '',
  resourceSearch: '',
  containerStats: {}, // id -> ContainerStats
  statsLoading: false,
  desktopFilter: 'all', // all | docker | system | bookmarks

  // Timers
  logTimer: null,
  pollTimer: null,
  clockTimer: null,
  idleTimer: null,
};

const isWinVisible = (id) => state.win === id || state.splitWin === id;

// resetSessionData wipes every per-session / per-user cached piece of state:
// identity, open windows, cached server responses (Security report, VNC target,
// Files listings and previews, Updates, Users, Maintenance...) so nothing from
// a previous session or user can be rendered for the next one. Live sockets
// (terminal PTY, noVNC) must be closed by the caller first.
function resetSessionData() {
  state.authenticated = false;
  state.locked = false;
  state.csrf = '';
  state.sysUnlockedUntil = 0;
  state.username = '';
  state.displayName = '';
  state.avatar = '';
  state.role = '';
  state.isAdmin = false;
  state.mustChangePassword = false;
  state.folders = [];
  state.apps = [];
  state.win = null;
  state.winMax = false;
  state.winSnap = null;
  state.splitWin = null;
  state.splitRatio = 0.5;
  state.winPos = null;
  state.minimized = {};
  state.desktopEdit = false;
  state.dockEditOpen = false;
  state.ccOpen = false;
  state.appMenuOpen = false;
  state.notifOpen = false;
  state.jobsOpen = false;
  state.clockOpen = false;
  state.users = [];
  state.usersLoaded = false;
  state.usersLoading = false;
  state.usersErr = '';
  state.usersSearch = '';
  state.usersSelection = '';
  state.usersMobileDetail = false;
  state.userFolderOptions = [];
  state.userAppOptions = [];
  state.userDraftFolders = [];
  state.userDraftExcludedFolders = [];
  state.userDraftApps = [];
  state.updateCheck = null;
  state.updateCenter = null;
  state.updateCenterLoading = false;
  state.updateCenterError = '';
  state.updateScan = null;
  state.maintenance = null;
  state.maintenanceSources = null;
  state.maintenanceGit = null;
  state.security = null;
  state.securityLoaded = false;
  state.securityLoading = false;
  state.securityError = '';
  state.securitySource = 'all';
  state.securityImageFilter = '';
  state.securityQuery = '';
  state.serverUpdates = null;
  state.imageUpdates = null;
  state.imageUpdatesChecking = false;
  state.imageUpdatesPending = false;
  state.jobs = [];
  state.localJobs = [];
  state.system = null;
  state.engine = null;
  state.containers = [];
  state.containersErr = '';
  state.apiOffline = false;
  state.stacks = [];
  state.stacksDir = '';
  state.catalog = [];
  state.bookmarks = [];
  state.desktops = [];
  state.localVnc = [];
  state.sshHosts = [];
  state.widgets = [];
  state.widgetData = {};
  state.widgetLoading = {};
  state.shares = [];
  state.images = [];
  state.volumes = [];
  state.networks = [];
  state.termTarget = 'host';
  state.termCwd = '~';
  state.vncActive = null;
  state.activity = [];
  state.communityCache = { casaos: null, umbrel: null, runtipi: null };
  state.communityLoading = {};
  state.communityErr = {};
  state.containerStats = {};
  state.filesSource = { type: 'local', remote: '', remoteType: '', mount: '', mountLabel: '' };
  state.filesPlaces = [];
  state.filesDisks = [];
  state.filesRoot = '';
  state.filesRecent = [];
  state.cloudRemotes = [];
  state.cloudOpenlistLists = new Map();
  state.cloudOAuthSessionId = null;
  state.fileClipboard = null;
  state.filesSidebarOpen = false;
  state.filesDrawerOpen = false;
  state.filesPath = '';
  state.filesListing = null;
  state.filesLoading = false;
  state.filesOpeningPath = '';
  state.filesErr = '';
  state.filesFilter = '';
  state.filesSelected = [];
  state.filesPreviewItem = null;
  state.filesPreviewText = '';
  state.filesPreviewSheet = null;
  state.filesPreviewSheetIdx = 0;
  state.filesPreviewTruncated = false;
  state.filesPreviewLoading = false;
  state.filesPreviewErr = '';
  state.deleting = false;
}

const isSplitMode = () => !!(state.win && (state.winSnap === 'left' || state.winSnap === 'right'));

const isSplitDesktop = () => isSplitMode() && window.innerWidth > 760;

const SPLIT_APPS = [
  { id: 'terminal', ic: 'terminal', tone: 'emerald', labelKey: 'dockTerminal' },
  { id: 'files',    ic: 'folder',   tone: 'amber',   labelKey: 'dockFiles' },
  { id: 'docker',   ic: 'box',      tone: 'sky',     labelKey: 'dockDocker' },
  { id: 'store',    ic: 'store',    tone: 'sky',     labelKey: 'dockStore' },
  { id: 'vnc',      ic: 'monitor',  tone: 'violet',  labelKey: 'dockVnc' },
  { id: 'system',   ic: 'activity', tone: 'emerald', labelKey: 'dockSystem' },
  { id: 'security', ic: 'shield',   tone: 'emerald', labelKey: 'dockSecurity' },
  { id: 'settings', ic: 'settings', tone: 'rose',    labelKey: 'dockSettings' },
];

const $app = document.getElementById('app');

const $modalRoot = document.getElementById('modal-root');

function t(k) {
  const d = I18N[state.prefs.locale] || I18N.tr;
  return d[k] || I18N.tr[k] || k;
}

function esc(s) {
  return String(s ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

function fmtBytes(n) {
  if (!n || n < 0) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0, v = n;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return `${v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`;
}

function fmtRate(bps) { return !bps || bps < 1 ? '0 B/s' : `${fmtBytes(bps)}/s`; }

function fmtUptime(sec) {
  if (!sec || sec <= 0) return '—';
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
  return d > 0 ? `${d}g ${h}s` : (h > 0 ? `${h}s ${m}dk` : `${m}dk`);
}

function uiLocale() {
  return state.prefs?.locale === 'en' ? 'en-US' : 'tr-TR';
}

function fmtDate(ts) {
  if (!ts) return '—';
  return new Date(ts * 1000).toLocaleDateString(uiLocale(), { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
}

function meterCls(pct) { return pct >= 88 ? 'err' : (pct >= 72 ? 'warn' : ''); }

function directPortHost() {
  const hn = location.hostname;
  if (hn === 'localhost' || /^\d{1,3}(\.\d{1,3}){3}$/.test(hn) || hn.startsWith('[') || hn.endsWith('.ts.net')) return hn;
  const raw = (state.system?.ips || []).map((ip) => String(ip).trim().split(' ')[0]).filter(Boolean);
  const lan = raw.find((ip) => /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(ip));
  const any4 = raw.find((ip) => /^\d{1,3}(\.\d{1,3}){3}$/.test(ip));
  return lan || any4 || hn;
}

function appURL(port, container = null) {
  const proto = [443, 8443, 9443].includes(port) ? 'https:' : 'http:';
  let host = directPortHost();
  const bindings = (container?.ports || [])
    .filter((p) => p.public_port === port && p.type === 'tcp' && p.ip)
    .map((p) => String(p.ip))
    .filter((ip) => ip && ip !== '0.0.0.0' && ip !== '::');
  if (bindings.length) {
    const lan = bindings.find((ip) => /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(ip));
    host = lan || bindings[0] || host;
  }
  return `${proto}//${host}:${port}`;
}

function isSecretKey(line) { return /(PASS|SECRET|TOKEN|KEY|AUTH|CREDENTIAL|JWT|PRIVATE)/.test(String(line).split('=')[0].toUpperCase()); }

function clockStrings() {
  const now = new Date();
  const loc = state.prefs.locale === 'en' ? 'en-US' : 'tr-TR';
  return {
    time: now.toLocaleTimeString(loc, { hour: '2-digit', minute: '2-digit' }),
    timeSec: now.toLocaleTimeString(loc, { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
    date: now.toLocaleDateString(loc, { day: 'numeric', month: 'short', weekday: 'short' }),
    fullDate: now.toLocaleDateString(loc, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }),
  };
}

function svgSparkline(values, maxVal = 100, large = false) {
  if (!values || values.length < 2) return '';
  const w = 180, h = large ? 48 : 28;
  const peak = maxVal || Math.max(...values, 1);
  const pts = values.map((v, i) => {
    const x = (i / (values.length - 1)) * w;
    const y = h - 2 - (Math.max(0, Math.min(peak, v)) / peak) * (h - 6);
    return `${x.toFixed(1)},${y.toFixed(1)}`;
  });
  const line = `M ${pts.join(' L ')}`;
  const area = `${line} L ${w},${h} L 0,${h} Z`;
  return `<svg class="spark ${large ? 'spark-lg' : ''}" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" aria-hidden="true"><path class="spark-area" d="${area}" /><path class="spark-line" d="${line}" /></svg>`;
}

function svgRing(pct, label) {
  const r = 26, c = 2 * Math.PI * r;
  const clamped = Math.max(0, Math.min(100, pct || 0));
  const offset = c * (1 - clamped / 100);
  return `
    <div class="ring-wrap">
      <svg width="64" height="64" viewBox="0 0 64 64" aria-hidden="true">
        <circle class="ring-track" cx="32" cy="32" r="${r}" />
        <circle class="ring-fill ${meterCls(clamped)}" cx="32" cy="32" r="${r}" stroke-dasharray="${c.toFixed(1)}" stroke-dashoffset="${offset.toFixed(1)}" />
      </svg>
      <span class="ring-val">${esc(label)}</span>
    </div>
  `;
}

// Built-in profile pictures; keep ids in sync with store.AvatarPresets.
const AVATAR_PRESETS = Object.freeze([
  { id: 'aurora', label: 'Kuzey Işığı', icon: 'star', from: '#0ea5e9', to: '#7c3aed' },
  { id: 'sky', label: 'Gökyüzü', icon: 'globe', from: '#0e7490', to: '#2563eb' },
  { id: 'ocean', label: 'Okyanus', icon: 'cloud', from: '#0369a1', to: '#1d4ed8' },
  { id: 'forest', label: 'Orman', icon: 'home', from: '#15803d', to: '#065f46' },
  { id: 'sunset', label: 'Gün Batımı', icon: 'globe', from: '#ea580c', to: '#be123c' },
  { id: 'violet', label: 'Menekşe', icon: 'bookmark', from: '#7c3aed', to: '#db2777' },
  { id: 'slate', label: 'Antrasit', icon: 'key', from: '#475569', to: '#1e293b' },
  { id: 'amber', label: 'Kehribar', icon: 'users', from: '#b45309', to: '#c2410c' },
  { id: 'fox', label: 'Tilki', emoji: '🦊', from: '#f97316', to: '#be123c' },
  { id: 'cat', label: 'Kedi', emoji: '🐱', from: '#f9a8d4', to: '#db2777' },
  { id: 'panda', label: 'Panda', emoji: '🐼', from: '#cbd5e1', to: '#475569' },
  { id: 'koala', label: 'Koala', emoji: '🐨', from: '#a7f3d0', to: '#0f766e' },
  { id: 'owl', label: 'Baykuş', emoji: '🦉', from: '#c4b5fd', to: '#5b21b6' },
  { id: 'penguin', label: 'Penguen', emoji: '🐧', from: '#93c5fd', to: '#1d4ed8' },
  { id: 'frog', label: 'Kurbağa', emoji: '🐸', from: '#86efac', to: '#15803d' },
  { id: 'rabbit', label: 'Tavşan', emoji: '🐰', from: '#fbcfe8', to: '#f472b6' },
  { id: 'hamster', label: 'Hamster', emoji: '🐹', from: '#fde68a', to: '#d97706' },
  { id: 'octopus', label: 'Ahtapot', emoji: '🐙', from: '#f0abfc', to: '#a21caf' },
  { id: 'sun', label: 'Gün Işığı', icon: 'sun', from: '#f59e0b', to: '#ea580c' },
  { id: 'moon', label: 'Ay Işığı', icon: 'moon', from: '#6366f1', to: '#1e1b4b' },
  { id: 'palette', label: 'Palet', icon: 'palette', from: '#ec4899', to: '#7c3aed' },
  { id: 'unicorn', label: 'Tekboynuz', emoji: '🦄', from: '#f0abfc', to: '#2563eb' },
  { id: 'turtle', label: 'Kaplumbağa', emoji: '🐢', from: '#86efac', to: '#0f766e' },
]);

function avatarPreset(id) {
  return AVATAR_PRESETS.find((p) => p.id === id) || null;
}

function avatarHTML(name, avatar = '', size = 32, extraClass = '') {
  const px = Math.max(16, Math.min(160, Number(size) || 32));
  const label = String(name || '').trim();
  const initial = label ? [...label][0].toLocaleUpperCase('tr-TR') : '?';
  const value = String(avatar || '');
  const cls = `hc-avatar${extraClass ? ` ${extraClass}` : ''}`;
  if (/^data:image\/(png|jpeg);base64,[A-Za-z0-9+/=]+$/.test(value)) {
    return `<span class="${cls}" style="--av-size:${px}px" aria-hidden="true"><img src="${esc(value)}" alt="" draggable="false"></span>`;
  }
  if (value.startsWith('preset:')) {
    const preset = avatarPreset(value.slice(7));
    if (preset) {
      if (preset.emoji) {
        return `<span class="${cls} hc-avatar-preset hc-avatar-emoji" style="--av-size:${px}px;--av-from:${preset.from};--av-to:${preset.to}" aria-hidden="true"><span>${esc(preset.emoji)}</span></span>`;
      }
      return `<span class="${cls} hc-avatar-preset" style="--av-size:${px}px;--av-from:${preset.from};--av-to:${preset.to}" aria-hidden="true">${icon(preset.icon, Math.round(px * 0.52))}</span>`;
    }
  }
  return `<span class="${cls} hc-avatar-initial" style="--av-size:${px}px" aria-hidden="true"><span>${esc(initial)}</span></span>`;
}

const DOCK_ORDER_IDS = ['desktop', 'store', 'files', 'security', 'terminal', 'vnc', 'docker', 'system', 'settings'];
const DOCK_ADMIN_ONLY = new Set(['store', 'security', 'terminal', 'vnc', 'docker', 'system']);
const DOCK_MOBILE_BAR_MAX = 6;
const DOCK_META = {
  desktop: { labelKey: 'dockDesktop', icon: 'home' },
  store: { labelKey: 'dockStore', icon: 'store' },
  files: { labelKey: 'dockFiles', icon: 'folder' },
  security: { labelKey: 'dockSecurity', icon: 'shield' },
  terminal: { labelKey: 'dockTerminal', icon: 'terminal' },
  vnc: { labelKey: 'dockVnc', icon: 'monitor' },
  docker: { labelKey: 'dockDocker', icon: 'box' },
  system: { labelKey: 'dockSystem', icon: 'activity' },
  settings: { labelKey: 'dockSettings', icon: 'settings' },
};
const DOCK_DEFAULT_DESKTOP = DOCK_ORDER_IDS.slice();
const DOCK_DEFAULT_MOBILE_BAR = ['desktop', 'store', 'files', 'security', 'settings'];
const DOCK_DEFAULT_MOBILE_HUB = ['terminal', 'vnc', 'docker', 'system'];

function normalizeDockIds(list, maxItems = 16) {
  if (!Array.isArray(list)) return [];
  const seen = new Set();
  const out = [];
  for (const raw of list) {
    const id = typeof raw === 'string' ? raw.trim() : '';
    if (!DOCK_META[id] || seen.has(id)) continue;
    seen.add(id);
    out.push(id);
    if (out.length >= maxItems) break;
  }
  return out;
}

function dockAvailable(isAdmin) {
  return DOCK_ORDER_IDS.filter((id) => isAdmin || !DOCK_ADMIN_ONLY.has(id));
}

function resolveDockLayout(prefs, isAdmin, isMobile) {
  const avail = dockAvailable(isAdmin);
  const storedBar = normalizeDockIds(prefs?.dock_order).filter((id) => avail.includes(id));
  const storedHub = normalizeDockIds(prefs?.dock_hub).filter((id) => avail.includes(id));
  let bar;
  if (!storedBar.length) {
    bar = (isMobile ? DOCK_DEFAULT_MOBILE_BAR : DOCK_DEFAULT_DESKTOP).filter((id) => avail.includes(id));
  } else {
    bar = storedBar.slice(0, isMobile ? DOCK_MOBILE_BAR_MAX : avail.length);
  }
  bar = ['desktop', ...bar.filter((id) => id !== 'desktop')];
  if (isMobile) {
    bar = bar.slice(0, DOCK_MOBILE_BAR_MAX);
    const hub = (storedHub.length ? storedHub : DOCK_DEFAULT_MOBILE_HUB.filter((id) => avail.includes(id))).filter((id) => !bar.includes(id));
    for (const id of DOCK_ORDER_IDS) {
      if (avail.includes(id) && !bar.includes(id) && !hub.includes(id)) hub.push(id);
    }
    return { bar, hub };
  }
  for (const id of avail) if (!bar.includes(id)) bar.push(id);
  return { bar, hub: [] };
}

function safeHttpURL(raw) {
  const s = String(raw || '').trim();
  return /^https?:\/\//i.test(s) ? s : '';
}

function dockMeta(id) {
  return DOCK_META[id] || null;
}

// Transient state shared by the shell and its windows.
const runtime = {
  lastActivityAt: Date.now(),
  fastJobTimer: null,
  draggingPlacePath: '',
  justDraggedPlaceAt: 0,
  termWS: null,
  xterm: null,
  termFontSize: 14,
  novncRFB: null,
  novncHostEl: null,
};

export { $app, $modalRoot, AVATAR_PRESETS, CUSTOM_WIDGET_ID_RE, DEFAULT_WIDGET_ORDER, DOCK_MOBILE_BAR_MAX, MAX_WIDGET_ORDER, SPLIT_APPS, THEME_PRESETS, WALLPAPERS, WIDGET_DETAIL_WIN, WIDGET_KINDS, appURL, avatarHTML, avatarPreset, clockStrings, dockAvailable, dockMeta, esc, failedIconURLs, fmtBytes, fmtDate, fmtRate, fmtUptime, isSecretKey, isSplitDesktop, isSplitMode, isWinVisible, loadedIconURLs, meterCls, normalizeDockIds, resetSessionData, resolveDockLayout, runtime, safeHttpURL, state, svgRing, svgSparkline, t, uiLocale, widgetKindMeta };
