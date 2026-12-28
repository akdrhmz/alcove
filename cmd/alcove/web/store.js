import { api, closeModal, confirmDialog, loadCoreData, pollJobsNow, render, showModal, startFastJobPoll, toast } from "./app.js?v=pkg232";
import { customSourceId, normalizeCustomStoreSources, normalizeCustomStoreURL, persistPrefs } from "./settings.js?v=pkg232";
import { openStackModal } from "./docker.js?v=pkg232";
import { openWin } from "./desktop.js?v=pkg232";
import { formatPortList, inspectComposeDevices, inspectComposePorts } from "./compose-check.js?v=pkg232";
import { $modalRoot, appURL, esc, failedIconURLs, fmtBytes, isWinVisible, loadedIconURLs, state, t, uiLocale } from "./state.js?v=pkg232";
import { collectionMeta, collectionsFor, groupApps, guides, newestIndex, storeCandidates, storeMatcher } from "/discovery.js?v=pkg232";
import { icon } from "/icons.js?v=pkg232";

const storeNames = { curated: 'Alcove', casaos: 'CasaOS', umbrel: 'Umbrel', runtipi: 'Runtipi' };

// Optional host-folder overrides for primary data volumes. Must match
// internal/catalog/datadir.go's appDataDirFields table.
const APP_DATA_FIELDS = {
  jellyfin: { label: 'Medya klasörü (isteğe bağlı)', placeholder: '/srv/filmler', help: 'Mevcut film/dizi arşivini bağla. Boş bırakılırsa adlandırılmış birim kullanılır.', volume: 'jellyfin_media', target: '/media' },
  immich: { label: 'Kütüphane klasörü (isteğe bağlı)', placeholder: '/srv/fotograflar', help: 'Yüklenen fotoğraf/videolar bu ana makine klasöründe tutulur. Boş bırakılırsa adlandırılmış birim kullanılır.', volume: 'immich_upload', target: '/data' },
  navidrome: { label: 'Müzik klasörü (salt okunur)', placeholder: '/srv/muzik', help: 'Mevcut müzik arşivini salt okunur bağlar; uygulama bu klasörü değiştiremez.', volume: 'navidrome_music', target: '/music', ro: true },
  qbittorrent: { label: 'İndirme klasörü (isteğe bağlı)', placeholder: '/srv/indirilenler', help: 'İndirilen dosyaların tutulacağı ana makine klasörü.', volume: 'qbittorrent_downloads', target: '/downloads' },
  'paperless-ngx': { label: 'Belge arşivi (media) klasörü', placeholder: '/srv/belgeler', help: 'Taranan belgelerin arşiv kopyası bu klasörde tutulur; tüketilen dosyalar ayrı birimde kalır.', volume: 'paperless_media', target: '/usr/src/paperless/media' },
  homeassistant: { label: 'Yapılandırma klasörü', placeholder: '/srv/homeassistant', help: 'Home Assistant yapılandırmasını ana makinede görünür tutar.', volume: 'homeassistant_config', target: '/config' },
  openlist: { label: 'Veri klasörü', placeholder: '/srv/openlist', help: 'OpenList veritabanı ve ayarları için ana makine klasörü.', volume: 'openlist_data', target: '/opt/openlist/data' },
  vaultwarden: { label: 'Veri klasörü', placeholder: '/srv/vaultwarden', help: 'Kasa veritabanı ve ekleri bu klasörde tutulur; yedeğe dahil etmeyi unutma.', volume: 'vaultwarden_data', target: '/data' },
  'open-webui': { label: 'Veri klasörü', placeholder: '/srv/open-webui', help: 'Sohbet geçmişi ve modeller için ana makine klasörü.', volume: 'open_webui_data', target: '/app/backend/data' },
  memos: { label: 'Veri klasörü', placeholder: '/srv/memos', help: 'Notlar ve ekler için ana makine klasörü.', volume: 'memos_data', target: '/var/opt/memos' },
  'actual-budget': { label: 'Veri klasörü', placeholder: '/srv/butce', help: 'Bütçe veritabanı için ana makine klasörü.', volume: 'actual_data', target: '/data' },
  n8n: { label: 'Veri klasörü', placeholder: '/srv/n8n', help: 'İş akışları ve kimlik bilgileri bu klasörde tutulur; erişimi sınırla.', volume: 'n8n_data', target: '/home/node/.n8n' },
};

function escapeRegExp(s) {
  return String(s).replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}
const storeRelease = (p) => (p && (p.version || p.image?.split(':').at(-1))) || '';

// The store must not invent upstream facts. Only show values present in the
// catalog entry; every missing field is explicitly "bilinmiyor".
function storeMetadataLine(app, source = 'curated') {
  const known = (v) => String(v || '').trim() || 'bilinmiyor';
  const link = app.homepage || app.repo_url || app.source_url || app.repository || '';
  return [
    `Kimlik: ${known(app.id)}`,
    `Kaynak: ${sourceLabel(source) || 'bilinmiyor'}`,
    `Lisans: ${known(app.license || app.spdx)}`,
    `Yayıncı: ${known(app.publisher || app.author)}`,
    `Bakım durumu: ${known(app.maintenance || app.maintained)}`,
    `Kaynak bağlantısı: ${known(link)}`,
  ].join(' · ');
}

const communityLabels = { casaos: 'CasaOS', umbrel: 'Umbrel', runtipi: 'Runtipi' };
const builtinCommunitySources = ['casaos', 'umbrel', 'runtipi'];
const communitySourceInfo = { casaos: 'CasaOS uygulama kataloğu', umbrel: 'Umbrel uygulama kataloğu', runtipi: 'Runtipi uygulama kataloğu' };

function customStoreSources() {
  return normalizeCustomStoreSources(state.prefs?.store_custom_sources);
}
function customSourceDef(id) {
  return customStoreSources().find(s => s.id === id) || null;
}
function sourceLabel(id) {
  if (!id || id === 'curated') return 'Alcove';
  return storeNames[id] || customSourceDef(id)?.name || id;
}
// Community and custom sources are passive by default; prefs.enabled holds
// only the ones the user turned on. Alcove is always implicit.
function enabledCommunitySources() {
  const enabled = Array.isArray(state.prefs?.store_sources) ? state.prefs.store_sources : [];
  const ids = [...builtinCommunitySources, ...customStoreSources().map(s => s.id)];
  return ids.filter(id => enabled.includes(id));
}

const catalogDates = {};

function loadStore(refresh = false, retry = false) {
  const communitySources = enabledCommunitySources();
  const selected = state.storeSource;
  const sources = selected === 'all' ? communitySources : communitySources.filter(s => s === selected);
  for (const source of sources) {
    const force = refresh || (retry && !!state.communityErr[source] && !!state.communityCache[source]);
    if ((!force && state.communityCache[source]) || state.communityLoading[source]) continue;
    state.communityLoading[source] = true;
    state.communityErr[source] = '';
    const custom = customSourceDef(source);
    const path = custom
      ? `/api/catalog/custom?url=${encodeURIComponent(custom.url)}${force ? '&refresh=1' : ''}`
      : `/api/catalog/community?source=${source}${force ? '&refresh=1' : ''}`;
    api(path).then(res => {
      state.communityCache[source] = (res.items || []).map(a => ({ ...a, source, ...(custom ? { custom: true } : {}) }));
      catalogDates[source] = res.fetched_at;
      if (res.stale) state.communityErr[source] = 'Son kayıt gösteriliyor.';
    }).catch(err => { state.communityErr[source] = err.message; }).finally(() => {
      state.communityLoading[source] = false;
      if (!isWinVisible('store') || !['all', source].includes(state.storeSource)) return;
      if (state.storeSource === 'all' && communitySources.some(s => state.communityLoading[s])) return;
      if (!state.authenticated) return;
      const input = document.activeElement;
      const scroll = document.querySelector('.win-body')?.scrollTop || 0;
      const selection = input?.id === 'store-search' ? [input.selectionStart, input.selectionEnd] : null;
      const focus = input?.closest?.('.win-body') ? input.id || input.dataset?.ssrc : '';
      const inResults = input?.closest?.('.store-results, .store-grid, .store-pages');
      render();
      const field = document.getElementById(focus) || (input?.dataset?.ssrc && document.querySelector('[data-ssrc][aria-pressed=true]')) ||
        (inResults && document.querySelector('.store-results'));
      if (field) field.focus({ preventScroll: true });
      if (field && selection) field.setSelectionRange(...selection);
      const body = document.querySelector('.win-body');
      if (body) body.scrollTop = scroll;
    });
  }
  render();
}

// ---- Window 1: App Store (Curated + Community + URL Compose Import) ----
function projectNameError(name) {
  if (!/^[a-z0-9][a-z0-9_-]{0,47}$/.test(name)) return 'Proje adı küçük harf veya rakamla başlamalı. En fazla 48 karakter; küçük harf, rakam, - ve _ kullan.';
  return storeMatch(name) ? 'Bu ad kullanımda. Docker Studio’dan mevcut projeyi kontrol et veya başka bir ad seç.' : '';
}

function storeMatch(id) {
  const project = state.stacks.find(s => s.name === id);
  const container = state.containers.find(c => c.name === id);
  if (container || project?.total) return 'Ad eşleşmesi';
  if (project?.has_draft && !project.compose_path) return 'Taslak';
  return project ? 'Proje var' : '';
}

const installLabels = {
  running: 'Kurulu · Çalışıyor', stopped: 'Kurulu · Durdu', partial: 'Kısmen çalışıyor',
  missing: 'Konteyner bulunamadı', draft: 'Taslak', changed: 'Tanım değişti',
  demo: 'Demo · Proje kaydedildi', unknown: 'Durum bilinmiyor',
};

function storeProjects(group) {
  return state.stacks.filter(s => s.install && group.some(a =>
    s.install.source === (a.source || 'curated') && s.install.app_id === a.id));
}

