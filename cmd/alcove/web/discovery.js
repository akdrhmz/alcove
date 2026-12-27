// Intent labels are derived from the catalog's automatic categories. The
// available shortcuts and their counts follow whatever currently exists in
// the enabled sources; no per-app lists live in the UI.
export const collectionMeta = [
  ['photos', 'image', 'Fotoğraflarımı sakla', 'Fotoğraf, albüm ve galeri', 'Fotoğraflar'],
  ['media', 'play', 'Film ve müzik', 'Film, dizi, müzik ve indirme', 'Film & müzik'],
  ['security', 'lock', 'Şifrelerimi sakla', 'Parola, kasa ve giriş güvenliği', 'Şifreler'],
  ['network', 'shield', 'Ağımı yönet', 'DNS, reklam engelleme ve proxy', 'Ağ'],
  ['storage', 'cloud', 'Dosyalarımı sakla', 'Bulut depolama ve dosya paylaşımı', 'Dosyalar'],
  ['monitoring', 'activity', 'Sunucumu izle', 'İzleme, günlük ve sağlık', 'Sunucu'],
  ['smarthome', 'home', 'Evimi yönet', 'Akıllı ev ve ev otomasyonu', 'Akıllı ev'],
  ['productivity', 'file', 'Evraklarımı düzenle', 'Belge, not ve üretkenlik', 'Evraklar'],
  ['ai', 'star', 'Yapay zekâ araçları', 'Yerel modeller ve sohbet', 'Yapay zekâ'],
  ['tools', 'box', 'Araçlar', 'Günlük yardımcı uygulamalar', 'Araçlar'],
];

export function collectionsFor(apps) {
  const counts = new Map();
  for (const a of apps || []) {
    const c = String(a.category || 'tools').toLowerCase();
    counts.set(c, (counts.get(c) || 0) + 1);
  }
  return collectionMeta
    .filter(([id]) => id !== 'tools' && counts.get(id))
    .map(([id, ic, title, desc, short]) => ({ id, ic, title, desc, short: short || title, count: counts.get(id) }));
}

