import { api, closeModal, confirmDialog, loadCoreData, lockScreen, render, showModal, showRecoveryCodesModal, toast } from "./app.js?v=pkg217";
import { $wpLayer, deleteCustomWidget, normalizeIdList, normalizeWidgetIdList, openWidgetModal, openWin, stopPolling, toggleDesktopEdit } from "./desktop.js?v=pkg217";
import { applyFilesIconSizeCSS, openSharesManagerModal } from "./files.js?v=pkg217";
import { disconnectRFB, disconnectTerminalWS, disposeXterm, fitXterm, openSSHHostsModal } from "./remote.js?v=pkg217";
import { THEME_PRESETS, WALLPAPERS, esc, isWinVisible, normalizeDockIds, runtime, state, t, uiLocale, widgetKindMeta } from "./state.js?v=pkg217";
import { icon } from "/icons.js?v=pkg217";
import { bindUsersEvents, loadUsers, renderUsersPanel } from "./users.js?v=pkg217";
import { bindMaintenanceEvents, renderMaintenancePanel } from "./maintenance.js?v=pkg217";

function settingSwitch(id, checked, onLabel, offLabel) {
  return `<button type="button" class="setting-switch" role="switch" aria-checked="${checked ? 'true' : 'false'}" id="${id}">
    <span class="switch-track" aria-hidden="true"><span class="switch-thumb"></span></span>
    <span class="switch-text">${checked ? onLabel : offLabel}</span>
  </button>`;
}

const PREF_SYNC_GROUPS = [
  { id: 'appearance', label: 'Görünüm', icon: 'palette', desc: 'Tema, vurgu rengi, dil, duvar kağıdı ve cam efektleri', fields: ['theme', 'accent', 'locale', 'wallpaper', 'wallpaper_url', 'glass_blur', 'wallpaper_dim', 'glass_opacity'] },
  { id: 'layout', label: 'Ana ekran düzeni', icon: 'grid', desc: 'Favoriler, widget sırası ve gizlilikleri, uygulama sırası, port etiketleri, uygulama özel ayarları, OpenList görünürlüğü', fields: ['favorite_apps', 'hidden_apps', 'widget_order', 'hidden_widgets', 'app_order', 'show_widgets', 'hide_app_ports', 'app_overrides', 'openlist_collapsed', 'openlist_hidden'] },
  { id: 'dock', label: 'Dock', icon: 'columns', desc: 'Konum, kompaktlık, otomatik gizleme', fields: ['dock_compact', 'dock_position', 'dock_autohide'] },
  { id: 'files', label: 'Dosyalar', icon: 'folder', desc: 'Görünüm, simge boyutu, son dosyalar, çift tıkla açma, sabit klasörler ve gizli yerler', fields: ['files_view', 'files_icon_size', 'hide_recent_files', 'files_double_click', 'pinned_folders', 'hidden_places', 'places_order'] },
  { id: 'device', label: 'Cihaz tercihleri', icon: 'settings', desc: 'Arayüz yazı tipi, masaüstü simge boyutu, terminal yazı boyutu, pencere açılışı, otomatik kilit', fields: ['ui_font', 'desktop_icon_size', 'term_font_size', 'window_open_mode', 'auto_lock_min'] },
  { id: 'network', label: 'Ağ & paylaşım', icon: 'globe', desc: 'Paylaşım linklerinde kullanılan varsayılan alan adı', fields: ['public_url'] },
];

const PREF_FIELD_LABELS = {
  theme: 'Tema', accent: 'Vurgu rengi', locale: 'Dil', wallpaper: 'Duvar kağıdı', wallpaper_url: 'Özel duvar kağıdı',
  glass_blur: 'Cam bulanıklığı', wallpaper_dim: 'Duvar koyuluğu', glass_opacity: 'Cam saydamlığı',
  widget_order: 'Widget sırası', hidden_widgets: 'Gizli widget’lar', app_order: 'Uygulama sırası', favorite_apps: 'Favori uygulamalar', hidden_apps: 'Gizli uygulamalar', show_widgets: 'Widget’ları göster',
  hide_app_ports: 'Port etiketlerini gizle', app_overrides: 'Uygulama özel ayarları', openlist_collapsed: 'OpenList daraltma',
  openlist_hidden: 'OpenList gizli öğeler', dock_compact: 'Kompakt dock', dock_position: 'Dock konumu', dock_autohide: 'Dock otomatik gizleme', dock_order: 'Dock sırası', dock_hub: 'Mobil hub öğeleri',
  files_view: 'Dosya görünümü', files_icon_size: 'Dosya simge boyutu', hide_recent_files: 'Son dosyaları gizle', files_double_click: 'Çift tıkla aç',
  pinned_folders: 'Sabit klasörler', hidden_places: 'Gizli yerler', places_order: 'Yerler sırası',
  ui_font: 'Arayüz yazı tipi', desktop_icon_size: 'Masaüstü simge boyutu', term_font_size: 'Terminal yazı boyutu', window_open_mode: 'Pencere açılış biçimi', auto_lock_min: 'Otomatik kilit', public_url: 'Paylaşım alan adı',
};

const SYNC_LAST_KEY = 'hc-prefs-last-sync';

const PREF_FIELD_DEFAULTS = {
  theme: 'dark', accent: 'sky', locale: 'tr', wallpaper: 'aurora', wallpaper_url: '', glass_blur: 18, wallpaper_dim: 32, glass_opacity: 62,
  widget_order: [], hidden_widgets: [], app_order: [], favorite_apps: [], hidden_apps: [], show_widgets: true, hide_app_ports: false, app_overrides: {}, openlist_collapsed: false, openlist_hidden: [], store_sources: [], store_custom_sources: [],
  dock_compact: false, dock_position: 'bottom', dock_autohide: true, dock_order: [], dock_hub: [],
  files_view: 'grid', files_icon_size: 60, hide_recent_files: false, files_double_click: false, pinned_folders: [], hidden_places: [], places_order: [],
  ui_font: 'system', desktop_icon_size: 'md', term_font_size: 14, window_open_mode: 'last', auto_lock_min: 0, public_url: '',
};

function prefFieldValue(v, field) {
  return v === undefined || v === null ? PREF_FIELD_DEFAULTS[field] : v;
}

function prefFieldKey(v) {
  if (Array.isArray(v)) return '[' + v.map(prefFieldKey).join(',') + ']';
  if (v && typeof v === 'object') return '{' + Object.keys(v).sort().map((k) => JSON.stringify(k) + ':' + prefFieldKey(v[k])).join(',') + '}';
  return JSON.stringify(v);
}

function syncGroupDiff(a, b, group) {
  return group.fields.filter((f) => prefFieldKey(prefFieldValue(a?.[f], f)) !== prefFieldKey(prefFieldValue(b?.[f], f)));
}

function syncLastInfo() {
  try {
    const v = JSON.parse(localStorage.getItem(SYNC_LAST_KEY) || 'null');
    return v && v.at ? v : null;
  } catch { return null; }
}

function syncLastText() {
  const x = syncLastInfo();
  if (!x) return '';
  let when = '';
  try { when = new Date(x.at).toLocaleString(uiLocale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }); } catch { when = ''; }
  return `${when} · ${x.from || '—'} → ${x.to || '—'}${x.fields ? ` (${x.fields} alan)` : ''}`;
}