function projectRow(s, dupAttr = '') {
  const status = s.install.status;
  const healthLine = status === 'running'
    ? (({ healthy: 'Sağlık denetimi geçti', starting: 'Başlatılıyor…', unhealthy: 'Sağlık denetimi başarısız' })[s.install.health] || 'Hazır olduğu doğrulanamadı')
    : '';
  const meta = [
    s.name,
    s.install.external ? 'Haricî · Alcove’dan yönetilebilir' : (s.install.template_version ? `Şablon: ${s.install.template_version}` : 'Şablon sürümü bilinmiyor'),
    healthLine,
    s.update_available ? `Güncelleme: ${s.current_version || '?'} → ${s.catalog_version || '?'}` : '',
    s.has_draft && s.compose_path ? 'Taslak var' : '',
  ].filter(Boolean).join(' · ');
  return `<div class="store-foot store-project-foot" title="${esc(meta)}">
      ${status === 'running' && s.web_port > 0 ? `<a class="btn btn-sm btn-primary" href="${esc(appURL(s.web_port))}" target="_blank" rel="noopener noreferrer">Aç</a>` : ''}
      ${s.update_available ? `<button class="btn btn-sm btn-primary" data-sact="update" data-sname="${esc(s.name)}">Güncelle</button>` : ''}
      ${status === 'stopped' && (s.compose_path || s.external_compose_path) ? `<button class="btn btn-sm btn-primary" data-sact="start" data-sname="${esc(s.name)}">Başlat</button>` : ''}
      ${s.install.external ? `${s.external_compose_path ? `<button class="btn btn-sm" data-sedit="${esc(s.name)}">Yönet</button>` : ''}<button class="btn btn-sm" data-unlink="${esc(s.install.id)}">Bağı kaldır</button>` : `<button class="btn btn-sm" data-sedit="${esc(s.name)}">Yönet</button>`}
      ${dupAttr ? `<button class="btn btn-sm" ${dupAttr} title="Başka kopya kur" aria-label="Başka kopya kur">Kopya</button>` : ''}
    </div>`;
}

function openProjectLink(group, linked, preset = {}) {
  const choices = state.stacks.filter(s => s.selection && !s.managed && !s.install);
  const title = linked ? 'Mağaza bağını kaldır' : 'Haricî projeyi bağla';
  const presetIndex = Number.isInteger(preset.appIndex) && preset.appIndex >= 0 ? preset.appIndex : 0;
  const fields = linked ? `<p><strong>${esc(linked.name)}</strong> mağaza kartından ayrılacak.</p>` : `
    <div class="field"><label for="link-package">Mağaza paketi</label>
      <select class="select" id="link-package">${group.map((a,i) => `<option value="${i}" ${i === presetIndex ? 'selected' : ''}>${esc(a.name)} · ${esc(sourceLabel(a.source || 'curated'))}</option>`).join('')}</select></div>
    <div class="field"><label for="link-project">Compose projesi</label>
      <select class="select" id="link-project"><option value="">Proje seç</option>${choices.map(s => `<option value="${esc(s.name)}" ${s.name === preset.project ? 'selected' : ''}>${esc(s.name)} · ${s.running}/${s.total} çalışıyor</option>`).join('')}</select></div>`;
  showModal(title, `${fields}<p class="store-info">Yalnızca mağaza kaydı değişir. Dosyalara ve konteynerlere dokunulmaz.</p>`,
    `<button class="btn" id="link-cancel">İptal</button><button class="btn btn-primary" id="link-apply" ${linked ? '' : 'disabled'}>${linked ? 'Bağı kaldır' : 'Bağla'}</button>`);
  const apply = document.getElementById('link-apply');
  const pick = document.getElementById('link-project');
  const cancel = document.getElementById('link-cancel');
  cancel.onclick = closeModal;
  (pick || cancel).focus();
  if (pick) pick.onchange = () => { apply.disabled = !pick.value; };
  if (pick) pick.onchange();
  apply.onclick = async () => {
    const target = linked || choices.find(s => s.name === pick.value);
    if (!target) return;
    const app = !linked && group[document.getElementById('link-package').value];
    const body = linked ? { project: linked.name, id: linked.install.id } :
      { project: target.name, selection: target.selection, source: app.source || 'curated', app_id: app.id };
    apply.disabled = true;
    try {
      await api('/api/catalog/links', { method: linked ? 'DELETE' : 'POST', body });
      if (apply.isConnected) closeModal();
      await loadCoreData();
      if (isWinVisible('store')) { state.storePage = 0; render(); document.querySelector('.store-results')?.focus(); }
      const current = state.stacks.find(s => s.name === target.name)?.install;
      const ok = !state.stacksError && (linked ? !current : current?.external && current.source === body.source && current.app_id === body.app_id);
      if (!ok) toast('Kayıt doğrulanamadı. Listeyi yenile.', 'err');
    } catch (err) { toast(err.message, 'err'); apply.disabled = false; }
  };
}

// Read only visible cards; share in-flight reads across search renders.
const pendingVersions = new Map();

async function showVersions(card) {
  const label = card.querySelector('.store-version');
  const buttons = [...card.querySelectorAll('[data-install], [data-cinstall]')];
  const versions = await Promise.all(buttons.map(b => {
    if (b.dataset.install) return label.dataset.tag;
    const path = `/api/catalog/community/${encodeURIComponent(b.dataset.csrc)}/${encodeURIComponent(b.dataset.cinstall)}/version`;
    if (!pendingVersions.has(path)) {
      pendingVersions.set(path, api(path).then(r => r.version || '').catch(() => '').finally(() => pendingVersions.delete(path)));
    }
    return pendingVersions.get(path);
  }));
  if (!card.isConnected) return;
  buttons.forEach((b, i) => {
    if (buttons.length > 1) b.lastElementChild.textContent = versions[i] || 'Bilinmiyor';
  });
  const best = newestIndex(versions);
  if (best < 0) {
    label.textContent = buttons.length === 1 && versions[0] ? `Etiket: ${versions[0]}` :
      versions.some(Boolean) ? 'Sürümler kıyaslanamıyor' : 'Sürüm bilinmiyor';
    return;
  }
  const title = versions.filter(v => newestIndex([v]) === 0).length > 1 ? 'En yüksek sürüm' : 'Paket sürümü';
  label.textContent = `${title}: ${versions[best]} · ${sourceLabel(buttons[best].dataset.csrc || 'curated')}`;
}

const versionObserver = new IntersectionObserver(entries => {
  for (const entry of entries) {
    if (!entry.isIntersecting || !entry.target.isConnected) continue;
    versionObserver.unobserve(entry.target);
    showVersions(entry.target);
  }
});

// Community list entries come from GitHub directory names and have no
// description. Fetch detail lazily for visible cards only and let the server
// cache it; cards without detail simply drop the placeholder.
const pendingDescriptions = new Map();
function cardDescriptionTargets(card) {
  const pairs = [];
  const add = (source, id) => {
    if (source && id && !pairs.some(([s, i]) => s === source && i === id)) pairs.push([source, id]);
  };
  add(card.dataset.csrcId, card.dataset.cid);
  card.querySelectorAll('[data-cinstall][data-csrc]').forEach(b => add(b.dataset.csrc, b.dataset.cinstall));
  return pairs;
}
async function fillDescription(card) {
  const el = card.querySelector('[data-cdesc]');
  if (!el) return;
  for (const [source, id] of cardDescriptionTargets(card)) {
    const path = `/api/catalog/community/${encodeURIComponent(source)}/${encodeURIComponent(id)}`;
    if (!pendingDescriptions.has(path)) {
      pendingDescriptions.set(path, api(path).then(r => r.description || '').catch(() => '').finally(() => pendingDescriptions.delete(path)));
    }
    const text = await pendingDescriptions.get(path);
    if (!card.isConnected) return;
    if (text) {
      el.textContent = text;
      el.classList.remove('is-loading');
      el.removeAttribute('data-cdesc');
      return;
    }
  }
  if (card.isConnected) {
    el.classList.remove('is-loading');
    el.removeAttribute('data-cdesc');
  }
}
const descObserver = new IntersectionObserver(entries => {
  for (const entry of entries) {
    if (!entry.isIntersecting || !entry.target.isConnected) continue;
    descObserver.unobserve(entry.target);
    fillDescription(entry.target);
  }
});