// A concrete use case and the first decision before or after setup.
export const guides = {
  immich: ['Telefondaki fotoğrafları albümlerde topla, tarihe göre bul.', 'Bu şablon yeni kurulum içindir. Eski veritabanını taşımaz. Yüz ve nesne arama için ek hizmet gerekir. Arşiv alanını kontrol et. Alcove veritabanı parolasını kurulumda üretir ve yöneticiye açık Compose dosyasında saklar. Ayrı bir yedek tut.'],
  nextcloud: ['Fotoğrafları ve diğer dosyaları ailenle klasörler hâlinde paylaş.', 'Yeterli alan ayır. İlk açılışta yönetici hesabı oluştur.'],
  syncthing: ['Bir klasörü telefon ve bilgisayar arasında güncel tut.', 'Cihazları eşleştir. Silinen dosyalar da eşitlenebilir. Bu, bağımsız bir yedek değildir.'],
  jellyfin: ['Kendi filmlerini televizyondan izle, kaldığın yerden devam et.', 'Medya klasörü alanına mevcut film klasörünü yaz (örn. /srv/filmler); boş bırakılırsa jellyfin_media birimi kullanılır.'],
  navidrome: ['Müzik arşivini telefondan albüm albüm dinle.', 'Müziklerini içeren klasörü bağla.'],
  'paperless-ngx': ['Taranmış belgelerin içindeki kelimelerle eski faturalarını bul.', 'Belgeler için alan ayır. İlk kullanıcıyı ayrıca oluşturman gerekebilir.'],
  'stirling-pdf': ['PDF sayfalarını ayır, birleştir veya dosya boyutunu küçült.', 'Özel evrakları yüklemeden önce erişim ayarlarını incele.'],
  filebrowser: ['Tarayıcıdan dosya yükle ve paylaşım bağlantısı oluştur.', 'Yalnızca paylaşmak istediğin klasörleri bağla.'],
  openlist: ['Google Drive, OneDrive, S3 ve WebDAV depolarını tek ekranda topla.', 'İlk açılışta yönetici parolasını loglardan al ve güvenli değiştir.'],
  'actual-budget': ['Ev bütçeni planla, harcamalarını kategorilere ayır.', 'İlk açılışta parolanı belirle ve bütçe oluştur.'],
  homeassistant: ['Işıkları gün batımında aç, evdeki sensörleri tek ekrandan izle.', 'İlk açılışta ev cihazlarını ekle. Bazı cihazlar ek ağ ayarı ister.'],
  adguardhome: ['Ev ağındaki cihazlarda reklam ve izleyici isteklerini engelle.', 'DNS için 53, web erişimi için 8083 de gerekir. Mevcut DNS hizmetini kontrol et.'],
  vaultwarden: ['Parolalarını tek kasada tut, telefondan ve bilgisayardan eriş.', 'Kullanmadan önce güvenli bir HTTPS adresi ayarla.'],
  npm: ['Uygulamalarını port numarası yerine alan adıyla aç.', '80 ve 443 portlarını da kullanır. Mevcut web sunucunla çakışabilir.'],
  'uptime-kuma': ['Siten açılmadığında haber al.', 'İzleyeceğin adresleri ve bildirim kanalını ekle.'],
  dozzle: ['Bir uygulamanın neden durduğunu canlı kayıtlardan araştır.', 'Docker soketine erişir. Yalnızca güvendiğin yöneticilere aç.'],
  homepage: ['Sık açtığın hizmetleri tek başlangıç sayfasında topla.', 'Docker soketine erişir. Göstereceğin hizmetleri yapılandır.'],
  portainer: ['Konteynerlerini, ağlarını ve disk birimlerini yönet.', 'Docker soketine yönetici erişimi verir. İlk yönetici hesabını oluştur.'],
  qbittorrent: ['İndirmelerini bilgisayar kapalıyken de sunucuda sürdür.', 'İndirme klasörünü ve 6881 portunu kontrol et.'],
  'open-webui': ['Bir sohbet ekranından farklı yapay zekâ modellerini kullan.', 'Bir model hizmeti bağla. Şablon modeli kurmaz.'],
  n8n: ['Tekrarlanan işleri uygulamalar arasında otomatikleştir.', 'Bağlayacağın hesapların izinlerini ve erişim adresini kontrol et.'],
  memos: ['Kısa notlarını ve fikirlerini etiketlerle düzenle.', 'İlk hesabını oluştur. Notların paylaşım ayarını kontrol et.'],
  beszel: ['Sunucundaki işlemci ve bellek kullanımını zaman içinde izle.', 'Takip edeceğin sunucuya izleme ajanı bağla.'],
  freshrss: ['Sevdiğin sitelerin haberlerini tek yerde oku.', 'İlk kurulumu tamamla ve takip edeceğin RSS adreslerini ekle.'],
  'it-tools': ['QR kod oluştur, metin dönüştür veya JSON dosyasını düzenle.', 'Tarayıcıdan açıp kullanacağın aracı seç.'],
  webtop: ['Tarayıcıda bir Linux masaüstü aç.', 'Şablon ek sistem izinleri ister. Erişimi ve izinleri incele.'],
  guacamole: ['Windows/XRDP (3389), VNC ve SSH bağlantılarını tarayıcıdan yönet.', 'guacd ile birlikte çalışır. Kimlik doğrulama ve erişim ayarlarını yapılandır.'],
};

// Map everyday words to the same automatic categories the catalog uses.
// App membership is never listed here; new catalog entries inherit it.
const topics = [
  [/\b(fotograf\w*|resim\w*|album\w*|galeri\w*|photos?)\b/, ['@photos'], /\b(fotograf\w*|resim\w*|galeri\w*|photos?)\b/],
  [/\b(medya|film\w*|dizi\w*|muzik\w*|sarki\w*|televizyon\w*|video\w*)\b/, ['@media']],
  [/\b(evrak\w*|belge\w*|fatura\w*|pdf\w*)\b/, ['@productivity']],
  [/\b(ev isleri|evimi yonet|akilli ev|ev)\b/, ['@smarthome']],
  [/\b(sifre\w*|parola\w*|kasa|guvenlik)\b/, ['@security'], /\b(sifre\w*|parola\w*|kasa|password\w*|vault\w*)\b/],
  [/\b(reklam\w*|pihole|adguard|ag\w*|network)\b/, ['@network']],
  [/\b(indir\w*|torrent\w*)\b/, ['@media']],
  [/\b(sunucu\w* izle\w*|izleme|monitoring)\b/, ['@monitoring']],
  [/\b(bulut\w*|depolama\w*|cloud|dosya\w*)\b/, ['@storage']],
  [/\b(yapay zeka|ai|llm|sohbet)\b/, ['@ai'], /\b(yapay zeka|ollama|openai|llm|ai)\b/],
  [/\b(butce\w*|harcama\w*|not\w*)\b/, ['@productivity']],
];

// Match package IDs, not partial titles. Preserve editions (e.g. jellyfin_nvidia).
const aliases = new Map([
  ['casaos:nginxproxymanager', 'npm'], ['umbrel:nginx-proxy-manager', 'npm'],
  ['umbrel:home-assistant', 'homeassistant'], ['umbrel:file-browser', 'filebrowser'],
  ['umbrel:adguard-home', 'adguardhome'], ['runtipi:adguard', 'adguardhome'],
  ['umbrel:actual', 'actualbudget'],
]);