async function openPrefsSyncModal() {
  const me = state.deviceProfile === 'mobile' ? 'mobile' : 'desktop';
  const other = me === 'mobile' ? 'desktop' : 'mobile';
  const label = (p) => (p === 'mobile' ? 'Mobil' : 'Masaüstü');
  const syncGroups = me === 'mobile'
    ? PREF_SYNC_GROUPS.map((g) => g.id === 'device'
      ? { ...g, fields: g.fields.filter((f) => f !== 'auto_lock_min'), desc: 'Masaüstü simge boyutu, terminal yazı boyutu, pencere açılışı' }
      : g)
    : PREF_SYNC_GROUPS;
  const iconFor = (p) => (p === 'mobile' ? 'grid' : 'columns');
  const meLabel = label(me);
  const otherLabel = label(other);
  let otherPrefs;
  try {
    otherPrefs = await api(`/api/prefs?profile=${other}`);
  } catch (err) {
    toast(err.message, 'err');
    return;
  }

  const groupCards = syncGroups.map((g) => {
    const diff = syncGroupDiff(state.prefs, otherPrefs, g);
    const names = diff.map((f) => PREF_FIELD_LABELS[f] || f);
    const changed = names.length ? `Farklı: ${names.slice(0, 2).join(', ')}${names.length > 2 ? ` +${names.length - 2}` : ''}` : '';
    return `<label class="sync-group" data-sync-group="${g.id}">
      <input type="checkbox" value="${g.id}" checked />
      <span class="sync-group-body">
        <span class="sync-group-top">
          <span class="sync-group-icon" aria-hidden="true">${icon(g.icon, 15)}</span>
          <span class="sync-group-title">${esc(g.label)}</span>
          <span class="sync-chip ${diff.length ? 'is-diff' : 'is-same'}">${diff.length ? `${diff.length} fark` : 'Aynı'}</span>
        </span>
        <span class="sync-group-desc">${esc(g.desc)}</span>
        <span class="sync-group-diff" title="${esc(changed)}">${changed ? esc(changed) : '&nbsp;'}</span>
      </span>
    </label>`;
  }).join('');

  showModal(
    `${icon('refresh', 17)} Cihazlar Arası Eşitleme`,
    `<div class="sync-modal">
      <div class="sync-intro">${icon('info', 12)} Mobil ve masaüstü tercihleri ayrı saklanır. Seçtiğin gruplar hedef cihaza kopyalanır; kaynak cihaz değişmez.</div>
      <div class="sync-flow" id="sync-flow" aria-live="polite"></div>
      <div class="field">
        <label>Yön</label>
        <div class="sync-dir" role="radiogroup" aria-label="Eşitleme yönü">
          <button type="button" class="sync-dir-btn is-active" data-sync-dir="to" role="radio" aria-checked="true">
            <span class="sync-dir-title">Bu cihazdan ${esc(otherLabel)} cihazına</span>
            <span class="sync-dir-sub">${esc(meLabel)} → ${esc(otherLabel)}</span>
          </button>
          <button type="button" class="sync-dir-btn" data-sync-dir="from" role="radio" aria-checked="false">
            <span class="sync-dir-title">${esc(otherLabel)} cihazından bu cihaza</span>
            <span class="sync-dir-sub">${esc(otherLabel)} → ${esc(meLabel)}</span>
          </button>
        </div>
      </div>
      <div class="sync-groups-head">
        <label>Eşitlenecek gruplar <span class="sync-count" id="sync-groups-count">${PREF_SYNC_GROUPS.length}/${PREF_SYNC_GROUPS.length}</span></label>
        <div class="sync-quick">
          <button type="button" class="sync-quick-btn" id="sync-select-diff">Sadece farklılar</button>
          <button type="button" class="sync-quick-btn" id="sync-select-all">Tümünü seç</button>
        </div>
      </div>
      <div class="sync-groups" id="sync-groups">${groupCards}</div>
      <div class="sync-preview" id="sync-preview" aria-live="polite"></div>
      <div class="sync-last" id="sync-last"></div>
    </div>`,
    `<button class="btn" id="sync-cancel">Vazgeç</button><button class="btn btn-primary" id="sync-apply">${icon('refresh', 14)} <span id="sync-apply-label">Eşitle</span></button>`,
    false
  );

  let dir = 'to';
  const flow = () => {
    const src = dir === 'to' ? { name: meLabel, sub: 'Bu cihaz', p: me } : { name: otherLabel, sub: 'Diğer cihaz', p: other };
    const tgt = dir === 'to' ? { name: otherLabel, sub: 'Diğer cihaz', p: other } : { name: meLabel, sub: 'Bu cihaz', p: me };
    const el = document.getElementById('sync-flow');
    if (!el) return;
    el.innerHTML = `<div class="sync-device is-source">
        <span class="sync-device-ico" aria-hidden="true">${icon(iconFor(src.p), 18)}</span>
        <span class="sync-device-main"><span class="sync-device-role">KAYNAK</span><strong>${esc(src.name)}</strong><span>${esc(src.sub)}</span></span>
      </div>
      <span class="sync-flow-arrow" aria-hidden="true">→</span>
      <div class="sync-device is-target">
        <span class="sync-device-ico" aria-hidden="true">${icon(iconFor(tgt.p), 18)}</span>
        <span class="sync-device-main"><span class="sync-device-role">HEDEF</span><strong>${esc(tgt.name)}</strong><span>${esc(tgt.sub)}</span></span>
      </div>`;
  };

  const selection = () => {
    const ids = [...document.querySelectorAll('#sync-groups input:checked')].map((i) => i.value);
    const source = dir === 'to' ? state.prefs : otherPrefs;
    const base = dir === 'to' ? otherPrefs : state.prefs;
    const targetLabel = dir === 'to' ? otherLabel : meLabel;
    const totalFields = [];
    const byGroup = [];
    for (const g of syncGroups) {
      if (!ids.includes(g.id)) continue;
      const diff = syncGroupDiff(base, source, g);
      if (diff.length) {
        byGroup.push({ label: g.label, count: diff.length });
        totalFields.push(...diff);
      }
    }
    return { ids, targetLabel, totalFields, byGroup };
  };

  const update = () => {
    const checkedCount = document.querySelectorAll('#sync-groups input:checked').length;
    const count = document.getElementById('sync-groups-count');
    if (count) count.textContent = `${checkedCount}/${syncGroups.length}`;
    const selectAll = document.getElementById('sync-select-all');
    if (selectAll) selectAll.textContent = checkedCount === syncGroups.length ? 'Seçimi temizle' : 'Tümünü seç';
    const sel = selection();
    const preview = document.getElementById('sync-preview');
    const apply = document.getElementById('sync-apply');
    const applyLabel = document.getElementById('sync-apply-label');
    if (!preview || !apply) return;
    if (!sel.ids.length) {
      preview.className = 'sync-preview is-muted';
      preview.innerHTML = `<div class="sync-preview-head"><span class="sync-preview-icon" aria-hidden="true">${icon('info', 14)}</span><span>En az bir grup seç.</span></div>`;
      apply.disabled = true;
      if (applyLabel) applyLabel.textContent = 'Eşitle';
      return;
    }
    if (!sel.totalFields.length) {
      preview.className = 'sync-preview is-same';
      preview.innerHTML = `<div class="sync-preview-head"><span class="sync-preview-icon" aria-hidden="true">${icon('check', 14)}</span><span>Seçili gruplar hedef cihazla zaten aynı; değişecek alan yok.</span></div>`;
      apply.disabled = true;
      if (applyLabel) applyLabel.textContent = 'Eşitle';
      return;
    }
    preview.className = 'sync-preview';
    const groups = sel.byGroup.map((g) => `${esc(g.label)} <b class="mono">${g.count}</b>`).join(' · ');
    preview.innerHTML = `<div class="sync-preview-head"><span class="sync-preview-icon" aria-hidden="true">${icon('info', 14)}</span><span><strong>${esc(sel.targetLabel)}</strong> cihazında <strong>${sel.totalFields.length} alan</strong> güncellenecek</span></div>
      <div class="sync-preview-groups">${groups}</div>
      <div class="sync-preview-hint">${dir === 'to' ? 'Bu cihazdaki ayarlar değişmez.' : 'Diğer cihazdaki ayarlar değişmez.'}</div>`;
    apply.disabled = false;
    if (applyLabel) applyLabel.textContent = `Eşitle (${sel.totalFields.length})`;
  };

  const last = document.getElementById('sync-last');
  if (last) {
    const txt = syncLastText();
    last.innerHTML = txt ? `${icon('clock', 12)} <span>Son eşitleme: ${esc(txt)}</span>` : `${icon('info', 12)} <span>Bu cihazda henüz eşitleme kaydı yok.</span>`;
  }
  flow();
  update();

  document.getElementById('sync-cancel')?.addEventListener('click', () => closeModal());
  document.querySelectorAll('#sync-groups input').forEach((inp) => inp.addEventListener('change', update));
  document.querySelectorAll('[data-sync-dir]').forEach((btn) => btn.addEventListener('click', () => {
    dir = btn.dataset.syncDir === 'from' ? 'from' : 'to';
    document.querySelectorAll('[data-sync-dir]').forEach((b) => {
      const active = b === btn;
      b.classList.toggle('is-active', active);
      b.setAttribute('aria-checked', active ? 'true' : 'false');
    });
    flow();
    update();
  }));
  document.getElementById('sync-select-diff')?.addEventListener('click', () => {
    document.querySelectorAll('#sync-groups input').forEach((inp) => {
      const g = syncGroups.find((x) => x.id === inp.value);
      inp.checked = !!g && syncGroupDiff(state.prefs, otherPrefs, g).length > 0;
    });
    update();
  });
  document.getElementById('sync-select-all')?.addEventListener('click', () => {
    const inputs = [...document.querySelectorAll('#sync-groups input')];
    const allChecked = inputs.length > 0 && inputs.every((inp) => inp.checked);
    inputs.forEach((inp) => { inp.checked = !allChecked; });
    update();
  });

  document.getElementById('sync-apply')?.addEventListener('click', async () => {
    const sel = selection();
    if (!sel.ids.length || !sel.totalFields.length) return;
    const btn = document.getElementById('sync-apply');
    if (btn) btn.disabled = true;
    const fields = new Set(sel.ids.flatMap((id) => syncGroups.find((g) => g.id === id)?.fields || []));
    const source = dir === 'to' ? state.prefs : otherPrefs;
    const base = dir === 'to' ? otherPrefs : state.prefs;
    const target = dir === 'to' ? other : me;
    const targetLabel = dir === 'to' ? otherLabel : meLabel;
    const merged = { ...base };
    for (const f of fields) merged[f] = prefFieldValue(source[f], f);
    try {
      const saved = await api(`/api/prefs?profile=${target}`, { method: 'PUT', body: merged });
      try {
        localStorage.setItem(SYNC_LAST_KEY, JSON.stringify({
          at: Date.now(),
          from: dir === 'to' ? meLabel : otherLabel,
          to: targetLabel,
          fields: sel.totalFields.length,
        }));
      } catch {}
      if (target === me) applyPrefs(saved);
      closeModal();
      render();
      toast(`${targetLabel} güncellendi · ${sel.totalFields.length} alan`);
    } catch (err) {
      toast(err.message, 'err');
      if (btn) btn.disabled = false;
    }
  });
}

async function persistPrefs(patch, opts = {}) {
  const next = { ...state.prefs, ...patch };
  applyPrefs(next);
  if (!opts.silentRender) render();
  try { await api('/api/prefs', { method: 'PUT', body: next }); }
  catch (err) { toast(err.message, 'err'); }
}