function renderStoreWindow() {
  if (!isWinVisible('store')) return '';
  const communitySources = enabledCommunitySources();
  let src = state.storeSource;
  if (!['all', 'curated', 'url', ...communitySources].includes(src)) { state.storeSource = 'all'; src = 'all'; }
  const all = src === 'all';
  const curated = src === 'curated';
  const list = all ? [...state.catalog, ...communitySources.flatMap(s => state.communityCache[s] || [])]
    : curated ? state.catalog : state.communityCache[src];
  const allUnique = all ? groupApps(list) : null;
  const sources = [
    ['all', `Tümü${allUnique ? ` (${allUnique.length})` : ''}`], ['curated', `Alcove (${state.catalog.length})`],
    ...communitySources.map(id => [id, state.communityCache[id] ? `${sourceLabel(id)} (${state.communityCache[id].length})` : sourceLabel(id)]),
    ['url', 'URL’den ekle'],
  ];
  const view = state.storeInstalledOnly ? 'installed' : 'discover';
  const viewTabs = `<div class="store-views" role="tablist" aria-label="Mağaza görünümü">
    <button class="pill ${view === 'discover' ? 'active' : ''}" role="tab" aria-selected="${view === 'discover'}" data-store-view="discover">Keşfet</button>
    <button class="pill ${view === 'installed' ? 'active' : ''}" role="tab" aria-selected="${view === 'installed'}" data-store-view="installed">Kurulu</button>
    <button class="pill store-src-manage" role="tab" aria-selected="false" id="btn-store-sources-view">${icon('settings', 14)} Kaynaklar</button>
  </div>`;
  const tabs = `<div class="store-source-bar"><div class="store-sources" role="group" aria-label="Kaynak">${sources.map(([id, label]) =>
    `<button class="pill ${src === id ? 'active' : ''}" aria-pressed="${src === id}" data-ssrc="${id}">${esc(label)}</button>`).join('')}</div>
    <select class="select store-source-select" id="store-source-select" aria-label="Kaynak">${sources.map(([id, label]) =>
      `<option value="${esc(id)}" ${src === id ? 'selected' : ''}>${esc(label)}</option>`).join('')}</select></div>`;
  const presentCats = new Set((allUnique || groupApps(list || [])).map(g => g[0]?.category || 'tools'));
  const catNames = { photos: 'Fotoğraflar', media: 'Medya', security: 'Güvenlik', network: 'Ağ', storage: 'Depolama', monitoring: 'İzleme', smarthome: 'Akıllı Ev', productivity: 'Üretkenlik', ai: 'Yapay Zekâ', tools: 'Araçlar' };
  const cats = [
    ['all', 'Tümü'], ...collectionMeta.filter(([id]) => presentCats.has(id)).map(([id]) => [id, catNames[id] || id]),
  ];

  if (state.storeSource === 'url') {
    return `
      ${viewTabs}
      ${tabs}
      <div class="panel panel-pad" style="max-width:760px">
        <h3 style="margin:0 0 8px;font-size:16px">${icon('link', 17)} Herhangi Bir GitHub / selfh.st Projesinden Compose İçe Aktar</h3>
        <p style="margin:0 0 16px;color:var(--fg-2);font-size:13px">
          <a href="https://selfh.st/apps/" target="_blank" rel="noopener noreferrer" style="color:var(--accent)">selfh.st/apps</a> üzerinde beğendiğin herhangi bir uygulamanın GitHub <code>docker-compose.yml</code> linkini yapıştır; Alcove indirip düzenleyebileceğin kurulum ekranına açsın.
        </p>
        <div style="display:flex;gap:8px;margin-bottom:12px;flex-wrap:wrap">
          <input class="input mono" id="import-url-inp" aria-label="Compose dosyasının adresi" style="flex:1;min-width:min(100%, 260px)" placeholder="https://github.com/owner/repo/blob/main/docker-compose.yml" />
          <button class="btn btn-primary" id="btn-import-url">${icon('download', 15)} Getir ve Önizle</button>
        </div>
        <div class="cell-sub">GitHub <code>/blob/</code> bağlantıları otomatik olarak <code>raw.githubusercontent.com</code> adresine çevrilir.</div>
      </div>
    `;
  }

  const unavailable = communitySources.filter(s => state.communityErr[s]).map(sourceLabel);
  const matches = storeMatcher(state.storeSearch);
  const registered = state.stacks.filter(s => s.install && (all || s.install.source === src));
  const groups = all ? groupApps(list) : (list || []).map(a => [a]);
  const live = s => ['running', 'stopped', 'partial'].includes(s.install.status);
  const items = groups.filter(group => (group.some(matches) || storeProjects(group).some(s => state.storeSearch.trim() && s.name.includes(state.storeSearch.trim().toLowerCase()))) &&
    (state.storeCategory === 'all' || group.some(a => a.category === state.storeCategory)) &&
    (!state.storeInstalledOnly || storeProjects(group).some(live)));
  const offline = registered.filter(s => !(list || []).some(a => (a.source || 'curated') === s.install.source && a.id === s.install.app_id) &&
    (!state.storeInstalledOnly || live(s)) && state.storeCategory === 'all' &&
    `${s.name} ${s.install.app_id}`.toLowerCase().includes(state.storeSearch.trim().toLowerCase()));
  const filtered = state.storeSearch.trim() || state.storeCategory !== 'all' || state.storeInstalledOnly;
  const installedQ = state.storeSearch.trim().toLowerCase();
  const installedList = state.storeInstalledOnly
    ? installedProjectList().filter((p) => !installedQ || `${p.name} ${p.image} ${p.source}`.toLowerCase().includes(installedQ))
    : [];
  const isEN = state.prefs.locale === 'en';
  const pageSize = 36;
  // A refreshed catalog can shrink while the last page is selected.
  state.storePage = Math.min(state.storePage, Math.max(0, Math.ceil(items.length / pageSize) - 1));
  const start = state.storePage * pageSize;
  let gridHTML = '';
  if (state.storeInstalledOnly) {
    gridHTML = installedList.length
      ? `<div class="store-grid">${installedList.map(renderInstalledCard).join('')}</div>`
      : `<p class="empty-state">${installedQ ? 'Kurulu projelerde eşleşme yok.' : 'Henüz kurulu proje bulunamadı.'}</p>`;
  } else if (!list && state.communityLoading[src]) {
    gridHTML = '<p role="status">Katalog yükleniyor…</p>';
  } else if (!list) {
    gridHTML = `<div class="empty-state"><h3>Katalog yüklenemedi</h3><p>${esc(state.communityErr[src] || '')}</p><button class="btn" id="btn-retry-comm">Tekrar dene</button></div>`;
  } else if (!items.length) {
    gridHTML = offline.length ? '' : `<p class="empty-state">${filtered ? 'Bu kaynakta eşleşme yok. Filtreleri temizle veya başka bir kaynağa geç.' : 'Bu kaynakta henüz uygulama yok.'}</p>`;
  } else {
    gridHTML = `
        <div class="store-grid">
          ${items.slice(start, start + pageSize).map(group => {
            const a = group[0];
            const source = sourceLabel(a.source || 'curated');
            const projects = storeProjects(group);
            const candidates = storeCandidates(group, state.stacks, state.containers);
            const installed = projects.some(s => ['running', 'stopped', 'partial'].includes(s.install && s.install.status));
            const pState = projects.find(s => s.install.status === 'running') || projects.find(s => ['stopped', 'partial'].includes(s.install.status));
            const badgeShort = pState ? (pState.install.status === 'running' ? 'Çalışıyor' : pState.install.status === 'stopped' ? 'Durdu' : 'Kısmi') : 'Kurulu';
            const badgeTitle = pState ? (installLabels[pState.install.status] || 'Kurulu') : 'Bu uygulama Kurulu';
            const match = !projects.length && group.map(p => storeMatch(p.id.toLowerCase())).find(Boolean);
            const desc = a.custom
              ? (isEN ? (a.desc_en || a.tagline_en) : (a.desc_tr || a.tagline_tr)) || ''
              : (a.source ? (a.summary || guides[a.id]?.[0]) : isEN ? a.desc_en : guides[a.id]?.[0] || a.desc_tr) || '';
            const logo = a.logo ? `https://cdn.jsdelivr.net/gh/selfhst/icons/svg/${a.logo}.svg` : a.icon_url;
            const primary = group.find(p => !p.source) || a;
            const tag = storeRelease(primary);
            const preview = p => p.custom
              ? `data-custinstall="${esc(p.id)}" data-custsrc="${esc(p.source)}"`
              : p.source ? `data-cinstall="${esc(p.id)}" data-csrc="${esc(p.source)}"` : `data-install="${esc(p.id)}"`;
            const linkable = state.stacks.some(s => s.selection && !s.managed && !s.install);
            const hasActions = group.length > 1 || !!candidates.length || linkable;
            const pkgs = group.map(p => ({ id: p.id, source: p.source || 'curated', custom: !!p.custom }));
            const catLabel = cats.find(([id]) => id === a.category)?.[1] || a.category || 'Diğer';
            const versionText = primary.version
              ? `Sürüm: ${esc(tag)}`
              : group.some(p => p.source) && !a.custom && group.length === 1 ? 'Sürüm aranıyor…' : `İmaj etiketi: ${esc(tag || 'bilinmiyor')}`;
            return `<article class="store-card" ${a.source && !a.custom ? `data-csrc-id="${esc(a.source)}" data-cid="${esc(a.id)}"` : ''}>
              <div class="store-head">
                <div class="store-icon ${esc(a.tone || 'sky')}">
                  <span class="tile-fallback-ic${logo && loadedIconURLs.has(logo) ? ' is-hidden no-fade' : ''}">${icon(a.icon || 'box', 24)}</span>
                  ${logo && !failedIconURLs.has(logo) ? `<img class="store-logo ${loadedIconURLs.has(logo) ? 'is-loaded no-fade' : 'is-loading'}" data-fallback-img="1" src="${esc(logo)}" alt="" loading="lazy" />` : ''}
                </div>
                <div class="store-head-text">
                  <div class="store-title-row">
                    <strong>${esc(a.name)}</strong>
                    ${installed ? `<span class="badge ok store-installed-badge" title="${esc(badgeTitle)}">${icon('check', 11)} ${esc(badgeShort)}</span>` : ''}
                  </div>
                  <div class="store-info">${esc(catLabel)} · ${group.length > 1 ? `${group.length} kaynak` : esc(source)}</div>
                </div>
                ${hasActions ? `<button type="button" class="btn btn-sm store-more" data-store-more data-store-group="${esc(JSON.stringify(pkgs))}" aria-label="Diğer işlemler: ${esc(a.name)}" title="Diğer işlemler">${icon('menu', 15)}</button>` : ''}
              </div>
              <p class="store-desc${desc ? '' : a.source && !a.custom ? ' is-loading' : ''}"${desc ? '' : a.source && !a.custom ? ' data-cdesc aria-hidden="true"' : ''}>${desc ? esc(desc) : ''}</p>
              <div class="store-version" data-tag="${esc(tag)}">${versionText}</div>
              ${projects.map(s => projectRow(s, group.length === 1 ? preview(a) : '')).join('')}
              ${projects.length ? '' : `<div class="store-foot">
                <span class="${match ? 'badge' : 'store-info'}">${match || (a.source ? (a.custom ? `Port: ${a.default_port}` : 'Topluluk') : `Web: ${a.default_port}`)}</span>
                ${group.length === 1 ? `<button class="btn btn-primary btn-sm" ${preview(a)}>${isEN ? 'Preview' : 'İncele'}</button>` : `<button class="btn btn-primary btn-sm" data-store-cmp="${esc(JSON.stringify(pkgs))}" title="${group.length} kaynağı karşılaştır">Kaynak seç</button>`}
              </div>`}
            </article>`;
          }).join('')}
        </div>
        ${items.length > pageSize ? (() => {
          const totalPages = Math.ceil(items.length / pageSize);
          return `<nav class="store-pages" aria-label="Sonuç sayfaları">
          <button class="btn" data-page="-1" ${start ? '' : 'disabled'}>Önceki</button>
          <span class="store-page-jump"><input id="store-page-input" class="store-page-input" type="number" inputmode="numeric" min="1" max="${totalPages}" value="${state.storePage + 1}" aria-label="Sayfa numarası" /><span class="store-page-total">/ ${totalPages}</span></span>
          <button class="btn" data-page="1" ${start + pageSize >= items.length ? 'disabled' : ''}>Sonraki</button>
        </nav>`;
        })() : ''}
      `;
  }

  const datedSources = communitySources.filter(s => (all || s === src) && catalogDates[s]);
  const syncDetail = datedSources.map(s => `${sourceLabel(s)} ${new Date(catalogDates[s]).toLocaleString(uiLocale())}${state.communityErr[s] ? ` (${t('cached')})` : ''}`).join(' · ');
  const latestSync = datedSources.length ? Math.max(...datedSources.map(s => Date.parse(catalogDates[s]) || 0)) : 0;
  const syncTime = latestSync
    ? new Date(latestSync).toLocaleTimeString(uiLocale(), { hour: '2-digit', minute: '2-digit' })
    : '';
  const syncCached = datedSources.some(s => !!state.communityErr[s]);
  const uniqueForIdeas = all ? allUnique : groupApps(list || []);

  return `
    ${viewTabs}
    ${tabs}
    <div class="store-controls panel">
      <div class="store-controls-row">
        <div class="search-box store-search-wrap">
          ${icon('search', 15)}
          <input class="input" id="store-search" aria-label="${all ? 'Tüm kaynaklarda ara' : 'Bu kaynakta ara'}" placeholder="${all || curated ? 'Ne yapmak istiyorsun? Örn. film izle' : 'Bu kaynakta ara'}" value="${esc(state.storeSearch)}" />
        </div>
        <div class="store-controls-filters">
          <select class="select store-cat-select" id="store-category" aria-label="Kategori">${cats.map(([id, lbl]) =>
            `<option value="${id}" ${state.storeCategory === id ? 'selected' : ''}>${id === 'all' ? 'Tüm kategoriler' : esc(lbl)}</option>`).join('')}</select>
          <button class="store-chip ${state.storeInstalledOnly ? 'active' : ''}" id="btn-store-inst" aria-pressed="${state.storeInstalledOnly}">${icon('box', 14)} Kurulu</button>
          <button class="store-chip store-refresh" id="store-refresh">${icon('refresh', 14)} Yenile</button>
        </div>
      </div>
    </div>
    ${all && communitySources.some(s => state.communityLoading[s]) ? '<div class="store-partial" role="status">Topluluk katalogları yükleniyor…</div>' :
      all && unavailable.length ? `<div class="store-partial" role="status">${esc(unavailable.join(', '))} yüklenemedi. Diğer kaynaklar kullanılabilir. <button class="btn btn-sm" id="btn-retry-comm">Tekrar dene</button></div>` : ''}
    ${syncTime ? `<div class="store-sync-line" title="${esc(syncDetail)}">${icon('clock', 12)} <span>Kaynaklar güncel · son yenileme ${esc(syncTime)}${syncCached ? ' · önbellek' : ''}</span></div>` : ''}
    ${!all && state.communityErr[src] && list ? '<p role="status">Yenilenemedi. Önceki liste gösteriliyor.</p>' : ''}
    ${(all || curated) && !filtered ? (() => {
      const collapsed = (() => { try { return localStorage.getItem('hc_store_ideas_collapsed') === '1'; } catch { return false; } })();
      const ideaItems = collectionsFor(uniqueForIdeas.map(g => g[0]));
      return `<section class="store-hero ${collapsed ? 'is-collapsed' : ''}">
      <button class="store-hero-toggle" id="btn-ideas-toggle" type="button" aria-expanded="${!collapsed}" aria-controls="store-ideas">
        <span class="store-hero-title"><span><h3>Ne yapmak istiyorsun?</h3><small>${ideaItems.length} kategori · otomatik</small></span>${icon('chevronDown', 18)}</span>
      </button>
      ${collapsed ? '' : `<div class="store-ideas" id="store-ideas">${ideaItems.map(c =>
        `<button data-idea-cat="${esc(c.id)}" aria-label="${esc(c.title)} (${c.count})"><span class="store-idea-ic">${icon(c.ic, 21)}</span><span class="store-idea-txt"><strong>${esc(c.title)}</strong><span class="store-idea-short">${esc(c.short)}</span><small>${esc(c.desc)}</small></span><span class="store-idea-count">${c.count}</span></button>`).join('')}</div>`}
    </section>`;
    })() : ''}
    <div class="store-results" tabindex="-1">
      <strong role="status">${items.length} uyumlu paket${state.storeInstalledOnly ? ` · ${installedList.length} kurulu uygulama` : ''}</strong>
      <span class="store-info">${list ? `${list.length} katalog kaydı` : ''} · ${state.stacks.filter(s => s.install && ['running', 'stopped', 'partial'].includes(s.install.status)).length} doğrulanmış kurulum</span>
      ${filtered ? '<button class="btn btn-sm" id="store-clear">Filtreleri temizle</button>' : ''}
    </div>
    ${state.stacksError ? '<p role="alert">Proje bilgisi alınamadı. Yenile ve tekrar dene.</p>' : ''}
    ${state.storeInstalledOnly ? '<p class="store-info">Kurulu Compose projeleri ve tekil konteynerler; mağaza kaydı olmayan haricî kurulumlar da listelenir.</p>' : ''}
    ${!state.storeInstalledOnly && offline.length ? `<h3>Katalog dışında kalan kayıtlar</h3><div class="store-grid">${offline.map(s => `<article class="store-card"><strong>${esc(s.install.app_id)}</strong>${projectRow(s)}</article>`).join('')}</div>` : ''}
    ${gridHTML}
  `;
}

function installedProjectList() {
  const stacks = state.stacks || [];
  const stackNames = new Set(stacks.map((s) => s.name));
  const out = [];
  for (const st of stacks) {
    if (!st.total && !st.running) continue;
    const cs = (state.containers || []).filter((c) => c.compose_project === st.name);
    const main = cs.find((c) => c.state === 'running' && (c.proxy_url || c.web_port > 0)) || cs.find((c) => c.proxy_url || c.web_port > 0) || cs[0];
    out.push({
      id: `stack:${st.name}`,
      name: st.name,
      image: main?.image || '',
      status: `${st.running}/${st.total} aktif`,
      running: st.running > 0,
      source: st.install ? sourceLabel(st.install.source) : (st.managed ? 'Alcove' : 'Harici proje'),
      href: main ? (main.proxy_url || (main.web_port ? appURL(main.web_port, main) : '')) : '',
    });
  }
  for (const c of state.containers || []) {
    if (c.compose_project && stackNames.has(c.compose_project)) continue;
    out.push({
      id: `container:${c.id}`,
      name: c.name,
      image: c.image || '',
      status: c.status || c.state,
      running: c.state === 'running',
      source: 'Tekil konteyner',
      href: c.proxy_url || (c.web_port ? appURL(c.web_port, c) : ''),
    });
  }
  return out.sort((a, b) => Number(b.running) - Number(a.running) || a.name.localeCompare(b.name, 'tr'));
}

function renderInstalledCard(p) {
  return `<article class="store-card installed-card">
    <div class="store-head">
      <div class="store-icon sky"><span class="tile-fallback-ic">${icon('box', 24)}</span></div>
      <div style="min-width:0;flex:1">
        <strong>${esc(p.name)}</strong>
        <div class="store-info">${esc(p.source)}</div>
      </div>
      <span class="badge ${p.running ? 'ok' : ''}"><span class="dot ${p.running ? 'ok' : 'off'}"></span>${esc(p.status)}</span>
    </div>
    ${p.image ? `<p class="store-desc store-image-line mono">${esc(p.image)}</p>` : ''}
    <div class="store-foot">
      ${p.href ? `<a class="btn btn-sm btn-primary" href="${esc(p.href)}" target="_blank" rel="noopener noreferrer">${icon('external', 13)} Aç</a>` : ''}
      <button class="btn btn-sm" data-open-win="docker">${icon('box', 13)} Docker Studio</button>
    </div>
  </article>`;
}

function findPortConflict(port) {
  const p = Number(port);
  if (!p) return null;
  for (const c of state.containers) {
    if ((c.ports || []).some((b) => b.public_port === p && b.type === 'tcp')) return c.name;
  }
  return null;
}

function installStateLabel(stateName) {
  if (stateName === 'ready') return t('instReady');
  if (stateName === 'needs_setup') return t('instNeedsSetup');
  if (stateName === 'problem') return t('instProblem');
  return t('instUnverified');
}

function installStateIcon(stateName) {
  if (stateName === 'ready') return 'check';
  if (stateName === 'problem') return 'close';
  return 'clock';
}

function installHref(name, port) {
  const cs = (state.containers || []).filter((c) => c.compose_project === name);
  const main = cs.find((c) => c.state === 'running' && (c.proxy_url || c.web_port > 0))
    || cs.find((c) => c.proxy_url || c.web_port > 0) || cs[0];
  if (main?.proxy_url) return main.proxy_url;
  if (main?.web_port) return appURL(main.web_port, main);
  if (Number(port) > 0) return appURL(Number(port), main || null);
  return '';
}

function installFlowHTML(stateName) {
  return `<div class="inst-flow" aria-label="${esc([t('instDownloading'), t('instStarting'), installStateLabel(stateName)].join(' → '))}">
    <span class="inst-step done">${icon('download', 13)} ${esc(t('instDownloading'))}</span>
    <span class="inst-arrow" aria-hidden="true">→</span>
    <span class="inst-step done">${icon('play', 13)} ${esc(t('instStarting'))}</span>
    <span class="inst-arrow" aria-hidden="true">→</span>
    <span class="inst-step final ${esc(stateName)}">${icon(installStateIcon(stateName), 13)} <strong>${esc(installStateLabel(stateName))}</strong></span>
  </div>`;
}

function showInstallPending(panel) {
  if (!panel) return;
  panel.hidden = false;
  panel.innerHTML = `<div class="inst-result-card pending" role="status" aria-live="polite">
    <div class="inst-flow">
      <span class="inst-step active">${icon('download', 13)} ${esc(t('instDownloading'))}</span>
      <span class="inst-arrow" aria-hidden="true">→</span>
      <span class="inst-step active">${icon('play', 13)} ${esc(t('instStarting'))}</span>
      <span class="inst-arrow" aria-hidden="true">→</span>
      <span class="inst-step pending">${icon('clock', 13)} ${esc(t('instVerifying'))}</span>
    </div>
    <p class="store-info inst-detail">${esc(t('instPendingNote'))}</p>
  </div>`;
}

function renderInstallOutcome(panel, opts) {
  if (!panel?.isConnected) return;
  const stateName = opts.error ? 'problem' : (opts.verification?.state || 'unverified');
  const detail = opts.error ? String(opts.error.message || opts.error) : (opts.verification?.detail || '');
  const href = !opts.error && (stateName === 'ready' || stateName === 'needs_setup')
    ? installHref(opts.name, opts.port)
    : '';
  const logs = String(opts.output || (opts.error ? detail : '')).trim() || '—';
  panel.hidden = false;
  panel.innerHTML = `<div class="inst-result-card state-${esc(stateName)}" role="status" aria-live="polite">
    ${installFlowHTML(stateName)}
    ${detail ? `<p class="store-info inst-detail">${esc(detail)}</p>` : ''}
    <details class="store-advanced inst-logs"><summary>${esc(t('instLogs'))}</summary><pre class="inst-log">${esc(logs)}</pre></details>
    <div class="inst-actions">
      ${href ? `<a class="btn btn-sm btn-primary" href="${esc(href)}" target="_blank" rel="noopener noreferrer">${icon('external', 13)} ${esc(t('open'))}</a>` : ''}
      ${opts.error && opts.onRetry ? `<button type="button" class="btn btn-sm btn-primary" data-inst-retry>${icon('refresh', 13)} ${esc(t('instRetry'))}</button>` : ''}
      <button type="button" class="btn btn-sm" data-inst-recheck>${icon('refresh', 13)} ${esc(t('instRecheck'))}</button>
      <button type="button" class="btn btn-sm" data-inst-rollback>${icon('trash', 13)} ${esc(t('instRollback'))}</button>
      <button type="button" class="btn btn-sm btn-ghost" data-inst-close>${esc(t('close'))}</button>
    </div>
  </div>`;
  const $retry = panel.querySelector('[data-inst-retry]');
  const $recheck = panel.querySelector('[data-inst-recheck]');
  const $rollback = panel.querySelector('[data-inst-rollback]');
  $retry?.addEventListener('click', () => opts.onRetry?.());
  panel.querySelector('[data-inst-close]')?.addEventListener('click', closeModal);
  $recheck?.addEventListener('click', async () => {
    if (!$recheck.isConnected) return;
    $recheck.disabled = true;
    try {
      const v = await api(`/api/stacks/${encodeURIComponent(opts.name)}/verify`);
      await loadCoreData(); render();
      renderInstallOutcome(panel, { ...opts, verification: v, error: null });
    } catch (err) {
      toast(err.message, 'err');
      if ($recheck.isConnected) $recheck.disabled = false;
    }
  });
  $rollback?.addEventListener('click', async () => {
    if (!$rollback.isConnected) return;
    const ok = await confirmDialog(t('instRollbackConfirm'), {
      title: t('instRollback'), confirmText: t('instRollback'), cancelText: t('cancel'), icon: 'trash',
    });
    if (!ok) return;
    $rollback.disabled = true;
    try {
      await api(`/api/stacks/${encodeURIComponent(opts.name)}`, { method: 'DELETE' });
      toast(t('instRolledBack'));
      const modalOpen = panel.isConnected;
      if (modalOpen) closeModal();
      await loadCoreData(); render();
    } catch (err) {
      toast(err.message, 'err');
      if ($rollback.isConnected) $rollback.disabled = false;
    }
  });
}

function openInstallModal(app) {
  const dataField = APP_DATA_FIELDS[app.id] || null;
  const hasDataDir = app.id === 'jellyfin' || !!dataField || /\{\{DATA_DIR/.test(app.compose || '');
  const applyDataDir = (yaml, dataDir) => {
    let out = yaml.replace(/\{\{DATA_DIR(?::([A-Za-z0-9_.-]+))?\}\}/g, (_, def) => dataDir || def || '');
    if (dataDir && dataDir !== 'jellyfin_media') {
      out = out.replace(/^(\s*-\s*)["']?jellyfin_media:\/media["']?\s*$/m, (_, prefix) => `${prefix}"${dataDir}:/media"`)
               .replace(/^[ \t]+jellyfin_media:[ \t]*\r?\n?/gm, '');
    }
    if (dataDir && dataField) {
      const re = new RegExp(`^(\\s*-\\s*)["']?${escapeRegExp(dataField.volume)}:${escapeRegExp(dataField.target)}(:ro)?["']?\\s*$`, 'm');
      out = out.replace(re, (_, prefix, mode) => `${prefix}"${dataDir}:${dataField.target}${mode || ''}"`);
    }
    return out;
  };
  const renderTpl = (port, dataDir = '') => {
    const p = String(port || app.default_port);
    const base = app.compose.replaceAll('{{PORT}}', p).replace(/\$\{PORT:-\d+\}/g, p);
    return applyDataDir(base, String(dataDir || '').trim());
  };
  const guide = guides[app.id];
  showModal(
    `${icon(app.icon, 18)} ${esc(app.name)} — Kurulum önizlemesi`,
    `
      <p>${esc(state.prefs.locale === 'en' ? app.desc_en : guide?.[0] || app.desc_tr)}</p>
      <div class="store-meta" id="inst-meta">${esc(storeMetadataLine(app, app.source || 'curated'))}</div>
      <div class="store-setup"><strong>Bilmen gerekenler</strong><br>${esc(guide?.[1] || app.desc_tr)}</div>
      <div class="form-grid-2">
        <div class="field"><label for="inst-name">Proje adı</label><input class="input mono" id="inst-name" required value="${esc(app.id)}" /></div>
        <div class="field"><label for="inst-port">Web portu</label><input class="input mono" id="inst-port" required type="number" min="1" max="65535" value="${app.default_port}" /></div>
      </div>
      ${hasDataDir ? `<div class="field"><label for="inst-datadir">${esc(dataField?.label || (app.id === 'jellyfin' ? 'Medya klasörü (isteğe bağlı)' : 'Veri klasörü (isteğe bağlı)'))}</label><input class="input mono" id="inst-datadir" placeholder="${esc(dataField?.placeholder || `Boş = ${app.id} veri birimi; örn. /srv/medya`)}" autocomplete="off" /><div class="store-info">${esc(dataField?.help || 'Ana makinedeki mutlak klasör. Boş bırakılırsa adlandırılmış birim kullanılır.')}</div></div>` : ''}
      <div id="inst-port-warn" role="status"></div>
      <div id="inst-env" class="store-info mono" role="status"></div>
      <div id="inst-ports" class="store-info mono" role="status"></div>
      <div id="inst-devices" class="store-info mono" role="status"></div>
      <div id="inst-state" class="store-info" role="status"></div>
      <button type="button" class="btn btn-sm" id="inst-port-pick" hidden></button>
      <p class="store-info">Tüm yayımlı servis portları, motor erişimi ve kök disk boş alanı ön kontrolde denetlenir.</p>
      <details class="store-advanced">
        <summary>Gelişmiş ayarlar · Docker Compose</summary>
        <div class="field"><label for="inst-yaml">docker-compose.yml</label><textarea class="textarea" id="inst-yaml" spellcheck="false">${esc(renderTpl(app.default_port))}</textarea></div>
      </details>
      <div id="inst-result" class="inst-result" hidden aria-live="polite"></div>
    `,
    `<button class="btn" id="inst-cancel">İptal</button><button class="btn btn-primary" id="inst-go">${icon('download', 14)} Kur ve Başlat</button>`,
    true
  );
  const $port = document.getElementById('inst-port'), $yaml = document.getElementById('inst-yaml'), $warn = document.getElementById('inst-port-warn');
  const $name = document.getElementById('inst-name'), $go = document.getElementById('inst-go');
  const $state = document.getElementById('inst-state');
  const $ports = document.getElementById('inst-ports');
  const $env = document.getElementById('inst-env');
  const $devices = document.getElementById('inst-devices');
  const $datadir = document.getElementById('inst-datadir');
  const pick = document.getElementById('inst-port-pick');
  const reserved = new Set(Array.from(app.compose.matchAll(/^\s*-\s*["']?(\d+):\d+(?!\d|\/udp)/gm), m => Number(m[1])));
  pick.addEventListener('click', () => {
    $port.value = pick.dataset.port;
    $port.dispatchEvent(new Event('input'));
    $port.focus();
  });
  function checkPreview() {
    const reasons = [];
    const nameError = projectNameError($name.value.trim());
    if (nameError) reasons.push(nameError);
    const dataDir = ($datadir?.value || '').trim();
    const custom = $yaml.value !== renderTpl($port.value, dataDir);
    $port.disabled = custom;
    if ($datadir) $datadir.disabled = custom;
    if (!custom && dataDir) {
      const segs = dataDir.split('/').slice(1);
      const badSeg = segs.some(seg => !seg || seg === '.' || seg === '..');
      if (!dataDir.startsWith('/') || dataDir === '/' || badSeg || /[:"'`$\\\x00-\x1f]/.test(dataDir)) {
        reasons.push('Klasör yolu mutlak ve normalleştirilmiş olmalı (ör. /srv/medya).');
      }
    }
    const hit = !custom && $port.validity.valid && (findPortConflict($port.value) || (reserved.has(Number($port.value)) && 'aynı şablondaki başka bir hizmet'));
    pick.hidden = true;
    if (!$port.validity.valid && !custom) reasons.push('Web portu 1 ile 65535 arasında olmalı.');
    if (hit) {
      reasons.push(`${$port.value} portunu ${hit} kullanıyor. Başka bir port seç.`);
      let next = Math.max(1024, Number($port.value) + 1);
      while (next <= 65535 && (findPortConflict(next) || reserved.has(next))) next++;
      if (next <= 65535) {
        pick.hidden = false;
        pick.dataset.port = next;
        pick.textContent = `${next} portunu kullan`;
      }
    }
    for (const [, fixed] of $yaml.value.matchAll(/^[ \t]*container_name:\s*["']?([\w.-]+)["']?[ \t]*(?:#.*)?$/gm)) {
      if (state.containers.some(c => c.name === fixed)) reasons.push(`${fixed} konteyner adı kullanımda. Gelişmiş ayarlardan değiştir.`);
    }
    const audit = inspectComposePorts($yaml.value, state.containers);
    for (const issue of audit.issues) {
      if (!custom && hit && issue.kind === 'container' && issue.port === Number($port.value) && issue.proto === 'tcp') continue;
      if (!reasons.includes(issue.message)) reasons.push(issue.message);
    }
    if ($ports) $ports.textContent = audit.ports.length ? `Yayımlı portlar: ${formatPortList(audit.ports)}` : 'Yayımlı port bulunamadı';
    const hostDevices = Array.isArray(state.system?.devices) ? state.system.devices : null;
    const devAudit = inspectComposeDevices($yaml.value, hostDevices);
    if (devAudit.missing.length) reasons.push(`Gerekli aygıt bulunamadı: ${devAudit.missing.join(', ')}.`);
    if (devAudit.unknown.length) reasons.push('Kontrol eksik: gerekli aygıtlar doğrulanamıyor.');
    if ($devices) $devices.textContent = devAudit.devices.length ? `Gerekli aygıtlar: ${devAudit.devices.join(', ')}` : 'Aygıt gerekmiyor';
    if (!$yaml.value.trim()) reasons.push('Compose tanımı boş olamaz.');
    const eng = state.engine || {};
    if (eng.available === false) reasons.push('Docker motoruna erişilemiyor; kurulum başlatılamaz.');
    if (eng.available !== false && !eng.arch) reasons.push('Kontrol eksik: motor mimarisi okunamadı.');
    if (eng.compose_available === false) reasons.push('Docker Compose bulunamadı; kurulum başlatılamaz.');
    if ($env) {
      const composeLabel = eng.compose_available === false ? 'yok' : (eng.compose_version || (eng.compose_available ? 'hazır' : 'bilinmiyor'));
      $env.textContent = `Ortam: ${[eng.runtime || 'Motor', eng.version, eng.arch || 'mimari bilinmiyor', `Compose ${composeLabel}`].filter(Boolean).join(' · ')}`;
    }
    const rootDisk = (state.system?.disks || []).find(d => d.mount === '/') || (state.system?.disks || [])[0];
    if (rootDisk && Number(rootDisk.free) > 0 && Number(rootDisk.free) < 512 * 1024 * 1024) {
      reasons.push(`Kök diskte yeterli boş alan yok (${fmtBytes(rootDisk.free)} boş).`);
    }
    if (app.id === 'immich') {
      const db = $yaml.value.match(/^\s*- DB_PASSWORD=(.*)$/m)?.[1].trim();
      const pg = $yaml.value.match(/^\s*- POSTGRES_PASSWORD=(.*)$/m)?.[1].trim();
      if (db !== undefined || pg !== undefined) {
        if (!db || db.length < 16 || db !== pg) reasons.push('DB_PASSWORD ve POSTGRES_PASSWORD için aynı güçlü parolayı yaz (en az 16 karakter).');
      }
    }
    $go.disabled = reasons.length > 0;
    if (custom) reasons.push('Elle düzenleme etkin. Portları ve sabit konteyner adlarını doğrudan Compose metninde kontrol et.');
    const missing = !$name.value.trim() || (!custom && !$port.value.trim());
    if ($state) {
      const label = reasons.length ? 'Uyumsuz veya düzeltme gerekli' : custom ? 'Elle düzenle' : missing ? 'Bilgi gerekli' : 'Hazır';
      $state.textContent = `Kurulum durumu: ${label}`;
      $state.style.color = reasons.length ? 'var(--warn)' : 'var(--fg-2)';
    }
    $warn.textContent = reasons.join(' ');
  }
  $port.addEventListener('input', () => {
    $yaml.value = renderTpl($port.value, $datadir?.value || '');
    checkPreview();
  });
  $datadir?.addEventListener('input', () => {
    const prev = renderTpl($port.value, $datadir.dataset.prev || '');
    if ($yaml.value === prev) $yaml.value = renderTpl($port.value, $datadir.value);
    $datadir.dataset.prev = $datadir.value;
    checkPreview();
  });
  $name.addEventListener('input', checkPreview);
  $yaml.addEventListener('input', checkPreview);
  checkPreview();
  $name.focus();
  document.getElementById('inst-cancel').addEventListener('click', closeModal);
  $go.addEventListener('click', async () => {
    $go.disabled = true; $go.textContent = t('installing');
    const inputs = [$name, $port, $yaml];
    if ($datadir) inputs.push($datadir);
    for (const input of inputs) input.disabled = true;
    const panel = document.getElementById('inst-result');
    const name = $name.value.trim();
    const port = Number($port.value);
    const retry = () => {
      if (!$go.isConnected) return;
      for (const input of inputs) input.disabled = false;
      $go.disabled = false; $go.textContent = 'Kur ve Başlat';
      checkPreview();
      $go.click();
    };
    showInstallPending(panel);
    state.activeJobRequests++;
    startFastJobPoll();
    try {
      const res = await api(`/api/catalog/${encodeURIComponent(app.id)}/install`, {
        method: 'POST',
        body: { stack_name: name, port, compose: $yaml.value, data_dir: ($datadir?.value || '').trim() },
      });
      await loadCoreData(); render();
      renderInstallOutcome(panel, { name, port, verification: res.verification, output: res.output, onRetry: retry });
    } catch (err) {
      renderInstallOutcome(panel, { name, port, error: err, output: '', onRetry: retry });
      $name.disabled = $yaml.disabled = false;
      if ($datadir) $datadir.disabled = false;
      $go.textContent = 'Kur ve Başlat';
      checkPreview();
      toast(err.message, 'err');
    } finally {
      state.activeJobRequests = Math.max(0, state.activeJobRequests - 1);
      pollJobsNow();
    }
  });
}

async function openCommunityInstall(source, id) {
  showModal(`${icon('store', 17)} Şablon getiriliyor...`, '<div class="empty-state"><div class="boot-spinner" style="margin:0 auto"></div></div>');
  const loading = $modalRoot.querySelector('.modal-body');
  try {
    const d = await api(`/api/catalog/community/${encodeURIComponent(source)}/${encodeURIComponent(id)}`);
    if (!loading.isConnected) return;
    const guide = guides[d.id];
    showModal(
      `${icon('store', 17)} ${esc(d.name)} · ${esc(sourceLabel(source))}`,
      `
        ${d.description || guide ? `<p>${esc(d.description || guide[0])}</p>` : ''}
        ${d.version ? `<div class="store-info">Paket sürümü: ${esc(d.version)}</div>` : ''}
        <div class="store-meta" id="ci-meta">${esc(storeMetadataLine(d, source))}</div>
        <div class="store-setup">Bu topluluk paketinin sunucuna uygunluğu doğrulanmadı. Portları, veri klasörlerini ve ek hizmetleri kurmadan önce kontrol et.</div>
        <div class="field"><label for="ci-name">Proje adı</label><input class="input mono" id="ci-name" value="${esc(d.id)}" /></div>
        <div class="field" style="margin-bottom:0"><label for="ci-yaml">docker-compose.yml</label><textarea class="textarea" id="ci-yaml">${esc(d.compose)}</textarea></div>
        <p id="ci-warning" role="status"></p>
        <div id="ci-result" class="inst-result" hidden aria-live="polite"></div>
      `,
      `<button class="btn" id="ci-cancel">İptal</button><button class="btn btn-primary" id="ci-deploy">${icon('download', 14)} Kur ve Başlat</button>`,
      true
    );
    wireComposeTemplateInstall({ source, app_id: id });
  } catch (err) {
    if (loading.isConnected) loading.textContent = err.message;
  }
}

// Shared install binding for community and custom source modals: reads the
// #ci-* fields, installs through PUT /api/stacks and records the origin.
function wireComposeTemplateInstall(origin) {
  document.getElementById('ci-cancel').addEventListener('click', closeModal);
  const project = document.getElementById('ci-name'), yaml = document.getElementById('ci-yaml');
  project.value = String(origin.app_id || '').toLowerCase().replace(/[^a-z0-9_-]/g, '-').slice(0, 48);
  const btn = document.getElementById('ci-deploy'), warning = document.getElementById('ci-warning');
  const check = () => {
    warning.textContent = projectNameError(project.value.trim()) || (!yaml.value.trim() ? 'Compose tanımı boş olamaz.' : '');
    btn.disabled = !!warning.textContent;
  };
  project.addEventListener('input', check);
  yaml.addEventListener('input', check);
  check();
  project.focus();
  btn.addEventListener('click', async () => {
    project.disabled = yaml.disabled = btn.disabled = true;
    btn.textContent = t('installing');
    const panel = document.getElementById('ci-result');
    const name = project.value.trim();
    const retry = () => {
      if (!btn.isConnected) return;
      project.disabled = yaml.disabled = false;
      btn.textContent = 'Kur ve Başlat';
      check();
      btn.click();
    };
    showInstallPending(panel);
    state.activeJobRequests++;
    startFastJobPoll();
    try {
      const res = await api(`/api/stacks/${encodeURIComponent(name)}`, { method: 'PUT', body: { compose: yaml.value, deploy: true, create_only: true, origin } });
      await loadCoreData(); render();
      renderInstallOutcome(panel, { name, port: 0, verification: res.verification, output: res.output, onRetry: retry });
    } catch (err) {
      renderInstallOutcome(panel, { name, port: 0, error: err, output: '', onRetry: retry });
      project.disabled = yaml.disabled = false;
      btn.textContent = 'Kur ve Başlat';
      check();
      toast(err.message, 'err');
    } finally {
      state.activeJobRequests = Math.max(0, state.activeJobRequests - 1);
      pollJobsNow();
    }
  });
}

async function openCustomInstall(source, id) {
  const def = customSourceDef(source);
  if (!def) { toast('Kaynak bulunamadı. Kaynaklar bölümünden tekrar ekle.', 'err'); return; }
  showModal(`${icon('store', 17)} Şablon getiriliyor...`, '<div class="empty-state"><div class="boot-spinner" style="margin:0 auto"></div></div>');
  const loading = $modalRoot.querySelector('.modal-body');
  try {
    const d = await api(`/api/catalog/custom/detail?url=${encodeURIComponent(def.url)}&id=${encodeURIComponent(id)}`);
    if (!loading.isConnected) return;
    const isEN = state.prefs.locale === 'en';
    const desc = (isEN ? d.desc_en || d.tagline_en : d.desc_tr || d.tagline_tr) || '';
    showModal(
      `${icon('store', 17)} ${esc(d.name)} · ${esc(def.name)}`,
      `
        ${desc ? `<p>${esc(desc)}</p>` : ''}
        ${d.version ? `<div class="store-info">Paket sürümü: ${esc(d.version)}</div>` : ''}
        <div class="store-meta" id="ci-meta">Kimlik: ${esc(d.id)} · Kaynak: ${esc(def.name)} · Lisans: bilinmiyor</div>
        <div class="store-setup">Bu özel kaynak paketinin sunucuna uygunluğu doğrulanmadı. Portları, veri klasörlerini ve ek hizmetleri kurmadan önce kontrol et.</div>
        <div class="field"><label for="ci-name">Proje adı</label><input class="input mono" id="ci-name" value="${esc(d.id)}" /></div>
        <div class="field" style="margin-bottom:0"><label for="ci-yaml">docker-compose.yml</label><textarea class="textarea" id="ci-yaml">${esc(d.compose)}</textarea></div>
        <p id="ci-warning" role="status"></p>
        <div id="ci-result" class="inst-result" hidden aria-live="polite"></div>
      `,
      `<button class="btn" id="ci-cancel">İptal</button><button class="btn btn-primary" id="ci-deploy">${icon('download', 14)} Kur ve Başlat</button>`,
      true
    );
    wireComposeTemplateInstall({ source, app_id: d.id });
  } catch (err) {
    if (loading.isConnected) loading.textContent = err.message;
  }
}

function openSourceManager() {
  const stage = {
    custom: customStoreSources().map(s => ({ ...s })),
    enabled: new Set(Array.isArray(state.prefs.store_sources) ? state.prefs.store_sources : []),
  };
  const draw = () => {
    const builtinRows = builtinCommunitySources.map(id => `
      <label class="store-src-row">
        <input type="checkbox" data-src-toggle="${id}" ${stage.enabled.has(id) ? 'checked' : ''} />
        <span><strong>${esc(sourceLabel(id))}</strong><small>${esc(communitySourceInfo[id] || 'Uygulama kataloğu')}</small></span>
        <em>${state.communityCache[id] ? `${state.communityCache[id].length} kayıt` : 'Yüklü değil'}</em>
      </label>`).join('');
    const customRows = stage.custom.map(s => `
      <div class="store-src-row">
        <label class="store-src-check">
          <input type="checkbox" data-src-toggle="${esc(s.id)}" ${stage.enabled.has(s.id) ? 'checked' : ''} />
          <span><strong>${esc(s.name)}</strong><small>${esc(s.url)}</small></span>
        </label>
        <em>${state.communityCache[s.id] ? `${state.communityCache[s.id].length} kayıt` : 'Yüklü değil'}</em>
        <button type="button" class="btn btn-sm" data-src-remove="${esc(s.id)}">Kaldır</button>
      </div>`).join('');
    showModal('Mağaza kaynakları',
      `<p class="store-info" style="margin:0 0 12px">Alcove kataloğu her zaman açıktır. Kapalı kaynaklar mağazada listelenmez ve yeni katalog isteği yapılmaz; topluluk kaynakları varsayılan olarak kapalıdır.</p>
       <h4 class="store-src-title">Yerleşik kaynaklar</h4>
       <div class="store-src-list">
         <div class="store-src-row"><div class="store-src-check is-static"><input type="checkbox" checked disabled aria-label="Alcove her zaman açık" /><span><strong>Alcove</strong><small>Yerleşik katalog · her zaman açık</small></span></div><em>${state.catalog.length} kayıt</em></div>
         ${builtinRows}
       </div>
       <h4 class="store-src-title">Özel kaynaklar <small>index.json (schema: 1)</small></h4>
       <div class="store-src-list">${customRows || '<p class="store-info" style="margin:0">Henüz özel kaynak eklenmedi.</p>'}</div>
       <div class="store-src-add">
         <input class="input mono" id="src-add-url" aria-label="Özel kaynak index.json adresi" placeholder="https://raw.githubusercontent.com/kullanici/repo/main/index.json" />
         <button class="btn btn-sm btn-primary" id="src-add-btn" type="button">${icon('plus', 14)} Kaynak ekle</button>
       </div>
       <p class="store-info" id="src-add-msg" role="status" style="margin:6px 0 0"></p>`,
      `<button class="btn" id="src-cancel">İptal</button><button class="btn btn-primary" id="src-apply">Kaydet</button>`);
    document.getElementById('src-cancel').onclick = closeModal;
    document.querySelectorAll('[data-src-toggle]').forEach(cb => cb.onchange = () => {
      if (cb.checked) stage.enabled.add(cb.dataset.srcToggle);
      else stage.enabled.delete(cb.dataset.srcToggle);
    });
    document.querySelectorAll('[data-src-remove]').forEach(b => b.onclick = () => {
      const id = b.dataset.srcRemove;
      stage.custom = stage.custom.filter(s => s.id !== id);
      stage.enabled.delete(id);
      draw();
    });
    document.getElementById('src-add-btn').onclick = async () => {
      const input = document.getElementById('src-add-url');
      const msg = document.getElementById('src-add-msg');
      const btn = document.getElementById('src-add-btn');
      const url = normalizeCustomStoreURL(input.value);
      if (!url) { msg.textContent = 'Geçerli bir https:// index.json adresi gir.'; input.focus(); return; }
      if (stage.custom.length >= 8) { msg.textContent = 'En fazla 8 özel kaynak eklenebilir.'; return; }
      const id = customSourceId(url);
      if (stage.custom.some(s => s.id === id)) { msg.textContent = 'Bu kaynak zaten ekli.'; return; }
      btn.disabled = true;
      msg.textContent = 'Kaynak doğrulanıyor…';
      try {
        const res = await api(`/api/catalog/custom?url=${encodeURIComponent(url)}`);
        stage.custom.push({ id, name: String(res.name || new URL(url).host).slice(0, 48), url });
        stage.enabled.add(id);
        draw();
        const msg2 = document.getElementById('src-add-msg');
        if (msg2) msg2.textContent = `${res.name || 'Kaynak'} eklendi · ${(res.items || []).length} kayıt`;
      } catch (err) {
        btn.disabled = false;
        msg.textContent = err.message;
      }
    };
    document.getElementById('src-apply').onclick = async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      const ordered = [...builtinCommunitySources, ...stage.custom.map(s => s.id)];
      const nextSources = ordered.filter(id => stage.enabled.has(id));
      const keep = new Set(stage.custom.map(s => s.id));
      Object.keys(state.communityCache).forEach(id => {
        if (id.startsWith('c-') && !keep.has(id)) {
          delete state.communityCache[id];
          delete state.communityErr[id];
          delete state.communityLoading[id];
          delete catalogDates[id];
        }
      });
      await persistPrefs({ store_custom_sources: stage.custom, store_sources: nextSources }, { silentRender: true });
      closeModal();
      if (state.storeSource !== 'all' && state.storeSource !== 'curated' && state.storeSource !== 'url' && !nextSources.includes(state.storeSource)) state.storeSource = 'all';
      await loadCoreData();
      loadStore();
      render();
      toast('Mağaza kaynakları güncellendi');
    };
  };
  draw();
}

// Resolve a card's package list (serialized in data-store-group) back to the
// live catalog entries so the options modal can act on them.
function resolveStoreApps(pkgs) {
  return (pkgs || []).map(p => {
    if (p.source && p.source !== 'curated') return (state.communityCache[p.source] || []).find(a => a.id === p.id);
    return state.catalog.find(a => a.id === p.id);
  }).filter(Boolean);
}

function openStorePackage(a) {
  if (!a) return;
  if (a.custom) return openCustomInstall(a.source, a.id);
  if (a.source) return openCommunityInstall(a.source, a.id);
  return openInstallModal(a);
}

function openGroupCompare(group) {
  const rows = group.map((a, i) => `
    <div class="store-cmp-row">
      <span class="store-cmp-main"><strong>${esc(a.name)}</strong><small>${esc(sourceLabel(a.source || 'curated'))}${a.version ? ` · Sürüm: ${esc(a.version)}` : ''}</small></span>
      <button type="button" class="btn btn-sm" data-cmp-open="${i}">İncele</button>
    </div>`).join('');
  showModal('Kaynakları karşılaştır', `<div class="store-cmp">${rows}</div>`, '<button type="button" class="btn" id="cmp-close">Kapat</button>');
  document.getElementById('cmp-close').onclick = closeModal;
  document.querySelectorAll('[data-cmp-open]').forEach(b => b.onclick = () => {
    const a = group[Number(b.dataset.cmpOpen)];
    if (a) openStorePackage(a);
  });
}

function openCardMore(pkgs) {
  const group = resolveStoreApps(pkgs);
  if (!group.length) return;
  const candidates = storeCandidates(group, state.stacks, state.containers);
  const linkable = state.stacks.some(s => s.selection && !s.managed && !s.install);
  const actions = [];
  if (group.length > 1) actions.push(`<button type="button" class="btn store-act" data-card-act="compare">${icon('layers', 15)} Kaynakları karşılaştır (${group.length})</button>`);
  if (linkable) actions.push(`<button type="button" class="btn store-act" data-card-act="link">${icon('link', 15)} Haricî proje bağla…</button>`);
  candidates.forEach(c => actions.push(`<button type="button" class="btn store-act" data-card-act="candidate" data-project="${esc(c.stack.name)}" data-app-index="${group.indexOf(c.app)}">${icon('search', 15)} Kurulu adayı bağla: ${esc(c.stack.name)}</button>`));
  if (!actions.length) return;
  showModal(`${icon('menu', 16)} <span>${esc(group[0].name)} · Seçenekler</span>`,
    `<p class="store-info" style="margin:0 0 10px">Bağlama yalnızca mağaza kaydını değiştirir; dosyalara ve konteynerlere dokunulmaz.${candidates.length ? ' Aday eşleşmesi onaylamadan bağlanmaz.' : ''}</p><div class="store-actions">${actions.join('')}</div>`,
    '<button type="button" class="btn" id="store-act-close">Kapat</button>');
  document.getElementById('store-act-close').onclick = closeModal;
  document.querySelectorAll('[data-card-act]').forEach(b => b.onclick = () => {
    const act = b.dataset.cardAct;
    if (act === 'compare') openGroupCompare(group);
    else if (act === 'link') openProjectLink(group);
    else if (act === 'candidate') openProjectLink(group, null, { project: b.dataset.project, appIndex: Number(b.dataset.appIndex) || 0 });
  });
}

function bindStoreEvents() {
  // Store events
  document.querySelectorAll('[data-store-view]').forEach((b) => b.addEventListener('click', () => {
    const next = b.dataset.storeView;
    state.storeInstalledOnly = next === 'installed';
    state.storePage = 0;
    showResults(`[data-store-view="${next}"]`);
  }));
  document.getElementById('btn-store-sources-view')?.addEventListener('click', openSourceManager);
  document.querySelectorAll('[data-ssrc]').forEach((b) => b.addEventListener('click', () => {
    state.storeSource = b.dataset.ssrc;
    state.storePage = 0;
    loadStore();
    document.querySelector('[data-ssrc][aria-pressed=true]')?.focus();
  }));
  document.getElementById('store-source-select')?.addEventListener('change', (e) => {
    state.storeSource = e.target.value;
    state.storePage = 0;
    loadStore();
    requestAnimationFrame(() => document.getElementById('store-source-select')?.focus({ preventScroll: true }));
  });
  document.getElementById('btn-retry-comm')?.addEventListener('click', () => loadStore(false, true));
  document.getElementById('btn-ideas-toggle')?.addEventListener('click', () => {
    try { localStorage.setItem('hc_store_ideas_collapsed', localStorage.getItem('hc_store_ideas_collapsed') === '1' ? '0' : '1'); } catch {}
    render();
    requestAnimationFrame(() => document.getElementById('btn-ideas-toggle')?.focus({ preventScroll: true }));
  });
  document.querySelectorAll('.store-card:has([data-cinstall])').forEach(card => versionObserver.observe(card));
  descObserver.disconnect();
  document.querySelectorAll('.store-card:has([data-cdesc])').forEach(card => descObserver.observe(card));
  function showResults(focus = '.store-results', page = 0) {
    state.storePage = page;
    render();
    document.querySelector(focus)?.focus();
  }
  document.getElementById('store-search')?.addEventListener('input', (e) => {
    state.storeSearch = e.target.value;
    const pos = e.target.selectionStart;
    showResults('#store-search');
    document.getElementById('store-search').setSelectionRange(pos, pos);
  });
  document.getElementById('store-category')?.addEventListener('change', e => {
    state.storeCategory = e.target.value;
    showResults('#store-category');
  });
  document.getElementById('store-refresh')?.addEventListener('click', async e => {
    const button = e.currentTarget;
    button.disabled = true;
    button.textContent = 'Yenileniyor…';
    await loadCoreData(true);
    if (button.isConnected) {
      loadStore(true);
      showResults('#store-refresh', state.storePage);
    }
  });
  document.getElementById('btn-store-inst')?.addEventListener('click', () => {
    state.storeInstalledOnly = !state.storeInstalledOnly;
    showResults('#btn-store-inst');
  });
  document.querySelectorAll('[data-idea-cat], #store-clear').forEach(b => b.addEventListener('click', () => {
    state.storeCategory = b.dataset.ideaCat || 'all';
    state.storeSearch = '';
    state.storeInstalledOnly = false;
    showResults('.store-results');
  }));
  document.querySelectorAll('[data-page]').forEach(b => b.addEventListener('click', () => {
    showResults('.store-results', state.storePage + Number(b.dataset.page));
  }));
  (() => {
    const pageInput = document.getElementById('store-page-input');
    if (!pageInput) return;
    const totalPages = Math.max(1, Number(pageInput.max) || 1);
    const jump = () => {
      const n = Math.min(totalPages, Math.max(1, Math.floor(Number(pageInput.value)) || 1));
      if (n - 1 === state.storePage) { pageInput.value = String(state.storePage + 1); return; }
      showResults('.store-results', n - 1);
    };
    pageInput.addEventListener('change', jump);
    pageInput.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); jump(); } });
  })();
  document.querySelectorAll('[data-link-project]').forEach(b => b.onclick = () => {
    const group = Array.from(b.closest('.store-card').querySelectorAll('[data-install],[data-cinstall]'), el => {
      const { install, csrc, cinstall } = el.dataset;
      return csrc ? state.communityCache[csrc]?.find(a => a.id === cinstall) : state.catalog.find(a => a.id === install);
    }).filter(Boolean);
    if (group.length) openProjectLink(group);
  });
  document.querySelectorAll('[data-link-candidate]').forEach(b => b.onclick = () => {
    const group = Array.from(b.closest('.store-card').querySelectorAll('[data-install],[data-cinstall]'), el => {
      const { install, csrc, cinstall } = el.dataset;
      return csrc ? state.communityCache[csrc]?.find(a => a.id === cinstall) : state.catalog.find(a => a.id === install);
    }).filter(Boolean);
    if (!group.length) return;
    const appIndex = Number(b.dataset.linkAppIndex);
    openProjectLink(group, null, { project: b.dataset.linkCandidate, appIndex: Number.isInteger(appIndex) ? appIndex : 0 });
  });
  document.querySelectorAll('[data-unlink]').forEach(b => b.onclick = () => {
    const st = state.stacks.find(s => s.install?.external && s.install.id === b.dataset.unlink);
    if (st) openProjectLink([], st);
  });
  document.querySelectorAll('[data-install]').forEach((b) => b.addEventListener('click', () => {
    const a = state.catalog.find((x) => x.id === b.dataset.install); if (a) openInstallModal(a);
  }));
  document.querySelectorAll('[data-cinstall]').forEach((b) => b.addEventListener('click', () => openCommunityInstall(b.dataset.csrc, b.dataset.cinstall)));
  document.querySelectorAll('[data-custinstall]').forEach((b) => b.addEventListener('click', () => openCustomInstall(b.dataset.custsrc, b.dataset.custinstall)));
  document.querySelectorAll('[data-store-more]').forEach((b) => b.addEventListener('click', () => {
    try { openCardMore(JSON.parse(b.dataset.storeGroup || '[]')); }
    catch { toast('Seçenekler açılamadı', 'err'); }
  }));
  document.querySelectorAll('[data-store-cmp]').forEach((b) => b.addEventListener('click', () => {
    try {
      const group = resolveStoreApps(JSON.parse(b.dataset.storeCmp || '[]'));
      if (group.length) openGroupCompare(group);
    } catch { toast('Kaynaklar açılamadı', 'err'); }
  }));
  document.getElementById('btn-import-url')?.addEventListener('click', async (e) => {
    const url = document.getElementById('import-url-inp')?.value.trim();
    if (!url) return toast('Bir URL yapıştır', 'err');
    const btn = e.currentTarget; btn.disabled = true; btn.textContent = 'İndiriliyor...';
    try {
      const res = await api('/api/catalog/import-url', { method: 'POST', body: { url } });
      openStackModal(res.stack_name, res.compose);
    } catch (err) { toast(err.message, 'err'); }
    finally { btn.disabled = false; btn.textContent = 'Getir ve Önizle'; }
  });
}

function storeBackOnce() {
  if (!isWinVisible('store')) return false;
  if (state.storePage > 0) {
    state.storePage -= 1;
    render();
    requestAnimationFrame(() => document.querySelector('.store-results')?.focus());
    return true;
  }
  return false;
}

export { bindStoreEvents, descObserver, loadStore, openInstallModal, renderStoreWindow, storeBackOnce, versionObserver };