const fold = s => s.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').replaceAll('ı', 'i').trim();
const compact = s => fold(s).replace(/[^a-z0-9]/g, '');

export function groupApps(apps) {
  const groups = new Map();
  for (const a of apps) {
    const id = a.id.toLowerCase();
    // "Actual Budget" (CasaOS) and "actual-budget" (Runtipi) are one app.
    const key = aliases.get(`${a.source}:${id}`) || compact(id) || id;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(a);
  }
  return [...groups.values()];
}

// Rank only comparable stable numeric versions. Keep vendor tags as labels.
export function newestIndex(versions) {
  let best = -1, parts;
  versions.forEach((v, i) => {
    if (!/^v?\d{1,12}(?:\.\d{1,12}){1,3}$/i.test(v)) return;
    const next = v.replace(/^v/i, '').split('.').map(Number);
    let diff = 0;
    for (let j = 0; parts && !diff && j < 4; j++) diff = (next[j] || 0) - (parts[j] || 0);
    if (best < 0 || diff > 0) { best = i; parts = next; }
  });
  return best;
}

export function storeMatcher(query) {
  const q = fold(query);
  if (!q) return () => true;
  const matched = topics.filter(([pattern]) => pattern.test(q));
  const cats = new Set(matched.flatMap(([, keys]) => keys).filter(k => k.startsWith('@')).map(k => k.slice(1)));
  const textPatterns = matched.map(([, , textRe]) => textRe).filter(Boolean);
  return a => {
    if (cats.has(String(a.category || '').toLowerCase())) return true;
    const hay = fold([a.id, a.name, a.category, a.image, a.summary, a.tagline_tr, a.tagline_en,
      a.desc_tr, a.desc_en, guides[a.id]?.[0]].join(' '));
    return hay.includes(q) || textPatterns.some(re => re.test(hay));
  };
}

// Auto-detection is deliberately exact and advisory. A project is offered as
// a candidate only when its project/service/directory name or an image
// repository matches the catalog identity; the user still confirms the link.
const genericServiceNames = new Set(['app', 'web', 'server', 'main', 'api', 'db', 'database', 'redis', 'worker', 'proxy', 'frontend', 'backend', 'nginx']);
const genericImageNames = new Set(['server', 'app', 'web', 'main', 'proxy', 'database', 'db', 'redis']);
const candidateLabelKeys = new Set(['alcove.app', 'alcove.app_id', 'selfh.st/app', 'org.opencontainers.image.title']);

function imageRepository(image) {
  let raw = String(image || '').trim().toLowerCase().split('@')[0];
  const slash = raw.lastIndexOf('/');
  const colon = raw.lastIndexOf(':');
  if (colon > slash) raw = raw.slice(0, colon);
  return raw;
}

function imageKeys(image) {
  const repo = imageRepository(image);
  if (!repo) return [];
  return [compact(repo), compact(repo.split('/').pop())].filter(k => k && !genericImageNames.has(k));
}

function appIdentity(app) {
  const keys = new Set([compact(app.id), compact(app.name)]);
  for (const key of imageKeys(app.image)) keys.add(key);
  keys.delete('');
  return keys;
}

export function storeCandidates(group, stacks, containers) {
  const apps = (group || []).filter(Boolean);
  const eligible = (stacks || []).filter(s => s && s.selection && !s.managed && !s.install);
  if (!apps.length || !eligible.length) return [];
  const found = [];
  for (const stack of eligible) {
    const names = new Set([compact(stack.name)]);
    const images = new Set();
    const addPath = (p) => {
      const parts = String(p || '').split(/[\\/]+/).filter(Boolean);
      if (parts.length) names.add(compact(parts.at(-1)));
    };
    addPath(stack.external_compose_path ? String(stack.external_compose_path).replace(/[\\/][^\\/]+$/, '') : '');
    for (const c of containers || []) {
      if (!c || c.compose_project !== stack.name) continue;
      for (const key of imageKeys(c.image)) images.add(key);
      const service = compact(c.compose_service);
      if (service && !genericServiceNames.has(service)) names.add(service);
      for (const [k, v] of Object.entries(c.labels || {})) {
        if (candidateLabelKeys.has(String(k).toLowerCase())) {
          const label = compact(v);
          if (label) names.add(label);
        }
      }
      addPath(c.labels?.['com.docker.compose.project.working_dir']);
    }
    for (const app of apps) {
      const keys = appIdentity(app);
      let basis = '';
      for (const key of keys) if (names.has(key)) { basis = 'name'; break; }
      if (!basis) for (const key of keys) if (images.has(key)) { basis = 'image'; break; }
      if (basis) { found.push({ stack, app, basis }); break; }
    }
  }
  return found;
}
