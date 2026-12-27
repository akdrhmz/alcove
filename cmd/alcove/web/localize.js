import { EN_TEXT } from './i18n-extra.js?v=pkg226';

// Human-checked overrides for short labels where a context-free translator is unreliable.
const OVERRIDES = {
  'Aç': 'Open',
  'Bulut': 'Cloud',
  'Bulutlar': 'Clouds',
  'Dosyalar': 'Files',
  'Ayarlar': 'Settings',
  'Hesap': 'Account',
  'Hesabım': 'My Account',
  'Kurulu': 'Installed',
  'Kurulu değil': 'Not installed',
  'Çalışıyor': 'Running',
  'Durdu': 'Stopped',
  'Kısmi': 'Partial',
  'Kapsandı': 'Covered',
  'Kapsam dışı': 'Not covered',
  'Veri değil': 'Not data',
  'Eksik kapsam': 'Missing coverage',
  'Yedek & Geri Dönüş': 'Backup & Restore',
  'Yedek': 'Backup',
  'km/sa': 'km/h',
  'KB': 'KB', 'MB': 'MB', 'GB': 'GB', 'TB': 'TB', 'B': 'B',
  'KB/s': 'KB/s', 'MB/s': 'MB/s', 'GB/s': 'GB/s', 'B/s': 'B/s',
  'Orman camı · Forest · Yeşil': 'Forest glass · Forest · Green',
  'Koyu cam · Aurora · Sky': 'Dark glass · Aurora · Sky',
  'Buzlu cam · Nordic · Sky': 'Frosted glass · Nordic · Sky',
  'Sıcak akşam · Sunset · Rose': 'Warm evening · Sunset · Rose',
  'Açık buzlu cam · Ocean': 'Clear frosted glass · Ocean',
  'Derin siyah · Yüksek kontrast': 'Deep black · High contrast',
  'Açık cam · Meadow · Emerald': 'Light glass · Meadow · Emerald',
  'Açık cam · Lavender · Violet': 'Light glass · Lavender · Violet',
  'Açık cam · Peach · Rose': 'Light glass · Peach · Rose',
  'Açık cam · Dune · Amber': 'Light glass · Dune · Amber',
  'Açık cam · Lagoon · Teal': 'Light glass · Lagoon · Teal',
  'Koyu cam · Plum · Indigo': 'Dark glass · Plum · Indigo',
  'Koyu cam · Ember · Coral': 'Dark glass · Ember · Coral',
  'Açık cam · Nebula · Fuchsia': 'Light glass · Nebula · Fuchsia',
  'Koyu cam · Pine · Lime': 'Dark glass · Pine · Lime',
  'Açık cam · Sand · Blue': 'Light glass · Sand · Blue',
  'depo': 'repos', 'deposu': 'repo', 'depolar': 'repos', 'son': 'last',
  'Yedek kapsamı yalnız Backrest/Restic snapshot yollarıyla eşleştirilir; eşleşmeyen uygulama verisi korunmuş sayılmaz. Veritabanı için tutarlı dışa aktarma veya kontrollü duraklatma gerekir.': 'Backup coverage is matched only against Backrest/Restic snapshot paths; unmatched application data is not considered protected. Consistent export or controlled pausing is required for databases.',
  'Bakım Merkezi': 'Maintenance Center',
  'Git Compose': 'Git Compose',
  'Geri yükle': 'Restore',
  'Yönetilen uygulama yok.': 'No managed applications.',
  'Yeniden doğrula': 'Verify again',
  'Yeniden dene': 'Retry',
  'Kurulumu geri al': 'Roll back install',
  'Günlükler': 'Logs',
  'İlk ayar gerekli': 'Initial setup required',
  'Sorun var': 'Problem',
  'Hazır': 'Ready',
  'Başlat': 'Start',
  'Durdur': 'Stop',
  'Yeniden Başlat': 'Restart',
  'Kaydet': 'Save',
  'Kapat': 'Close',
  'İptal': 'Cancel',
  'Düzenle': 'Edit',
  'Sil': 'Delete',
  'Yenile': 'Refresh',
  'Yükle': 'Upload',
  'İndir': 'Download',
  'Kopyala': 'Copy',
  'Bağla': 'Connect',
  'Bağla…': 'Connect…',
  'Bağlan': 'Connect',
  'Kur': 'Install',
  'Kaldır': 'Remove',
  'Güncelle': 'Update',
  'Genel': 'General',
  'Görünüm': 'Appearance',
  'Sistem': 'System',
  'Diskler': 'Disks',
  'Aygıtlar': 'Devices',
  'Klasörler': 'Folders',
  'Kullanıcılar': 'Users',
  'Kullanıcı Adı': 'Username',
  'Kullanıcı': 'User',
  'Parola': 'Password',
  'Şifre': 'Password',
  'Güvenlik': 'Security',
  'Güncellemeler': 'Updates',
  'Sistem & Diskler': 'System & Disks',
  'Uygulama Mağazası': 'App Store',
  'Uzak Masaüstü': 'Remote Desktop',
  'Hızlı Kontrol': 'Quick Check',
  'Kilitle': 'Lock',
  'Çıkış': 'Sign out',
  'Bildirimler': 'Notifications',
  'Bugün': 'Today',
  'Dün': 'Yesterday',
  'Yarın': 'Tomorrow',
  'Çevrimiçi': 'Online',
  'Çevrimdışı': 'Offline',
  'Özel': 'Custom',
  'Toplam Sorgu': 'Total Queries',
  'Engellenen': 'Blocked',
  'Ort. Süre': 'Avg. Time',
  'Son snapshot': 'Last snapshot',
  'Son snapshot:': 'Last snapshot:',
  'Yedek kapsamı eksik': 'Missing backup coverage',
  'yedekte': 'backed up',
  'Çekirdek': 'Cores',
  'çekirdek': 'cores',
  'kesinti': 'outages',
  'KESINTI': 'OUTAGES',
  'uygulama': 'apps',
  'aktif': 'active',
  'çevrimiçi': 'online',
  'çevrimdışı': 'offline',
  'boş': 'free',
  'kapalı': 'closed',
  'uygulaması': 'app',
  'platform': 'platform',
  'sürüm': 'version',
  'durum': 'status',
  'kaynak': 'source',
  'bağlantı': 'connection',
  'anahtar': 'key',
  'dışa aktarma': 'export',
  // Bakım Merkezi — kaynak yönetimi, özet ve güvenlik ekranları
  'Bakım bölümleri': 'Maintenance sections',
  'Yedek, güncelleme, güvenlik ve Git karşılaştırması': 'Backup, updates, security and Git comparison',
  'Bu ekran açıkken 60 saniyede bir yenilenir': 'Refreshes every 60 seconds while this screen is open',
  'Yenileniyor…': 'Refreshing…',
  'Son güncelleme': 'Last refresh',
  'otomatik': 'auto',
  'Otomatik yenileme açık': 'Auto-refresh on',
  'Kaynaklar': 'Sources',
  'Yedek kaynağı': 'Backup source',
  'Yedek kaynakları': 'Backup sources',
  'Yeni yedek kaynağı': 'New backup source',
  'Yedek kaynağını düzenle': 'Edit backup source',
  'Kaynak ekle': 'Add source',
  'Kaynak adı': 'Source name',
  'Tür': 'Type',
  'Backrest adresi': 'Backrest URL',
  'Restic deposu': 'Restic repository',
  'Depo parolası': 'Repository password',
  'Depo parolası (varsa)': 'Repository password (if any)',
  'Kayıtlı parolayı temizle': 'Clear saved password',
  'Kayıtlı parola korunur; değiştirmek için yaz': 'Saved password is kept; type to replace',
  'Etkin': 'Enabled',
  'Devre dışı': 'Disabled',
  'Test et': 'Test',
  'Test ediliyor…': 'Testing…',
  'Kaynak tanımlı değil.': 'No backup source configured.',
  'Kaynak tanımlı değil. Backrest veya Restic kaynağı ekleyin.': 'No backup source configured. Add a Backrest or Restic source.',
  'Kaynaklar yükleniyor…': 'Loading sources…',
  'Kaynaklar yüklenemedi.': 'Sources could not be loaded.',
  'Kaynak kaydedilemedi': 'Could not save source',
  'Yedek kaynağı eklendi': 'Backup source added',
  'Yedek kaynağı güncellendi': 'Backup source updated',
  'Yedek kaynağı kaldırıldı': 'Backup source removed',
  'Yedek kaynağını kaldır': 'Remove backup source',
  'Bağlantı testi başarısız': 'Connection test failed',
  'Tanımlı değil': 'Not configured',
  'Kaynak başına durum aşağıda': 'Per-source status below',
  'Kaynaklar sekmesinden ekleyin': 'Add one in the Sources tab',
  'Verisi kanıtlanmamış uygulama var': 'Some data is not proven covered',
  'Tüm uygulama verileri kapsanıyor': 'All application data is covered',
  'Son başarılı geri yükleme': 'Last successful restore',
  'Henüz yok': 'None yet',
  'Ayrı hedefe geri yükleme geçmişi': 'History of restores to a separate target',
  'Kapsam nasıl hesaplanır?': 'How is coverage calculated?',
  'Yedek kapsamı yalnız yapılandırılmış Backrest/Restic snapshot yollarıyla eşleştirilir; eşleşmeyen uygulama verisi korunmuş sayılmaz. Veritabanı için tutarlı dışa aktarma veya kontrollü duraklatma gerekir.': 'Backup coverage is matched only against configured Backrest/Restic snapshot paths; unmatched application data is not considered protected. Consistent export or controlled pausing is required for databases.',
  'Kaynak': 'Source',
  'erişilemedi': 'unreachable',
  'sağlıklı': 'healthy',
  'Eksik': 'Missing',
  'Servisler': 'Services',
  'Kaynak:': 'Source:',
  'Rapor': 'Report',
  'Veri kaynağı': 'Data source',
  'Destek durumu': 'Support status',
  'Çalışan bağlama okunamadı; kapsam doğrulanamadı.': 'Running mount could not be read; coverage could not be verified.',
  'Veri bağlaması yok': 'No data mounts',
  'veri bağlaması': 'data mounts',
  'ayrı hedefe geri yükle': 'restore to a separate target',
  'Ayrı hedefe geri yükle': 'Restore to separate target',
  'Vazgeç': 'Cancel',
  'Hedef klasör (mutlak, boş)': 'Target folder (absolute, empty)',
  'Yönetici parolası': 'Administrator password',
  'Geri yükleniyor...': 'Restoring…',
  'Bu bağlantı için snapshot bilgisi yok': 'No snapshot information for this link',
  'Etkin veri ezilmez. Hedef mevcut dolu bir klasörse istek reddedilir; üzerine yazmak ayrı bir karardır.': 'Live data is not overwritten. If the target is an existing non-empty folder the request is refused; overwriting is a separate decision.',
  'Geri yükleme yerel restic ile yapılır ve başarılı/başarısız sonuç kayda geçer. Parola sunucuda yalnız doğrulama için kullanılır, kaydedilmez.': 'Restore runs with local restic and the result is recorded whether it succeeds or fails. The password is used only for verification and is not stored.',
  'Güncelleme bekleyen proje': 'Projects with pending updates',
  'İmaj taraması': 'Image scan',
  'Varsayılan kural': 'Default policy',
  'Yalnız bildir': 'Notify only',
  'Güncelleme bekleyen proje yok.': 'No projects with pending updates.',
  'Etkilenen servisler': 'Affected services',
  'Katalog sürümü': 'Catalog version',
  'İmaj digest değişti': 'Image digest changed',
  'Sürüm notu yayınlanmadı.': 'Release notes were not published.',
  'Yedek kontrolü': 'Backup check',
  'Yedek kapsandı': 'Backup covered',
  'Yedek durumu okunamadı': 'Backup status could not be read',
  'Backrest kapsamı doğrulandı': 'Backrest coverage verified',
  'Güncelleniyor...': 'Updating…',
  'Uygulamayı güncelle': 'Update application',
  'Güncelleme sonrası': 'After update',
  'Güncelleme başarısız': 'Update failed',
  'Açık uyarı yok': 'No open warnings',
  'dikkat': 'warnings',
  'Dikkat': 'Warning',
  'bilgi': 'info',
  'Bilgi': 'Info',
  'uygun': 'OK',
  'Uygun': 'OK',
  'yapılandırma': 'configuration',
  'hesap': 'account',
  'bulgusu': 'findings',
  'yapılandırma/hesap bulgusu': 'configuration/account findings',
  'Güvenlik güncellemesi': 'Security updates',
  'Yeniden başlatma': 'Reboot',
  'Bekliyor': 'Pending',
  'Gerekmiyor': 'Not required',
  'İşletim sistemi': 'Operating system',
  'Bilinmiyor': 'Unknown',
  'Destek ve paket ayrıntıları': 'Support and package details',
  'Bekleyen güvenlik paketleri': 'Pending security packages',
  'Uygulama imajları': 'Application images',
  'Taranmadı': 'Not scanned',
  'Rapor bağlı': 'Report available',
  'Rapor eski': 'Stale report',
  'Yerel Trivy raporu yok; güvenlik açığı durumu bilinmiyor.': 'No local Trivy report; vulnerability status is unknown.',
  'Düzeltme ve doğrulama': 'Fix and verification',
  'Düzeltme': 'Fix',
  'Doğrulama': 'Verify',
  'Bulgular': 'Findings',
  'Yapılandırma ve hesap': 'Configuration and account',
  'Bulgu yok.': 'No findings.',
  'Güncel': 'Current',
  'Eski': 'Stale',
  'Kritik': 'Critical',
  'Yüksek': 'High',
  'Orta': 'Medium',
  'Düşük': 'Low',
  'Hata': 'Error',
  'veritabanı için tutarlı dışa aktarma veya kontrollü duraklatma gerekir': 'consistent export or controlled pausing is required for databases',
  'Tilki': 'Fox', 'Kedi': 'Cat', 'Panda': 'Panda', 'Koala': 'Koala', 'Baykuş': 'Owl',
  'Penguen': 'Penguin', 'Kurbağa': 'Frog', 'Tavşan': 'Rabbit', 'Hamster': 'Hamster', 'Ahtapot': 'Octopus',
  'Hesabım ayarları': 'My Account settings',
  'Kendi hesabın: profil bilgileri, resim ve oturum özeti.': 'Your account: profile details, picture and session summary.',
  'Değişiklikler yalnız kendi hesabına uygulanır.': 'Changes apply only to your own account.',
  'Oturumları gör': 'View sessions',
  'Seçilen erişim': 'Selected access',
  'Seçim yok': 'No selection',
  'Klasör seçilmezse kullanıcı Dosyalar uygulamasında hiçbir klasöre erişemez.': 'If no folder is selected, the user cannot access any folder in the Files app.',
  'Kutuyu işaretle: seçilen klasör ve alt klasörleri kapsar. Okla alt klasörleri aç veya kapat.': 'Checking the box covers the selected folder and its subfolders. Use the arrow to expand or collapse subfolders.',
  'Temizle': 'Clear',
  'klasör': 'folder',
  'kural': 'rule',
  'son giriş': 'last login',
  'Tüm dosyalar': 'All files',
};