// Custom catalog sources: index.json URLs (https). Custom sources are
// passive by default; users enable them in the store source manager.
const MAX_CUSTOM_STORE_SOURCES = 8;
function normalizeCustomStoreSources(list) {
  if (!Array.isArray(list)) return [];
  const out = [];
  for (const c of list) {
    const id = String(c?.id || '').trim();
    const url = String(c?.url || '').trim();
    if (!/^c-[a-z0-9]{4,16}$/.test(id) || out.some(s => s.id === id)) continue;
    if (!url || url.length > 500 || !/^https:\/\//i.test(url)) continue;
    let name = String(c?.name || '').trim().slice(0, 48);
    try { if (!name) name = new URL(url).host; } catch { continue; }
    out.push({ id, name, url });
    if (out.length >= MAX_CUSTOM_STORE_SOURCES) break;
  }
  return out;
}

// Stable client-side id for a custom source; the server only validates format.
function customSourceId(url) {
  let h = 0x811c9dc5;
  for (let i = 0; i < url.length; i++) {
    h ^= url.charCodeAt(i);
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return 'c-' + h.toString(36).padStart(7, '0').slice(-8);
}

// Accepts raw.githubusercontent.com style index URLs and GitHub blob links.
function normalizeCustomStoreURL(raw) {
  const value = String(raw || '').trim();
  if (!value) return '';
  let u;
  try { u = new URL(value); } catch { return ''; }
  if (u.protocol !== 'https:') return '';
  if (u.hostname === 'github.com') {
    const parts = u.pathname.split('/').filter(Boolean);
    if (parts.length >= 5 && parts[2] === 'blob') return `https://raw.githubusercontent.com/${parts[0]}/${parts[1]}/${parts.slice(3).join('/')}`;
    return '';
  }
  if (u.hostname === 'raw.githubusercontent.com' || u.hostname !== 'github.com') return u.toString();
  return '';
}

function applyPrefs(p) {
  const dockPos = ['bottom', 'left', 'right'].includes(p?.dock_position) ? p.dock_position : 'bottom';
  const customStoreSources = normalizeCustomStoreSources(p?.store_custom_sources);
  const storeSourceIds = ['casaos', 'umbrel', 'runtipi', ...customStoreSources.map(s => s.id)];
  state.prefs = {
    theme: p?.theme || 'dark',
    accent: p?.accent || 'sky',
    locale: p?.locale || 'tr',
    wallpaper: p?.wallpaper || 'aurora',
    wallpaper_url: p?.wallpaper_url || '',
    glass_blur: Number(p?.glass_blur) || 18,
    wallpaper_dim: p?.wallpaper_dim ?? 32,
    glass_opacity: Number(p?.glass_opacity) || 62,
    dock_compact: !!p?.dock_compact,
    dock_position: dockPos,
    dock_autohide: p?.dock_autohide !== undefined ? !!p.dock_autohide : true,
    dock_order: normalizeDockIds(p?.dock_order),
    dock_hub: normalizeDockIds(p?.dock_hub),
    show_widgets: p?.show_widgets !== undefined ? !!p.show_widgets : true,
    auto_lock_min: Math.max(0, Math.min(240, Number(p?.auto_lock_min) || 0)),
    term_font_size: Math.max(10, Math.min(24, Number(p?.term_font_size) || 14)),
    ui_font: ['system', 'mono', 'serif'].includes(p?.ui_font) ? p.ui_font : 'system',
    public_url: String(p?.public_url || '').trim().replace(/\/+$/, ''),
    widget_order: normalizeWidgetIdList(p?.widget_order),
    hidden_widgets: normalizeWidgetIdList(p?.hidden_widgets),
    app_order: normalizeIdList(p?.app_order, null, 200),
    favorite_apps: normalizeIdList(p?.favorite_apps, null, 200),
    hidden_apps: normalizeIdList(p?.hidden_apps, null, 200),
    pinned_folders: normalizeIdList(p?.pinned_folders, null, 50),
    hidden_places: normalizeIdList(p?.hidden_places, null, 30),
    places_order: normalizeIdList(p?.places_order, null, 40),
    hide_recent_files: !!p?.hide_recent_files,
    files_double_click: !!p?.files_double_click,
    desktop_icon_size: ['sm', 'md', 'lg'].includes(p?.desktop_icon_size) ? p.desktop_icon_size : 'md',
    files_icon_size: Math.max(44, Math.min(96, Number(p?.files_icon_size) || 60)),
    files_view: p?.files_view === 'list' ? 'list' : 'grid',
    window_open_mode: ['window', 'maximized', 'last'].includes(p?.window_open_mode) ? p.window_open_mode : 'last',
    hide_app_ports: !!p?.hide_app_ports,
    app_overrides: (p?.app_overrides && typeof p.app_overrides === 'object') ? p.app_overrides : {},
    openlist_collapsed: !!p?.openlist_collapsed,
    openlist_hidden: normalizeIdList(p?.openlist_hidden, null, 50),
    store_sources: Array.isArray(p?.store_sources)
      ? storeSourceIds.filter(id => p.store_sources.includes(id))
      : [],
    store_custom_sources: customStoreSources,
  };
  state.filesView = state.prefs.files_view;
  runtime.termFontSize = state.prefs.term_font_size;
  let effTheme = state.prefs.theme;
  if (effTheme === 'system') {
    effTheme = window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
  }
  const root = document.documentElement;
  root.dataset.theme = effTheme;
  root.dataset.uiFont = state.prefs.ui_font || 'system';
  root.dataset.accent = state.prefs.accent;
  root.dataset.wallpaper = state.prefs.wallpaper;
  root.lang = state.prefs.locale;
  try { localStorage.setItem('hc-locale', state.prefs.locale); } catch {}
  document.body.dataset.dockPos = state.prefs.dock_position;
  document.body.dataset.dockAutohide = state.prefs.dock_autohide ? 'true' : 'false';
  document.body.dataset.desktopIconSize = state.prefs.desktop_icon_size;
  document.body.dataset.hideAppPorts = state.prefs.hide_app_ports ? 'true' : 'false';
  applyFilesIconSizeCSS(state.prefs.files_icon_size);
  root.style.setProperty('--glass-blur', `${state.prefs.glass_blur}px`);
  root.style.setProperty('--wallpaper-dim', String(Math.max(0, Math.min(0.8, state.prefs.wallpaper_dim / 100))));
  root.style.setProperty('--glass-alpha', String(Math.max(0.35, Math.min(0.92, state.prefs.glass_opacity / 100))));

  // Custom wallpaper is served behind the session cookie. Setting it on the
  // login screen makes the request 401 and the browser may not retry the same
  // URL after login; only attach it once authenticated (and reload on unlock).
  if (state.authenticated && state.prefs.wallpaper === 'custom' && state.prefs.wallpaper_url) {
    const bg = `url("${state.prefs.wallpaper_url.replaceAll('"', '')}")`;
    if ($wpLayer.style.backgroundImage === bg) {
      $wpLayer.style.backgroundImage = '';
      void $wpLayer.offsetWidth;
    }
    $wpLayer.style.backgroundImage = bg;
  } else {
    $wpLayer.style.backgroundImage = '';
  }
}

// ---- Window 5: Modern Sidebar Settings & Theme Studio ----
function renderSettingsWindow() {
  const accents = [['sky', '#0284c7'], ['cyan', '#0891b2'], ['blue', '#2563eb'], ['indigo', '#4f46e5'], ['violet', '#7c3aed'], ['fuchsia', '#c026d3'], ['rose', '#e11d48'], ['red', '#dc2626'], ['coral', '#ea580c'], ['amber', '#d97706'], ['yellow', '#ca8a04'], ['lime', '#65a30d'], ['green', '#16a34a'], ['emerald', '#059669'], ['teal', '#0d9488'], ['slate', '#475569']];
  const stabs = [
    ['themes',    'Görünüm & Temalar', 'palette', 'Tema, vurgu rengi, duvar kağıdı ve cam'],
    ['desktop',   'Masaüstü & Dock', 'grid', 'Widget’lar, simge boyutu ve dock düzeni'],
    ...(state.isAdmin ? [
      ['network',   'Ağ & Paylaşım', 'globe', 'Dosya paylaşımları ve bulut bağlantıları'],
      ['connections', 'Bağlantılar', 'link', 'Ters proxy algılama ve uygulama eşlemesi'],
      ['remote',    'Uzak Erişim', 'monitor', 'Terminal, VNC ve SSH kısayolları'],
      ['maintenance', 'Bakım Merkezi', 'layers', 'Yedek, güncelleme, güvenlik ve Git karşılaştırması'],
    ] : []),
    ['security',  state.isAdmin ? 'Güvenlik & Sistem' : 'Güvenlik', 'shield', state.isAdmin ? 'Oturum kilidi, yedekleme ve sürüm' : 'Oturum güvenliği ve parola'],
    ...(state.isAdmin ? [['users', 'Kullanıcılar', 'users', 'Aile hesapları, klasör ve uygulama izinleri']] : []),
    ['about',     'Hakkında', 'info', 'Sürüm, geliştirici ve destek'],
  ];
  const requestedTab = (state.settingsTab === 'users' || state.settingsTab === 'maintenance') && !state.isAdmin ? 'themes' : state.settingsTab;
  const validTab = stabs.some(([id]) => id === requestedTab) ? requestedTab : 'themes';
  const mobile = window.matchMedia('(max-width: 760px)').matches;
  const mobileDevice = state.deviceProfile === 'mobile' || mobile;
  if (mobile && !state.settingsMobileOpen) {
    return `<div class="settings-mobile-list" data-settings-page="menu" aria-label="Ayar kategorileri">
      ${stabs.map(([id, lbl, ic, desc]) => `
        <button class="settings-mobile-cat" data-stab="${id}">
          <span class="settings-mobile-cat-ic">${icon(ic, 20)}</span>
          <span class="settings-mobile-cat-text">
            <strong>${esc(lbl)}</strong>
            <span class="cell-sub">${esc(mobileDevice && id === 'security' ? (state.isAdmin ? 'Oturum güvenliği, yedekleme ve sürüm' : 'Oturum güvenliği ve parola') : desc)}</span>
          </span>
          ${icon('chevronRight', 18)}
        </button>
      `).join('')}
    </div>`;
  }
  const mobileDetail = mobile && state.settingsMobileOpen;

  let body = '';
  if (validTab === 'themes') {
    body = `
      <div class="settings-head">
        <h2>Görünüm & Temalar</h2>
        <span class="cell-sub">Tek tıkla hazır tema uygula veya vurgu rengini ve dili özelleştir</span>
      </div>
      <section class="panel panel-pad">
        <h3 style="margin:0 0 12px;font-size:15px">${icon('palette', 16)} Hazır Görünüm Temaları</h3>
        <div class="preset-grid" style="margin-bottom:0">
          ${THEME_PRESETS.map((pr) => `
            <button class="preset-card" data-preset="${pr.id}">
              <span class="preset-preview" style="background:${pr.bg}"></span>
              <span class="preset-meta">
                <strong class="preset-name">${esc(pr.name)}</strong>
                <span class="preset-desc cell-sub">${esc(pr.desc)}</span>
              </span>
            </button>
          `).join('')}
        </div>
      </section>
      <div class="two-col">
        <section class="panel panel-pad">
          <div class="field">
            <label>Tema Modu</label>
            <div class="pills">
              ${[['dark', 'Koyu Cam'], ['light', 'Açık Cam'], ['system', 'Sistem']].map(([id, lbl]) => `<button class="pill ${state.prefs.theme === id ? 'active' : ''}" data-set-theme="${id}">${lbl}</button>`).join('')}
            </div>
          </div>
          <div class="field" style="margin-bottom:0">
            <label>Vurgu Rengi</label>
            <div class="swatch-row">
              ${accents.map(([id, hex]) => `<button class="swatch ${state.prefs.accent === id ? 'active' : ''}" style="background:${hex}" data-set-accent="${id}">${state.prefs.accent === id ? icon('check', 14) : ''}</button>`).join('')}
            </div>
          </div>
        </section>
        <section class="panel panel-pad">
          <div class="field" style="margin-bottom:0">
            <label>Arayüz Dili</label>
            <div class="cell-sub" style="margin-bottom:8px">Temel etiket ve bildirim dilini seç.</div>
            <div class="pills">
              <button class="pill ${state.prefs.locale === 'tr' ? 'active' : ''}" data-set-locale="tr">Türkçe</button>
              <button class="pill ${state.prefs.locale === 'en' ? 'active' : ''}" data-set-locale="en">English</button>
            </div>
          </div>
        </section>
      </div>
      <div class="two-col">
        <section class="panel panel-pad">
          <h3 style="margin:0 0 12px;font-size:15px">${icon('image', 16)} Duvar Kağıdı Galerisi</h3>
          <div class="wp-grid">
            ${WALLPAPERS.map((w) => `<button class="wp-item ${state.prefs.wallpaper === w.id ? 'active' : ''}" style="background:${w.bg}" data-set-wp="${w.id}" title="${esc(w.name)}" aria-label="${esc(w.name)}" aria-pressed="${state.prefs.wallpaper === w.id}"><span class="wp-item-check" aria-hidden="true">${icon('check', 11)}</span><span class="wp-item-name">${esc(w.name)}</span></button>`).join('')}
          </div>
          <div style="display:flex;gap:8px;margin-bottom:14px;flex-wrap:wrap">
            ${state.isAdmin ? `<label class="btn btn-primary btn-sm" style="cursor:pointer">
              ${icon('upload', 14)} Kendi Fotoğrafını Yükle
              <input type="file" id="inp-wp-upload" accept="image/png,image/jpeg,image/webp" style="display:none" />
            </label>` : `<span class="cell-sub" style="display:flex;align-items:center">${icon('info', 14)} Sunucuya görsel yükleme yalnız yöneticiye açık; https:// adresi kullanabilirsin.</span>`}
          </div>
          <div class="field" style="margin-bottom:0">
            <label for="wp-url-inp">veya Görsel URL’si (https://)</label>
            <div style="display:flex;gap:8px">
              <input class="input mono" id="wp-url-inp" placeholder="https://..." value="${esc(state.prefs.wallpaper === 'custom' ? state.prefs.wallpaper_url : '')}" />
              <button class="btn btn-sm" id="btn-wp-url">Uygula</button>
            </div>
          </div>
        </section>

        <section class="panel panel-pad">
          <h3 style="margin:0 0 16px;font-size:15px">${icon('sliders', 16)} Buzlu Cam İnce Ayarları</h3>
          <div class="field">
            <label>Cam Bulanıklığı: <strong class="mono">${state.prefs.glass_blur}px</strong></label>
            <input type="range" id="rng-blur" min="6" max="30" value="${state.prefs.glass_blur}" />
          </div>
          <div class="field">
            <label>Cam Opaklığı: <strong class="mono">${state.prefs.glass_opacity}%</strong></label>
            <input type="range" id="rng-alpha" min="40" max="90" value="${state.prefs.glass_opacity}" />
          </div>
          <div class="field" style="margin-bottom:0">
            <label>Duvar Kağıdı Karartma: <strong class="mono">${state.prefs.wallpaper_dim}%</strong></label>
            <input type="range" id="rng-dim" min="0" max="80" value="${state.prefs.wallpaper_dim}" />
          </div>
        </section>
      </div>
    `;
  } else if (validTab === 'desktop') {
    const hiddenWidgets = (state.prefs.hidden_widgets || []).length;
    body = `
      <div class="settings-head">
        <h2>Masaüstü & Dock</h2>
        <span class="cell-sub">Dock davranışını, sistem widget’larını, dosyalar ve terminal yazı boyutunu düzenle</span>
      </div>
      <section class="panel panel-pad">
        <div class="kv-list">
          <div class="kv-row">
            <div><strong>Dock Konumu</strong><div class="cell-sub">Dock çubuğunu masaüstünün altına, soluna veya sağına hizalar.</div></div>
            <div class="pills">
              ${[['bottom', 'Alt'], ['left', 'Sol'], ['right', 'Sağ']].map(([id, lbl]) => `<button class="pill ${state.prefs.dock_position === id ? 'active' : ''}" data-set-dockpos="${id}">${lbl}</button>`).join('')}
            </div>
          </div>
          <div class="kv-row">
            <div><strong>Tam Ekranda Dock’u Otomatik Gizle</strong><div class="cell-sub">Kapalıyken tam ekranda pencereyle bitişik kenar paneline dönüşür; açıkken fare kenara gelince görünür.</div></div>
            ${settingSwitch('btn-toggle-dock-autohide', state.prefs.dock_autohide, 'Açık', 'Kapalı')}
          </div>
          <div class="kv-row">
            <div><strong>Kompakt Dock</strong><div class="cell-sub">Küçük ekranlar veya daha fazla çalışma alanı için daha ince dock simgeleri ve ray (56px).</div></div>
            ${settingSwitch('btn-toggle-dock', state.prefs.dock_compact, 'Açık', 'Kapalı')}
          </div>
          ${state.isAdmin ? `<div class="kv-row">
            <div><strong>Port Etiketlerini Gizle</strong><div class="cell-sub">Ana ekrandaki uygulama kartlarında <code>:32780</code> gibi port bilgisini gizler.</div></div>
            ${settingSwitch('btn-toggle-app-ports', state.prefs.hide_app_ports, 'Gizli', 'Görünür')}
          </div>` : ''}
          <div class="kv-row">
            <div><strong>Masaüstü Simge Boyutu</strong><div class="cell-sub">${state.isAdmin ? 'Ana ekrandaki uygulama ve konteyner simgelerinin boyutunu ayarlar.' : 'Ana ekrandaki uygulama simgelerinin boyutunu ayarlar.'} Mobilde Küçük 4'lü, Normal 3'lü, Büyük 2'li sıra gösterir.</div></div>
            <div class="pills">
              ${[['sm', 'Küçük'], ['md', 'Normal'], ['lg', 'Büyük']].map(([id, lbl]) => `<button class="pill ${(state.prefs.desktop_icon_size || 'md') === id ? 'active' : ''}" data-set-desktop-iconsize="${id}">${lbl}</button>`).join('')}
            </div>
          </div>
          <div class="kv-row">
            ${state.isAdmin
              ? `<div><strong>Sistem Widget Şeridini Göster</strong><div class="cell-sub">CPU, RAM, depolama ve ağ cam kartları masaüstünün üst bölümünde görünür.</div></div>`
              : `<div><strong>Widget’ları Göster</strong><div class="cell-sub">Hava durumu ve not kartlarını masaüstünün üst bölümünde gösterir.</div></div>`}
            ${settingSwitch('btn-toggle-widgets', state.prefs.show_widgets, 'Açık', 'Gizli')}
          </div>
          <div class="kv-row">
            <div><strong>Pencere Açılış Biçimi</strong><div class="cell-sub">Yeni pencerelerin nasıl açılacağını belirler. “Son Durumu Hatırla” son kullandığın büyütme durumunu korur.</div></div>
            <div class="pills win-mode-pills">
              ${[['window', 'Pencere'], ['maximized', 'Tam Ekran'], ['last', 'Son Durumu Hatırla']].map(([id, lbl]) => `<button type="button" class="pill ${(state.prefs.window_open_mode || 'last') === id ? 'active' : ''}" data-set-winopen="${id}">${lbl}</button>`).join('')}
            </div>
          </div>
          ${hiddenWidgets > 0 || !state.prefs.show_widgets ? `
          <div class="kv-row">
            <div><strong>Gizli Widget’lar</strong><div class="cell-sub">${!state.prefs.show_widgets ? (state.isAdmin ? 'Widget şeridi şu anda tamamen gizli; tek tıkla geri açabilirsin.' : 'Widget’lar şu anda tamamen gizli; tek tıkla geri açabilirsin.') : `${hiddenWidgets} widget tekil olarak gizlendi.`}</div></div>
            <button class="btn btn-sm" id="btn-restore-widgets-settings">${icon('eye', 14)} Tüm Widget’ları Geri Getir</button>
          </div>` : ''}
          <div class="kv-row">
            <div><strong>Masaüstü Düzeni</strong><div class="cell-sub">Widget ve uygulama simge sırasını sürükleyip bırakarak düzenle veya varsayılana sıfırla.</div></div>
            <div class="settings-inline-actions">
              <button class="btn btn-sm" id="btn-enter-desktop-edit">${icon('edit', 14)} Konumları Düzenle</button>
              <button class="btn btn-sm" id="btn-reset-layout">${icon('refresh', 14)} Düzeni Sıfırla</button>
            </div>
          </div>
          <div class="kv-row">
            <div><strong>Arayüz Yazı Tipi</strong><div class="cell-sub">Mono seçimi arayüze ve terminale IBM Plex Mono uygular.</div></div>
            <div class="pills ui-font-pills" role="group" aria-label="Arayüz yazı tipi">
              ${[['system', 'Sistem'], ['mono', 'Mono'], ['serif', 'Serif']].map(([id, lbl]) => `<button type="button" class="pill ${(state.prefs.ui_font || 'system') === id ? 'active' : ''}" data-set-uifont="${id}" aria-pressed="${(state.prefs.ui_font || 'system') === id}">${lbl}</button>`).join('')}
            </div>
          </div>
          ${state.isAdmin ? `<div class="kv-row">
            <div><strong>Varsayılan Terminal Yazı Boyutu</strong><div class="cell-sub">Canlı PTY terminalinde kullanılan yazı boyutu; terminal içindeki A-/A+ düğmeleri de bu değeri kaydeder.</div></div>
            <div class="pills">
              ${[12, 13, 14, 15, 16, 18].map((sz) => `<button class="pill ${(Number(state.prefs.term_font_size) || 14) === sz ? 'active' : ''}" data-set-termfont="${sz}">${sz}px</button>`).join('')}
            </div>
          </div>` : ''}
        </div>
      </section>
      <section class="panel panel-pad" style="margin-top:16px">
        <div class="cw-settings-head">
          <div>
            <h3 style="margin:0;font-size:15px">${icon('folder', 15)} Dosyalar</h3>
            <div class="cell-sub">Dosya yöneticisi ve masaüstü dosya açma davranışı</div>
          </div>
        </div>
        <div class="kv-list">
          <div class="kv-row">
            <div><strong>Son Gidilen Klasörleri Göster</strong><div class="cell-sub">Dosyalar uygulamasının sol hızlı erişim menüsünde “Son Gidilenler” bölümünü gösterir.</div></div>
            ${settingSwitch('btn-toggle-recent-files', !state.prefs.hide_recent_files, 'Açık', 'Gizli')}
          </div>
          <div class="kv-row">
            <div><strong>Dosyaları Çift Tıkla Aç</strong><div class="cell-sub">Masaüstünde tek tık seçer, çift tık klasör veya dosyayı açar. Kapalıyken tek tıkla açılır; mobilde her zaman tek dokunuş geçerlidir.</div></div>
            ${settingSwitch('btn-toggle-files-dblclick', state.prefs.files_double_click, 'Açık', 'Kapalı')}
          </div>
        </div>
      </section>
      <section class="panel panel-pad" style="margin-top:16px">
        <div class="cw-settings-head">
          <div>
            <h3 style="margin:0;font-size:15px">${icon('grid', 15)} ${state.isAdmin ? 'Uygulama Widget’ları' : 'Kişisel Widget’larım'}</h3>
            <div class="cell-sub">${state.isAdmin ? 'Uptime Kuma, AdGuard Home, Jellyfin, qBittorrent, özel JSON API, hava durumu veya not kartlarını ekle; sistem widget’larını seçtiğin kullanıcılarla paylaş.' : 'Hava durumu ve hızlı not kartlarını ekle. Herkes yalnız kendi kartlarını görür.'}</div>
          </div>
          <button class="btn btn-primary btn-sm" id="btn-settings-add-widget">${icon('plus', 14)} Widget Ekle</button>
        </div>
        ${(state.widgets || []).length ? `
          <div class="cw-settings-list">
            ${(state.widgets || []).map((w) => {
              const meta = widgetKindMeta(w.kind);
              const isHidden = (state.prefs.hidden_widgets || []).includes(`cw:${w.id}`);
              const isPersonalKind = w.kind === 'weather' || w.kind === 'notes';
              const ownedByMember = !!w.owner;
              const isMine = ownedByMember && String(w.owner).toLowerCase() === String(state.username || '').toLowerCase();
              const canManage = state.isAdmin || isMine;
              const sharedCount = (w.shared_with || []).length;
              const badges = [];
              if (ownedByMember) badges.push(state.isAdmin && !isMine ? `${w.owner} · kişisel` : 'Kişisel');
              else if (isPersonalKind) badges.push('Kişisel');
              if (!isPersonalKind) badges.push(sharedCount ? (state.isAdmin ? `${sharedCount} kullanıcıya açık` : 'Paylaşılan') : 'Yalnız yönetici');
              if (isHidden) badges.push('Gizli');
              return `
                <div class="cw-settings-row">
                  <div class="cw-settings-info">
                    ${icon(meta.icon, 16)}
                    <div style="min-width:0">
                      <div><strong>${esc(w.title)}</strong> <span class="badge">${esc(meta.label)}</span> ${badges.map((b) => `<span class="badge">${esc(b)}</span>`).join(' ')}</div>
                      <div class="cell-sub mono" style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(w.kind === 'notes' ? (w.notes || 'Not').slice(0, 60) : (w.kind === 'weather' ? (w.city || 'Şehir') : (w.container ? `konteyner: ${w.container}` : (w.url || ''))))}</div>
                    </div>
                  </div>
                  <div class="cw-settings-actions">
                    ${canManage ? `<button class="btn btn-sm" data-cw-edit="${esc(w.id)}" title="Düzenle">${icon('edit', 13)} Düzenle</button>
                    <button class="btn btn-sm btn-danger" data-cw-del="${esc(w.id)}" title="Sil">${icon('trash', 13)}</button>` : ''}
                  </div>
                </div>`;
            }).join('')}
          </div>
        ` : `<div class="cell-sub">${state.isAdmin ? 'Henüz özel widget eklenmedi. “Widget Ekle” ile Uptime Kuma, API veya hızlı not ekleyebilirsin.' : 'Henüz widget’ın yok. “Widget Ekle” ile hava durumu veya hızlı not ekleyebilirsin.'}</div>`}
      </section>
      <section class="panel panel-pad" style="margin-top:16px">
        <div class="cw-settings-head">
          <div>
            <h3 style="margin:0;font-size:15px">${icon('refresh', 15)} Cihazlar Arası Eşitleme</h3>
            <div class="cell-sub">Bu cihaz: <strong>${state.deviceProfile === 'mobile' ? 'Mobil' : 'Masaüstü'}</strong>. Tema, düzen, dock, dosyalar, cihaz ve ağ tercihlerini gruplar hâlinde diğer cihaza kopyala.</div>
            ${syncLastText() ? `<div class="cell-sub" style="margin-top:4px">${icon('clock', 12)} Son eşitleme: ${esc(syncLastText())}</div>` : ''}
          </div>
          <button class="btn btn-sm" id="btn-sync-prefs">${icon('refresh', 14)} Eşitle…</button>
        </div>
      </section>
    `;
  } else if (validTab === 'network') {
    const rawIPs = (state.system?.ips || []).map((ip) => String(ip).trim()).filter(Boolean);
    const tsIPs = rawIPs.filter((ip) => ip.split(' ')[0].startsWith('100.'));
    const lanIPs = rawIPs.filter((ip) => !ip.split(' ')[0].startsWith('100.'));
    body = `
      <div class="settings-head">
        <h2>Ağ & Paylaşım</h2>
        <span class="cell-sub">Kısa paylaşım linkleri ve QR kodları için varsayılan alan adını yönet</span>
      </div>
      <section class="panel panel-pad">
        <h3 style="margin:0 0 8px;font-size:15px">${icon('globe', 16)} Varsayılan Paylaşım / Public Base URL</h3>
        <div class="cell-sub" style="margin-bottom:12px">Reverse proxy veya özel alan adın varsa (ör. <span class="mono">https://home.alanadim.com</span>) paylaşım linklerinde ve QR kodlarında ilk seçenek olarak kullanılır.</div>
        <div style="display:flex;gap:8px;flex-wrap:wrap">
          <input class="input mono" id="public-url-inp" type="url" placeholder="https://home.alanadim.com" value="${esc(state.prefs.public_url || '')}" style="flex:1;min-width:220px" />
          <button class="btn btn-primary btn-sm" id="btn-save-public-url">${icon('check', 14)} Kaydet</button>
          ${state.prefs.public_url ? `<button class="btn btn-sm" id="btn-clear-public-url">Temizle</button>` : ''}
        </div>
      </section>
      <div class="two-col">
        <section class="panel panel-pad">
          <h3 style="margin:0 0 12px;font-size:15px">${icon('activity', 16)} Yerel & Tailscale IP Adresleri</h3>
          ${rawIPs.length === 0 ? `<div class="cell-sub">Algılanan ağ adresi bulunamadı.</div>` : `
            ${tsIPs.length ? `
              <div class="field">
                <label>Tailscale</label>
                <div class="ip-chip-row">
                  ${tsIPs.map((ip) => { const clean = ip.split(' ')[0]; return `<button class="ip-chip mono" data-copy-text="${esc(clean)}" title="IP kopyala">${icon('copy', 12)} ${esc(clean)}</button>`; }).join('')}
                </div>
              </div>` : ''}
            ${lanIPs.length ? `
              <div class="field" style="margin-bottom:0">
                <label>Yerel Ağ (LAN)</label>
                <div class="ip-chip-row">
                  ${lanIPs.map((ip) => { const clean = ip.split(' ')[0]; return `<button class="ip-chip mono" data-copy-text="${esc(clean)}" title="IP kopyala">${icon('copy', 12)} ${esc(clean)}</button>`; }).join('')}
                </div>
              </div>` : ''}
          `}
        </section>
        <section class="panel panel-pad">
          <h3 style="margin:0 0 12px;font-size:15px">${icon('link', 16)} Aktif Dosya Paylaşımları</h3>
          <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
            <div>
              <strong class="summary-num mono">${state.shares.length}</strong>
              <div class="cell-sub">Aktif kısa link / QR paylaşımı</div>
            </div>
            <button class="btn btn-primary btn-sm" id="btn-jump-shares">${icon('link', 14)} Paylaşımları Yönet</button>
          </div>
        </section>
      </div>
    `;
  } else if (validTab === 'connections') {
    const nst = state.npmStatus || {};
    const cfgd = !!nst.configured;
    const det = nst.detected || [];
    const pref = nst.preference || 'auto';
    const lastSync = nst.last_sync ? new Date(nst.last_sync).toLocaleString(uiLocale()) : '';
    const proxyOpts = [['auto', 'Otomatik algıla (önerilen)'], ['npm', 'Nginx Proxy Manager'], ['traefik', 'Traefik'], ['caddy', 'Caddy'], ['nginx', 'Nginx']];
    const showNPM = pref === 'npm' || (pref === 'auto' && nst.effective === 'npm');
    const hasMap = (nst.mappings || []).length > 0;
    body = `
      <div class="settings-head">
        <h2>Bağlantılar</h2>
        <span class="cell-sub">Ters proxy türü çalışan konteynerlerden otomatik algılanır; parolalar sunucuda 0600 dosyada saklanır, arayüze dönmez</span>
      </div>
      <section class="panel panel-pad">
        <h3 style="margin:0 0 8px;font-size:15px">${icon('link', 16)} Ters Proxy</h3>
        <div class="cell-sub" style="margin-bottom:10px">NPM, Traefik, Caddy ve Nginx konteynerleri algılanır; alan adları Docker konteynerleriyle eşlenir. Alcove proxy yapılandırmasını değiştirmez, yalnız okur.</div>
        <div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:10px" aria-label="Algılanan ters proxy konteynerleri">
          ${det.length ? det.map((d) => `<span class="badge ok" title="${esc(d.image || '')}">${icon('check', 12)} ${esc(d.label || d.type)}${d.container ? ` · ${esc(d.container)}` : ''}</span>`).join('') : `<span class="badge">Algılanan proxy konteyneri yok</span>`}
        </div>
        <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:flex-end">
          <div class="field" style="margin:0;flex:1;min-width:200px;max-width:420px">
            <label for="proxy-pref">Proxy türü</label>
            <select class="input" id="proxy-pref">
              ${proxyOpts.map(([v, l]) => `<option value="${v}" ${pref === v ? 'selected' : ''}>${l}</option>`).join('')}
            </select>
          </div>
          <button class="btn btn-primary btn-sm" id="btn-proxy-pref">${icon('check', 14)} Kaydet</button>
          <button class="btn btn-sm" id="btn-proxy-sync">${icon('refresh', 14)} Şimdi Eşle</button>
        </div>
        <div style="margin-top:10px;display:flex;gap:6px;flex-wrap:wrap;align-items:center">
          ${nst.effective ? `<span class="badge ok">${icon('check', 12)} Etkin: ${esc(nst.effective_label || nst.effective)}</span>` : `<span class="badge">Etkin proxy yok</span>`}
          ${nst.source ? `<span class="cell-sub">${esc(nst.source)}</span>` : ''}
          ${(nst.matched_count || nst.host_count) ? `<span class="cell-sub">${nst.host_count || 0} kayıt · ${nst.matched_count || 0} uygulama eşleşti${lastSync ? ` · ${esc(lastSync)}` : ''}</span>` : ''}
        </div>
        ${nst.last_error ? `<div class="settings-note" style="color:var(--err);margin-top:8px">${icon('info', 13)} ${esc(nst.last_error)}</div>` : ''}
        ${hasMap ? `
          <div class="kv-list" style="margin-top:10px">
            ${(nst.mappings || []).map((m) => `<div class="kv-row proxy-map-row"><span class="kv-k mono">${esc(m.container_name)}</span><span class="kv-v mono proxy-map-target" style="font-size:12px"><span class="proxy-map-domain">${esc(m.domain)}</span>${m.forward_host ? `<span class="proxy-map-sep" aria-hidden="true">·</span><span class="proxy-map-host">${esc(m.forward_host)}:${m.forward_port || 80}</span>` : ''}</span></div>`).join('')}
          </div>` : `<div class="cell-sub" style="margin-top:8px">Henüz eşleşen uygulama yok; proxy hedefi konteyner adı, ağ IP'si veya yayınlanan port olmalı.</div>`}
        ${(nst.externals || []).length ? `<div class="cell-sub" style="margin-top:8px">Dış servisler: ${(nst.externals || []).map((e) => `${esc(e.name)} (${esc(e.domain)})`).join(', ')}</div>` : ''}
      </section>
      <section class="panel panel-pad" id="npm-config-panel"${showNPM ? '' : ' hidden'}>
        <h3 style="margin:0 0 8px;font-size:15px">${icon('link', 16)} Nginx Proxy Manager (NPM)</h3>
        <div class="cell-sub" style="margin-bottom:12px">NPM API'si parola ile oturum açar; Alcove yalnız proxy kayıtlarını okur, NPM'de hiçbir şeyi değiştirmez.</div>
        <div class="field"><label for="npm-url">NPM Adresi</label><input class="input mono" id="npm-url" type="url" placeholder="http://192.168.1.10:8181" value="${esc(nst.url || '')}" /></div>
        <div class="form-grid-2">
          <div class="field"><label for="npm-email">E-posta</label><input class="input" id="npm-email" type="email" placeholder="admin@ornek.com" value="${esc(nst.email || '')}" autocomplete="username" /></div>
          <div class="field"><label for="npm-pass">Parola</label><input class="input" id="npm-pass" type="password" placeholder="${cfgd ? 'Kayıtlı — değiştirmek için yaz' : 'NPM parolası'}" autocomplete="current-password" /></div>
        </div>
        <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:4px">
          <button class="btn btn-primary btn-sm" id="btn-npm-save">${icon('check', 14)} ${cfgd ? 'Güncelle' : 'Bağlan'}</button>
          ${cfgd ? `<button class="btn btn-danger btn-sm" id="btn-npm-remove">${icon('trash', 14)} Bağlantıyı Kaldır</button>` : ''}
        </div>
        ${!cfgd ? `<div class="settings-note" style="margin-top:12px">${icon('info', 13)} NPM algılandıysa API parolasıyla bağlanın; diğer proxy türleri kimlik bilgisi istemez.</div>` : ''}
      </section>
    `;
  } else if (validTab === 'remote') {
    const localVncCount = (state.localVnc || []).length;
    const has5900 = (state.localVnc || []).some((v) => String(v.port || v.id || v.url || '').includes('5900'));
    body = `
      <div class="settings-head">
        <h2>Uzak Erişim (VNC & SSH)</h2>
        <span class="cell-sub">Yerel VNC servisi ve kayıtlı uzak bağlantı profillerine hızlı erişim</span>
      </div>
      <section class="panel panel-pad">
        <div class="kv-list">
          <div class="kv-row">
            <div>
              <strong>Yerel VNC (:5900)</strong>
              <div class="cell-sub">Bu makine üzerinde yerel VNC sunucusu algılama durumu.</div>
            </div>
            <span class="badge mono">${has5900 || localVncCount > 0 ? `Algılandı (${localVncCount || 1})` : 'Kapalı / Algılanmadı'}</span>
          </div>
          <div class="kv-row">
            <div>
              <strong>Kayıtlı VNC Profilleri</strong>
              <div class="cell-sub">Tarayıcı içinden doğrudan bağlanabileceğin masaüstü profilleri.</div>
            </div>
            <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
              <span class="badge mono">${state.desktops.length} kayıtlı</span>
              <button class="btn btn-primary btn-sm" id="btn-jump-vnc">${icon('monitor', 14)} Uzak Masaüstü’nü Aç</button>
            </div>
          </div>
          <div class="kv-row">
            <div>
              <strong>Kayıtlı SSH Sunucuları</strong>
              <div class="cell-sub">Web terminalinde tek tıkla bağlanabileceğin SSH hedefleri.</div>
            </div>
            <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
              <span class="badge mono">${state.sshHosts.length} kayıtlı</span>
              <button class="btn btn-sm" id="btn-jump-ssh">${icon('terminal', 14)} SSH Sunucularını Yönet</button>
            </div>
          </div>
        </div>
      </section>
    `;
  } else if (validTab === 'users' && state.isAdmin) {
    body = renderUsersPanel();
  } else if (validTab === 'maintenance' && state.isAdmin) {
    body = renderMaintenancePanel();
  } else if (validTab === 'about') {
    body = `
      <div class="settings-head">
        <h2>Hakkında</h2>
        <span class="cell-sub">Sürüm, geliştirici ve destek</span>
      </div>
      <section class="panel panel-pad about-hero">
        <div class="about-brand">
          <span class="about-logo"><img src="/alcove.svg" alt="" width="56" height="56" /></span>
          <div class="about-brand-text">
            <div class="about-title-row">
              <h3>Alcove</h3>
              <span class="badge mono about-ver">v${esc(state.version)}</span>
            </div>
            <p class="about-tagline">Ev sunucun için tek pencerede cam masaüstü: konteynerler, uygulama mağazası, dosyalar, uzak erişim ve yedekleme.</p>
          </div>
        </div>
        <div class="about-chips" aria-label="Öne çıkan özellikler">
          <span class="about-chip">${icon('box', 13)} Konteynerler</span>
          <span class="about-chip">${icon('store', 13)} Uygulama Mağazası</span>
          <span class="about-chip">${icon('folder', 13)} Dosyalarım</span>
          <span class="about-chip">${icon('monitor', 13)} Uzak Erişim</span>
          <span class="about-chip">${icon('database', 13)} Yedekleme</span>
        </div>
      </section>
      <div class="two-col">
        <section class="panel panel-pad about-card">
          <div class="about-card-head"><span class="about-ic">${icon('user', 16)}</span>Geliştirici</div>
          <div class="about-person">
            <span class="about-avatar" aria-hidden="true">KH</span>
            <div>
              <strong>Kadir Hamza</strong>
              <span class="cell-sub">Geliştirici &amp; bakımcı</span>
            </div>
          </div>
          <div class="about-links">
            <a class="about-link" href="mailto:support@kadirhamza.com">
              <span class="about-link-ic">${icon('mail', 15)}</span>
              <span class="about-link-text"><span class="about-link-k">Destek</span><span class="about-link-v">support@kadirhamza.com</span></span>
              ${icon('external', 13)}
            </a>
            <a class="about-link" href="https://kadirhamza.com" target="_blank" rel="noopener noreferrer">
              <span class="about-link-ic">${icon('globe', 15)}</span>
              <span class="about-link-text"><span class="about-link-k">Web sitesi</span><span class="about-link-v">kadirhamza.com</span></span>
              ${icon('external', 13)}
            </a>
          </div>
        </section>
        <section class="panel panel-pad about-card">
          <div class="about-card-head"><span class="about-ic">${icon('info', 16)}</span>Uygulama</div>
          <dl class="about-facts">
            <div class="about-fact"><dt>Sürüm</dt><dd class="mono">v${esc(state.version)}</dd></div>
            <div class="about-fact"><dt>Lisans</dt><dd>AGPL-3.0-or-later</dd></div>
            <div class="about-fact"><dt>Kaynak kodu</dt><dd><a href="https://github.com/akdrhmz/alcove" target="_blank" rel="noopener noreferrer">github.com/akdrhmz/alcove ${icon('external', 12)}</a></dd></div>
            <div class="about-fact"><dt>Teknoloji</dt><dd>Saf Go + gömülü arayüz · sıfır bağımlılık</dd></div>
          </dl>
        </section>
      </div>
      <div class="about-legal">
        <span>© 2026 Kadir Hamza · Alcove</span>
        <span>Özgür yazılım · AGPL-3.0-or-later</span>
      </div>
    `;
  } else {
    const autoLock = Number(state.prefs.auto_lock_min) || 0;
    const upd = state.updateCheck;
    let updHTML = '';
    if (state.updateChecking) {
      updHTML = `<span class="update-status">Denetleniyor...</span>`;
    } else if (upd) {
      if (upd.error) {
        updHTML = `<span class="update-status err">${icon('info', 13)} ${esc(upd.error)}</span>`;
      } else if (upd.update_available) {
        updHTML = `<span class="update-status warn">${icon('arrowUp', 13)} Yeni sürüm mevcut: <strong class="mono">v${esc(upd.latest)}</strong>${upd.release_url ? ` · <a href="${esc(upd.release_url)}" target="_blank" rel="noopener noreferrer">Sürüm Notları</a>` : ''}</span>`;
      } else if (upd.latest) {
        updHTML = `<span class="update-status ok">${icon('check', 13)} Güncel (v${esc(upd.latest)})</span>`;
      }
    }
    body = `
      <div class="settings-head">
        <h2>${state.isAdmin ? 'Güvenlik & Sistem' : 'Güvenlik'}</h2>
        <span class="cell-sub">${state.isAdmin ? (mobileDevice ? 'Oturum güvenliği, parola, sürüm denetimi ve yapılandırma yedekleri' : 'Oturum kilidi, parola, sürüm denetimi ve yapılandırma yedekleri') : 'Oturum güvenliği ve parola'}</span>
      </div>
      <div class="two-col">
        <section class="panel panel-pad">
          <h3 style="margin:0 0 16px;font-size:15px">${icon('lock', 16)} ${state.isAdmin ? (mobileDevice ? 'Oturum Güvenliği' : 'Otomatik Kilit & Oturum Güvenliği') : (mobileDevice ? 'Oturum Güvenliği' : 'Otomatik Kilit & Oturum Güvenliği')}</h3>
          ${mobileDevice ? '' : `<div class="field">
            <label>Otomatik Kilit Süresi</label>
            <div class="cell-sub" style="margin-bottom:8px">${state.isAdmin ? 'Belirlenen süre boyunca işlem yapılmazsa açık terminal/VNC bağlantıları kesilir ve ekran kilitlenir.' : 'Belirlenen süre boyunca işlem yapılmazsa ekran kilitlenir.'}</div>
            <div class="settings-inline-actions">
              <div class="pills">
                ${[[0, 'Kapalı'], [5, '5 dk'], [15, '15 dk'], [30, '30 dk'], [60, '60 dk']].map(([m, lbl]) => `<button class="pill ${autoLock === m ? 'active' : ''}" data-set-autolock="${m}">${lbl}</button>`).join('')}
              </div>
              <button class="btn btn-sm" id="btn-lock-now">${icon('lock', 14)} Şimdi Kilitle</button>
            </div>
          </div>`}
          <div class="kv-list" style="margin-top:14px">
            <div class="kv-row">
              <div><strong>Açık Oturumlar</strong><div class="cell-sub">Son 2 dakikada etkin olan tarayıcı oturumları (bu cihaz dahil)</div></div>
              <span class="badge mono">${state.sessionsCount ?? 1} açık</span>
            </div>
          </div>
          <div style="margin-top:12px">
            <button class="btn btn-danger btn-sm" id="btn-logout-all">${icon('logout', 14)} ${state.isAdmin ? 'Tüm Cihazlardan Çıkış Yap' : 'Tüm Oturumlarımdan Çıkış Yap'}</button>
          </div>
          <div class="settings-note">
            ${icon('info', 13)} ${state.isAdmin ? 'Aile üyeleri her uygulamada kendi girişini kullanmaya devam eder; mevcut ters vekil (NPM, Caddy, Traefik) ayarları değişmez.' : 'Parola değişikliği bu hesabın diğer oturumlarını kapatır; diğer kullanıcıların oturumları etkilenmez.'}
          </div>
        </section>

        <section class="panel panel-pad">
          <h3 style="margin:0 0 16px;font-size:15px">${icon('lock', 16)} ${state.isAdmin ? 'Yönetici Parolası' : 'Parola'}</h3>
          <form id="pass-form">
            <div class="field"><label>Mevcut Parola</label><input class="input" name="current_password" type="password" required /></div>
            <div class="field"><label>Yeni Parola</label><input class="input" name="new_password" type="password" required minlength="6" /></div>
            <button class="btn btn-primary btn-sm" type="submit">Parolayı Güncelle</button>
          </form>
          <div style="margin-top:14px;border-top:1px solid var(--border);padding-top:12px">
            <strong>${esc(t('recoveryRegenTitle'))}</strong>
            <div class="cell-sub" style="margin:6px 0 10px">${esc(t('recoveryRegenNote'))}</div>
            <div id="recovery-code-count" style="margin-bottom:10px">${state.recoveryCodesRemaining > 0 ? `<span class="badge mono">${state.recoveryCodesRemaining} ${esc(t('recoveryRemaining'))}</span>` : `<span class="badge warn">${esc(t('recoveryNone'))}</span>`}</div>
            <div class="field"><label for="regen-pass">${esc(t('recoveryPasswordPrompt'))}</label><input class="input" id="regen-pass" type="password" autocomplete="current-password" /></div>
            <button class="btn btn-sm" type="button" id="btn-regen-recovery">${icon('refresh', 14)} ${esc(t('recoveryRegenBtn'))}</button>
          </div>
        </section>
      </div>

      ${state.isAdmin ? `<section class="panel panel-pad os-about-card">
        <div class="os-about-head">
          <span class="os-about-icon">${icon('info', 17)}</span>
          <div class="os-about-heading">
            <h3>Alcove</h3>
            <span class="cell-sub">Sürüm, sistem bilgisi ve yedekleme</span>
          </div>
          <span class="badge mono os-version-badge">v${esc(state.version)}</span>
        </div>

        <div class="os-update-box">
          <div class="os-update-head">
            <div class="os-update-copy">
              <strong>Güncellemeler</strong>
              <span class="cell-sub">GitHub üzerinden en güncel sürümü kontrol et.</span>
            </div>
            <button class="btn btn-primary btn-sm os-update-btn" id="btn-update-check" ${state.updateChecking ? 'disabled' : ''}>${icon('refresh', 14)} ${state.updateChecking ? 'Denetleniyor...' : 'Güncellemeleri Denetle'}</button>
          </div>
          ${updHTML ? `<div class="os-update-result">${updHTML}</div>` : ''}
        </div>

        <div class="os-info-grid">
          <div class="os-info-item">
            <span class="os-info-k">Terminal Erişimi</span>
            <span class="badge ${state.termEnabled ? 'ok' : 'err'} os-status-badge">${state.termEnabled ? 'Etkin' : 'Devre Dışı'}</span>
          </div>
          <div class="os-info-item">
            <span class="os-info-k">Mimari</span>
            <span class="os-info-v">Sıfır bağımlılıklı Go + Gömülü Cam OS</span>
          </div>
          <div class="os-info-item os-info-wide">
            <span class="os-info-k">Stacks Dizini</span>
            <div class="os-path-row">
              <code class="os-path mono" title="${esc(state.stacksDir)}">${esc(state.stacksDir).replaceAll('/', '/<wbr>')}</code>
              <button type="button" class="os-copy-btn" data-copy-text="${esc(state.stacksDir)}" title="Yolu kopyala" aria-label="Stacks dizinini kopyala">${icon('copy', 14)}</button>
            </div>
          </div>
        </div>

        <div class="os-backup-box">
          <div class="os-backup-head">
            <span class="os-backup-icon">${icon('database', 15)}</span>
            <div>
              <strong>Yedekleme</strong>
              <span class="cell-sub">Ayarları ve kısayolları JSON olarak dışa aktar veya geri yükle.</span>
            </div>
          </div>
          <div class="settings-actions-row os-backup-actions">
            <a class="btn btn-sm os-backup-btn" href="/api/backup/export">${icon('download', 14)} <span>Ayarları Dışa Aktar</span> <span class="os-hint mono">.json</span></a>
            <label class="btn btn-sm os-backup-btn" style="cursor:pointer">
              ${icon('upload', 14)} <span>Yedekten Geri Yükle</span> <span class="os-hint mono">.json</span>
              <input type="file" id="inp-backup-import" accept="application/json,.json" style="display:none" />
            </label>
          </div>
          <div class="os-backup-note">${icon('info', 12)} Yedek dosyası parola içermez.</div>
        </div>

        <div class="os-reset-row">
          <div class="os-reset-copy">
            <strong>Görünüm</strong>
            <span class="cell-sub">Tema, duvar kağıdı, dock ve masaüstü tercihlerini varsayılana döndür.</span>
          </div>
          <button class="btn btn-sm os-reset-btn" id="btn-reset-prefs">${icon('refresh', 14)} Görünümü Sıfırla</button>
        </div>
      </section>` : ''}
    `;
  }

  const userPage = validTab === 'users' && state.usersMobileDetail ? `:${state.usersSelection || 'detail'}` : '';
  return `
    <div class="settings-layout${mobileDetail ? ' mobile-detail' : ''}"${mobileDetail ? ` data-settings-page="${esc(validTab + userPage)}"` : ''}>
      ${mobileDetail ? `<div class="settings-mobile-head">
        <button class="btn btn-icon" id="btn-settings-back" aria-label="Ayar kategorilerine dön" title="Geri">${icon('chevronLeft', 20)}</button>
        <strong>${esc(validTab === 'users' && state.usersMobileDetail && state.usersSelection && state.usersSelection !== 'new' ? state.usersSelection : (stabs.find(([id]) => id === validTab)?.[1] || 'Ayarlar'))}</strong>
      </div>` : `<select class="select settings-mobile-nav" id="settings-mobile-nav" aria-label="Ayar kategorisi">
        ${stabs.map(([id, lbl]) => `<option value="${id}" ${validTab === id ? 'selected' : ''}>${esc(lbl)}</option>`).join('')}
      </select>
      <nav class="settings-nav" aria-label="Ayar kategorileri">
        ${stabs.map(([id, lbl, ic]) => `
          <button class="settings-nav-btn ${validTab === id ? 'active' : ''}" data-stab="${id}" aria-current="${validTab === id ? 'page' : 'false'}">
            ${icon(ic, 17)}<span>${esc(lbl)}</span>
          </button>
        `).join('')}
      </nav>`}
      <div class="settings-content">
        ${body}
      </div>
    </div>
  `;
}

function bindAppearanceEvents() {
  document.querySelectorAll('[data-set-wp]').forEach((b) => b.addEventListener('click', () => persistPrefs({ wallpaper: b.dataset.setWp })));
  document.querySelectorAll('[data-set-theme]').forEach((b) => b.addEventListener('click', () => persistPrefs({ theme: b.dataset.setTheme })));
  document.querySelectorAll('[data-toggle-widgets]').forEach((b) => b.addEventListener('click', () => {
    const next = !state.prefs.show_widgets;
    persistPrefs({ show_widgets: next });
    toast(next ? 'Widget’lar gösteriliyor' : 'Widget’lar gizlendi');
  }));
}

function refreshNpmStatus() {
  if (state.npmStatusLoading) return;
  state.npmStatusLoading = true;
  api('/api/integrations/npm').then((st) => {
    state.npmStatus = st || { configured: false };
  }).catch((err) => {
    state.npmStatus = { configured: false, last_error: err.message || 'NPM durumu okunamadı' };
  }).finally(() => {
    state.npmStatusLoading = false;
    if (isWinVisible('settings') && state.settingsTab === 'connections') render();
  });
}

function bindSettingsEvents() {
  bindMaintenanceEvents();
  // Settings & Wallpaper studio
  const savePrefs = persistPrefs;
  document.querySelectorAll('[data-stab]').forEach((b) => b.addEventListener('click', () => {
    state.settingsTab = b.dataset.stab;
    if (window.matchMedia('(max-width: 760px)').matches) state.settingsMobileOpen = true;
    if (state.settingsTab === 'users' && state.isAdmin) { state.usersErr = ''; loadUsers(true); }
    render();
  }));
  document.getElementById('btn-settings-back')?.addEventListener('click', () => {
    if (state.settingsTab === 'users' && state.isAdmin && state.usersMobileDetail) {
      state.usersMobileDetail = false;
      render();
      return;
    }
    state.settingsMobileOpen = false;
    render();
  });
  document.getElementById('settings-mobile-nav')?.addEventListener('change', (e) => { state.settingsTab = e.target.value; render(); });
  document.querySelectorAll('[data-preset]').forEach((b) => b.addEventListener('click', () => {
    const pr = THEME_PRESETS.find((x) => x.id === b.dataset.preset);
    if (pr) { savePrefs(pr.patch); toast(`Tema uygulandı: ${pr.name}`); }
  }));
  document.getElementById('btn-toggle-widgets')?.addEventListener('click', () => savePrefs({ show_widgets: !state.prefs.show_widgets }));
  document.getElementById('btn-toggle-recent-files')?.addEventListener('click', () => savePrefs({ hide_recent_files: !state.prefs.hide_recent_files }));
  document.getElementById('btn-toggle-files-dblclick')?.addEventListener('click', () => savePrefs({ files_double_click: !state.prefs.files_double_click }));
  document.querySelectorAll('[data-set-winopen]').forEach((b) => b.addEventListener('click', () => {
    savePrefs({ window_open_mode: b.dataset.setWinopen || 'last' });
  }));
  document.getElementById('btn-restore-widgets-settings')?.addEventListener('click', () => {
    savePrefs({ hidden_widgets: [], show_widgets: true });
    toast('Tüm widget’lar geri getirildi');
  });
  document.getElementById('btn-enter-desktop-edit')?.addEventListener('click', () => toggleDesktopEdit(true));
  document.getElementById('btn-settings-add-widget')?.addEventListener('click', () => openWidgetModal());
  document.getElementById('btn-sync-prefs')?.addEventListener('click', () => openPrefsSyncModal());
  document.querySelectorAll('[data-cw-edit]').forEach((b) => b.addEventListener('click', () => {
    const w = (state.widgets || []).find((x) => x.id === b.dataset.cwEdit);
    if (w) openWidgetModal(w);
  }));
  document.querySelectorAll('[data-cw-del]').forEach((b) => b.addEventListener('click', () => {
    const w = (state.widgets || []).find((x) => x.id === b.dataset.cwDel);
    if (w) deleteCustomWidget(w);
  }));
  document.getElementById('btn-reset-layout')?.addEventListener('click', () => {
    savePrefs({ widget_order: [], hidden_widgets: [], app_order: [], favorite_apps: [], hidden_apps: [], show_widgets: true });
    toast('Masaüstü düzeni sıfırlandı');
  });
  document.getElementById('btn-toggle-app-ports')?.addEventListener('click', () => {
    savePrefs({ hide_app_ports: !state.prefs.hide_app_ports });
  });
  document.getElementById('btn-toggle-dock')?.addEventListener('click', () => {
    savePrefs({ dock_compact: !state.prefs.dock_compact });
    if (isWinVisible('terminal')) setTimeout(fitXterm, 220);
  });
  document.querySelectorAll('[data-set-desktop-iconsize]').forEach((b) => b.addEventListener('click', () => {
    const sz = b.dataset.setDesktopIconsize || 'md';
    savePrefs({ desktop_icon_size: sz });
    const lbl = sz === 'sm' ? 'Küçük' : (sz === 'lg' ? 'Büyük' : 'Normal');
    toast(`Masaüstü simge boyutu: ${lbl}`);
  }));
  document.querySelectorAll('[data-set-dockpos]').forEach((b) => b.addEventListener('click', () => {
    savePrefs({ dock_position: b.dataset.setDockpos });
    if (isWinVisible('terminal')) setTimeout(fitXterm, 220);
  }));
  document.getElementById('btn-toggle-dock-autohide')?.addEventListener('click', () => {
    savePrefs({ dock_autohide: !state.prefs.dock_autohide });
    if (isWinVisible('terminal')) setTimeout(fitXterm, 220);
  });
  document.querySelectorAll('[data-set-uifont]').forEach((b) => b.addEventListener('click', () => {
    savePrefs({ ui_font: b.dataset.setUifont || 'system' });
    toast('Arayüz yazı tipi güncellendi');
  }));
  document.querySelectorAll('[data-set-termfont]').forEach((b) => b.addEventListener('click', () => {
    const sz = Number(b.dataset.setTermfont) || 14;
    savePrefs({ term_font_size: sz });
    toast(`Terminal yazı boyutu: ${sz}px`);
  }));
  document.querySelectorAll('[data-set-autolock]').forEach((b) => b.addEventListener('click', () => {
    const m = Number(b.dataset.setAutolock) || 0;
    runtime.lastActivityAt = Date.now();
    savePrefs({ auto_lock_min: m });
    toast(m > 0 ? `Otomatik kilit: ${m} dk` : 'Otomatik kilit kapatıldı');
  }));
  document.getElementById('btn-lock-now')?.addEventListener('click', () => lockScreen());
  document.getElementById('btn-logout-all')?.addEventListener('click', async () => {
    if (!(await confirmDialog('Tüm cihazlardaki aktif oturumlar sonlandırılıp çıkış yapılsın mı?'))) return;
    disposeXterm();
    disconnectTerminalWS();
    disconnectRFB();
    try {
      await api('/api/auth/logout-all', { method: 'POST' });
      state.authenticated = false;
      state.locked = false;
      state.sessionsCount = 0;
      state.csrf = '';
      state.sysUnlockedUntil = 0;
      state.win = null;
      state.splitWin = null;
      state.winSnap = null;
      state.winPos = null;
      state.winMax = false;
      stopPolling();
      render();
      toast('Tüm cihazlardan çıkış yapıldı');
    } catch (err) { toast(err.message, 'err'); }
  });
  document.getElementById('btn-jump-vnc')?.addEventListener('click', () => openWin('vnc'));
  document.getElementById('btn-jump-ssh')?.addEventListener('click', () => openSSHHostsModal());
  document.getElementById('btn-jump-shares')?.addEventListener('click', () => openSharesManagerModal());
  document.getElementById('btn-save-public-url')?.addEventListener('click', () => {
    const raw = (document.getElementById('public-url-inp')?.value || '').trim().replace(/\/+$/, '');
    if (raw && !raw.startsWith('http://') && !raw.startsWith('https://')) {
      return toast('Public URL http:// veya https:// ile başlamalı', 'err');
    }
    savePrefs({ public_url: raw });
    toast(raw ? 'Varsayılan paylaşım adresi kaydedildi' : 'Varsayılan paylaşım adresi temizlendi');
  });
  document.getElementById('btn-clear-public-url')?.addEventListener('click', () => {
    savePrefs({ public_url: '' });
    toast('Varsayılan paylaşım adresi temizlendi');
  });
  document.getElementById('btn-update-check')?.addEventListener('click', async () => {
    state.updateChecking = true;
    render();
    try {
      state.updateCheck = await api('/api/system/update-check?refresh=1');
      if (state.updateCheck?.update_available) toast(`Yeni sürüm mevcut: v${state.updateCheck.latest}`);
      else if (state.updateCheck?.error) toast(state.updateCheck.error, 'err');
      else toast('Alcove güncel');
    } catch (err) {
      state.updateCheck = { error: err.message || 'Güncelleme kontrolü başarısız' };
      toast(state.updateCheck.error, 'err');
    } finally {
      state.updateChecking = false;
      render();
    }
  });
  document.getElementById('btn-reset-prefs')?.addEventListener('click', () => {
    savePrefs({ theme: 'dark', accent: 'sky', locale: 'tr', wallpaper: 'aurora', wallpaper_url: '', glass_blur: 18, wallpaper_dim: 32, glass_opacity: 62, dock_compact: false, dock_position: 'bottom', dock_autohide: true, show_widgets: true, auto_lock_min: 0, ui_font: 'system', term_font_size: 14, desktop_icon_size: 'md', files_icon_size: 60, files_view: 'grid', files_double_click: false, window_open_mode: 'last', hide_app_ports: false, app_overrides: {}, openlist_collapsed: false, openlist_hidden: [], store_sources: [], store_custom_sources: [] });
    toast('Görünüm varsayılana sıfırlandı');
  });
  document.getElementById('inp-backup-import')?.addEventListener('change', async (e) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      const parsed = JSON.parse(await file.text());
      const res = await api('/api/backup/import', { method: 'POST', body: parsed });
      if (res.prefs) applyPrefs(res.prefs);
      await loadCoreData();
      render();
      toast(`Yedek geri yüklendi (${res.bookmarks} kısayol, ${res.desktops} masaüstü)`);
    } catch (err) { toast(`Geri yükleme hatası: ${err.message}`, 'err'); }
  });
  document.querySelectorAll('[data-set-accent]').forEach((b) => b.addEventListener('click', () => savePrefs({ accent: b.dataset.setAccent })));
  document.querySelectorAll('[data-set-locale]').forEach((b) => b.addEventListener('click', () => savePrefs({ locale: b.dataset.setLocale })));
  document.getElementById('btn-wp-url')?.addEventListener('click', () => {
    const u = document.getElementById('wp-url-inp')?.value.trim();
    if (!u || !u.startsWith('https://')) return toast('Geçerli bir https:// görsel adresi gir', 'err');
    savePrefs({ wallpaper: 'custom', wallpaper_url: u });
  });
  document.getElementById('inp-wp-upload')?.addEventListener('change', async (e) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const fd = new FormData(); fd.append('file', file, file.name);
    try {
      const saved = await api('/api/wallpaper', { method: 'POST', formData: fd });
      applyPrefs(saved); render(); toast('Duvar kağıdı güncellendi');
    } catch (err) { toast(err.message, 'err'); }
  });
  document.getElementById('rng-blur')?.addEventListener('change', (e) => savePrefs({ glass_blur: Number(e.target.value) }));
  document.getElementById('rng-alpha')?.addEventListener('change', (e) => savePrefs({ glass_opacity: Number(e.target.value) }));
  document.getElementById('rng-dim')?.addEventListener('change', (e) => savePrefs({ wallpaper_dim: Number(e.target.value) }));
  document.getElementById('btn-npm-save')?.addEventListener('click', async () => {
    const url = document.getElementById('npm-url')?.value.trim() || '';
    const email = document.getElementById('npm-email')?.value.trim() || '';
    const password = document.getElementById('npm-pass')?.value || '';
    if (!url || !email || (!password && !state.npmStatus?.configured)) return toast('NPM adresi, e-posta ve parola gerekli', 'err');
    const btn = document.getElementById('btn-npm-save');
    if (btn) btn.disabled = true;
    try {
      const st = await api('/api/integrations/npm', { method: 'PUT', body: { url, email, password } });
      state.npmStatus = st;
      toast(`NPM bağlandı: ${st.host_count || 0} kayıt, ${st.matched_count || 0} eşleşme`);
      await loadCoreData();
      render();
    } catch (err) { toast(err.message, 'err'); }
    finally { if (btn) btn.disabled = false; }
  });
  document.getElementById('btn-npm-remove')?.addEventListener('click', async () => {
    if (!(await confirmDialog('NPM bağlantısı kaldırılsın mı? Kayıtlı parola silinir.'))) return;
    try {
      const st = await api('/api/integrations/npm', { method: 'DELETE' });
      state.npmStatus = st || { configured: false };
      await loadCoreData();
      render();
      toast('NPM bağlantısı kaldırıldı');
    } catch (err) { toast(err.message, 'err'); }
  });
  document.getElementById('proxy-pref')?.addEventListener('change', (e) => {
    const p = e.target.value || 'auto';
    const panel = document.getElementById('npm-config-panel');
    if (panel) panel.hidden = !(p === 'npm' || (p === 'auto' && state.npmStatus?.effective === 'npm'));
  });
  document.getElementById('btn-proxy-pref')?.addEventListener('click', async () => {
    const provider = document.getElementById('proxy-pref')?.value || 'auto';
    try {
      const st = await api('/api/integrations/proxy/preference', { method: 'PUT', body: { provider } });
      state.npmStatus = st;
      await loadCoreData();
      render();
      toast(`Proxy tercihi kaydedildi: ${provider === 'auto' ? 'otomatik' : provider}`);
    } catch (err) { toast(err.message, 'err'); }
  });
  document.getElementById('btn-proxy-sync')?.addEventListener('click', async () => {
    try {
      const st = await api('/api/integrations/proxy/sync', { method: 'POST' });
      state.npmStatus = st;
      await loadCoreData();
      render();
      toast(`Proxy eşlemesi güncellendi: ${st.matched_count || 0} uygulama`);
    } catch (err) { toast(err.message, 'err'); }
  });
  if (state.settingsTab === 'connections' && !state.npmStatus) refreshNpmStatus();
  document.getElementById('btn-regen-recovery')?.addEventListener('click', async () => {
    const passInput = document.getElementById('regen-pass');
    const password = String(passInput?.value || '');
    if (!password) { toast(t('recoveryPasswordPrompt'), 'err'); passInput?.focus(); return; }
    try {
      const res = await api('/api/auth/recovery-codes', { method: 'POST', body: { current_password: password } });
      if (passInput) passInput.value = '';
      state.recoveryCodesRemaining = Array.isArray(res.recovery_codes) ? res.recovery_codes.length : 0;
      render();
      showRecoveryCodesModal(res.recovery_codes);
      toast(t('recoveryRegenDone'));
    } catch (err) { toast(err.message, 'err'); }
  });
  document.getElementById('pass-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      await api('/api/auth/password', { method: 'POST', body: { current_password: String(fd.get('current_password')), new_password: String(fd.get('new_password')) } });
      e.target.reset(); toast('Parola güncellendi');
    } catch (err) { toast(err.message, 'err'); }
  });
  if (state.settingsTab === 'users' && state.isAdmin) {
    if (!state.usersLoaded && !state.usersLoading && !state.usersErr) loadUsers();
    bindUsersEvents();
  }
}

export { applyPrefs, bindAppearanceEvents, bindSettingsEvents, customSourceId, normalizeCustomStoreSources, normalizeCustomStoreURL, persistPrefs, renderSettingsWindow };