// Multi-word fragments that can occur inside dynamically assembled text nodes.
const PHRASES = [
  ['son giriş', 'last login'],
  ['etkin oturum', 'active session'],
  ['veri bağlaması', 'data mounts'],
  ['Yedek kapsamı eksik', 'Missing backup coverage'],
  ['kapsam dışı', 'not covered'],
  ['Toplam Sorgu', 'Total Queries'],
  ['Ort. Süre', 'Avg. Time'],
  ['son snapshot', 'last snapshot'],
  ['Son snapshot', 'Last snapshot'],
  ['Yedek & Geri Dönüş', 'Backup & Restore'],
  ['çevrimiçi sistem', 'online system'],
  ['km/sa', 'km/h'],
  ['çevrimiçi', 'online'],
  ['çevrimdışı', 'offline'],
].sort((a, b) => b[0].length - a[0].length);

const WORD_LOOKUP = new Map();
for (const [k, v] of Object.entries(EN_TEXT)) {
  if (!/\s/.test(k) && k.length >= 2 && /^[A-Za-zÇĞİÖŞÜçğıöşü]+$/.test(k)) WORD_LOOKUP.set(k, v);
}
for (const [k, v] of Object.entries(OVERRIDES)) {
  if (!/\s/.test(k) && /^[A-Za-zÇĞİÖŞÜçğıöşü]+$/.test(k)) WORD_LOOKUP.set(k, v);
}

const ATTRS = ['placeholder', 'title', 'aria-label', 'aria-placeholder', 'alt'];
const SKIP = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEXTAREA', 'CODE', 'PRE']);
const SKIP_SEL = '.file-name, .cw-notes-preview, .xterm, .docker-name, .docker-image, [data-no-i18n]';
let started = false;
let busy = false;

function isSkippedEl(el) {
  return !el || SKIP.has(el.tagName) || !!el.matches?.(SKIP_SEL) || !!el.closest?.(SKIP_SEL);
}

function translateValue(raw) {
  if (!raw) return null;
  const core = raw.replace(/\s+/g, ' ').trim();
  if (!core) return null;
  return OVERRIDES[core] ?? EN_TEXT[core] ?? null;
}

function translateLoose(raw) {
  const core = raw.replace(/\s+/g, ' ').trim();
  // Only handle dynamically assembled nodes (counts, status lines, key/value rows).
  if (!/[\d:]|·|\//.test(core)) return null;
  let out = core;
  for (const [tr, en] of PHRASES) {
    if (out.includes(tr)) out = out.split(tr).join(en);
  }
  const colon = out.indexOf(':');
  if (colon > 0) {
    const prefix = out.slice(0, colon).trim();
    const pv = OVERRIDES[prefix] ?? EN_TEXT[prefix] ?? EN_TEXT[prefix + ':'];
    if (pv) out = pv.replace(/:$/, '') + out.slice(colon);
  }
  out = out.replace(/[A-Za-zÇĞİÖŞÜçğıöşü]+/g, (tok) => {
    const direct = OVERRIDES[tok] ?? WORD_LOOKUP.get(tok);
    if (direct) return direct;
    const lower = tok.toLowerCase();
    if (lower !== tok) {
      const lv = OVERRIDES[lower] ?? WORD_LOOKUP.get(lower);
      if (lv) return lv[0].toUpperCase() + lv.slice(1);
    }
    return tok;
  });
  out = out.replace(/\b([2-9]|[1-9]\d+) folder\b/g, '$1 folders');
  out = out.replace(/\b([2-9]|[1-9]\d+) active session\b/g, '$1 active sessions');
  return out !== core ? out : null;
}

function translateText(node) {
  const s = node.nodeValue;
  if (!s || !s.trim()) return;
  const m = s.match(/^(\s*)([\s\S]*?)(\s*)$/);
  if (!m) return;
  let out = translateValue(m[2]);
  if (out === null) out = translateLoose(m[2]);
  if (out !== null && out !== m[2]) node.nodeValue = m[1] + out + m[3];
}

function translateAttrs(el) {
  for (const name of ATTRS) {
    const val = el.getAttribute?.(name);
    if (!val) continue;
    const out = translateValue(val);
    if (out !== null && out !== val) el.setAttribute(name, out);
  }
}

function walk(node) {
  if (!node) return;
  if (node.nodeType === 3) { if (!isSkippedEl(node.parentElement)) translateText(node); return; }
  if (node.nodeType !== 1) return;
  if (SKIP.has(node.tagName) || node.matches?.(SKIP_SEL)) return;
  translateAttrs(node);
  for (const c of node.childNodes) walk(c);
}

function active() { return document.documentElement.lang === 'en'; }

export function localizeExtra(root = document.body) {
  if (!active() || !root) return;
  busy = true;
  try { walk(root); } finally { busy = false; }
}

export function initExtraI18n() {
  if (started || typeof MutationObserver === 'undefined') return;
  started = true;
  const obs = new MutationObserver((mutations) => {
    if (busy || !active()) return;
    busy = true;
    try {
      for (const m of mutations) {
        if (m.type === 'characterData') {
          if (!isSkippedEl(m.target.parentElement)) translateText(m.target);
        } else if (m.type === 'attributes' && m.target.nodeType === 1) {
          if (!isSkippedEl(m.target)) translateAttrs(m.target);
        } else {
          for (const n of m.addedNodes) {
            if (n.nodeType === 3 && isSkippedEl(n.parentElement)) continue;
            if (n.nodeType === 1 && isSkippedEl(n)) continue;
            walk(n);
          }
        }
      }
    } finally { busy = false; }
  });
  obs.observe(document.body, {
    childList: true, subtree: true, characterData: true,
    attributes: true, attributeFilter: ATTRS,
  });
  if (active()) localizeExtra(document.body);
}
