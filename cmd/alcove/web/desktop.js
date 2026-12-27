import { allJobs, api, bindJobsPopEvents, closeModal, confirmDialog, dropLocalSession, loadCoreData, lockScreen, logoutOnServer, pollJobsNow, releaseBackGuard, render, showModal, syncBackGuard, toast, updateJobsUI } from "./app.js?v=pkg217";
import { containerCtxItems, loadResources, openLogsModal, patchSystemWindow, renderDockerWindow, renderSystemWindow } from "./docker.js?v=pkg217";
import { loadFiles, loadFilesMeta, renderFilesWindow } from "./files.js?v=pkg217";
import { connectTerminalWS, disconnectRFB, disconnectTerminalWS, disposeXterm, fitXterm, isRawVNCEntry, renderTerminalWindow, renderVncWindow } from "./remote.js?v=pkg217";
import { persistPrefs, renderSettingsWindow } from "./settings.js?v=pkg217";
import { renderSecurityWindow } from "./security.js?v=pkg217";
import { loadUpdateCenter, renderUpdateCenterWindow, updateCenterCount } from "./updates.js?v=pkg217";
import { $modalRoot, AVATAR_PRESETS, CUSTOM_WIDGET_ID_RE, DEFAULT_WIDGET_ORDER, DOCK_MOBILE_BAR_MAX, MAX_WIDGET_ORDER, SPLIT_APPS, WALLPAPERS, WIDGET_DETAIL_WIN, WIDGET_KINDS, appURL, avatarHTML, clockStrings, dockMeta, esc, failedIconURLs, fmtBytes, fmtRate, fmtUptime, isSplitDesktop, isSplitMode, isWinVisible, loadedIconURLs, meterCls, normalizeDockIds, resolveDockLayout, runtime, state, svgRing, svgSparkline, t, uiLocale, widgetKindMeta } from "./state.js?v=pkg217";
import { loadStore, openInstallModal, renderStoreWindow } from "./store.js?v=pkg217";
import { readAvatarFile } from "./avatar-utils.js?v=pkg217";
import { guessContainerMeta, icon } from "/icons.js?v=pkg217";

const $toastRoot = document.getElementById('toast-root');

const $wpLayer = document.getElementById('wallpaper-layer');

let dockRevealTimer = null;

let dragState = null;

let dockEditDrag = null;

// { kind: 'widget' | 'app', key: string }
let suppressBackdropClick = false;

let snapGhostEl = null;

function normalizeIdList(arr, allowed = null, maxItems = 200) {
  if (!Array.isArray(arr)) return [];
  const seen = new Set();
  const out = [];
  for (const raw of arr) {
    const k = typeof raw === 'string' ? raw.trim() : '';
    if (!k || k.length > 120 || seen.has(k)) continue;
    if (allowed && !allowed.includes(k)) continue;
    seen.add(k);
    out.push(k);
    if (out.length >= maxItems) break;
  }
  return out;
}

function normalizeWidgetIdList(arr) {
  if (!Array.isArray(arr)) return [];
  const seen = new Set();
  const out = [];
  for (const raw of arr) {
    const k = typeof raw === 'string' ? raw.trim() : '';
    if (!k || k.length > 40 || seen.has(k)) continue;
    if (!DEFAULT_WIDGET_ORDER.includes(k) && !CUSTOM_WIDGET_ID_RE.test(k)) continue;
    seen.add(k);
    out.push(k);
    if (out.length >= MAX_WIDGET_ORDER) break;
  }
  return out;
}

function orderedWidgetIds() {
  const validCustomIds = new Set((state.widgets || []).map((w) => `cw:${w.id}`));
  const allAvailable = [...DEFAULT_WIDGET_ORDER, ...validCustomIds];
  const saved = normalizeWidgetIdList(state.prefs.widget_order).filter(
    (id) => DEFAULT_WIDGET_ORDER.includes(id) || validCustomIds.has(id)
  );
  for (const id of allAvailable) {
    if (!saved.includes(id)) saved.push(id);
  }
  return saved;
}

function sortByAppOrder(items) {
  const order = state.prefs.app_order || [];
  if (!order.length) return items;
  const idx = new Map(order.map((k, i) => [k, i]));
  return items
    .map((it, pos) => ({ it, pos, rank: idx.has(it.key) ? idx.get(it.key) : Number.MAX_SAFE_INTEGER }))
    .sort((a, b) => a.rank - b.rank || a.pos - b.pos)
    .map((x) => x.it);
}

function reorderList(list, srcKey, dstKey) {
  const out = list.slice();
  const from = out.indexOf(srcKey);
  const to = out.indexOf(dstKey);
  if (from === -1 || to === -1 || from === to) return out;
  const [moved] = out.splice(from, 1);
  out.splice(to, 0, moved);
  return out;
}

function isFavoriteApp(key) {
  return normalizeIdList(state.prefs.favorite_apps).includes(key);
}

function favoriteToggleHTML(key, label) {
  const isFav = isFavoriteApp(key);
  if (isFav) return '';
  const text = 'Favorilere ekle';
  const name = label || key;
  return `<button type="button" class="tile-fav" data-fav-key="${esc(key)}" data-fav-label="${esc(name)}" title="${esc(text)}" aria-label="${esc(`${text}: ${name}`)}" aria-pressed="false">${icon('star', 13)}</button>`;
}

function toggleFavoriteApp(key, label = '') {
  const cur = normalizeIdList(state.prefs.favorite_apps);
  const exists = cur.includes(key);
  const next = exists ? cur.filter((k) => k !== key) : [...cur, key];
  persistPrefs({ favorite_apps: next });
  toast(exists ? `${label || 'Uygulama'} favorilerden çıkarıldı` : `${label || 'Uygulama'} favorilere eklendi`);
}

function favoriteCtxItem(key, label) {
  const isFav = isFavoriteApp(key);
  return {
    label: isFav ? 'Favorilerden Çıkar' : 'Favorilere Ekle',
    icon: 'star',
    onClick: () => toggleFavoriteApp(key, label),
  };
}

function hideApp(key, label = '') {
  const cur = normalizeIdList(state.prefs.hidden_apps);
  if (!cur.includes(key)) persistPrefs({ hidden_apps: [...cur, key] });
  toast(`${label || 'Uygulama'} gizlendi`);
}

function unhideApp(key, label = '') {
  const next = normalizeIdList(state.prefs.hidden_apps).filter((k) => k !== key);
  if (next.length === 0) state.hiddenAppsOpen = false;
  persistPrefs({ hidden_apps: next });
  toast(`${label || 'Uygulama'} gösteriliyor`);
}

function hideAppCtxItem(key, label) {
  if (normalizeIdList(state.prefs.hidden_apps).includes(key)) {
    return {
      label: 'Uygulamayı Göster',
      icon: 'eye',
      onClick: () => unhideApp(key, label),
    };
  }
  return {
    label: 'Uygulamayı Gizle',
    icon: 'eye',
    onClick: () => hideApp(key, label),
  };
}

function renderAppTile(it) {
  if (it.kind === 'system') return osTile(...it.args);
  if (it.kind === 'docker') return renderContainerTile(it.container);
  if (it.kind === 'npm') return renderExternalTile(it.external);
  return renderBookmarkTile(it.bookmark);
}

const DOCKER_APP_CATEGORIES = [
  { id: 'media', label: 'Medya', order: 1, re: /freshrss|newsapp|murmur|plex|jellyfin|emby|sonarr|radarr|lidarr|bazarr|prowlarr|transmission|qbittorrent|deluge|calibre|kavita|navidrome|audiobookshelf|immich|photoprism/ },
  { id: 'network', label: 'Ağ', order: 2, re: /\bnpm\b|nginx|proxy|traefik|caddy|homepage|guacamole|openlist|alist|statusd|uptime|kuma|beszel|watchtower|vscode|code-server/ },
  { id: 'security', label: 'Güvenlik', order: 3, re: /adguard|pihole|authelia|authentik|vaultwarden|bitwarden|crowdsec|fail2ban|wazuh/ },
  { id: 'productivity', label: 'Verimlilik', order: 4, re: /paperless|filebrowser|stirling|arcane|portainer|nextcloud|syncthing|bookstack|wikijs|memos|wordpress/ },
];

function dockerAppCategory(c) {
  const hay = `${c?.name || ''} ${c?.image || ''}`.toLowerCase();
  for (const rule of DOCKER_APP_CATEGORIES) {
    if (rule.re.test(hay)) return rule;
  }
  return { id: 'other', label: 'Diğer', order: 5 };
}

function appItemLabel(it) {
  if (!it) return '';
  const ov = state.prefs.app_overrides || {};
  if (it.kind === 'system') {
    const winId = it.args?.[0] || '';
    return ov[`os:${winId}`]?.name || it.args?.[3] || winId;
  }
  if (it.kind === 'docker') {
    return ov[`docker:${it.container?.name}`]?.name || it.container?.name || '';
  }
  if (it.kind === 'npm') {
    return ov[`npm:${it.external?.domain}`]?.name || it.external?.name || it.external?.domain || '';
  }
  if (it.kind === 'bookmarks') {
    return ov[`bm:${it.bookmark?.id}`]?.name || it.bookmark?.name || '';
  }
  return '';
}

function appGroupMeta(it) {
  if (it.kind === 'system') return { id: 'system', label: 'Sistem', order: 0 };
  if (it.kind === 'npm') return { id: 'links', label: 'Bağlantılar', order: 6 };
  if (it.kind === 'bookmarks') return { id: 'bookmarks', label: 'Kısayollar', order: 7 };
  const cat = dockerAppCategory(it.container);
  return { id: `docker-${cat.id}`, label: cat.label, order: cat.order };
}

function sortAppItems(items) {
  const arr = items.slice();
  if (state.appAlphaSort) {
    arr.sort((a, b) => appItemLabel(a).localeCompare(appItemLabel(b), 'tr', { sensitivity: 'base', numeric: true }));
  }
  return arr;
}

function appSearchText(it) {
  const cat = it.kind === 'docker' ? dockerAppCategory(it.container).label : '';
  const extra = it.kind === 'docker'
    ? `${it.container?.name || ''} ${it.container?.image || ''}`
    : (it.kind === 'npm' ? (it.external?.domain || '') : '');
  return `${appItemLabel(it)} ${it.key || ''} ${cat} ${extra}`.toLocaleLowerCase('tr');
}

function appInCategory(it, catId) {
  if (catId === 'all') return true;
  if (it.kind === 'system') return catId === 'system';
  if (it.kind === 'docker') {
    if (catId === 'docker') return true;
    return catId.startsWith('docker-') && appGroupMeta(it).id === catId;
  }
  if (it.kind === 'npm') return catId === 'links';
  if (it.kind === 'bookmarks') return catId === 'bookmarks';
  return false;
}

function toggleDesktopEdit(force) {
  const next = typeof force === 'boolean' ? force : !state.desktopEdit;
  if (next && state.win) closeWin();
  state.desktopEdit = next;
  if (!next) state.dockEditOpen = false;
  render();
}

function cycleWallpaper() {
  const idx = WALLPAPERS.findIndex((w) => w.id === state.prefs.wallpaper);
  const next = WALLPAPERS[(idx + 1) % WALLPAPERS.length];
  persistPrefs({ wallpaper: next.id });
  toast(`Duvar kağıdı: ${next.name}`);
}

function toggleTheme() {
  const eff = document.documentElement.dataset.theme === 'light' ? 'light' : 'dark';
  const next = eff === 'light' ? 'dark' : 'light';
  persistPrefs({ theme: next });
  toast(next === 'light' ? 'Açık tema etkin' : 'Koyu tema etkin');
}

function visibleCustomWidgets() {
  if (!state.prefs.show_widgets) return [];
  const hiddenSet = new Set(state.prefs.hidden_widgets || []);
  return (state.widgets || []).filter((w) => !hiddenSet.has(`cw:${w.id}`));
}

function containerWidgetURL(name) {
  if (!name) return '';
  const c = (state.containers || []).find((x) => x.name === name);
  if (!c) return '';
  if (c.proxy_url) return c.proxy_url;
  if (c.web_port > 0) return appURL(c.web_port, c);
  return '';
}

function widgetOpenURL(w) {
  if (!w) return '';
  if (w.open_url) return w.open_url;
  return containerWidgetURL(w.container) || w.url || '';
}

function weatherGlyph(code, desc) {
  if (typeof code === 'number') {
    if (code === 0) return '☀️';
    if (code === 1) return '🌤️';
    if (code === 2) return '⛅';
    if (code === 3) return '☁️';
    if (code === 45 || code === 48) return '🌫️';
    if (code >= 51 && code <= 57) return '🌦️';
    if (code >= 61 && code <= 67) return '🌧️';
    if (code >= 71 && code <= 77) return '❄️';
    if (code >= 80 && code <= 82) return '🌦️';
    if (code === 85 || code === 86) return '🌨️';
    if (code >= 95) return '⛈️';
  }
  const d = String(desc || '').toLocaleLowerCase('tr');
  if (d.includes('fırtına')) return '⛈️';
  if (d.includes('kar') || d.includes('dolu')) return '❄️';
  if (d.includes('yağmur') || d.includes('yağış') || d.includes('çisenti') || d.includes('sağanak')) return '🌧️';
  if (d.includes('sis')) return '🌫️';
  if (d.includes('parçalı') || d.includes('az bulut')) return '⛅';
  if (d.includes('bulut') || d.includes('kapalı')) return '☁️';
  if (d.includes('açık')) return '☀️';
  return '🌤️';
}

function weatherConditionOf(data) {
  if (!data) return '';
  if (data.condition) return String(data.condition).trim();
  return String(data.status_text || '').split('·')[0].trim();
}

function renderStatCards(stats) {
  return `<div class="wd-stats">${stats.map((s) => `<div class="wd-stat ${esc(s.tone || '')}">
    <span class="wd-stat-lbl">${esc(s.label)}</span>
    <span class="wd-stat-val mono ${esc(s.tone || '')}">${esc(s.value)}</span>
    ${s.sub ? `<span class="wd-stat-sub" title="${esc(s.sub)}">${esc(s.sub)}</span>` : ''}
  </div>`).join('')}</div>`;
}

function renderBarsChart(chart) {
  const series = Array.isArray(chart.series) ? chart.series : [];
  const totals = (series[0]?.values || []).map((v) => Math.max(0, Number(v) || 0));
  const blocked = (series[1]?.values || []).map((v) => Math.max(0, Number(v) || 0));
  const n = Math.max(totals.length, blocked.length);
  if (!n) return '';
  const max = Math.max(1, ...totals, ...blocked);
  const bars = Array.from({ length: n }).map((_, i) => {
    const total = totals[i] || 0;
    const blk = blocked[i] || 0;
    const h = total > 0 ? Math.max(3, (total / max) * 100) : 0;
    const bh = total > 0 ? Math.min(100, (blk / total) * 100) : 0;
    const tip = `${Math.round(total).toLocaleString(uiLocale())} ${t('queries')}${blocked.length ? ` · ${Math.round(blk).toLocaleString(uiLocale())} ${t('blocked')}` : ''}`;
    return `<div class="wd-bar-col" title="${esc(tip)}">${total > 0 ? `<div class="wd-bar-total" style="height:${h.toFixed(1)}%">${bh > 0 ? `<span class="wd-bar-blocked" style="height:${bh.toFixed(1)}%"></span>` : ''}</div>` : ''}</div>`;
  }).join('');
  const legend = series.map((s) => `<span class="wd-legend-item"><i class="wd-legend-dot tone-${esc(s.tone || 'accent')}"></i>${esc(s.name)}</span>`).join('');
  return `<div class="wd-chart-card">
    <div class="wd-chart-head">
      <div class="wd-chart-titles"><span class="wd-chart-title">${esc(chart.title)}</span>${chart.sub ? `<span class="wd-chart-sub">${esc(chart.sub)}</span>` : ''}</div>
      <div class="wd-chart-legend">${legend}</div>
    </div>
    <div class="wd-bars" role="img" aria-label="${esc(chart.title)}">${bars}</div>
    <div class="wd-bars-axis"><span>24 sa önce</span><span>Şimdi</span></div>
  </div>`;
}

function renderLinesChart(chart) {
  const series = (Array.isArray(chart.series) ? chart.series : []).filter((s) => Array.isArray(s.values) && s.values.length);
  if (!series.length) return '';
  const n = Math.max(...series.map((s) => s.values.length));
  if (n < 2) return '';
  const W = 600, H = 150, padX = 6, padY = 10;
  const allVals = series.flatMap((s) => s.values.map((v) => Number(v) || 0));
  const maxV = chart.unit === '%' ? 100 : Math.max(1, ...allVals);
  const grid = [0, 25, 50, 75, 100].map((p) => {
    const y = (H - padY - (p / 100) * (H - padY * 2)).toFixed(1);
    return `<line x1="${padX}" y1="${y}" x2="${W - padX}" y2="${y}" class="wd-grid-line"/>`;
  }).join('');
  const paths = series.map((s) => {
    const tone = s.tone || 'accent';
    const pts = s.values.map((v, i) => {
      const x = padX + (i / (n - 1)) * (W - padX * 2);
      const val = Math.max(0, Math.min(maxV, Number(v) || 0));
      const y = H - padY - (val / maxV) * (H - padY * 2);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    }).join(' ');
    const lastX = padX + ((s.values.length - 1) / (n - 1)) * (W - padX * 2);
    const area = `${padX},${H - padY} ${pts} ${lastX.toFixed(1)},${H - padY}`;
    return `<polygon points="${area}" class="wd-area tone-${esc(tone)}"/><polyline points="${pts}" class="wd-line tone-${esc(tone)}" vector-effect="non-scaling-stroke"/>`;
  }).join('');
  const legend = series.map((s) => {
    const last = Number(s.values[s.values.length - 1]) || 0;
    return `<span class="wd-legend-item"><i class="wd-legend-dot tone-${esc(s.tone || 'accent')}"></i>${esc(s.name)} <b class="mono">${Math.round(last)}${esc(chart.unit || '')}</b></span>`;
  }).join('');
  return `<div class="wd-chart-card">
    <div class="wd-chart-head">
      <div class="wd-chart-titles"><span class="wd-chart-title">${esc(chart.title)}</span>${chart.sub ? `<span class="wd-chart-sub">${esc(chart.sub)}</span>` : ''}</div>
      <div class="wd-chart-legend">${legend}</div>
    </div>
    <div class="wd-line-wrap"><svg class="wd-line-svg" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" role="img" aria-label="${esc(chart.title)}">${grid}${paths}</svg></div>
  </div>`;
}

function renderCharts(charts) {
  return (Array.isArray(charts) ? charts : []).map((c) => (c.style === 'lines' ? renderLinesChart(c) : renderBarsChart(c))).join('');
}

function renderBoards(boards) {
  return `<div class="wd-board-grid">${(Array.isArray(boards) ? boards : []).map((b) => `<section class="wd-board tone-${esc(b.tone || 'accent')}">
    <div class="wd-board-head"><h4 class="wd-board-title">${esc(b.title)}</h4>${b.sub ? `<span class="wd-board-sub">${esc(b.sub)}</span>` : ''}</div>
    <div class="wd-board-items">${(b.items || []).map((it) => `<div class="wd-board-row" title="${esc([it.label, it.value, it.sub].filter(Boolean).join(' · '))}">
      <div class="wd-board-top"><span class="wd-board-label">${esc(it.label)}</span><span class="wd-board-val mono">${esc(it.value || '')}</span></div>
      <div class="wd-board-bar"><span style="width:${Math.max(2, Math.min(100, Number(it.pct) || 0)).toFixed(1)}%"></span></div>
      ${it.sub ? `<div class="wd-board-subline">${esc(it.sub)}</div>` : ''}
    </div>`).join('')}</div>
  </section>`).join('')}</div>`;
}

function renderBeszelNodes(nodes) {
  if (!Array.isArray(nodes) || !nodes.length) return '';
  return `<div class="wd-nodes">${nodes.map((n) => {
    const tone = n.tone === 'ok' ? 'ok' : (n.tone === 'err' ? 'err' : 'warn');
    const statusText = n.status === 'up' ? 'Çevrimiçi' : (n.status === 'down' ? 'Çevrimdışı' : (n.status || ''));
    const meters = [['CPU', n.cpu], ['RAM', n.mem], ['Disk', n.disk]].map(([label, val]) => {
      const v = Math.max(0, Math.min(100, Number(val) || 0));
      return `<div class="wd-meter-row"><span class="wd-meter-lbl">${label}</span><div class="wd-meter-track"><span class="wd-meter-fill ${meterCls(v)}" style="width:${v.toFixed(0)}%"></span></div><span class="wd-meter-val mono">${Math.round(v)}%</span></div>`;
    }).join('');
    const facts = (n.facts || []).map((f) => `<span class="wd-fact"><span class="wd-fact-lbl">${esc(f.label)}</span><span class="wd-fact-val mono">${esc(f.value)}</span></span>`).join('');
    return `<div class="wd-node ${esc(n.tone || '')}">
      <div class="wd-node-head"><span class="dot ${tone}"></span><strong>${esc(n.name)}</strong>${n.sub ? `<span class="wd-node-sub mono">${esc(n.sub)}</span>` : ''}<span class="wd-node-status">${esc(statusText)}</span></div>
      <div class="wd-node-meters">${meters}</div>
      ${facts ? `<div class="wd-node-facts">${facts}</div>` : ''}
    </div>`;
  }).join('')}</div>`;
}

function renderBeszelContainers(containers) {
  if (!Array.isArray(containers) || !containers.length) return '';
  const up = containers.filter((c) => c.tone === 'ok').length;
  return `<div class="wd-section-head"><h4 class="wd-section-title">Konteynerler <span class="mono">${containers.length}</span></h4><span class="wd-section-meta">${up}/${containers.length} çalışıyor</span></div>
    <div class="wd-cont-list">${containers.map((c) => {
      const tone = c.tone === 'ok' ? 'ok' : (c.tone === 'err' ? 'err' : 'warn');
      const subline = [c.status, c.sub].filter(Boolean).join(' · ');
      return `<div class="wd-cont-row" title="${esc([c.name, subline, c.memory, c.cpu].filter(Boolean).join(' · '))}">
        <span class="dot ${tone}"></span>
        <span class="wd-cont-main"><span class="wd-cont-name">${esc(c.name)}</span><span class="wd-cont-sub">${esc(subline)}</span></span>
        <span class="wd-cont-stats"><span class="mono">${esc(c.memory || '')}</span><span class="mono">${esc(c.cpu || '')}</span></span>
      </div>`;
    }).join('')}</div>`;
}

function renderMonitorRow(m) {
  const stateLabel = m.status === 'up' ? 'Çevrimiçi' : (m.status === 'down' ? 'Kesinti' : 'Bekliyor');
  const dotTone = m.status === 'up' ? 'ok' : (m.status === 'down' ? 'err' : 'warn');
  const ping = m.ping || (m.ping_ms ? `${Math.round(Number(m.ping_ms))} ms` : '');
  const pingTone = Number(m.ping_ms) >= 500 ? 'warn' : '';
  const uptimeTone = (m.uptime_pct != null && Number(m.uptime_pct) < 99) ? 'warn' : '';
  const history = Array.isArray(m.history) ? m.history : [];
  const ticks = history.map((code) => `<span class="wd-tick ${code === 1 ? 'up' : (code === 0 ? 'down' : 'pending')}"></span>`).join('');
  return `<div class="wd-mon ${esc(m.status)}" data-mon-status="${esc(m.status)}" data-mon-name="${esc(String(m.name || '').toLocaleLowerCase('tr'))}" data-mon-ping="${Number(m.ping_ms) || 0}">
    <div class="wd-mon-top">
      <span class="dot ${dotTone}"></span>
      <span class="wd-mon-name">${esc(m.name)}</span>
      <span class="wd-mon-side"><span class="wd-mon-uptime mono ${uptimeTone}">${esc(m.uptime || '')}</span><span class="wd-mon-ping mono ${pingTone}">${esc(ping)}</span><span class="wd-mon-state">${stateLabel}</span></span>
    </div>
    <div class="wd-mon-bottom">
      <div class="wd-mon-ticks" title="Son ${history.length} kontrol">${ticks}</div>
      <span class="wd-mon-check">${m.last_check ? `Son kontrol ${esc(m.last_check)}` : ''}</span>
    </div>
    ${m.message ? `<div class="wd-mon-msg">${esc(m.message)}</div>` : ''}
  </div>`;
}

function renderWidgetDetailHTML(w, data) {
  const isErr = !!(data && data.ok === false);
  const tone = data?.tone || (isErr ? 'err' : 'ok');
  const loading = state.widgetLoading?.[w.id] && !data;
  const wxCtx = w.kind === 'weather' ? weatherConditionOf(data) : '';
  const wxGlyph = wxCtx ? weatherGlyph(null, wxCtx) : '';
  let html = `<div class="wd-status-row">
    ${data?.status_text && w.kind !== 'weather' ? `<span class="cw-status-pill ${esc(tone)}">${esc(data.status_text)}</span>` : ''}
    ${data?.fetched_at ? `<span class="wd-fetched">${new Date(data.fetched_at).toLocaleTimeString(uiLocale(), { hour: '2-digit', minute: '2-digit' })}</span>` : ''}
  </div>`;
  if (loading) return html + '<div class="widget-sub">Veri getiriliyor…</div>';
  if (isErr) return html + `<div class="cw-err wd-error">${esc(data.error || 'Veri alınamadı')}</div>`;
  if (!data) return html + '<div class="widget-sub">Veri bekleniyor…</div>';

  const alerts = Array.isArray(data.alerts) ? data.alerts : [];
  if (alerts.length) {
    html += `<div class="cw-alert-box" role="alert"><span class="cw-alert-badge">Kesinti (${alerts.length})</span><span class="cw-alert-list">${esc(alerts.join(', '))}</span></div>`;
  }
  const metrics = Array.isArray(data.metrics) ? data.metrics : [];
  if (w.kind === 'weather') {
    const metric = (label) => (metrics.find((m) => m.label === label)?.value || '—');
    const forecast = Array.isArray(data.forecast) ? data.forecast : [];
    const today = forecast[0] || {};
    const rainToday = today.precip != null ? `%${Math.round(today.precip)}` : '—';
    html += `<div class="wd-wx">
      <div class="wd-wx-hero">
        <div class="wd-wx-current">
          <div class="wd-wx-big-glyph" aria-hidden="true">${wxGlyph || '🌤️'}</div>
          <div class="wd-wx-temp-wrap">
            <div class="wd-wx-temp mono">${esc(metric('Sıcaklık'))}</div>
            <div class="wd-wx-cond">${esc(wxCtx || 'Hava durumu')}</div>
            <div class="wd-wx-place">${esc(metric('Konum'))}</div>
          </div>
        </div>
        <div class="wd-wx-facts">
          <div class="wd-wx-fact"><span class="wd-wx-fact-lbl">Hissedilen</span><span class="wd-wx-fact-val mono">${esc(metric('Hissedilen'))}</span></div>
          <div class="wd-wx-fact"><span class="wd-wx-fact-lbl">Rüzgar</span><span class="wd-wx-fact-val mono">${esc(metric('Rüzgar'))}</span></div>
          <div class="wd-wx-fact"><span class="wd-wx-fact-lbl">Yağış (bugün)</span><span class="wd-wx-fact-val mono">${esc(rainToday)}</span></div>
          <div class="wd-wx-fact"><span class="wd-wx-fact-lbl">En yüksek / en düşük</span><span class="wd-wx-fact-val mono">${today.max != null ? `${Math.round(today.max)}°` : '—'} / ${today.min != null ? `${Math.round(today.min)}°` : '—'}</span></div>
        </div>
      </div>`;
    if (forecast.length) {
      html += `<h4 class="wd-section-title">10 Günlük Tahmin</h4><div class="wd-forecast">${forecast.map((d, i) => {
        let day = '';
        try { day = i === 0 ? t('today') : new Date(`${d.date}T12:00:00`).toLocaleDateString(uiLocale(), { weekday: 'short', day: 'numeric', month: 'short' }); } catch { day = d.date; }
        const hi = d.max != null ? `${Math.round(d.max)}°` : '—';
        const lo = d.min != null ? `${Math.round(d.min)}°` : '—';
        const rain = d.precip != null ? `%${Math.round(d.precip)}` : '';
        const rainClass = rain && d.precip >= 20 ? 'wd-rain-chip' : 'wd-rain-chip low';
        return `<div class="wd-forecast-row${i === 0 ? ' is-today' : ''}">
          <span class="wd-forecast-day">${esc(day)}</span>
          <span class="wd-wx-ico" aria-hidden="true">${d.desc ? weatherGlyph(d.code, d.desc) : '🌤️'}</span>
          <span class="wd-forecast-desc">${esc(d.desc || '—')}</span>
          <span class="wd-forecast-temp mono"><b>${esc(hi)}</b> <span>/ ${esc(lo)}</span></span>
          <span class="${rainClass}"${rain ? ' title="Yağış olasılığı"' : ' aria-hidden="true"'}>${rain || '—'}</span>
        </div>`;
      }).join('')}</div>`;
    }
    html += '</div>';
    return html;
  }
  if (Array.isArray(data.stat_cards) && data.stat_cards.length) {
    html += renderStatCards(data.stat_cards);
  } else if (metrics.length) {
    html += `<div class="wd-metrics">${metrics.map((m) => `<div class="wd-metric"><span class="wd-metric-lbl">${esc(m.label)}</span><span class="wd-metric-val mono ${esc(m.tone || '')}">${esc(m.value)}</span></div>`).join('')}</div>`;
  }
  if (Array.isArray(data.charts) && data.charts.length) {
    html += `<div class="wd-charts">${renderCharts(data.charts)}</div>`;
  }
  if (w.kind === 'adguard' && Array.isArray(data.boards) && data.boards.length) {
    html += renderBoards(data.boards);
  }

  if (w.kind === 'uptime_kuma') {
    const monitors = Array.isArray(data.monitors) ? [...data.monitors] : [];
    const rank = { down: 0, pending: 1, up: 2 };
    monitors.sort((a, b) => (rank[a.status] ?? 3) - (rank[b.status] ?? 3) || String(a.name).localeCompare(String(b.name), 'tr'));
    html += `<div class="wd-mon-toolbar">
      <div class="wd-mon-search-wrap">${icon('search', 14)}<input class="input wd-mon-search" id="wd-mon-search" type="search" placeholder="Monitör ara…" autocomplete="off" aria-label="Monitör ara" /></div>
      <div class="wd-mon-filters" role="group" aria-label="Monitör filtresi">
        <button type="button" class="wd-mon-filter is-active" data-mon-filter="all">Tümü</button>
        <button type="button" class="wd-mon-filter" data-mon-filter="issues">Sorunlu</button>
        <button type="button" class="wd-mon-filter" data-mon-filter="slow">Yavaş</button>
      </div>
      <span class="wd-mon-count mono" id="wd-mon-count">${monitors.length} monitör</span>
    </div>`;
    html += monitors.length ? `<div class="wd-monitors" id="wd-monitors">${monitors.map(renderMonitorRow).join('')}</div><div class="wd-mon-empty" id="wd-mon-empty" hidden>Eşleşen monitör yok</div>` : '<div class="cell-sub">Monitör bilgisi yok</div>';
  }

  if (w.kind === 'beszel') {
    if (Array.isArray(data.nodes) && data.nodes.length) html += renderBeszelNodes(data.nodes);
    if (Array.isArray(data.containers) && data.containers.length) html += renderBeszelContainers(data.containers);
  }

  return html;
}

function openWidgetNoteReadOnly(w) {
  if (!w) return;
  const meta = widgetKindMeta(w.kind);
  const note = String(state.widgetData[w.id]?.notes ?? w.notes ?? '').trim();
  showModal(
    `${icon(meta.icon, 17)} ${esc(w.title)}`,
    `<div class="cw-notes-preview" style="white-space:pre-wrap">${note ? esc(note) : '<span style="opacity:.7">Not boş.</span>'}</div>`,
    `<button class="btn btn-primary" id="wd-note-ok">Kapat</button>`
  );
  document.getElementById('wd-note-ok')?.addEventListener('click', closeModal);
}

function canManageWidget(w) {
  if (!w) return false;
  if (state.isAdmin) return true;
  return !!w.owner && String(w.owner).toLowerCase() === String(state.username || '').toLowerCase();
}

function openWidgetDetail(w) {
  if (!w) return;
  const meta = widgetKindMeta(w.kind);
  const openURL = widgetOpenURL(w);
  const foot = `<button class="btn" id="wd-refresh">${icon('refresh', 14)} Yenile</button>${canManageWidget(w) ? `<button class="btn" id="wd-edit">${icon('edit', 14)} Düzenle</button>` : ''}${openURL ? `<a class="btn btn-primary" href="${esc(openURL)}" target="_blank" rel="noopener noreferrer">${icon('external', 14)} Aç</a>` : ''}`;
  showModal(`${icon(meta.icon, 17)} ${esc(w.title)}`, `<div id="wd-body">${renderWidgetDetailHTML(w, state.widgetData[w.id])}</div>`, foot, true);
  const filterState = { q: '', mode: 'all' };
  const modalBody = document.querySelector('.modal-body');
  const applyMonFilter = (syncInput = false) => {
    const host = document.getElementById('wd-body');
    if (!host) return;
    const rows = [...host.querySelectorAll('.wd-mon[data-mon-name]')];
    if (!rows.length) return;
    const q = filterState.q.trim().toLocaleLowerCase('tr');
    let shown = 0;
    rows.forEach((row) => {
      const name = row.dataset.monName || '';
      const status = row.dataset.monStatus || '';
      const ping = Number(row.dataset.monPing) || 0;
      let ok = !q || name.includes(q);
      if (filterState.mode === 'issues') ok = ok && (status === 'down' || status === 'pending');
      if (filterState.mode === 'slow') ok = ok && ping >= 500;
      row.style.display = ok ? '' : 'none';
      if (ok) shown++;
    });
    const count = document.getElementById('wd-mon-count');
    if (count) count.textContent = shown === rows.length ? `${rows.length} monitör` : `${shown} / ${rows.length} monitör`;
    const empty = document.getElementById('wd-mon-empty');
    if (empty) empty.hidden = shown > 0;
    host.querySelectorAll('[data-mon-filter]').forEach((btn) => btn.classList.toggle('is-active', (btn.dataset.monFilter || 'all') === filterState.mode));
    if (syncInput) {
      const inp = document.getElementById('wd-mon-search');
      if (inp) inp.value = filterState.q;
    }
  };
  const draw = () => {
    const host = document.getElementById('wd-body');
    if (host) {
      host.innerHTML = renderWidgetDetailHTML(w, state.widgetData[w.id]);
      applyMonFilter(true);
    }
  };
  modalBody?.addEventListener('input', (e) => {
    if (e.target?.id === 'wd-mon-search') {
      filterState.q = e.target.value || '';
      applyMonFilter(false);
    }
  });
  modalBody?.addEventListener('click', (e) => {
    const btn = e.target?.closest?.('[data-mon-filter]');
    if (!btn || !btn.closest('#wd-body')) return;
    filterState.mode = btn.dataset.monFilter || 'all';
    applyMonFilter(true);
  });
  document.getElementById('wd-edit')?.addEventListener('click', () => { closeModal(); openWidgetModal(w); });
  document.getElementById('wd-refresh')?.addEventListener('click', async () => {
    const btn = document.getElementById('wd-refresh');
    if (btn) btn.disabled = true;
    await loadWidgetData(w.id, true);
    draw();
    if (btn) btn.disabled = false;
  });
  loadWidgetData(w.id, true).then(draw);
}

function bindCustomWidgetCardEvents(el) {
  if (!el) return;
  const id = el.dataset.customWidgetId;
  const wid = `cw:${id}`;
  const getW = () => (state.widgets || []).find((x) => x.id === id);

  el.addEventListener('click', (e) => {
    if (state.desktopEdit) return;
    if (e.target.closest('[data-hide-widget]')) return;
    const w = getW();
    if (!w) return;
    if (w.kind === 'notes') {
      if (canManageWidget(w)) openWidgetModal(w);
      else openWidgetNoteReadOnly(w);
    } else {
      openWidgetDetail(w);
    }
  });

  el.addEventListener('contextmenu', (e) => {
    e.preventDefault();
    e.stopPropagation();
    const w = getW();
    if (!w) return;
    const openURL = widgetOpenURL(w);
    openCtxMenu(e.clientX, e.clientY, [
      w.kind !== 'notes' ? { label: 'Detay', icon: 'info', onClick: () => openWidgetDetail(w) } : null,
      w.kind !== 'notes' ? { label: 'Yenile', icon: 'refresh', onClick: () => loadWidgetData(w.id, true) } : null,
      canManageWidget(w) ? { label: 'Düzenle', icon: 'edit', onClick: () => openWidgetModal(w) } : null,
      openURL ? { label: 'Aç', icon: 'external', href: openURL } : null,
      { sep: true },
      state.isAdmin ? { label: state.desktopEdit ? 'Düzenleme Modunu Bitir' : 'Konumları Düzenle', icon: 'sliders', onClick: () => toggleDesktopEdit() } : null,
      { label: 'Bu Widget’ı Gizle', icon: 'eye', onClick: () => {
        const nextHidden = Array.from(new Set([...(state.prefs.hidden_widgets || []), wid]));
        persistPrefs({ hidden_widgets: nextHidden });
        toast('Widget gizlendi');
      } },
      canManageWidget(w) ? { label: 'Sil', icon: 'trash', danger: true, onClick: () => deleteCustomWidget(w) } : null,
    ]);
  });

  el.querySelector('[data-hide-widget]')?.addEventListener('click', (e) => {
    e.preventDefault();
    e.stopPropagation();
    const nextHidden = Array.from(new Set([...(state.prefs.hidden_widgets || []), wid]));
    persistPrefs({ hidden_widgets: nextHidden });
    toast('Widget gizlendi');
  });

  if (state.desktopEdit) {
    const clearDragVisuals = () => {
      document.querySelectorAll('.dragging, .drag-target').forEach((n) => n.classList.remove('dragging', 'drag-target'));
    };
    el.addEventListener('dragstart', (e) => {
      dragState = { kind: 'widget', key: wid };
      e.dataTransfer.effectAllowed = 'move';
      try { e.dataTransfer.setData('text/plain', `widget:${wid}`); } catch {}
      el.classList.add('dragging');
    });
    el.addEventListener('dragend', () => { dragState = null; clearDragVisuals(); });
    el.addEventListener('dragover', (e) => {
      if (dragState?.kind !== 'widget' || dragState.key === wid) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
      el.classList.add('drag-target');
    });
    el.addEventListener('dragleave', (e) => {
      if (!el.contains(e.relatedTarget)) el.classList.remove('drag-target');
    });
    el.addEventListener('drop', (e) => {
      if (dragState?.kind !== 'widget' || dragState.key === wid) return;
      e.preventDefault();
      const nextOrder = reorderList(orderedWidgetIds(), dragState.key, wid);
      dragState = null;
      clearDragVisuals();
      persistPrefs({ widget_order: nextOrder });
    });
  }
}

function patchCustomWidgetCard(id) {
  if (dragState) return;
  const el = document.querySelector(`.widget[data-custom-widget-id="${id}"]`);
  const w = (state.widgets || []).find((x) => x.id === id);
  if (!el || !w) return;
  const tpl = document.createElement('template');
  tpl.innerHTML = renderCustomWidgetCard(w).trim();
  const next = tpl.content.firstElementChild;
  if (!next) return;
  el.replaceWith(next);
  bindCustomWidgetCardEvents(next);
}

async function loadWidgetData(id, force = false) {
  if (!id) return;
  if (state.widgetLoading[id] && !force) return;
  state.widgetLoading[id] = true;
  if (force) patchCustomWidgetCard(id);
  try {
    const data = await api(`/api/widgets/${encodeURIComponent(id)}/data${force ? '?refresh=1' : ''}`);
    state.widgetData[id] = data;
  } catch (err) {
    state.widgetData[id] = { id, ok: false, tone: 'err', status_text: 'Hata', error: err.message };
  } finally {
    state.widgetLoading[id] = false;
    patchCustomWidgetCard(id);
  }
}

function loadVisibleWidgetData(force = false) {
  const list = visibleCustomWidgets();
  if (!list.length) return;
  for (const w of list) {
    if (w.kind === 'notes' && !force) {
      state.widgetData[w.id] = { id: w.id, kind: 'notes', ok: true, notes: w.notes };
      continue;
    }
    loadWidgetData(w.id, force);
  }
}

function desktopAppsSignature() {
  const eng = state.engine || {};
  const cs = (state.containers || []).map((c) => `${c.id}|${c.name}|${c.image}|${c.state}|${c.health}|${c.web_port}|${c.proxy_url || ''}|${c.status}`).join(';');
  const bms = (state.bookmarks || []).map((b) => `${b.id}|${b.name}|${b.url}|${b.icon}|${b.tone}`).join(';');
  const npx = ((state.npmStatus && state.npmStatus.externals) || []).map((e) => `${e.domain}|${e.name}`).join(';');
  return `${!!eng.available}|${eng.runtime || ''}|${cs}||${bms}|${npx}`;
}

function patchDesktopTelemetryLive() {
  updateTopbarLive();
  const h = state.system || {};
  const heroHost = document.getElementById('hero-host-line');
  if (heroHost) heroHost.textContent = h.hostname || 'Alcove';
  const heroOs = document.getElementById('hero-os-line');
  if (heroOs) {
    const shortOs = heroOsShort(h.os);
    heroOs.textContent = shortOs;
    heroOs.title = h.os || 'Linux';
  }
  const heroUp = document.getElementById('hero-uptime-line');
  if (heroUp) heroUp.textContent = fmtUptime(h.uptime_sec);
  const wg = document.getElementById('desktop-widget-grid');
  if (wg && state.prefs.show_widgets) {
    const disks = h.disks || [];
    const rootDisk = disks[0] || null;
    const running = state.containers.filter((c) => c.state === 'running');
    const hiddenSet = new Set(state.prefs.hidden_widgets || []);
    // Üyeler yalnız kendi özel widget'larını görür; sistem kartları yöneticiye özel.
    const visibleWidgets = orderedWidgetIds().filter((id) => (state.isAdmin || id.startsWith('cw:')) && !hiddenSet.has(id));
    wg.innerHTML = visibleWidgets.map((id) => renderWidgetCard(id, h, disks, rootDisk, running)).join('');
    wg.querySelectorAll('[data-open-win]').forEach((el) => el.addEventListener('click', (e) => {
      if (state.desktopEdit) { e.preventDefault(); e.stopPropagation(); return; }
      openWin(el.dataset.openWin);
    }));
    wg.querySelectorAll('.widget[data-custom-widget-id]').forEach((el) => bindCustomWidgetCardEvents(el));
    wg.querySelectorAll('.widget[data-widget-id]:not([data-custom-widget-id])').forEach((wEl) => {
      wEl.addEventListener('contextmenu', (e) => {
        e.preventDefault(); e.stopPropagation();
        const wid = wEl.dataset.widgetId;
        openCtxMenu(e.clientX, e.clientY, [
          { label: 'Detayları Aç', icon: 'activity', onClick: () => openWin(WIDGET_DETAIL_WIN[wid] || 'system') },
          { label: state.desktopEdit ? 'Düzenleme Modunu Bitir' : 'Konumları Düzenle', icon: 'sliders', onClick: () => toggleDesktopEdit() },
          { sep: true },
          { label: 'Bu Widget’ı Gizle', icon: 'eye', onClick: () => {
            const nextHidden = Array.from(new Set([...(state.prefs.hidden_widgets || []), wid]));
            persistPrefs({ hidden_widgets: nextHidden });
            toast('Widget gizlendi');
          } },
        ]);
      });
    });
  }
}

function dockerWindowSignature() {
  return JSON.stringify({
    t: state.dockerTab, f: state.containerFilter, q: state.containerSearch,
    c: state.containers.map((c) => [c.id, c.state, c.health, c.status, c.web_port, c.proxy_url || '']),
    s: state.stacks.map((x) => [x.name, x.running, x.total]),
    r: [state.images.length, state.volumes.length, state.networks.length],
  });
}

function startPolling() {
  stopPolling();
  const tick = async () => {
    if (document.hidden) return;
    if (!state.authenticated || state.locked || $modalRoot.children.length > 0) return;
    const act = document.activeElement;
    if (act && ['INPUT', 'TEXTAREA', 'SELECT'].includes(act.tagName)) return;
    if (document.body.classList.contains('win-dragging')) return;
    if (state.desktopEdit || ['files', 'settings', 'store', 'terminal', 'vnc', 'security'].some((id) => isWinVisible(id))) {
      // Only refresh top telemetry lightly without disrupting interactive windows or drag-drop
      const sysRes = await api('/api/system').catch(() => null);
      if (sysRes) { state.system = sysRes.host; state.engine = sysRes.engine; updateTopbarLive(); }
      return;
    }
    const prevSig = desktopAppsSignature();
    const prevDockerSig = state.win === 'docker' ? dockerWindowSignature() : '';
    // Poll yalnız canlı veriyi çeker: sistem + konteynerler; stack'ler sadece Docker/Sistem açıkken.
    const needStacks = state.win === 'docker' || state.win === 'system';
    const [sysRes, cRes, stRes] = await Promise.all([
      api('/api/system').catch(() => null),
      api('/api/containers').catch(() => null),
      needStacks ? api('/api/stacks').catch(() => null) : Promise.resolve(null),
    ]);
    if (sysRes) { state.system = sysRes.host; state.engine = sysRes.engine; }
    if (cRes) { state.containers = cRes.items || []; state.containersErr = cRes.error || ''; }
    if (stRes) { state.stacks = stRes.items || []; state.stacksError = false; state.stacksDir = stRes.stacks_dir || ''; }
    if (!state.win && !state.appMenuOpen && !state.clockOpen && !state.notifOpen && !state.ccOpen && !state.jobsOpen && desktopAppsSignature() === prevSig) {
      patchDesktopTelemetryLive();
      return;
    }
    if (state.win === 'system' && !state.appMenuOpen && !state.clockOpen && !state.notifOpen && !state.ccOpen && !state.jobsOpen) {
      updateTopbarLive();
      patchSystemWindow();
      return;
    }
    if (isWinVisible('docker') && ['images', 'volumes', 'networks'].includes(state.dockerTab)) await loadResources();
    if (state.win === 'docker' && dockerWindowSignature() === prevDockerSig) {
      updateTopbarLive();
      return;
    }
    render();
  };
  runtime.pollTick = tick;
  state.pollTimer = setInterval(tick, 5000);
  if (!runtime.visibilityPollBound) {
    runtime.visibilityPollBound = true;
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) runtime.pollTick?.();
    });
  }

  state.clockTimer = setInterval(updateTopbarLive, 1000);
  state.idleTimer = setInterval(() => {
    const mins = state.deviceProfile === 'mobile' ? 0 : (Number(state.prefs.auto_lock_min) || 0);
    if (state.authenticated && !state.locked && mins > 0 && Date.now() - runtime.lastActivityAt >= mins * 60000) {
      lockScreen();
    }
  }, 10000);
}

function stopPolling() {
  if (state.pollTimer) { clearInterval(state.pollTimer); state.pollTimer = null; }
  if (state.clockTimer) { clearInterval(state.clockTimer); state.clockTimer = null; }
  if (state.idleTimer) { clearInterval(state.idleTimer); state.idleTimer = null; }
  if (runtime.fastJobTimer) { clearInterval(runtime.fastJobTimer); runtime.fastJobTimer = null; }
}

function updateTopbarLive() {
  const clk = clockStrings();
  const elDate = document.getElementById('live-clock-date');
  if (elDate) elDate.textContent = clk.date;
  const elTime = document.getElementById('live-clock-time');
  if (elTime) elTime.textContent = clk.time;
  const elPopTime = document.getElementById('clock-pop-time');
  if (elPopTime) elPopTime.textContent = clk.timeSec;
  const elHero = document.getElementById('live-clock-hero');
  if (elHero) elHero.textContent = clk.time;
  const elHeroDate = document.getElementById('live-clock-hero-date');
  if (elHeroDate) elHeroDate.textContent = clk.fullDate;
  const elLockTime = document.getElementById('lock-clock-time');
  if (elLockTime) elLockTime.textContent = clk.time;
  const elLockDate = document.getElementById('lock-clock-date');
  if (elLockDate) elLockDate.textContent = clk.fullDate;
  const elStat = document.getElementById('live-stat-pill');
  if (elStat && state.system) {
    const h = state.system;
    elStat.textContent = `CPU ${(h.cpu_pct || 0).toFixed(0)}% · RAM ${(h.mem_pct || 0).toFixed(0)}%${h.temp_c ? ` · ${h.temp_c.toFixed(0)}°C` : ''}`;
  }
  if (state.jobsOpen || allJobs().some((j) => j.status === 'running')) {
    updateJobsUI();
  }
}

function renderAccountMenu() {
  const name = state.displayName || state.username || 'Hesabım';
  const roleLabel = state.isAdmin ? 'Yönetici' : 'Aile üyesi';
  return `<div class="account-pop" id="account-pop" role="menu" aria-label="Hesap menüsü">
    <div class="account-pop-head">
      ${avatarHTML(name, state.avatar, 46)}
      <div class="account-pop-id">
        <strong>${esc(name)}</strong>
        <span>@${esc(state.username)} · ${roleLabel}</span>
      </div>
    </div>
    <div class="account-menu-list">
      <button type="button" class="account-menu-item" role="menuitem" data-account-act="profile">${icon('user', 16)} Hesabım</button>
      <button type="button" class="account-menu-item" role="menuitem" data-account-act="settings">${icon('settings', 16)} Ayarlar</button>
      <button type="button" class="account-menu-item" role="menuitem" data-account-act="cc">${icon('sliders', 16)} Hızlı Kontrol Merkezi</button>
      ${state.isAdmin ? `<button type="button" class="account-menu-item" role="menuitem" data-account-act="updates">${icon('download', 16)} Güncelleme Merkezi${updateCenterCount() ? `<span class="account-menu-badge">${updateCenterCount()}</span>` : ''}</button>` : ''}
      ${state.isAdmin ? `<button type="button" class="account-menu-item" role="menuitem" data-account-act="dockedit">${icon('columns', 16)} Dock’u Düzenle</button>` : ''}
      <div class="account-menu-sep" role="separator"></div>
      ${state.deviceProfile === 'mobile' ? '' : `<button type="button" class="account-menu-item" role="menuitem" data-account-act="lock">${icon('lock', 16)} Kilitle</button>`}
      <button type="button" class="account-menu-item is-danger" role="menuitem" data-account-act="logout">${icon('logout', 16)} Çıkış</button>
    </div>
  </div>`;
}

function openProfileModal() {
  if (!state.authenticated) return;
  let selectedAvatar = state.avatar || '';
  const modalName = state.displayName || state.username || '?';
  showModal(`${icon('user', 18)} Hesabım`, `
    <form id="profile-form" class="profile-form" novalidate>
      <div class="profile-hero">
        <div class="profile-hero-avatar" id="profile-preview">${avatarHTML(modalName, selectedAvatar, 88)}</div>
        <div class="profile-hero-text">
          <h4>Profil resmi</h4>
          <p>Hazır bir resim seç ya da kendi fotoğrafını yükle. Yükleme kareye kırpılıp 256×256 boyutuna getirilir.</p>
          <div class="profile-upload-row">
            <input type="file" id="profile-avatar-file" accept="image/png,image/jpeg" hidden />
            <button type="button" class="btn btn-sm" id="profile-upload-btn">${icon('upload', 14)} Resim Yükle</button>
            <button type="button" class="btn btn-sm btn-ghost" id="profile-avatar-clear"${selectedAvatar ? '' : ' hidden'}>${icon('trash', 14)} Resmi Kaldır</button>
            <span class="profile-upload-status" id="profile-upload-status" role="status"></span>
          </div>
        </div>
      </div>
      <div class="profile-presets" role="group" aria-label="Hazır profil resimleri">
        <button type="button" class="avatar-tile${selectedAvatar === '' ? ' is-active' : ''}" data-avatar-preset="" aria-pressed="${selectedAvatar === ''}" aria-label="Baş harfler" title="Baş harfler">${avatarHTML(modalName, '', 40)}</button>
        ${AVATAR_PRESETS.map((p) => {
          const value = `preset:${p.id}`;
          const active = selectedAvatar === value;
          return `<button type="button" class="avatar-tile${active ? ' is-active' : ''}" data-avatar-preset="${esc(value)}" aria-pressed="${active}" aria-label="${esc(p.label)}" title="${esc(p.label)}">${avatarHTML(modalName, value, 40)}</button>`;
        }).join('')}
      </div>
      <div class="profile-fields">
        <div class="field">
          <label for="profile-username">Kullanıcı adı</label>
          <input class="input" id="profile-username" name="username" value="${esc(state.username)}" maxlength="32" minlength="2" autocomplete="username" spellcheck="false" autocapitalize="off" required />
          <span class="field-hint">Girişte ve paylaşımlarda kullanılır.</span>
        </div>
        <div class="field">
          <label for="profile-display-name">Görünen ad</label>
          <input class="input" id="profile-display-name" name="display_name" value="${esc(state.displayName)}" maxlength="48" placeholder="${esc(state.username)}" autocomplete="name" />
          <span class="field-hint">Menülerde görünür; boş bırakılırsa kullanıcı adın kullanılır.</span>
        </div>
      </div>
      <div class="field profile-password-field" id="profile-password-field" hidden>
        <label for="profile-current-password">Mevcut parola</label>
        <input class="input" id="profile-current-password" name="current_password" type="password" autocomplete="current-password" />
        <span class="field-hint">Kullanıcı adını değiştirmek için mevcut parolan gerekir. Açık oturumların kapanmaz.</span>
      </div>
      <p class="form-err profile-err" id="profile-err" role="alert"></p>
    </form>
  `, `
    <button type="button" class="btn" id="profile-cancel">Vazgeç</button>
    <button type="button" class="btn btn-primary" id="profile-save">${icon('check', 14)} Kaydet</button>
  `);

  const form = document.getElementById('profile-form');
  const usernameInput = document.getElementById('profile-username');
  const displayInput = document.getElementById('profile-display-name');
  const passwordField = document.getElementById('profile-password-field');
  const passwordInput = document.getElementById('profile-current-password');
  const errEl = document.getElementById('profile-err');
  const preview = document.getElementById('profile-preview');
  const uploadBtn = document.getElementById('profile-upload-btn');
  const uploadInput = document.getElementById('profile-avatar-file');
  const uploadStatus = document.getElementById('profile-upload-status');
  const clearBtn = document.getElementById('profile-avatar-clear');
  const saveBtn = document.getElementById('profile-save');
  let saving = false;

  const currentName = () => displayInput.value.trim() || usernameInput.value.trim() || '?';
  const syncPreview = () => {
    preview.innerHTML = avatarHTML(currentName(), selectedAvatar, 88);
    const defaultTile = document.querySelector('.avatar-tile[data-avatar-preset=""]');
    if (defaultTile) defaultTile.innerHTML = avatarHTML(currentName(), '', 40);
  };
  const syncTiles = () => {
    document.querySelectorAll('.avatar-tile[data-avatar-preset]').forEach((btn) => {
      const active = btn.dataset.avatarPreset === selectedAvatar;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    });
    clearBtn.hidden = !selectedAvatar;
    syncPreview();
  };
  const syncPasswordField = () => {
    const changed = usernameInput.value.trim() !== state.username;
    passwordField.hidden = !changed;
    passwordInput.required = changed;
    if (!changed) passwordInput.value = '';
  };
  const fail = (msg) => { errEl.textContent = msg || ''; };

  document.querySelectorAll('.avatar-tile[data-avatar-preset]').forEach((btn) => {
    btn.addEventListener('click', () => {
      selectedAvatar = btn.dataset.avatarPreset || '';
      uploadStatus.textContent = '';
      fail('');
      syncTiles();
    });
  });
  clearBtn.addEventListener('click', () => {
    selectedAvatar = '';
    uploadStatus.textContent = '';
    fail('');
    syncTiles();
  });
  uploadBtn.addEventListener('click', () => uploadInput.click());
  uploadInput.addEventListener('change', async () => {
    const file = uploadInput.files?.[0];
    if (!file) return;
    fail('');
    uploadStatus.textContent = 'İşleniyor…';
    uploadBtn.disabled = true;
    try {
      selectedAvatar = await readAvatarFile(file);
      uploadStatus.textContent = 'Hazır · 256×256';
      syncTiles();
    } catch (err) {
      uploadStatus.textContent = '';
      fail(err.message || 'Resim yüklenemedi.');
    } finally {
      uploadBtn.disabled = false;
      uploadInput.value = '';
    }
  });
  usernameInput.addEventListener('input', () => { fail(''); syncPasswordField(); syncPreview(); });
  displayInput.addEventListener('input', () => { fail(''); syncPreview(); });
  document.getElementById('profile-cancel').addEventListener('click', () => closeModal());

  const submit = async () => {
    if (saving) return;
    fail('');
    const username = usernameInput.value.trim();
    const displayName = displayInput.value.trim();
    const password = passwordInput.value;
    if ([...username].length < 2 || [...username].length > 32 || !/^[\p{L}\p{N}._-]+$/u.test(username)) {
      fail('Kullanıcı adı 2–32 karakter olmalı; yalnız harf, rakam, nokta, tire ve alt çizgi içerebilir.');
      usernameInput.focus();
      return;
    }
    if ([...displayName].length > 48) {
      fail('Görünen ad en fazla 48 karakter olabilir.');
      displayInput.focus();
      return;
    }
    const renaming = username !== state.username;
    if (renaming && !password) {
      passwordField.hidden = false;
      fail('Kullanıcı adını değiştirmek için mevcut parolanı gir.');
      passwordInput.focus();
      return;
    }
    saving = true;
    saveBtn.disabled = true;
    try {
      const res = await api('/api/auth/profile', {
        method: 'PUT',
        body: {
          username,
          display_name: displayName,
          avatar: selectedAvatar,
          current_password: renaming ? password : '',
        },
      });
      state.username = res.username || username;
      state.displayName = res.display_name || '';
      state.avatar = res.avatar || '';
      state.accountOpen = false;
      closeModal();
      toast('Profil güncellendi');
      try { await loadCoreData(); } catch {}
      render();
    } catch (err) {
      fail(err.message || 'Profil kaydedilemedi.');
      saving = false;
      saveBtn.disabled = false;
    }
  };
  saveBtn.addEventListener('click', submit);
  form.addEventListener('submit', (e) => { e.preventDefault(); submit(); });
  syncPasswordField();
  requestAnimationFrame(() => usernameInput.focus());
}

function renderTopbarAppMenu() {
  const items = state.isAdmin ? `
      <button class="ctx-item" data-dock="desktop">${icon('home', 15)} Masaüstü</button>
      <button class="ctx-item" data-open-win="store">${icon('store', 15)} Uygulama Mağazası</button>
      <button class="ctx-item" data-open-win="files">${icon('folder', 15)} Dosyalar</button>
      <button class="ctx-item" data-open-win="terminal">${icon('terminal', 15)} Terminal (Host / Docker)</button>
      <button class="ctx-item" data-open-win="vnc">${icon('monitor', 15)} Uzak Masaüstü (VNC)</button>
      <button class="ctx-item" data-open-win="docker">${icon('box', 15)} Docker Studio</button>
      <button class="ctx-item" data-open-win="system">${icon('activity', 15)} Sistem & Diskler</button>
      <button class="ctx-item" data-open-dock-edit>${icon('columns', 15)} Dock’u Düzenle</button>
      <button class="ctx-item" data-open-win="settings">${icon('settings', 15)} Ayarlar & Temalar</button>
  ` : `
      <button class="ctx-item" data-dock="desktop">${icon('home', 15)} Masaüstü</button>
      <button class="ctx-item" data-open-win="files">${icon('folder', 15)} Dosyalar</button>
      <button class="ctx-item" data-open-win="settings">${icon('settings', 15)} Ayarlar</button>
  `;
  return `<div class="topbar-pop-left" id="app-menu-pop">${items}</div>`;
}

function renderClockPopover() {
  const clk = clockStrings();
  const now = new Date();
  const y = state.calYear;
  const m = state.calMonth;
  const loc = state.prefs.locale === 'en' ? 'en-US' : 'tr-TR';
  const monthTitle = new Date(y, m, 1).toLocaleDateString(loc, { month: 'long', year: 'numeric' });
  const dows = state.prefs.locale === 'en'
    ? ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su']
    : ['Pzt', 'Sal', 'Çar', 'Per', 'Cum', 'Cmt', 'Paz'];
  const firstDow = (new Date(y, m, 1).getDay() + 6) % 7;
  const daysInMonth = new Date(y, m + 1, 0).getDate();
  const prevMonthDays = new Date(y, m, 0).getDate();
  const cells = [];
  for (let i = firstDow - 1; i >= 0; i--) cells.push({ day: prevMonthDays - i, muted: true });
  for (let d = 1; d <= daysInMonth; d++) {
    const isToday = y === now.getFullYear() && m === now.getMonth() && d === now.getDate();
    cells.push({ day: d, today: isToday });
  }
  let nextDay = 1;
  while (cells.length % 7 !== 0) cells.push({ day: nextDay++, muted: true });

  const h = state.system || {};
  const isCurrentMonth = y === now.getFullYear() && m === now.getMonth();
  const ips = (h.ips || []).slice(0, 2);

  return `
    <div class="clock-pop" id="clock-pop">
      <div class="clock-pop-head">
        <div>
          <div class="clock-pop-time" id="clock-pop-time">${esc(clk.timeSec)}</div>
          <div class="clock-pop-date">${esc(clk.fullDate)}</div>
        </div>
        ${!isCurrentMonth ? '<button class="btn btn-sm" id="btn-cal-today">Bugün</button>' : ''}
      </div>
      <div class="cal-nav">
        <button class="btn btn-ghost btn-icon" id="btn-cal-prev" aria-label="Önceki ay">${icon('chevronLeft', 15)}</button>
        <span class="cal-month-title">${esc(monthTitle)}</span>
        <button class="btn btn-ghost btn-icon" id="btn-cal-next" aria-label="Sonraki ay">${icon('chevronRight', 15)}</button>
      </div>
      <div class="cal-grid">
        ${dows.map((d) => `<div class="cal-dow">${d}</div>`).join('')}
        ${cells.map((c) => `<div class="cal-day ${c.muted ? 'muted' : ''} ${c.today ? 'today' : ''}">${c.day}</div>`).join('')}
      </div>
      <div class="clock-pop-foot">
        <div style="display:flex;justify-content:space-between;gap:8px">
          <span>${esc(h.hostname || 'Alcove')}</span>
          <span class="mono">Çalışma: ${esc(fmtUptime(h.uptime_sec))}</span>
        </div>
        <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;flex-wrap:wrap">
          <span class="mono">CPU ${(h.cpu_pct || 0).toFixed(0)}% · RAM ${(h.mem_pct || 0).toFixed(0)}%${h.temp_c ? ` · ${h.temp_c.toFixed(0)}°C` : ''}</span>
          ${ips.length ? `<div style="display:flex;gap:4px">${ips.map((ip) => `<button class="badge mono" data-copy-text="${esc(ip.split(' ')[0])}" title="IP kopyala" style="cursor:pointer">${esc(ip.split(' ')[0])}</button>`).join('')}</div>` : ''}
        </div>
      </div>
    </div>
  `;
}

function renderNotifCenter() {
  const h = state.system || {};
  const eng = state.engine || {};
  const alerts = [];
  if (!eng.available) alerts.push({ msg: 'Konteyner motoru soketine erişilemiyor', kind: 'err' });
  if ((h.cpu_pct || 0) >= 85) alerts.push({ msg: `Yüksek CPU kullanımı: %${h.cpu_pct.toFixed(0)}`, kind: 'warn' });
  if ((h.mem_pct || 0) >= 85) alerts.push({ msg: `Yüksek RAM kullanımı: %${h.mem_pct.toFixed(0)}`, kind: 'warn' });
  if ((h.disks?.[0]?.used_pct || 0) >= 88) alerts.push({ msg: `Disk doluluk uyarısı (${h.disks[0].mount}): %${h.disks[0].used_pct.toFixed(0)}`, kind: 'warn' });
  if (state.updateCheck?.update_available) alerts.push({ msg: `Alcove güncellemesi mevcut: v${state.updateCheck.current || state.version || '?'} → v${state.updateCheck.latest || '?'}`, kind: 'warn', go: 'updatecenter', sub: 'Güncelleme Merkezi' });
  if ((state.serverUpdates?.count || 0) > 0) alerts.push({ msg: `Sunucu güncellemesi mevcut: ${state.serverUpdates.count} paket`, kind: 'warn', go: 'updatecenter', sub: 'Güncelleme Merkezi' });
  if (state.serverUpdates?.reboot_required) alerts.push({ msg: 'Sunucu yeniden başlatma bekliyor', kind: 'warn', go: 'updatecenter', sub: 'Güncelleme Merkezi' });
  if ((state.imageUpdates?.updates || 0) > 0) alerts.push({ msg: `Konteyner imaj güncellemesi mevcut: ${state.imageUpdates.updates} imaj`, kind: 'warn', go: 'updatecenter', sub: 'Güncelleme Merkezi' });
  const catalogUpdates = (state.stacks || []).filter((st) => st.update_available);
  if (catalogUpdates.length > 0) alerts.push({ msg: `Mağaza güncellemesi mevcut: ${catalogUpdates.slice(0, 3).map((st) => `${st.name} ${st.current_version || '?'}→${st.catalog_version || '?'}`).join(', ')}${catalogUpdates.length > 3 ? '…' : ''}`, kind: 'warn', go: 'updatecenter', sub: 'Güncelleme Merkezi' });
  const unhealthy = (state.containers || []).filter((c) => c.health === 'unhealthy');
  if (unhealthy.length > 0) alerts.push({ msg: `${unhealthy.length} servis sağlıksız: ${unhealthy.slice(0, 3).map((c) => c.name).join(', ')}${unhealthy.length > 3 ? '…' : ''}`, kind: 'err', go: 'docker', sub: 'Docker Studio' });

  return `
    <div class="cc-pop" id="notif-pop">
      <div style="display:flex;align-items:center;justify-content:space-between">
        <strong style="font-size:13px">Bildirimler & Etkinlik</strong>
        ${state.activity.length ? '<button class="btn btn-ghost btn-sm" id="btn-clear-act">Temizle</button>' : ''}
      </div>
      <div class="notif-list">
        ${alerts.map((a) => a.go
          ? `<button type="button" class="notif-item notif-action" data-notif-go="${esc(a.go)}" style="border-left:3px solid var(--${a.kind})"><span class="notif-action-main"><span>${esc(a.msg)}</span>${a.sub ? `<span class="cell-sub notif-action-sub">${esc(a.sub)}</span>` : ''}</span><span class="notif-action-go">Aç${icon('chevronRight', 13)}</span></button>`
          : `<div class="notif-item" style="border-left:3px solid var(--${a.kind})">${esc(a.msg)}</div>`).join('')}
        ${state.activity.length === 0 && alerts.length === 0 ? '<div class="cell-sub" style="padding:12px 0;text-align:center">Her şey yolunda — yeni bildirim yok.</div>' : ''}
        ${state.activity.map((a) => `<div class="notif-item"><div style="display:flex;justify-content:space-between;gap:8px"><span>${esc(a.msg)}</span><span class="mono cell-sub">${esc(a.at)}</span></div></div>`).join('')}
      </div>
    </div>
  `;
}

function renderControlCenter() {
  const admin = state.isAdmin;
  const name = state.displayName || state.username || 'Hesabım';
  const roleLabel = admin ? 'Yönetici' : 'Aile üyesi';
  const updateCount = admin ? updateCenterCount() : 0;
  const tiles = [];
  if (admin) tiles.push({ act: 'update', ic: 'download', title: 'Güncellemeler', sub: updateCount ? `${updateCount} güncelleme` : 'Her şey güncel', badge: updateCount });
  if (admin) tiles.push({ act: 'widget', ic: 'plus', title: 'Widget ekle', sub: 'Kart ekle' });
  if (admin) tiles.push({ act: 'edit', ic: 'columns', title: 'Düzenle', sub: 'Masaüstü sırası' });
  if (admin) tiles.push({ act: 'dockedit', ic: 'layers', title: 'Dock', sub: 'Dock sırası' });
  if (state.deviceProfile !== 'mobile') tiles.push({ act: 'lock', ic: 'lock', title: 'Kilitle', sub: 'Ekranı kilitle' });
  const shortcuts = tiles.map((t) => `<button type="button" class="cc-shortcut" data-cc-act="${t.act}"><span class="cc-shortcut-ic">${icon(t.ic, 17)}</span><span class="cc-shortcut-text"><strong>${esc(t.title)}</strong><span>${esc(t.sub)}</span></span>${t.badge ? `<span class="cc-shortcut-badge">${t.badge}</span>` : ''}</button>`).join('');
  const themes = [['dark', 'Koyu', 'moon'], ['light', 'Açık', 'sun'], ['system', 'Sistem', 'monitor']];
  return `
    <div class="cc-pop" id="cc-pop" role="dialog" aria-label="Hızlı Erişim">
      <div class="cc-head">
        <button type="button" class="cc-id" data-cc-act="profile" title="Hesabım" aria-label="Hesabım">
          ${avatarHTML(name, state.avatar, 38)}
          <span class="cc-id-text"><strong>${esc(name)}</strong><span>@${esc(state.username)} · ${roleLabel}</span></span>
        </button>
        <button type="button" class="btn btn-ghost btn-sm cc-settings-btn" data-cc-act="settings" title="Ayarlar" aria-label="Ayarlar">${icon('settings', 15)} Ayarlar</button>
      </div>
      ${shortcuts ? `<div class="cc-section"><div class="cc-sec-title">Kısayollar</div><div class="cc-shortcuts">${shortcuts}</div></div>` : ''}
      <div class="cc-section">
        <div class="cc-sec-title">Görünüm</div>
        <div class="cc-seg" role="group" aria-label="Tema">
          ${themes.map(([id, lbl, ic]) => `<button type="button" class="cc-seg-btn${state.prefs.theme === id ? ' is-active' : ''}" data-set-theme="${id}" aria-pressed="${state.prefs.theme === id}">${icon(ic, 14)}<span>${lbl}</span></button>`).join('')}
        </div>
        <div class="cc-toggle">
          <div class="cc-row-label"><strong>Widget’lar</strong><span>${state.prefs.show_widgets ? 'Ana ekranda görünüyor' : 'Gizli'}</span></div>
          <button type="button" class="setting-switch cc-switch" role="switch" aria-checked="${state.prefs.show_widgets}" aria-label="Widget’ları göster" data-toggle-widgets><span class="switch-track"><span class="switch-thumb"></span></span></button>
        </div>
      </div>
      <button type="button" class="cc-logout" data-cc-act="logout">${icon('logout', 15)} Çıkış</button>
    </div>
  `;
}

function dockItem(id, ic, tip, opts = {}) {
  const key = id ?? 'desktop';
  const active = key === 'desktop' ? !state.win : isWinVisible(key);
  const isMin = !!(key !== 'desktop' && !active && (state.minimized[key] || (key === 'terminal' && runtime.termWS) || (key === 'vnc' && runtime.novncRFB)));
  const hub = !!opts.hub;
  return `
    <button class="dock-btn ${hub ? 'dock-hub-btn' : ''} ${active ? 'active' : ''} ${isMin ? 'minimized' : ''}" data-dock="${esc(key)}" aria-label="${esc(tip)}">
      ${icon(ic, 22)}
      ${hub ? `<span class="dock-hub-name">${esc(tip)}${isMin ? ' · Açık' : ''}</span>` : `<span class="dock-tip">${esc(tip)}${isMin ? ' · Açık' : ''}</span>`}
    </button>
  `;
}

function renderDockEditor() {
  const mobileView = window.matchMedia('(max-width: 760px)').matches;
  const layout = resolveDockLayout(state.prefs, state.isAdmin, mobileView);
  const renderItem = (id, section, index, total) => {
    const meta = dockMeta(id);
    if (!meta) return '';
    const name = t(meta.labelKey);
    const fixed = id === 'desktop';
    const minUp = section === 'hub' ? 0 : 1;
    const canUp = !fixed && index > minUp;
    const canDown = !fixed && index < total - 1;
    const targetSection = section === 'bar' ? 'hub' : 'bar';
    const barFull = targetSection === 'bar' && layout.bar.length >= DOCK_MOBILE_BAR_MAX;
    return `<div class="dock-edit-item${fixed ? ' is-fixed' : ''}" data-dock-id="${esc(id)}" data-dock-section="${esc(section)}" draggable="${fixed ? 'false' : 'true'}">
      <span class="dock-edit-handle" aria-hidden="true">${icon('menu', 15)}</span>
      <span class="dock-edit-ic" aria-hidden="true">${icon(meta.icon, 16)}</span>
      <span class="dock-edit-name">${esc(name)}</span>
      ${fixed ? '<span class="dock-edit-fixed">Sabit</span>' : `<span class="dock-edit-actions">
        <button type="button" class="dock-edit-move" data-dock-move="up" aria-label="${esc(name)} yukarı taşı" title="Yukarı" ${canUp ? '' : 'disabled'}>${icon('arrowUp', 14)}</button>
        <button type="button" class="dock-edit-move" data-dock-move="down" aria-label="${esc(name)} aşağı taşı" title="Aşağı" ${canDown ? '' : 'disabled'}>${icon('chevronDown', 14)}</button>
        ${mobileView ? `<button type="button" class="dock-edit-transfer" data-dock-transfer="${targetSection}" ${barFull ? 'disabled' : ''}>${section === 'bar' ? 'Hub’a' : 'Alt bara'}</button>` : ''}
      </span>`}
    </div>`;
  };
  const group = (section, title, hint, items) => `<section class="dock-editor-group" data-dock-group="${section}">
    <div class="dock-editor-group-head">
      <strong>${esc(title)}</strong>
      <span class="cell-sub">${esc(hint)}</span>
    </div>
    <div class="dock-editor-list" data-dock-list="${section}">
      ${items.length ? items.map((id, i) => renderItem(id, section, i, items.length)).join('') : '<div class="dock-editor-empty">Bu bölümde simge yok.</div>'}
    </div>
  </section>`;
  return `<section class="dock-editor" id="dock-editor" aria-label="Dock düzeni">
    <div class="dock-editor-head">
      <div>
        <strong>${icon('columns', 15)} Dock düzeni</strong>
        <span class="cell-sub">${mobileView ? 'Alt bardaki sırayı ve hub’a taşınacak simgeleri seç. Değişiklikler hemen kaydedilir.' : 'Alt bar simgelerini sürükleyerek veya oklarla sırala. Değişiklikler hemen kaydedilir.'}</span>
      </div>
      <button type="button" class="btn btn-sm" id="btn-dock-reset">${icon('refresh', 14)} Varsayılana dön</button>
    </div>
    <div class="dock-editor-cols${mobileView ? ' is-mobile' : ''}">
      ${group('bar', mobileView ? 'Alt bar' : 'Alt bar sırası', mobileView ? `Masaüstü sabit · en fazla ${DOCK_MOBILE_BAR_MAX} simge` : 'Masaüstü sabit; diğerlerini sırala', layout.bar)}
      ${mobileView ? group('hub', 'Açılır hub', 'Hub düğmesine basınca görünen simgeler', layout.hub) : ''}
    </div>
  </section>`;
}

// ---- Desktop (Umbrel + ZimaOS Home Canvas) ----
function npmExternalItems() {
  const list = (state.npmStatus && Array.isArray(state.npmStatus.externals)) ? state.npmStatus.externals : [];
  return list.filter((e) => e && e.domain).map((e) => ({ kind: 'npm', key: `npm:${e.domain}`, external: e }));
}

function npmExternalMeta(e) {
  const n = String(e.name || e.domain || '').toLowerCase();
  const domain = String(e.domain || '').toLowerCase();
  const parts = domain.split('.').filter(Boolean);
  const isApex = parts.length <= 2 || (parts.length === 3 && parts[0] === 'www');
  if (n.includes('kısa link') || n.includes('short') || domain.startsWith('s.')) return { icon: 'link', tone: 'sky' };
  if (n.includes('ana site') || isApex) return { icon: 'globe', tone: 'violet' };
  if (n.includes('yedek') || n.includes('backrest')) return { icon: 'database', tone: 'emerald' };
  if (n.includes('cockpit')) return { icon: 'layers', tone: 'sky' };
  if (n.includes('nuvio')) return { icon: 'play', tone: 'rose' };
  if (n.includes('addon')) return { icon: 'box', tone: 'amber' };
  if (n.includes('webapp')) return { icon: 'grid', tone: 'sky' };
  return { icon: 'globe', tone: 'sky' };
}

function renderExternalTile(e) {
  const editing = state.desktopEdit;
  const key = `npm:${e.domain}`;
  const ov = (state.prefs.app_overrides || {})[key] || {};
  const base = npmExternalMeta(e);
  const tone = ov.tone || base.tone;
  const ic = ov.icon || base.icon;
  const label = ov.name || e.name || e.domain;
  const href = ov.url || `https://${e.domain}`;
  return `
    <div class="app-tile ${editing ? 'is-editing' : ''}" data-app-key="${esc(key)}" data-npm-domain="${esc(e.domain)}" data-ov-label="${esc(e.name || e.domain)}" data-ov-ic="${esc(base.icon)}" data-ov-tone="${esc(base.tone)}" draggable="${editing ? 'true' : 'false'}">
      <a href="${esc(href)}" target="_blank" rel="noopener noreferrer" draggable="false" style="text-decoration:none;display:flex;flex-direction:column;align-items:center;gap:8px">
        <div class="tile-squircle ${tone}">${icon(ic, 30)}</div>
        <span class="tile-label" title="${esc(label)}">${esc(label)}</span>
      </a>
      ${favoriteToggleHTML(key, label)}
    </div>
  `;
}

const MEMBER_WINDOWS = new Set(['files', 'settings']);

function windowAllowed(id) {
  return state.isAdmin || MEMBER_WINDOWS.has(id);
}

function allDesktopAppItems() {
  const running = state.containers.filter((c) => c.state === 'running');
  const webApps = running.filter((c) => c.web_port > 0 || c.proxy_url);
  const sysDefs = state.isAdmin ? [
    ['store', 'store', 'sky', t('dockStore')],
    ['files', 'folder', 'amber', t('dockFiles')],
    ['terminal', 'terminal', 'emerald', t('dockTerminal')],
    ['vnc', 'monitor', 'violet', t('dockVnc')],
    ['docker', 'box', 'sky', t('dockDocker')],
    ['system', 'activity', 'emerald', t('dockSystem')],
    ['security', 'shield', 'emerald', t('dockSecurity')],
    ['settings', 'settings', 'rose', t('dockSettings')],
  ] : [
    ['files', 'folder', 'amber', t('dockFiles')],
    ['settings', 'settings', 'rose', t('dockSettings')],
  ];
  const items = [
    ...sysDefs.map(([winId, ic, tone, label]) => ({ kind: 'system', key: `os:${winId}`, args: [winId, ic, tone, label] })),
    ...webApps.map((c) => ({ kind: 'docker', key: `docker:${c.name}`, container: c })),
    ...(state.isAdmin ? npmExternalItems() : []),
    ...(state.isAdmin ? state.bookmarks.map((b) => ({ kind: 'bookmarks', key: `bm:${b.id}`, bookmark: b })) : []),
  ];
  return sortByAppOrder(items);
}

function renderCustomWidgetCard(w) {
  const editing = state.desktopEdit;
  const wid = `cw:${w.id}`;
  const meta = widgetKindMeta(w.kind);
  const data = state.widgetData[w.id];
  const loading = !!state.widgetLoading[w.id];
  const hideBtn = editing
    ? `<button class="widget-hide-btn" data-hide-widget="${esc(wid)}" title="Bu Widget’ı Gizle" aria-label="Bu widget'ı gizle">${icon('close', 13)}</button>`
    : '';
  const isErr = !!(data && data.ok === false);
  const tone = isErr ? 'err' : (data?.tone || '');
  const wxCond = w.kind === 'weather' ? weatherConditionOf(data) : '';
  const wxGlyph = wxCond ? weatherGlyph(null, wxCond) : '';
  const attrs = `class="widget ${editing ? 'is-editing' : ''} ${isErr ? 'is-cw-err' : ''}" data-widget-id="${esc(wid)}" data-custom-widget-id="${esc(w.id)}" draggable="${editing ? 'true' : 'false'}"`;

  if (w.kind === 'notes') {
    const noteText = (data?.notes ?? w.notes ?? '').trim();
    return `
      <div ${attrs} title="Düzenlemek için tıkla">
        ${hideBtn}
        <div class="widget-head">
          <span class="widget-head-title">${icon(meta.icon, 14)} <span>${esc(w.title)}</span></span>
          <span class="cw-head-meta">${icon('edit', 12)}</span>
        </div>
        <div class="cw-notes-preview">${noteText ? esc(noteText) : '<span style="opacity:.7">Not eklemek için tıkla…</span>'}</div>
      </div>`;
  }

  const headRight = loading && !data
    ? '<span class="cw-status-pill">Yükleniyor</span>'
    : (data?.status_text
        ? `<span class="cw-status-pill ${esc(tone)}">${wxGlyph ? `<span class="wx-glyph" aria-hidden="true">${wxGlyph}</span>` : ''}${esc(w.kind === 'weather' && wxCond ? wxCond : data.status_text)}</span>`
        : `<span class="dot ${isErr ? 'err' : (data?.ok ? 'ok' : '')}"></span>`);

  let bodyHTML = '';
  if (loading && !data) {
    bodyHTML = '<div class="widget-sub">Veri getiriliyor…</div>';
  } else if (isErr) {
    bodyHTML = `<div class="cw-err">${esc(data.error || 'Bağlantı kurulamadı')}</div>`;
  } else if (data) {
    const alerts = Array.isArray(data.alerts) ? data.alerts : [];
    const metrics = Array.isArray(data.metrics) ? data.metrics : [];
    if (alerts.length > 0) {
      bodyHTML += `
        <div class="cw-alert-box" role="alert">
          <span class="cw-alert-badge">Kesinti (${alerts.length})</span>
          <span class="cw-alert-list" title="${esc(alerts.join(', '))}">${esc(alerts.join(', '))}</span>
        </div>`;
    }
    if (w.kind === 'weather' && wxCond) {
      const metric = (label) => (metrics.find((m) => m.label === label)?.value || '—');
      bodyHTML += `<div class="cw-wx-card">
        <div class="cw-wx-main">
          <span class="cw-wx-big" aria-hidden="true">${wxGlyph || '🌤️'}</span>
          <div class="cw-wx-tempwrap">
            <span class="cw-wx-temp mono">${esc(metric('Sıcaklık'))}</span>
          </div>
        </div>
        <div class="cw-wx-meta">
          <span>Hissedilen <b class="mono">${esc(metric('Hissedilen'))}</b></span>
          <span>Rüzgar <b class="mono">${esc(metric('Rüzgar'))}</b></span>
        </div>
        <div class="cw-wx-place">${esc(metric('Konum'))}${wxCond ? ` · ${esc(wxCond)}` : ''}</div>
      </div>`;
    } else if (metrics.length > 0) {
      bodyHTML += `<div class="cw-metrics">${metrics.slice(0, 4).map((m) => `
        <div class="cw-metric">
          <span class="cw-metric-lbl">${esc(m.label)}</span>
          <span class="cw-metric-val mono ${esc(m.tone || '')}">${esc(m.value)}</span>
        </div>`).join('')}</div>`;
    } else if (!alerts.length) {
      bodyHTML = '<div class="widget-sub">Veri bekleniyor…</div>';
    }
  } else {
    bodyHTML = '<div class="widget-sub">Veri bekleniyor…</div>';
  }

  return `
    <div ${attrs}>
      ${hideBtn}
      <div class="widget-head">
        <span class="widget-head-title">${icon(meta.icon, 14)} <span>${esc(w.title)}</span></span>
        <span class="cw-head-meta">${headRight}</span>
      </div>
      ${bodyHTML}
    </div>`;
}

function renderWidgetCard(id, h, disks, rootDisk, running) {
  if (id.startsWith('cw:')) {
    const cid = id.slice(3);
    const cw = (state.widgets || []).find((x) => x.id === cid);
    if (!cw) return '';
    return renderCustomWidgetCard(cw);
  }
  const editing = state.desktopEdit;
  const hideBtn = editing
    ? `<button class="widget-hide-btn" data-hide-widget="${id}" title="Bu Widget’ı Gizle" aria-label="Bu widget'ı gizle">${icon('close', 13)}</button>`
    : '';
  const attrs = `class="widget ${editing ? 'is-editing' : ''}" data-widget-id="${id}" data-open-win="${WIDGET_DETAIL_WIN[id]}" draggable="${editing ? 'true' : 'false'}"`;
  // Ölçüm gelmeden 0 gösterme: ilk yüklemede veya /api/system hatasında
  // kart "Ölçülüyor…" der, sonraki 5 sn'lik turda gerçek değerle dolar.
  if (!(Number(h.measured_at) > 0)) {
    const labels = { cpu: t('cpu'), memory: t('memory'), storage: t('storage'), network: t('network') };
    return `
      <div ${attrs}>
        ${hideBtn}
        <div class="widget-head"><span>${esc(labels[id] || id)}</span><span class="mono">—</span></div>
        <div class="widget-body" style="align-items:center;justify-content:center">
          <span class="widget-sub">Ölçülüyor…</span>
        </div>
      </div>`;
  }
  if (id === 'cpu') {
    return `
      <div ${attrs}>
        ${hideBtn}
        <div class="widget-head"><span>${esc(t('cpu'))}</span><span class="mono">${h.temp_c ? `${h.temp_c.toFixed(0)}°C` : `${h.cpu_cores || 0}c`}</span></div>
        <div class="widget-body">
          ${svgRing(h.cpu_pct, `${(h.cpu_pct || 0).toFixed(0)}%`)}
          <div class="widget-info">
            <div class="widget-big mono">${h.cpu_cores || 0} Çekirdek</div>
            <div class="widget-sub mono">Yük ${(h.load1 || 0).toFixed(2)}</div>
          </div>
        </div>
        ${svgSparkline((h.history || []).map((p) => p.cpu_pct), 100)}
      </div>`;
  }
  if (id === 'memory') {
    return `
      <div ${attrs}>
        ${hideBtn}
        <div class="widget-head"><span>${esc(t('memory'))}</span><span class="mono">${(h.mem_pct || 0).toFixed(0)}%</span></div>
        <div class="widget-body">
          ${svgRing(h.mem_pct, `${(h.mem_pct || 0).toFixed(0)}%`)}
          <div class="widget-info">
            <div class="widget-big mono">${esc(fmtBytes(h.mem_used))}</div>
            <div class="widget-sub mono">/ ${esc(fmtBytes(h.mem_total))}</div>
          </div>
        </div>
        ${svgSparkline((h.history || []).map((p) => p.mem_pct), 100)}
      </div>`;
  }
  if (id === 'storage') {
    return `
      <div ${attrs}>
        ${hideBtn}
        <div class="widget-head"><span>${esc(t('storage'))}</span><span class="mono">${rootDisk ? `${rootDisk.used_pct.toFixed(0)}%` : '—'}</span></div>
        <div style="display:flex;flex-direction:column;gap:8px;flex:1;justify-content:center">
          ${disks.slice(0, 2).map((d) => `
            <div>
              <div style="display:flex;justify-content:space-between;font-size:12px;margin-bottom:4px">
                <span class="mono" style="font-weight:600">${esc(d.mount)}</span>
                <span class="mono" style="color:var(--fg-2)">${esc(fmtBytes(d.free))} boş</span>
              </div>
              <div class="meter"><div class="meter-fill ${meterCls(d.used_pct)}" style="width:${Math.min(100, d.used_pct)}%"></div></div>
            </div>
          `).join('') || '<div class="widget-sub">Disk okunamadı</div>'}
        </div>
      </div>`;
  }
  return `
    <div ${attrs}>
      ${hideBtn}
      <div class="widget-head"><span>${esc(t('network'))}</span><span class="dot ${state.engine?.available ? 'ok' : 'err'}"></span></div>
      <div style="display:flex;flex-direction:column;gap:4px;flex:1;justify-content:center">
        <div class="widget-big mono">${running.length} / ${state.containers.length} <span style="font-size:12px;font-weight:500;color:var(--fg-2)">aktif</span></div>
        <div class="widget-sub mono">↓ ${esc(fmtRate(h.network?.rx_per_sec))} · ↑ ${esc(fmtRate(h.network?.tx_per_sec))}</div>
      </div>
      ${svgSparkline((h.history || []).map((p) => (p.rx_rate || 0) + (p.tx_rate || 0)), 0)}
    </div>`;
}

function heroOsShort(os) {
  return String(os || 'Linux').replace(/\s*GNU\/Linux\s*/i, ' ').replace(/\s+/g, ' ').trim();
}

function renderDesktop() {
  const admin = state.isAdmin;
  const h = state.system || {};
  const disks = h.disks || [];
  const rootDisk = disks[0] || null;
  const clk = clockStrings();
  const running = state.containers.filter((c) => c.state === 'running');
  const stopped = state.containers.filter((c) => c.state !== 'running');
  let f = state.desktopFilter;

  const hiddenSet = new Set(state.prefs.hidden_widgets || []);
  const allVisibleWidgets = orderedWidgetIds().filter((id) => (admin || id.startsWith('cw:')) && !hiddenSet.has(id));
  const totalCustomWidgets = allVisibleWidgets.filter((id) => id.startsWith('cw:')).length;
  const maxCollapsedCustom = 4;
  let customSeen = 0;
  const visibleWidgets = [];
  for (const id of allVisibleWidgets) {
    if (id.startsWith('cw:')) {
      if (!state.widgetsExpanded && customSeen >= maxCollapsedCustom) continue;
      customSeen++;
    }
    visibleWidgets.push(id);
  }
  const collapsedExtra = (!state.widgetsExpanded && totalCustomWidgets > maxCollapsedCustom) ? totalCustomWidgets - maxCollapsedCustom : 0;
  const canCollapseCustom = state.widgetsExpanded && totalCustomWidgets > maxCollapsedCustom;
  const hiddenCount = hiddenSet.size;

  const allAppItems = allDesktopAppItems();
  const hiddenKeys = new Set(normalizeIdList(state.prefs.hidden_apps));
  const hiddenAppItems = allAppItems.filter((it) => hiddenKeys.has(it.key));
  const visibleAppItems = allAppItems.filter((it) => !hiddenKeys.has(it.key));
  const favoriteKeys = new Set(normalizeIdList(state.prefs.favorite_apps));
  const favoriteItems = visibleAppItems.filter((it) => favoriteKeys.has(it.key));
  const dockerCount = visibleAppItems.filter((it) => it.kind === 'docker').length;
  const systemCount = visibleAppItems.filter((it) => it.kind === 'system').length;
  const bookmarkCount = visibleAppItems.filter((it) => it.kind === 'bookmarks').length;
  const linkCount = visibleAppItems.filter((it) => it.kind === 'npm').length;
  const dockerGroupCounts = new Map();
  for (const it of visibleAppItems) {
    if (it.kind !== 'docker') continue;
    const gid = appGroupMeta(it).id;
    dockerGroupCounts.set(gid, (dockerGroupCounts.get(gid) || 0) + 1);
  }
  const appNav = [{ id: 'all', label: 'Tümü', icon: 'grid', count: visibleAppItems.length }];
  if (systemCount > 0) appNav.push({ id: 'system', label: 'Sistem', icon: 'monitor', count: systemCount });
  if (dockerCount > 0) {
    appNav.push({ id: 'docker', label: 'Docker', icon: 'box', count: dockerCount, isGroup: true });
    for (const cat of [...DOCKER_APP_CATEGORIES, { id: 'other', label: 'Diğer', order: 5 }]) {
      const catId = `docker-${cat.id}`;
      const n = dockerGroupCounts.get(catId) || 0;
      if (n > 0) appNav.push({ id: catId, label: cat.label, count: n, level: 1, groupLabel: 'Docker' });
    }
  }
  if (linkCount > 0) appNav.push({ id: 'links', label: 'Bağlantılar', icon: 'external', count: linkCount });
  if (bookmarkCount > 0) appNav.push({ id: 'bookmarks', label: 'Kısayollar', icon: 'bookmark', count: bookmarkCount });
  if (!appNav.some((e) => e.id === f)) f = 'all';
  const activeNav = appNav.find((e) => e.id === f) || appNav[0];
  const rawAppQuery = String(state.appQuery || '');
  const appQuery = rawAppQuery.trim();
  const queryNorm = appQuery.toLocaleLowerCase('tr');
  const searchResults = queryNorm ? sortAppItems(visibleAppItems.filter((it) => appSearchText(it).includes(queryNorm))) : [];
  const sortedFavorites = sortAppItems(favoriteItems);
  const selectedItems = queryNorm ? searchResults : sortAppItems(visibleAppItems.filter((it) => appInCategory(it, f)));
  const showFavGroup = !queryNorm && f === 'all' && sortedFavorites.length > 0;
  const favoriteShown = showFavGroup ? sortedFavorites : [];
  const restShown = showFavGroup ? selectedItems.filter((it) => !favoriteKeys.has(it.key)) : selectedItems;
  const paneTitle = queryNorm ? 'Arama sonuçları' : activeNav.label;
  const paneMeta = queryNorm ? `${selectedItems.length} sonuç` : `${selectedItems.length} uygulama`;
  const activeCatLabel = activeNav.level ? `${activeNav.groupLabel} · ${activeNav.label} (${activeNav.count})` : `${activeNav.label} (${activeNav.count})`;
  const appNavHTML = appNav.map((e) => `
    <button type="button" class="apps-nav-item${e.level ? ' is-sub' : ''}${e.isGroup ? ' is-group' : ''}${!queryNorm && f === e.id ? ' is-active' : ''}" data-dfilter="${esc(e.id)}" ${!queryNorm && f === e.id ? 'aria-current="true"' : ''}>
      ${e.icon ? icon(e.icon, 16) : ''}
      <span class="apps-nav-label">${esc(e.label)}</span>
      <span class="apps-nav-count">${e.count}</span>
    </button>`).join('');

  return `
    <section class="hero-search-wrap">
      <div class="hero-greeting">
        <div class="hero-clock-row">
          <div id="live-clock-hero" class="hero-clock">${esc(clk.time)}</div>
          <div class="hero-date" id="live-clock-hero-date">${esc(clk.fullDate)}</div>
        </div>
        <div class="hero-host-row">
          <span class="hero-chip hero-chip-host"><span class="hero-status-dot" aria-hidden="true"></span><span class="hero-host" id="hero-host-line">${esc(h.hostname || 'Alcove')}</span></span>
          <span class="hero-chip"><span class="hero-os" id="hero-os-line" title="${esc(h.os || 'Linux')}">${esc(heroOsShort(h.os))}</span></span>
          <span class="hero-chip"><span class="hero-uptime" id="hero-uptime-line">${esc(fmtUptime(h.uptime_sec))}</span></span>
        </div>
      </div>
      <button class="hc-cmd-search" id="btn-cmd">
        <span class="hc-cmd-search-left">${icon('search', 18)} <span>${esc(t('searchDesktop'))}</span></span>
        <span class="kbd">⌘K</span>
      </button>
    </section>

    ${state.desktopEdit ? `
      <div class="edit-mode-bar" role="region" aria-label="Masaüstü düzenleme modu">
        <div class="edit-mode-info">
          ${icon('sliders', 15)}
          <span><strong class="edit-mode-label">Düzenleme Modu</strong><span class="edit-mode-desc"> — Widget'ları ve uygulama simgelerini sürükleyip bırakarak konumlandır</span></span>
        </div>
        <div class="edit-mode-actions">
          <div class="pills" role="group" aria-label="Uygulama Simge Boyutu" title="Uygulama Simge Boyutu">
            ${[['sm', 'S'], ['md', 'M'], ['lg', 'L']].map(([sz, lbl]) => `<button class="pill ${(state.prefs.desktop_icon_size || 'md') === sz ? 'active' : ''}" data-set-desktop-iconsize="${sz}" aria-label="${lbl === 'S' ? 'Küçük' : lbl === 'M' ? 'Orta' : 'Büyük'} simge boyutu" style="min-height:28px;padding:0 10px">${lbl}</button>`).join('')}
          </div>
          <button class="btn btn-sm" id="btn-edit-add-widget" title="Widget Ekle" aria-label="Widget Ekle">${icon('plus', 14)}<span class="edit-lbl-full">Widget Ekle</span><span class="edit-lbl-short">Widget</span></button>
          <button class="btn btn-sm${state.dockEditOpen ? ' btn-primary' : ''}" id="btn-edit-dock" title="Dock Düzeni" aria-label="Dock Düzeni" aria-expanded="${state.dockEditOpen ? 'true' : 'false'}">${icon('columns', 14)}<span class="edit-lbl-full">Dock Düzeni</span><span class="edit-lbl-short">Dock</span></button>
          ${hiddenCount > 0 || !state.prefs.show_widgets ? `<button class="btn btn-sm" id="btn-edit-show-hidden" title="Gizli widget’ları göster" aria-label="Gizli widget’ları göster">${icon('eye', 14)}<span class="edit-lbl-full">Gizli Widget’ları Göster (${!state.prefs.show_widgets ? orderedWidgetIds().length : hiddenCount})</span><span class="edit-lbl-short">Gizli (${!state.prefs.show_widgets ? orderedWidgetIds().length : hiddenCount})</span></button>` : ''}
          <button class="btn btn-sm" id="btn-edit-reset" title="Sırayı Sıfırla" aria-label="Sırayı Sıfırla">${icon('refresh', 14)}<span class="edit-lbl-full">Sırayı Sıfırla</span><span class="edit-lbl-short">Sıfırla</span></button>
        </div>
        <button class="btn btn-primary btn-sm edit-mode-done" id="btn-edit-done" title="Düzenlemeyi bitir (Esc)" aria-label="Düzenlemeyi bitir (Esc)">${icon('check', 14)}<span class="edit-lbl-full">Bitti (Esc)</span><span class="edit-lbl-short">Bitti</span></button>
      </div>
    ` : ''}

    ${state.desktopEdit && state.dockEditOpen ? renderDockEditor() : ''}

    ${state.prefs.show_widgets && visibleWidgets.length > 0 ? `<section class="widget-grid" id="desktop-widget-grid" aria-label="Sistem göstergeleri">
      ${visibleWidgets.map((id) => renderWidgetCard(id, h, disks, rootDisk, running)).join('')}
      ${(collapsedExtra > 0 || canCollapseCustom) ? `<div class="widget-more-wrap">
        <span class="widget-more-rule" aria-hidden="true"></span>
        <button type="button" class="widget-more-btn${state.widgetsExpanded ? ' is-expanded' : ''}" id="btn-widgets-expand" aria-expanded="${state.widgetsExpanded ? 'true' : 'false'}" aria-controls="desktop-widget-grid" title="${state.widgetsExpanded ? 'Widget’ları daralt' : 'Gizli widget’ları göster'}">
          <span class="widget-more-title">${state.widgetsExpanded ? 'Widget’ları daralt' : `${collapsedExtra} gizli widget daha göster`}</span>
          <span class="widget-more-chev" aria-hidden="true">${icon('chevronDown', 15)}</span>
        </button>
        <span class="widget-more-rule" aria-hidden="true"></span>
      </div>` : ''}
    </section>` : ((state.desktopEdit || !state.prefs.show_widgets || hiddenCount > 0) ? `
      <div class="widget-restore-bar">
        <span>${!state.prefs.show_widgets ? 'Tüm widget şeridi gizli.' : 'Tüm widget’lar gizli.'}</span>
        <button class="btn btn-sm" id="btn-restore-widgets">${icon('eye', 14)} Gizli widget’ları geri getir</button>
      </div>
    ` : '')}

    <section class="launchpad-section apps-library${queryNorm ? ' is-searching' : ''}" aria-label="${esc(t('appsTitle'))}">
      <header class="apps-header">
        <h2 class="apps-title">${esc(t('appsTitle'))}</h2>
        <div class="apps-header-actions">
          ${hiddenAppItems.length > 0 ? `<button type="button" class="btn btn-sm apps-hidden-btn${state.hiddenAppsOpen ? ' is-active' : ''}" id="btn-hidden-apps" title="Gizli uygulamalar (${hiddenAppItems.length})" aria-label="Gizli uygulamalar (${hiddenAppItems.length})" aria-expanded="${state.hiddenAppsOpen}" aria-controls="hidden-apps-panel">${icon('eye', 15)} <span class="apps-hidden-label">Gizli</span><span class="apps-hidden-count">${hiddenAppItems.length}</span></button>` : ''}
          ${admin ? `<button type="button" class="btn btn-sm apps-add-btn launchpad-add-bm" id="btn-add-bm" title="${esc(t('addShortcut'))}" aria-label="${esc(t('addShortcut'))}">${icon('plus', 15)} <span>${esc(t('addShortcut'))}</span></button>` : ''}
        </div>
      </header>
      ${hiddenAppItems.length > 0 && state.hiddenAppsOpen ? `
        <section class="hidden-apps-panel" id="hidden-apps-panel" aria-label="Gizli uygulamalar">
          <div class="hidden-apps-panel-head">
            <div class="hidden-apps-panel-title">${icon('eye', 15)} <strong>Gizli uygulamalar</strong><span class="hidden-apps-count">${hiddenAppItems.length} uygulama</span></div>
            <div class="hidden-apps-panel-actions">
              <button type="button" class="btn btn-sm" id="btn-show-all-apps" title="Tüm gizli uygulamaları göster">Tümünü Göster</button>
              <button type="button" class="btn btn-ghost btn-icon btn-sm" id="btn-close-hidden-apps" aria-label="Gizli uygulamalar panelini kapat" title="Kapat">${icon('close', 14)}</button>
            </div>
          </div>
          <div class="icon-grid apps-grid hidden-apps-grid">${sortAppItems(hiddenAppItems).map((it) => renderAppTile(it)).join('')}</div>
        </section>
      ` : ''}
      <div class="apps-controls">
        <div class="apps-search">
          ${icon('search', 16)}
          <input id="apps-search" type="search" value="${esc(rawAppQuery)}" placeholder="Uygulama veya servis ara…" autocomplete="off" spellcheck="false" aria-label="Uygulama ara" />
          ${rawAppQuery ? `<button type="button" class="apps-search-clear" data-apps-search-clear aria-label="Aramayı temizle">${icon('close', 13)}</button>` : ''}
        </div>
        <div class="apps-sort-wrap">
          <span class="apps-sort-label" aria-hidden="true">Sırala</span>
          <div class="apps-sort-seg" role="group" aria-label="Sıralama">
            <button type="button" class="apps-sort-opt${state.appAlphaSort ? '' : ' is-active'}" data-apps-sort="custom" aria-pressed="${!state.appAlphaSort}">Özel</button>
            <button type="button" class="apps-sort-opt${state.appAlphaSort ? ' is-active' : ''}" data-apps-sort="alpha" aria-pressed="${state.appAlphaSort}">A→Z</button>
          </div>
        </div>
      </div>
      <div class="apps-layout">
        <nav class="apps-nav" aria-label="Uygulama kategorileri">
          ${appNavHTML}
        </nav>
        <div class="apps-pane">
          <button type="button" class="apps-cat-mobile" id="apps-cat-trigger" aria-haspopup="dialog" aria-controls="apps-cat-dialog" aria-expanded="false">
            <span class="apps-cat-icon" aria-hidden="true">${icon('list', 16)}</span>
            <span class="apps-cat-label">${esc(activeCatLabel)}</span>
            <span class="apps-cat-chevron" aria-hidden="true">${icon('chevronDown', 16)}</span>
          </button>
          <dialog class="apps-cat-dialog" id="apps-cat-dialog" aria-labelledby="apps-cat-dialog-title">
            <div class="apps-sheet-grab" aria-hidden="true"></div>
            <div class="apps-sheet-head">
              <h3 class="apps-sheet-title" id="apps-cat-dialog-title">Kategoriler</h3>
              <button type="button" class="apps-sheet-close" data-apps-cat-close aria-label="Kategori menüsünü kapat">${icon('close', 16)}</button>
            </div>
            <div class="apps-sheet-list">
              ${appNav.map((e) => {
                const isActive = !queryNorm && f === e.id;
                return `<button type="button" class="apps-sheet-item${e.level ? ' is-sub' : ''}${e.isGroup ? ' is-group' : ''}${isActive ? ' is-active' : ''}" data-dfilter="${esc(e.id)}"${isActive ? ' aria-current="true"' : ''}>
                  <span class="apps-sheet-item-label">${e.icon ? icon(e.icon, 17) : ''}<span>${esc(e.label)}</span></span>
                  <span class="apps-sheet-trail"><span class="apps-sheet-count">${e.count}</span><span class="apps-sheet-check" aria-hidden="true">${isActive ? icon('check', 16) : ''}</span></span>
                </button>`;
              }).join('')}
            </div>
          </dialog>
          <div class="apps-pane-head">
            <h3 class="apps-pane-title">${esc(paneTitle)}</h3>
            <span class="apps-pane-meta">${esc(paneMeta)}</span>
          </div>
          ${selectedItems.length > 0
            ? (favoriteShown.length > 0
                ? `<div class="apps-group apps-fav-group">
                    <div class="apps-group-head">
                      <h4 class="apps-group-title">${icon('star', 12)} Favoriler</h4>
                      <span class="apps-group-count">${favoriteShown.length}</span>
                    </div>
                    <div class="icon-grid apps-grid">${favoriteShown.map((it) => renderAppTile(it)).join('')}</div>
                  </div>
                  ${restShown.length > 0 ? `<div class="apps-group apps-group-rest">
                    <div class="apps-group-rule" aria-hidden="true"></div>
                    <div class="icon-grid apps-grid">${restShown.map((it) => renderAppTile(it)).join('')}</div>
                  </div>` : ''}`
                : `<div class="icon-grid apps-grid">${selectedItems.map((it) => renderAppTile(it)).join('')}</div>`)
            : queryNorm
              ? `<div class="launchpad-empty apps-empty"><p>“${esc(appQuery)}” için uygulama bulunamadı.</p><button type="button" class="btn btn-sm" data-apps-search-clear>Aramayı temizle</button></div>`
              : `<div class="launchpad-empty apps-empty">${f === 'all' ? 'Henüz görünür uygulama yok.' : 'Bu kategoride uygulama yok.'}</div>`}
        </div>
      </div>
    </section>

    ${admin && stopped.length > 0 ? `
      <section class="stopped-strip">
        <span class="cell-sub" style="font-weight:600">Durdurulmuş Servisler (${stopped.length}):</span>
        ${stopped.map((c) => `
          <button class="btn btn-sm" data-cact="start" data-cid="${esc(c.id)}" title="Tek tıkla başlat">
            ${icon('play', 12)} <span>${esc(c.name)}</span>
          </button>
        `).join('')}
      </section>
    ` : ''}
  `;
}

function osTile(winId, ic, tone, label) {
  const editing = state.desktopEdit;
  const ov = (state.prefs.app_overrides || {})[`os:${winId}`] || {};
  const useIc = ov.icon || ic;
  const useTone = ov.tone || tone;
  const useLabel = ov.name || label;
  const key = `os:${winId}`;
  return `
    <div class="app-tile ${editing ? 'is-editing' : ''}" data-app-key="${esc(key)}" data-ov-label="${esc(label)}" data-ov-ic="${esc(ic)}" data-ov-tone="${esc(tone)}" draggable="${editing ? 'true' : 'false'}">
      <button type="button" class="tile-main" data-open-win="${winId}">
        <div class="tile-squircle ${useTone}">${icon(useIc, 30)}</div>
        <span class="tile-label" title="${esc(useLabel)}">${esc(useLabel)}</span>
      </button>
      ${favoriteToggleHTML(key, useLabel)}
    </div>
  `;
}

function renderContainerTile(c) {
  const ov = (state.prefs.app_overrides || {})[`docker:${c.name}`] || {};
  const baseMeta = guessContainerMeta(c.name, c.image);
  const customIcon = !!(ov.icon && ov.icon !== baseMeta.icon);
  const meta = { ...baseMeta, icon: customIcon ? ov.icon : baseMeta.icon, tone: ov.tone || baseMeta.tone };
  const label = ov.name || c.name;
  const href = ov.url || c.proxy_url || appURL(c.web_port, c);
  const hasIssue = c.health === 'unhealthy';
  const logoURL = (!customIcon && baseMeta.logo) ? `https://cdn.jsdelivr.net/gh/selfhst/icons/svg/${baseMeta.logo}.svg` : '';
  const logoLoaded = !!(logoURL && loadedIconURLs.has(logoURL));
  const logoFailed = !!(logoURL && failedIconURLs.has(logoURL));
  const editing = state.desktopEdit;
  const admin = state.isAdmin;
  return `
    <div class="app-tile ${editing ? 'is-editing' : ''}" data-app-key="docker:${esc(c.name)}"${admin ? ` data-ctx-cid="${esc(c.id)}" data-ctx-cname="${esc(c.name)}" data-ctx-port="${c.web_port}"` : ''} draggable="${editing ? 'true' : 'false'}">
      <a href="${esc(href)}" target="_blank" rel="noopener noreferrer" draggable="false" style="text-decoration:none;display:flex;flex-direction:column;align-items:center;gap:8px">
        <div class="tile-squircle ${meta.tone}${hasIssue ? ' has-issue' : ''}">
          <span class="tile-fallback-ic${logoLoaded ? ' is-hidden no-fade' : ''}">${icon(meta.icon, 30)}</span>
          ${logoURL && !logoFailed
            ? `<img class="tile-logo ${logoLoaded ? 'is-loaded no-fade' : 'is-loading'}" data-fallback-img="1" src="${esc(logoURL)}" alt="" draggable="false" />`
            : ''
          }
          ${hasIssue ? `<span class="tile-dot err" title="${esc(c.status || 'Sağlık sorunu')}" aria-label="Sağlık sorunu"></span>` : ''}
        </div>
        <span class="tile-label" title="${esc(label)}">${esc(label)}</span>
        ${ov.url || c.proxy_url || !c.web_port ? '' : `<span class="tile-port">:${c.web_port}</span>`}
      </a>
      ${favoriteToggleHTML(`docker:${c.name}`, label)}
      ${admin ? `<div class="tile-actions">
        <button class="mini-act" title="${esc(t('logs'))}" data-clogs="${esc(c.id)}" data-cname="${esc(c.name)}">${icon('terminal', 12)}</button>
        <button class="mini-act" title="${esc(t('restart'))}" data-cact="restart" data-cid="${esc(c.id)}">${icon('refresh', 12)}</button>
        <button class="mini-act" title="${esc(t('inspect'))}" data-cinspect="${esc(c.id)}" data-cname="${esc(c.name)}">${icon('info', 12)}</button>
      </div>` : ''}
    </div>
  `;
}

function renderBookmarkTile(b) {
  const editing = state.desktopEdit;
  return `
    <div class="app-tile ${editing ? 'is-editing' : ''}" data-app-key="bm:${esc(b.id)}" data-ctx-bm="${esc(b.id)}" draggable="${editing ? 'true' : 'false'}">
      <a href="${esc(b.url)}" target="_blank" rel="noopener noreferrer" draggable="false" style="text-decoration:none;display:flex;flex-direction:column;align-items:center;gap:8px">
        <div class="tile-squircle ${esc(b.tone || 'sky')}">${icon(b.icon || 'globe', 30)}</div>
        <span class="tile-label" title="${esc(b.name)}">${esc(b.name)}</span>
      </a>
      ${favoriteToggleHTML(`bm:${b.id}`, b.name)}
      <div class="tile-actions">
        <button class="mini-act" title="${esc(t('edit'))}" data-edit-bm="${esc(b.id)}">${icon('edit', 12)}</button>
        <button class="mini-act" title="${esc(t('remove'))}" data-del-bm="${esc(b.id)}">${icon('trash', 12)}</button>
      </div>
    </div>
  `;
}

// ---- Floating Frosted Glass OS Window & Split View ----
function getWindowMeta(winId) {
  return {
    store:    { ic: 'store',    title: t('dockStore'),    body: () => renderStoreWindow() },
    files:    { ic: 'folder',   title: t('dockFiles'),    body: () => renderFilesWindow() },
    terminal: { ic: 'terminal', title: t('dockTerminal'), body: () => renderTerminalWindow() },
    vnc:      { ic: 'monitor',  title: t('dockVnc'),      body: () => renderVncWindow() },
    docker:   { ic: 'box',      title: t('dockDocker'),   body: () => renderDockerWindow() },
    system:   { ic: 'activity', title: t('dockSystem'),   body: () => renderSystemWindow() },
    security: { ic: 'shield',   title: t('dockSecurity'), body: () => renderSecurityWindow() },
    updatecenter: { ic: 'download', title: 'Güncelleme Merkezi', body: () => renderUpdateCenterWindow() },
    settings: { ic: 'settings', title: t('dockSettings'), body: () => renderSettingsWindow() },
  }[winId] || null;
}

function clampWinPos(x, y, w, h) {
  const minX = 8;
  const maxX = Math.max(minX, window.innerWidth - w - 8);
  const minY = 48;
  const fitMaxY = window.innerHeight - h - 8;
  const fallbackMaxY = Math.max(minY, window.innerHeight - 64);
  const maxY = fitMaxY >= minY ? fitMaxY : fallbackMaxY;
  return {
    x: Math.round(Math.max(minX, Math.min(maxX, x))),
    y: Math.round(Math.max(minY, Math.min(maxY, y))),
  };
}

function renderWindowPane(winId, role = 'primary') {
  if (!windowAllowed(winId)) return '';
  const meta = getWindowMeta(winId);
  if (!meta) return '';
  const isPrimary = role === 'primary';
  const inSplit = isSplitMode();
  const isMax = !inSplit && state.winMax;
  const hasPos = !inSplit && !state.winMax && !!state.winPos;
  const posStyle = hasPos
    ? (() => {
        const w = Math.min(1200, Math.max(320, window.innerWidth - 48));
        const h = Math.min(820, Math.max(260, window.innerHeight - 140));
        const c = clampWinPos(state.winPos.x, state.winPos.y, w, h);
        return ` style="left:${c.x}px;top:${c.y}px"`;
      })()
    : '';
  const closeHint = winId === 'terminal' || (winId === 'vnc' && isRawVNCEntry(state.vncActive)) ? 'Kapat (Shift+Esc)' : 'Kapat (Esc)';
  const cls = [
    'os-window',
    isPrimary ? 'os-window-primary' : 'os-window-secondary',
    isMax ? 'maximized' : '',
    inSplit ? 'is-split' : '',
    hasPos ? 'is-positioned' : '',
  ].filter(Boolean).join(' ');

  return `
    <section class="${cls}" data-win-pane="${esc(winId)}" data-win-role="${role}" role="dialog" aria-label="${esc(meta.title)}"${posStyle}>
      <div class="win-bar" data-win-bar="${esc(winId)}" data-win-role="${role}">
        <div class="win-title">${icon(meta.ic, inSplit ? 18 : 20)} <span>${esc(meta.title)}</span></div>
        <div class="win-controls">
          <button class="btn btn-ghost btn-icon win-split-btn ${inSplit ? 'active' : ''}" data-win-act="split" data-win-id="${esc(winId)}" title="${inSplit ? 'Tek Pencereye Dön' : 'Yan Yana Böl'}" aria-label="${inSplit ? 'Tek Pencereye Dön' : 'Yan Yana Böl'}">${icon('columns', 16)}</button>
          <button class="btn btn-ghost btn-icon" ${isPrimary ? 'id="btn-win-min"' : ''} data-win-act="min" data-win-id="${esc(winId)}" title="Simge Durumuna Küçült" aria-label="Simge Durumuna Küçült">${icon('minus', 16)}</button>
          <button class="btn btn-ghost btn-icon" ${isPrimary ? 'id="btn-win-max"' : ''} data-win-act="max" data-win-id="${esc(winId)}" title="${inSplit ? 'Tam Ekrana Çıkar' : 'Büyüt / Küçült'}" aria-label="Büyüt / Küçült">${icon(isMax ? 'minimize' : 'maximize', 16)}</button>
          <button class="btn btn-ghost btn-icon" ${isPrimary ? 'id="btn-win-close"' : ''} data-win-act="close" data-win-id="${esc(winId)}" title="${closeHint}" aria-label="Kapat">${icon('close', 18)}</button>
        </div>
      </div>
      <div class="win-body" data-win-body="${esc(winId)}">${meta.body()}</div>
    </section>
  `;
}

function renderSplitPicker() {
  const choices = SPLIT_APPS.filter((a) => a.id !== state.win && windowAllowed(a.id));
  return `
    <aside class="split-picker" aria-label="İkinci pencere seçici">
      <div class="split-picker-inner">
        <div class="split-picker-head">
          <h3>Yanına Bir Uygulama Seç</h3>
          <p>Hızlı açmak için aşağıdan seçebilir veya Dock’tan bir uygulama simgesine tıklayabilirsin.</p>
        </div>
        <div class="split-picker-grid">
          ${choices.map((a) => `
            <button type="button" class="split-pick-btn" data-split-pick="${esc(a.id)}">
              <span class="split-pick-ic ${esc(a.tone)}">${icon(a.ic, 20)}</span>
              <span class="split-pick-lbl">${esc(t(a.labelKey))}</span>
            </button>
          `).join('')}
        </div>
        <button type="button" class="btn btn-sm" id="btn-split-exit">${icon('maximize', 14)} Tek Pencereye Dön</button>
      </div>
    </aside>
  `;
}

function renderOSWindow() {
  if (!state.win || !windowAllowed(state.win) || !getWindowMeta(state.win)) return '';
  const inSplit = isSplitMode();
  const splitActive = isSplitDesktop();
  const withRail = !!((state.winMax || splitActive) && !state.prefs.dock_autohide);
  const compactRail = !!(withRail && state.prefs.dock_compact);
  const wrapCls = [
    'os-window-wrap',
    !inSplit && state.winMax ? 'maximized' : '',
    inSplit ? `split-view snap-${state.winSnap}` : '',
    withRail ? 'with-rail' : '',
    compactRail ? 'compact-rail' : '',
  ].filter(Boolean).join(' ');
  const secondPane = inSplit
    ? (state.splitWin && state.splitWin !== state.win && windowAllowed(state.splitWin) ? renderWindowPane(state.splitWin, 'secondary') : renderSplitPicker())
    : '';
  const splitRatio = Math.min(0.75, Math.max(0.25, Number(state.splitRatio) || 0.5));
  const splitStyle = inSplit ? ` style="--split-left:${splitRatio}fr;--split-right:${1 - splitRatio}fr"` : '';
  const splitResizer = inSplit
    ? `<button type="button" class="split-resizer" id="split-resizer" role="separator" aria-orientation="vertical" aria-label="Pencere ayırıcı; sol pencere genişliği" aria-valuemin="25" aria-valuemax="75" aria-valuenow="${Math.round(splitRatio * 100)}" title="Sürükleyerek genişliği değiştir · çift tıkla eşitle"><span class="split-resizer-grip" aria-hidden="true"></span></button>`
    : '';
  return `
    <div class="${wrapCls}" id="win-backdrop"${splitStyle}>
      ${renderWindowPane(state.win, 'primary')}
      ${splitResizer}
      ${secondPane}
    </div>
  `;
}

function openAppEditModal(key, defaults = {}) {
  const all = state.prefs.app_overrides || {};
  const existing = all[key] || {};
  const isOs = key.startsWith('os:');
  const name = existing.name || defaults.name || key;
  const url = existing.url || defaults.url || '';
  const ic = existing.icon || '';
  const tone = existing.tone || '';
  const icons = [['globe', 'Web / Router'], ['home', 'Akıllı Ev'], ['shield', 'Güvenlik / DNS'], ['cloud', 'Bulut / NAS'], ['play', 'Medya'], ['terminal', 'Sunucu'], ['folder', 'Dosyalar'], ['monitor', 'Masaüstü'], ['box', 'Konteyner'], ['activity', 'Sistem'], ['settings', 'Ayarlar'], ['link', 'Bağlantı']];
  const tones = [['sky', 'Sky'], ['emerald', 'Emerald'], ['violet', 'Violet'], ['amber', 'Amber'], ['rose', 'Rose']];
  const extraIcon = ic && !icons.some(([v]) => v === ic) ? `<option value="${esc(ic)}" selected>${esc(ic)} (özel)</option>` : '';
  const extraTone = tone && !tones.some(([v]) => v === tone) ? `<option value="${esc(tone)}" selected>${esc(tone)} (özel)</option>` : '';
  showModal(
    `${icon('edit', 17)} Uygulamayı Düzenle`,
    `
      <div class="field"><label for="app-ov-name">Ad</label><input class="input" id="app-ov-name" maxlength="40" value="${esc(name)}" /></div>
      ${isOs ? '' : `<div class="field"><label for="app-ov-url">URL (boş = otomatik port adresi)</label><input class="input mono" id="app-ov-url" placeholder="${esc(defaults.url || 'https://...')}" value="${esc(existing.url || '')}" /></div>`}
      <div class="form-grid-2">
        <div class="field"><label for="app-ov-icon">Simge</label><select class="select" id="app-ov-icon"><option value="" ${!ic ? 'selected' : ''}>Varsayılan (otomatik)</option>${icons.map(([v, l]) => `<option value="${v}" ${ic === v ? 'selected' : ''}>${l}</option>`).join('')}${extraIcon}</select></div>
        <div class="field"><label for="app-ov-tone">Renk Tonu</label><select class="select" id="app-ov-tone"><option value="" ${!tone ? 'selected' : ''}>Varsayılan</option>${tones.map(([v, l]) => `<option value="${v}" ${tone === v ? 'selected' : ''}>${l}</option>`).join('')}${extraTone}</select></div>
      </div>
      <div class="cell-sub">Bu ayar yalnız ana ekrandaki görünümü değiştirir; uygulamanın kendisine dokunmaz.</div>
    `,
    `<button class="btn" id="app-ov-cancel">İptal</button>${Object.keys(existing).length ? `<button class="btn" id="app-ov-reset">Varsayılana Dön</button>` : ''}<button class="btn btn-primary" id="app-ov-save">Kaydet</button>`
  );
  document.getElementById('app-ov-cancel')?.addEventListener('click', closeModal);
  document.getElementById('app-ov-save')?.addEventListener('click', () => {
    const next = { ...(state.prefs.app_overrides || {}) };
    const ov = {};
    const nextName = (document.getElementById('app-ov-name')?.value || '').trim();
    const nextUrl = isOs ? '' : (document.getElementById('app-ov-url')?.value || '').trim();
    const nextIcon = document.getElementById('app-ov-icon')?.value || '';
    const nextTone = document.getElementById('app-ov-tone')?.value || '';
    if (nextName) ov.name = nextName;
    if (!isOs && nextUrl) ov.url = nextUrl;
    if (nextIcon) ov.icon = nextIcon;
    if (nextTone) ov.tone = nextTone;
    if (Object.keys(ov).length) next[key] = ov; else delete next[key];
    closeModal();
    persistPrefs({ app_overrides: next });
    toast('Uygulama görünümü güncellendi');
  });
  document.getElementById('app-ov-reset')?.addEventListener('click', () => {
    const next = { ...(state.prefs.app_overrides || {}) };
    delete next[key];
    closeModal();
    persistPrefs({ app_overrides: next });
    toast('Varsayılan görünüme dönüldü');
  });
}

function openBookmarkModal(existing = null) {
  const isEdit = !!(existing && existing.id);
  const ic = existing?.icon || 'globe';
  const tone = existing?.tone || 'sky';
  showModal(
    `${icon('bookmark', 17)} ${esc(isEdit ? 'Kısayolu Düzenle' : t('addShortcut'))}`,
    `
      <div class="field"><label>Ad</label><input class="input" id="bm-name" placeholder="Router, Proxmox, NAS..." value="${esc(existing?.name || '')}" /></div>
      <div class="field"><label>URL</label><input class="input mono" id="bm-url" placeholder="http://192.168.1.1" value="${esc(existing?.url || '')}" /></div>
      <div class="form-grid-2">
        <div class="field"><label>Simge</label><select class="select" id="bm-icon">
          ${[['globe', 'Web / Router'], ['home', 'Akıllı Ev'], ['shield', 'Güvenlik / DNS'], ['cloud', 'Bulut / NAS'], ['play', 'Medya'], ['terminal', 'Sunucu']].map(([v, l]) => `<option value="${v}" ${ic === v ? 'selected' : ''}>${l}</option>`).join('')}
        </select></div>
        <div class="field"><label>Renk Tonu</label><select class="select" id="bm-tone">
          ${[['sky', 'Sky'], ['emerald', 'Emerald'], ['violet', 'Violet'], ['amber', 'Amber'], ['rose', 'Rose']].map(([v, l]) => `<option value="${v}" ${tone === v ? 'selected' : ''}>${l}</option>`).join('')}
        </select></div>
      </div>
    `,
    `<button class="btn" id="bm-cancel">İptal</button><button class="btn btn-primary" id="bm-save">${isEdit ? 'Güncelle' : 'Kaydet'}</button>`
  );
  document.getElementById('bm-cancel').addEventListener('click', closeModal);
  document.getElementById('bm-save').addEventListener('click', async () => {
    try {
      const body = { name: document.getElementById('bm-name').value.trim(), url: document.getElementById('bm-url').value.trim(), icon: document.getElementById('bm-icon').value, tone: document.getElementById('bm-tone').value };
      if (isEdit) body.id = existing.id;
      await api('/api/bookmarks', { method: 'POST', body });
      closeModal(); toast(isEdit ? 'Kısayol güncellendi' : 'Kısayol eklendi'); await loadCoreData(); render();
    } catch (err) { toast(err.message, 'err'); }
  });
}

function detectedWidgetPresets() {
  const out = [];
  const seen = new Set();
  for (const c of (state.containers || [])) {
    if (c.state && c.state !== 'running') continue;
    const image = (c.image || '').toLowerCase();
    const name = (c.name || '').toLowerCase();
    let kind = '';
    if (image.includes('uptime-kuma') || name.includes('uptime-kuma')) kind = 'uptime_kuma';
    else if (!image.includes('agent') && !name.includes('agent') && (image.includes('beszel') || name === 'beszel')) kind = 'beszel';
    else if (image.includes('adguard') || name.includes('adguard')) kind = 'adguard';
    else if (image.includes('jellyfin') || name.includes('jellyfin')) kind = 'jellyfin';
    else if (image.includes('qbittorrent') || name.includes('qbittorrent')) kind = 'qbittorrent';
    if (!kind || seen.has(kind)) continue;
    seen.add(kind);
    out.push({ kind, container: c.name, image: c.image || '' });
  }
  return out;
}

function openWidgetModal(existing = null) {
  const isEdit = !!(existing && existing.id);
  const personalOnly = !state.isAdmin;
  const personalKinds = ['weather', 'notes'];
  const modalKinds = personalOnly ? WIDGET_KINDS.filter((k) => personalKinds.includes(k.id)) : WIDGET_KINDS;
  const initialKind = existing?.kind || (personalOnly ? 'weather' : 'uptime_kuma');
  const presets = (isEdit || personalOnly) ? [] : detectedWidgetPresets();
  const containerKinds = ['uptime_kuma', 'beszel', 'adguard', 'jellyfin', 'qbittorrent'];
  const presetHTML = presets.map((p) => {
    const meta = widgetKindMeta(p.kind);
    return `<button type="button" class="cw-detect-card" data-cw-preset="${esc(p.kind)}" data-cw-container="${esc(p.container)}" data-cw-auto="${p.kind === 'uptime_kuma' ? '1' : '0'}">
      <span class="cw-detect-ic">${icon(meta.icon, 17)}</span>
      <span class="cw-detect-text"><strong>${esc(meta.label)}</strong><span class="mono">${esc(p.container)}</span></span>
      <span class="cw-detect-act">${p.kind === 'uptime_kuma' ? 'Ekle' : 'Seç'}</span>
    </button>`;
  }).join('');
  showModal(
    `${icon('grid', 17)} ${isEdit ? 'Widget’ı Düzenle' : 'Widget Ekle'}`,
    `
      ${!isEdit && !personalOnly ? `
        <div class="cw-detect-box">
          <div class="cw-detect-title">${icon('plus', 14)} Hızlı ekle</div>
          <div class="cw-detect-grid">
            ${presetHTML}
            <button type="button" class="cw-detect-card" data-cw-preset="weather" data-cw-container="" data-cw-auto="0">
              <span class="cw-detect-ic">${icon('cloud', 17)}</span>
              <span class="cw-detect-text"><strong>Hava Durumu</strong><span>Şehir seç</span></span>
              <span class="cw-detect-act">Seç</span>
            </button>
          </div>
          <div class="cw-modal-note">${icon('info', 12)} Konteynerli servisler iç Docker ağı adresiyle bağlanır; Authelia veya ters proxy girişi gerekmez. Diğerleri için API anahtarı istenebilir.</div>
        </div>` : ''}
      <div class="form-grid-2">
        <div class="field">
          <label for="cw-kind">Widget Türü</label>
          <select class="select" id="cw-kind">
            ${modalKinds.map((k) => `<option value="${k.id}" ${initialKind === k.id ? 'selected' : ''}>${esc(k.label)}</option>`).join('')}
          </select>
        </div>
        <div class="field">
          <label for="cw-title">Başlık</label>
          <input class="input" id="cw-title" maxlength="80" placeholder="Ev İzleme, AdGuard, Hava Durumu..." value="${esc(existing?.title || '')}" />
        </div>
      </div>
      <div class="cw-modal-note" id="cw-kind-desc"></div>
      <div class="field" id="cw-container-wrap" style="display:none">
        <label for="cw-container">Kaynak Konteyner (iç Docker ağı)</label>
        <input class="input mono" id="cw-container" readonly value="${esc(existing?.container || '')}" />
      </div>
      <div class="field" id="cw-city-wrap" style="display:none">
        <label for="cw-city">Şehir / İlçe</label>
        <div class="cw-city-box">
          <input class="input" id="cw-city" maxlength="80" autocomplete="off" role="combobox" aria-autocomplete="list" aria-controls="cw-city-suggest" placeholder="Şehir veya ilçe ara" value="${esc(existing?.city || '')}" />
          <div class="cw-suggest" id="cw-city-suggest" role="listbox" hidden></div>
        </div>
      </div>
      <div class="field" id="cw-url-wrap">
        <label for="cw-url">Servis URL <span class="cw-url-optional">(boşsa konteyner iç adresi kullanılır)</span></label>
        <input class="input mono" id="cw-url" placeholder="http://sunucu-ip:3001" value="${esc(existing?.url || '')}" />
      </div>
      <div class="field" id="cw-open-url-wrap">
        <label for="cw-open-url">Açılacak Adres (tarayıcı) <span class="cw-url-optional">(boşsa algılanan ters proxy veya Servis URL)</span></label>
        <input class="input mono" id="cw-open-url" placeholder="https://servis.example.com" value="${esc(existing?.open_url || '')}" />
      </div>
      <div class="field" id="cw-slug-wrap">
        <label for="cw-slug">Status Page Slug</label>
        <input class="input mono" id="cw-slug" placeholder="default" value="${esc(existing?.slug || '')}" />
      </div>
      <div class="field" id="cw-header-wrap">
        <label for="cw-header">Opsiyonel Header Adı</label>
        <input class="input mono" id="cw-header" placeholder="Authorization" value="${esc(existing?.header_name || '')}" />
      </div>
      <div class="form-grid-2" id="cw-auth-wrap">
        <div class="field" id="cw-user-wrap">
          <label for="cw-user">Kullanıcı Adı (opsiyonel)</label>
          <input class="input" id="cw-user" autocomplete="off" value="${esc(existing?.username || '')}" />
        </div>
        <div class="field" id="cw-secret-wrap">
          <label for="cw-secret" id="cw-secret-label">Parola / API Anahtarı</label>
          <input class="input mono" id="cw-secret" type="password" autocomplete="new-password" placeholder="${isEdit && existing?.has_secret ? 'Kayıtlı (korumak için boş bırak)' : 'Gerekli olabilir'}" />
        </div>
      </div>
      ${isEdit && existing?.has_secret ? '<div class="cw-modal-note" id="cw-secret-hint">Parola/API anahtarı alanını boş bırakırsanız mevcut gizli anahtar korunur.</div>' : ''}
      <div class="field" id="cw-fields-wrap">
        <label for="cw-fields">JSON Alanları (maks 4, virgül veya satır ile)</label>
        <input class="input mono" id="cw-fields" placeholder="Etiket=yol.alt, Diğer=a.0.b" value="${esc(existing?.fields || '')}" />
      </div>
      <div class="field" id="cw-notes-wrap">
        <label for="cw-notes">Not Metni (maks 2000 karakter)</label>
        <textarea class="input cw-textarea" id="cw-notes" maxlength="2000" placeholder="Hızlı hatırlatmalar, IP notları, yapılacaklar...">${esc(existing?.notes || '')}</textarea>
      </div>
      <div class="field" id="cw-share-wrap" style="display:none">
        <label>Paylaşılacak Kullanıcılar <span class="cw-url-optional">(seçilmezse yalnız sen görürsün)</span></label>
        <div class="pills" id="cw-share-pills"><span class="cell-sub">Yükleniyor…</span></div>
      </div>
    `,
    `<button class="btn" id="cw-cancel">İptal</button><button class="btn btn-primary" id="cw-save">${isEdit ? 'Güncelle' : 'Ekle'}</button>`
  );

  const kindSel = document.getElementById('cw-kind');
  const titleInp = document.getElementById('cw-title');
  const descEl = document.getElementById('cw-kind-desc');
  const containerWrap = document.getElementById('cw-container-wrap');
  const containerInp = document.getElementById('cw-container');
  const cityWrap = document.getElementById('cw-city-wrap');
  const cityInp = document.getElementById('cw-city');
  const citySuggest = document.getElementById('cw-city-suggest');
  let cityHits = [], cityActive = -1, cityTimer = null, citySeq = 0;
  const hideCitySuggest = () => { if (citySuggest) { citySuggest.hidden = true; citySuggest.innerHTML = ''; } cityHits = []; cityActive = -1; };
  const paintCitySuggest = () => {
    if (!citySuggest) return;
    citySuggest.hidden = !cityHits.length;
    citySuggest.innerHTML = cityHits.map((h, i) => `<button type="button" class="cw-suggest-item${i === cityActive ? ' active' : ''}" data-city-i="${i}" role="option"><span>${esc(h.label)}</span><span class="mono">${esc(h.country || '')}</span></button>`).join('');
    citySuggest.querySelectorAll('[data-city-i]').forEach((b) => {
      b.addEventListener('mousedown', (e) => e.preventDefault());
      b.addEventListener('click', () => {
        const hit = cityHits[Number(b.dataset.cityI)];
        if (hit) cityInp.value = hit.label;
        hideCitySuggest();
        cityInp.focus();
      });
    });
  };
  cityInp?.addEventListener('input', () => {
    clearTimeout(cityTimer);
    const q = cityInp.value.trim();
    if (q.length < 2) { citySeq++; hideCitySuggest(); return; }
    const seq = ++citySeq;
    cityTimer = setTimeout(async () => {
      try {
        const res = await api(`/api/widgets/weather/places?q=${encodeURIComponent(q)}`);
        if (seq !== citySeq || !document.body.contains(cityInp)) return;
        cityHits = Array.isArray(res.items) ? res.items : [];
        cityActive = cityHits.length ? 0 : -1;
        paintCitySuggest();
      } catch { hideCitySuggest(); }
    }, 220);
  });
  cityInp?.addEventListener('keydown', (e) => {
    if (!citySuggest || citySuggest.hidden || !cityHits.length) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      cityActive = (cityActive + (e.key === 'ArrowDown' ? 1 : -1) + cityHits.length) % cityHits.length;
      paintCitySuggest();
    } else if (e.key === 'Enter') {
      e.preventDefault();
      if (cityHits[cityActive]) cityInp.value = cityHits[cityActive].label;
      hideCitySuggest();
    } else if (e.key === 'Escape') {
      hideCitySuggest();
    }
  });
  cityInp?.addEventListener('blur', () => setTimeout(hideCitySuggest, 150));
  const urlWrap = document.getElementById('cw-url-wrap');
  const urlInp = document.getElementById('cw-url');
  const openUrlWrap = document.getElementById('cw-open-url-wrap');
  const openUrlInp = document.getElementById('cw-open-url');
  const slugWrap = document.getElementById('cw-slug-wrap');
  const headerWrap = document.getElementById('cw-header-wrap');
  const authWrap = document.getElementById('cw-auth-wrap');
  const userWrap = document.getElementById('cw-user-wrap');
  const secretWrap = document.getElementById('cw-secret-wrap');
  const secretInp = document.getElementById('cw-secret');
  const secretLbl = document.getElementById('cw-secret-label');
  const secretHint = document.getElementById('cw-secret-hint');
  const fieldsWrap = document.getElementById('cw-fields-wrap');
  const notesWrap = document.getElementById('cw-notes-wrap');
  const shareWrap = document.getElementById('cw-share-wrap');
  const sharePills = document.getElementById('cw-share-pills');
  let shareUsers = [];
  const shareSet = new Set(Array.isArray(existing?.shared_with) ? existing.shared_with : []);
  const paintShare = () => {
    if (!sharePills) return;
    if (!shareUsers.length) {
      sharePills.innerHTML = '<span class="cell-sub">Aile kullanıcısı yok</span>';
      return;
    }
    sharePills.innerHTML = shareUsers.map((u) => `<button type="button" class="pill ${shareSet.has(u) ? 'active' : ''}" data-cw-share="${esc(u)}">${esc(u)}</button>`).join('');
    sharePills.querySelectorAll('[data-cw-share]').forEach((b) => b.addEventListener('click', () => {
      const u = b.dataset.cwShare || '';
      if (!u) return;
      if (shareSet.has(u)) shareSet.delete(u); else shareSet.add(u);
      paintShare();
    }));
  };
  if (!personalOnly && sharePills) {
    api('/api/users').then((res) => {
      shareUsers = (res.items || []).filter((u) => u.role !== 'admin').map((u) => u.username);
      paintShare();
    }).catch(() => { sharePills.innerHTML = '<span class="cell-sub">Kullanıcılar yüklenemedi</span>'; });
  }

  const syncFields = () => {
    const k = kindSel.value;
    const meta = widgetKindMeta(k);
    descEl.textContent = meta.desc;
    const hasContainer = containerKinds.includes(k) && !!containerInp.value.trim();
    if (meta.urlHint) urlInp.placeholder = meta.urlHint;
    if (hasContainer) urlInp.placeholder = 'Boş bırakılırsa iç Docker adresi kullanılır';
    openUrlInp.placeholder = 'https://servis.example.com';

    const isNotes = k === 'notes';
    const isWeather = k === 'weather';
    const isPersonal = isNotes || isWeather;
    if (shareWrap) shareWrap.style.display = (!personalOnly && !isPersonal) ? '' : 'none';
    urlWrap.style.display = (isNotes || isWeather) ? 'none' : '';
    openUrlWrap.style.display = (isNotes || isWeather) ? 'none' : '';
    cityWrap.style.display = isWeather ? '' : 'none';
    containerWrap.style.display = hasContainer ? '' : 'none';
    slugWrap.style.display = k === 'uptime_kuma' ? '' : 'none';
    headerWrap.style.display = k === 'custom_json' ? '' : 'none';
    fieldsWrap.style.display = k === 'custom_json' ? '' : 'none';
    notesWrap.style.display = isNotes ? '' : 'none';

    const showUser = k === 'adguard' || k === 'qbittorrent';
    const showSecret = k === 'adguard' || k === 'jellyfin' || k === 'qbittorrent' || k === 'custom_json' || k === 'beszel';
    authWrap.style.display = (showUser || showSecret) ? '' : 'none';
    userWrap.style.display = showUser ? '' : 'none';
    secretWrap.style.display = showSecret ? '' : 'none';
    if (secretHint) secretHint.style.display = showSecret ? '' : 'none';

    if (k === 'jellyfin') secretLbl.textContent = 'API Anahtarı (X-Emby-Token)';
    else if (k === 'beszel') secretLbl.textContent = 'API Anahtarı (Bearer)';
    else if (k === 'custom_json') secretLbl.textContent = 'Header Değeri / Token';
    else secretLbl.textContent = 'Parola (opsiyonel)';
  };
  kindSel.addEventListener('change', () => {
    if (!containerKinds.includes(kindSel.value)) containerInp.value = '';
    syncFields();
  });
  syncFields();

  async function quickAddUptime(container, btn) {
    if (btn) btn.disabled = true;
    try {
      const saved = await api('/api/widgets', {
        method: 'POST',
        body: { kind: 'uptime_kuma', title: 'Uptime Kuma', container, slug: 'default' },
      });
      delete state.widgetData[saved.id];
      closeModal();
      toast('Uptime Kuma eklendi');
      await loadCoreData();
      loadWidgetData(saved.id, true);
      render();
    } catch (err) {
      toast(err.message, 'err');
      if (btn) btn.disabled = false;
    }
  }

  document.querySelectorAll('[data-cw-preset]').forEach((btn) => btn.addEventListener('click', () => {
    const kind = btn.dataset.cwPreset || '';
    const container = btn.dataset.cwContainer || '';
    if (btn.dataset.cwAuto === '1' && kind === 'uptime_kuma' && container) {
      quickAddUptime(container, btn);
      return;
    }
    kindSel.value = kind;
    if (!titleInp.value.trim()) titleInp.value = widgetKindMeta(kind).label;
    containerInp.value = containerKinds.includes(kind) ? container : '';
    syncFields();
    if (kind === 'weather') cityInp.focus();
    else if (kind === 'beszel' || kind === 'adguard' || kind === 'jellyfin' || kind === 'qbittorrent') secretInp.focus();
  }));

  document.getElementById('cw-cancel')?.addEventListener('click', closeModal);
  document.getElementById('cw-save')?.addEventListener('click', async () => {
    const kind = kindSel.value;
    const body = {
      kind,
      title: titleInp.value.trim(),
      url: urlInp.value.trim(),
      open_url: openUrlInp.value.trim(),
      container: containerKinds.includes(kind) ? containerInp.value.trim() : '',
      city: kind === 'weather' ? cityInp.value.trim() : '',
      slug: document.getElementById('cw-slug').value.trim(),
      username: document.getElementById('cw-user').value.trim(),
      secret: document.getElementById('cw-secret').value,
      header_name: document.getElementById('cw-header').value.trim(),
      fields: document.getElementById('cw-fields').value.trim(),
      notes: document.getElementById('cw-notes').value,
    };
    if (!personalOnly && kind !== 'weather' && kind !== 'notes') body.shared_with = Array.from(shareSet);
    if (isEdit) body.id = existing.id;
    try {
      const saved = await api('/api/widgets', { method: 'POST', body });
      delete state.widgetData[saved.id];
      closeModal();
      toast(isEdit ? 'Widget güncellendi' : 'Widget eklendi');
      await loadCoreData();
      if (saved.kind === 'notes') {
        state.widgetData[saved.id] = { id: saved.id, kind: 'notes', ok: true, notes: saved.notes };
      } else {
        loadWidgetData(saved.id, true);
      }
      render();
    } catch (err) {
      toast(err.message, 'err');
    }
  });
}

async function deleteCustomWidget(w) {
  if (!w || !(await confirmDialog(`"${w.title}" widget'ı silinsin mi?`))) return;
  try {
    await api(`/api/widgets/${encodeURIComponent(w.id)}`, { method: 'DELETE' });
    delete state.widgetData[w.id];
    const cwKey = `cw:${w.id}`;
    const nextOrder = (state.prefs.widget_order || []).filter((x) => x !== cwKey);
    const nextHidden = (state.prefs.hidden_widgets || []).filter((x) => x !== cwKey);
    if (nextOrder.length !== (state.prefs.widget_order || []).length || nextHidden.length !== (state.prefs.hidden_widgets || []).length) {
      await persistPrefs({ widget_order: nextOrder, hidden_widgets: nextHidden });
    }
    toast('Widget silindi');
    await loadCoreData();
    render();
  } catch (err) {
    toast(err.message, 'err');
  }
}

function openCommandPalette() {
  // Yönetici tüm araçları arar; üye yalnız kendi uygulamaları, klasörleri ve
  // iki temel pencereyi (Dosyalar, Ayarlar) görür.
  const admin = state.isAdmin;
  showModal(`${icon('search', 17)} Hızlı Arama`, `<input class="input" id="cmd-input" placeholder="${esc(t('searchDesktop'))}" /><div class="cmd-list" id="cmd-list"></div>`);
  const input = document.getElementById('cmd-input'), list = document.getElementById('cmd-list');
  const entries = [];
  if (admin) {
    entries.push(
      { kind: 'Uygulama', title: t('dockStore'), ic: 'store', run: () => openWin('store') },
      { kind: 'Uygulama', title: t('dockFiles'), ic: 'folder', run: () => openWin('files') },
      { kind: 'Uygulama', title: t('dockTerminal'), ic: 'terminal', run: () => openWin('terminal') },
      { kind: 'Uygulama', title: t('dockVnc'), ic: 'monitor', run: () => openWin('vnc') },
      { kind: 'Uygulama', title: t('dockDocker'), ic: 'box', run: () => openWin('docker') },
      { kind: 'Uygulama', title: t('dockSystem'), ic: 'activity', run: () => openWin('system') },
      { kind: 'Uygulama', title: t('dockSecurity'), ic: 'shield', run: () => openWin('security') },
      { kind: 'Uygulama', title: 'Güncelleme Merkezi', ic: 'download', run: () => openWin('updatecenter') },
      { kind: 'Uygulama', title: t('dockSettings'), ic: 'settings', run: () => openWin('settings') },
    );
  } else {
    entries.push(
      { kind: 'Uygulama', title: t('dockFiles'), ic: 'folder', run: () => openWin('files') },
      { kind: 'Uygulama', title: t('dockSettings'), ic: 'settings', run: () => openWin('settings') },
    );
  }
  entries.push(...state.containers.map((c) => {
    const ov = (state.prefs.app_overrides || {})[`docker:${c.name}`] || {};
    const url = c.state === 'running' ? (ov.url || c.proxy_url || (c.web_port > 0 ? appURL(c.web_port, c) : '')) : '';
    return { kind: url ? 'Uygulama' : (c.state === 'running' ? 'Açık' : 'Durmuş'), title: `${ov.name || c.name}${c.web_port ? ` :${c.web_port}` : ''}`, ic: 'terminal', run: () => { if (url) window.open(url, '_blank', 'noopener,noreferrer'); else openLogsModal(c.id, c.name); } };
  }));
  if (admin) entries.push(...state.catalog.map((a) => ({ kind: 'Mağaza', title: `${a.name} kur`, ic: a.icon, run: () => openInstallModal(a) })));
  let fileHits = [];
  let searchSeq = 0;
  let searchTimer = 0;
  const paint = (q = '') => {
    const low = q.trim().toLowerCase();
    const hits = low ? entries.filter((e) => `${e.title} ${e.kind}`.toLowerCase().includes(low)) : entries.slice(0, 12);
    const shown = [...hits, ...fileHits.map((h) => ({
      kind: h.is_dir ? 'Klasör' : 'Dosya',
      title: h.path,
      ic: h.is_dir ? 'folder' : 'eye',
      run: async () => {
        const dir = h.is_dir ? h.path : h.path.split('/').slice(0, -1).join('/');
        await loadFiles(dir).catch(() => {});
        openWin('files');
      },
    }))].slice(0, 14);
    list.innerHTML = shown.map((e, i) => `<button class="cmd-item" data-ci="${i}"><span style="display:flex;align-items:center;gap:10px">${icon(e.ic, 16)} ${esc(e.title)}</span><span class="badge">${esc(e.kind)}</span></button>`).join('') || '<div class="cell-sub" style="padding:12px">Sonuç yok</div>';
    list.querySelectorAll('[data-ci]').forEach((b) => b.addEventListener('click', () => { closeModal(); shown[Number(b.dataset.ci)].run(); }));
  };
  paint(''); input.focus();
  input.addEventListener('input', (e) => {
    const q = e.target.value;
    if (q.trim().length < 2) fileHits = [];
    paint(q);
    clearTimeout(searchTimer);
    const term = q.trim();
    if (term.length < 2) return;
    // Alt klasörlerde dosya/klasör adı araması (üyede yalnız atanmış klasörler).
    searchTimer = setTimeout(async () => {
      const seq = ++searchSeq;
      try {
        const res = await api(`/api/files/find?q=${encodeURIComponent(term)}`);
        if (seq !== searchSeq) return;
        fileHits = Array.isArray(res.items) ? res.items : [];
      } catch {
        if (seq !== searchSeq) return;
        fileHits = [];
      }
      paint(input.value);
    }, 220);
  });
  if (!admin) {
    api('/api/files/places').then((res) => {
      const places = Array.isArray(res?.places) ? res.places : [];
      places.forEach((pl) => {
        if (!pl?.path) return;
        entries.push({
          kind: 'Klasör', title: pl.name || pl.path, ic: 'folder',
          run: async () => { await loadFiles(pl.path).catch(() => {}); openWin('files'); },
        });
      });
      if (places.length) paint(input.value);
    }).catch(() => {});
  }
}

// ---- Window Controller & Events ----
function removeSnapGhost() {
  if (snapGhostEl) { snapGhostEl.remove(); snapGhostEl = null; }
}

function showSnapGhost(zone) {
  if (!zone) { removeSnapGhost(); return; }
  if (!snapGhostEl) {
    snapGhostEl = document.createElement('div');
    snapGhostEl.className = 'snap-ghost';
    snapGhostEl.setAttribute('aria-hidden', 'true');
    document.body.appendChild(snapGhostEl);
  }
  snapGhostEl.className = `snap-ghost snap-${zone}`;
}

function detectSnapZone(clientX, clientY) {
  if (clientY <= 58) return 'top';
  if (clientX <= 36) return 'left';
  if (clientX >= window.innerWidth - 36) return 'right';
  return null;
}

function preserveLiveSessionIfHidden(winId) {
  if (!winId) return;
  if (winId === 'terminal' && runtime.termWS) state.minimized.terminal = true;
  if (winId === 'vnc' && runtime.novncRFB) state.minimized.vnc = true;
}

function minimizeSpecificWin(winId) {
  if (!winId || !isWinVisible(winId)) return;
  releaseBackGuard();
  state.minimized[winId] = true;
  if (state.splitWin && state.splitWin !== state.win) {
    const remaining = winId === state.win ? state.splitWin : state.win;
    state.win = remaining;
    state.splitWin = null;
    state.winSnap = null;
    state.winPos = null;
  } else {
    state.win = null;
    state.splitWin = null;
    state.winSnap = null;
    state.winPos = null;
  }
  render();
  if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
}

function minimizeWin() {
  if (!state.win) return;
  releaseBackGuard();
  if (state.win) state.minimized[state.win] = true;
  if (state.splitWin) state.minimized[state.splitWin] = true;
  state.win = null;
  state.splitWin = null;
  state.winSnap = null;
  state.winPos = null;
  render();
}

function closeSpecificWin(winId) {
  if (!winId) return;
  releaseBackGuard();
  delete state.minimized[winId];
  if (winId === 'terminal') { disposeXterm(); disconnectTerminalWS(); }
  if (winId === 'vnc') { disconnectRFB(); }
  if (state.splitWin && state.splitWin !== state.win) {
    if (winId === state.win) state.win = state.splitWin;
    state.splitWin = null;
    state.winSnap = null;
    state.winPos = null;
  } else if (state.win === winId) {
    state.win = null;
    state.splitWin = null;
    state.winSnap = null;
    state.winPos = null;
  }
  render();
  if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
}

function closeWin() {
  releaseBackGuard();
  if (state.win) {
    delete state.minimized[state.win];
    if (state.win === 'terminal') { disposeXterm(); disconnectTerminalWS(); }
    if (state.win === 'vnc') { disconnectRFB(); }
  }
  if (state.splitWin) {
    delete state.minimized[state.splitWin];
    if (state.splitWin === 'terminal') { disposeXterm(); disconnectTerminalWS(); }
    if (state.splitWin === 'vnc') { disconnectRFB(); }
  }
  state.win = null;
  state.splitWin = null;
  state.winSnap = null;
  state.winPos = null;
  render();
}

function exitSplitView(focusWinId = state.win, maximize = false) {
  const keep = focusWinId || state.win;
  const other = keep === state.win ? state.splitWin : state.win;
  preserveLiveSessionIfHidden(other);
  state.win = keep;
  state.splitWin = null;
  state.winSnap = null;
  state.winPos = null;
  if (typeof maximize === 'boolean') state.winMax = maximize;
  render();
  if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
}

async function openWinInSplit(id) {
  if (!windowAllowed(id)) { toast('Bu araç yalnız yöneticiye açık', 'err'); return; }
  if (!state.win || state.win === id) return;
  if (state.splitWin && state.splitWin !== id) preserveLiveSessionIfHidden(state.splitWin);
  delete state.minimized[id];
  state.splitWin = id;
  if (id === 'files') {
    loadFilesMeta().then(() => { if (isWinVisible('files')) render(); }).catch(() => {});
    if (!state.filesListing) { loadFiles(state.filesPath); return; }
  }
  if (id === 'store') { loadStore(); return; }
  if (id === 'docker') await loadResources();
  render();
  if (id === 'terminal' && state.termEnabled) {
    if (!runtime.termWS || runtime.termWS.readyState > 1) connectTerminalWS();
    else { fitXterm(); runtime.xterm?.focus(); }
  }
  if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
}

async function snapWin(winId, side) {
  if (!windowAllowed(winId)) { toast('Bu araç yalnız yöneticiye açık', 'err'); return; }
  if (!['left', 'right'].includes(side)) return;
  if (window.innerWidth <= 760) return openWin(winId, false);
  if (!isWinVisible(winId)) {
    if (state.win && state.win !== winId) {
      if (state.splitWin && state.splitWin !== winId) preserveLiveSessionIfHidden(state.splitWin);
      state.splitWin = state.win;
    }
    state.win = winId;
  } else if (state.splitWin === winId) {
    state.splitWin = state.win;
    state.win = winId;
  }
  if (state.splitWin === state.win) state.splitWin = null;
  delete state.minimized[winId];
  state.winSnap = side;
  state.winMax = false;
  state.winPos = null;
  if (winId === 'files') {
    loadFilesMeta().then(() => { if (isWinVisible('files')) render(); }).catch(() => {});
    if (!state.filesListing) { loadFiles(state.filesPath); return; }
  }
  if (winId === 'store') return loadStore();
  if (winId === 'docker') await loadResources();
  render();
  if (winId === 'terminal' && state.termEnabled) {
    if (!runtime.termWS || runtime.termWS.readyState > 1) connectTerminalWS();
    else { fitXterm(); runtime.xterm?.focus(); }
  }
  if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
}

async function openWin(id, max) {
  if (!windowAllowed(id)) { toast('Bu araç yalnız yöneticiye açık', 'err'); return; }
  if (id === 'updatecenter') max = true;
  if (typeof max !== 'boolean' && isSplitDesktop() && state.win !== id && !state.splitWin) {
    return openWinInSplit(id);
  }
  if (state.win && state.win !== id) preserveLiveSessionIfHidden(state.win);
  if (state.splitWin && state.splitWin !== id) preserveLiveSessionIfHidden(state.splitWin);
  delete state.minimized[id];
  state.win = id;
  state.splitWin = null;
  state.winSnap = null;
  state.winPos = null;
  if (typeof max === 'boolean') state.winMax = max;
  else if (state.prefs.window_open_mode === 'maximized') state.winMax = true;
  else if (state.prefs.window_open_mode === 'window') state.winMax = false;
  if (id === 'files') {
    loadFilesMeta().then(() => { if (isWinVisible('files')) render(); }).catch(() => {});
    if (!state.filesListing) { loadFiles(state.filesPath); return; }
  }
  if (id === 'store') return loadStore();
  if (id === 'updatecenter') {
    state.winMax = true;
    if (!state.updateCenter || !state.updateCenterLoading) loadUpdateCenter();
  }
  if (id === 'docker') await loadResources();
  render();
  if (id === 'terminal' && state.termEnabled) {
    if (!runtime.termWS || runtime.termWS.readyState > 1) connectTerminalWS();
    else { fitXterm(); runtime.xterm?.focus(); }
  }
}

function removeCtxMenu(keepGuard = false) {
  const el = document.getElementById('hc-ctx-menu');
  if (!el) return;
  el.remove();
  if (keepGuard !== true) syncBackGuard();
}

function openCtxMenu(x, y, items) {
  removeCtxMenu(true);
  const visible = items.filter(Boolean);
  if (!visible.length) { syncBackGuard(); return; }
  const menu = document.createElement('div');
  menu.id = 'hc-ctx-menu';
  menu.className = 'ctx-menu';
  menu.innerHTML = visible.map((it, idx) => {
    if (it.sep) return '<div class="ctx-sep" role="separator"></div>';
    if (it.href) {
      return `<a class="ctx-item ${it.danger ? 'danger' : ''}" href="${esc(it.href)}" ${it.download ? 'download' : 'target="_blank" rel="noopener noreferrer"'}>${icon(it.icon || 'external', 15)} <span>${esc(it.label)}</span></a>`;
    }
    return `<button class="ctx-item ${it.danger ? 'danger' : ''}" data-ctx-idx="${idx}">${icon(it.icon || 'box', 15)} <span>${esc(it.label)}</span></button>`;
  }).join('');
  document.body.appendChild(menu);
  const rect = menu.getBoundingClientRect();
  const left = Math.max(8, Math.min(x, window.innerWidth - rect.width - 8));
  const top = Math.max(8, Math.min(y, window.innerHeight - rect.height - 8));
  menu.style.left = `${left}px`;
  menu.style.top = `${top}px`;
  menu.querySelectorAll('[data-ctx-idx]').forEach((btn) => {
    const item = visible[Number(btn.dataset.ctxIdx)];
    btn.addEventListener('click', (ev) => {
      ev.stopPropagation();
      removeCtxMenu();
      item?.onClick?.();
    });
  });
  syncBackGuard();
}

function openDesktopCtxMenu(x, y) {
  if (!state.isAdmin) {
    openCtxMenu(x, y, [
      { label: 'Duvar Kağıdını Değiştir', icon: 'image', onClick: cycleWallpaper },
      { label: 'Görünüm & Temalar', icon: 'palette', onClick: () => { state.settingsTab = 'themes'; openWin('settings'); } },
      { label: 'Koyu / Açık Tema Geçişi', icon: 'eye', onClick: toggleTheme },
      { sep: true },
      { label: 'Widget Ekle (Hava Durumu / Not)', icon: 'grid', onClick: () => openWidgetModal() },
      { label: 'Hızlı Arama (⌘K)', icon: 'search', onClick: openCommandPalette },
      { label: 'Dosyalar', icon: 'folder', onClick: () => openWin('files') },
      { label: 'Ayarlar', icon: 'settings', onClick: () => openWin('settings') },
      { label: 'Yenile', icon: 'refresh', onClick: async () => { await loadCoreData(); render(); toast('Yenilendi'); } },
    ]);
    return;
  }
  const hiddenCount = (state.prefs.hidden_widgets || []).length;
  const hiddenAppsCount = (state.prefs.hidden_apps || []).length;
  openCtxMenu(x, y, [
    { label: 'Duvar Kağıdını Değiştir', icon: 'image', onClick: cycleWallpaper },
    { label: 'Görünüm & Temalar', icon: 'palette', onClick: () => { state.settingsTab = 'themes'; openWin('settings'); } },
    { label: 'Koyu / Açık Tema Geçişi', icon: 'eye', onClick: toggleTheme },
    { sep: true },
    { label: state.desktopEdit ? 'Düzenleme Modunu Bitir' : 'Masaüstünü Düzenle', icon: 'edit', onClick: () => toggleDesktopEdit() },
    { label: 'Widget Ekle (Uptime Kuma / API / Not)', icon: 'grid', onClick: () => openWidgetModal() },
    { label: 'Kısayol Ekle', icon: 'plus', onClick: () => openBookmarkModal() },
    { label: state.prefs.show_widgets ? 'Widget’ları Gizle' : 'Widget’ları Göster', icon: 'sliders', onClick: () => persistPrefs({ show_widgets: !state.prefs.show_widgets }) },
    hiddenCount > 0 ? { label: `Gizli Widget’ları Geri Getir (${hiddenCount})`, icon: 'eye', onClick: () => persistPrefs({ hidden_widgets: [], show_widgets: true }) } : null,
    hiddenAppsCount > 0 ? { label: `Gizli Uygulamaları Geri Getir (${hiddenAppsCount})`, icon: 'eye', onClick: () => persistPrefs({ hidden_apps: [] }) } : null,
    { sep: true },
    { label: 'Hızlı Arama (⌘K)', icon: 'search', onClick: openCommandPalette },
    { label: 'Uygulama Mağazası', icon: 'store', onClick: () => openWin('store') },
    { label: 'Dosyalar', icon: 'folder', onClick: () => openWin('files') },
    { label: 'Terminal Aç', icon: 'terminal', onClick: () => openWin('terminal') },
    { sep: true },
    { label: 'Yenile', icon: 'refresh', onClick: async () => { await loadCoreData(); render(); toast('Yenilendi'); } },
  ]);
}

function openTextCtxMenu(x, y, el) {
  const isContentEditable = !!el.isContentEditable && el.tagName !== 'INPUT' && el.tagName !== 'TEXTAREA';
  const readonly = !!el.readOnly || !!el.disabled;
  const hasSelRange = !isContentEditable && typeof el.selectionStart === 'number' && typeof el.selectionEnd === 'number';
  const selStart = hasSelRange ? el.selectionStart : null;
  const selEnd = hasSelRange ? el.selectionEnd : null;

  const getSelectionText = () => {
    if (isContentEditable) return window.getSelection()?.toString() || '';
    if (hasSelRange) return el.value.slice(selStart, selEnd);
    return window.getSelection()?.toString() || '';
  };

  const replaceSelection = (text) => {
    el.focus();
    if (isContentEditable) {
      document.execCommand?.('insertText', false, text);
      el.dispatchEvent(new Event('input', { bubbles: true }));
      return;
    }
    if (hasSelRange && typeof el.setRangeText === 'function') {
      el.setRangeText(text, selStart, selEnd, 'end');
    } else {
      el.value = text;
    }
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
  };

  openCtxMenu(x, y, [
    { label: 'Kopyala', icon: 'copy', onClick: () => {
      const txt = getSelectionText();
      if (!txt) { toast('Seçili metin yok'); return; }
      navigator.clipboard?.writeText(txt).then(() => toast(t('copied'))).catch(() => toast('Kopyalanamadı', 'err'));
    } },
    !readonly ? { label: 'Kes', icon: 'edit', onClick: () => {
      const txt = getSelectionText();
      if (!txt) { toast('Seçili metin yok'); return; }
      navigator.clipboard?.writeText(txt).then(() => {
        replaceSelection('');
      }).catch(() => toast('Pano erişimine izin verilmedi (Ctrl+X kullanabilirsin)', 'err'));
    } } : null,
    !readonly ? { label: 'Yapıştır', icon: 'file', onClick: async () => {
      try {
        const txt = await navigator.clipboard.readText();
        replaceSelection(txt);
      } catch {
        toast('Pano erişimine izin verilmedi (Ctrl+V kullanabilirsin)', 'err');
      }
    } } : null,
    { label: 'Tümünü Seç', icon: 'check', onClick: () => {
      el.focus();
      if (isContentEditable) {
        const range = document.createRange();
        range.selectNodeContents(el);
        const sel = window.getSelection();
        sel?.removeAllRanges();
        sel?.addRange(range);
      } else {
        el.select?.();
      }
    } },
  ]);
}

function bindSplitResizer() {
  const wrap = document.getElementById('win-backdrop');
  const handle = document.getElementById('split-resizer');
  if (!wrap || !handle || !wrap.classList.contains('split-view')) return;
  const MIN = 0.25;
  const MAX = 0.75;
  const STEP = 0.04;
  const apply = (ratio) => {
    const r = Math.min(MAX, Math.max(MIN, Number(ratio) || 0.5));
    state.splitRatio = r;
    wrap.style.setProperty('--split-left', `${r}fr`);
    wrap.style.setProperty('--split-right', `${1 - r}fr`);
    handle.setAttribute('aria-valuenow', String(Math.round(r * 100)));
    handle.setAttribute('aria-valuetext', `Sol pencere %${Math.round(r * 100)}`);
    if (isWinVisible('terminal')) requestAnimationFrame(() => fitXterm());
  };
  apply(state.splitRatio);
  const ratioFromX = (clientX) => {
    const rect = wrap.getBoundingClientRect();
    const cs = getComputedStyle(wrap);
    const padL = parseFloat(cs.paddingLeft) || 0;
    const padR = parseFloat(cs.paddingRight) || 0;
    const handleW = handle.getBoundingClientRect().width || 10;
    const usable = rect.width - padL - padR - handleW;
    if (usable <= 0) return 0.5;
    return (clientX - rect.left - padL - handleW / 2) / usable;
  };
  let drag = null;
  handle.addEventListener('pointerdown', (e) => {
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    e.preventDefault();
    try { handle.setPointerCapture(e.pointerId); } catch {}
    drag = { pointerId: e.pointerId };
    handle.classList.add('is-dragging');
    document.body.classList.add('split-resizing');
    apply(ratioFromX(e.clientX));
  });
  handle.addEventListener('pointermove', (e) => {
    if (!drag || e.pointerId !== drag.pointerId) return;
    e.preventDefault();
    apply(ratioFromX(e.clientX));
  });
  const endDrag = (e) => {
    if (!drag) return;
    if (e && e.pointerId != null && e.pointerId !== drag.pointerId) return;
    drag = null;
    handle.classList.remove('is-dragging');
    document.body.classList.remove('split-resizing');
    if (isWinVisible('terminal')) requestAnimationFrame(() => fitXterm());
  };
  handle.addEventListener('pointerup', endDrag);
  handle.addEventListener('pointercancel', endDrag);
  handle.addEventListener('lostpointercapture', endDrag);
  handle.addEventListener('dblclick', () => apply(0.5));
  handle.addEventListener('keydown', (e) => {
    const cur = Number(state.splitRatio) || 0.5;
    if (e.key === 'ArrowLeft') { e.preventDefault(); apply(cur - STEP); }
    else if (e.key === 'ArrowRight') { e.preventDefault(); apply(cur + STEP); }
    else if (e.key === 'Home') { e.preventDefault(); apply(0.5); }
  });
}

function bindShellEvents() {
  const closePops = () => { state.ccOpen = false; state.appMenuOpen = false; state.accountOpen = false; state.notifOpen = false; state.jobsOpen = false; state.clockOpen = false; };
  document.getElementById('btn-app-menu')?.addEventListener('click', (e) => { e.stopPropagation(); const n = !state.appMenuOpen; closePops(); state.appMenuOpen = n; render(); });
  document.getElementById('btn-account')?.addEventListener('click', (e) => {
    e.stopPropagation();
    const n = !state.ccOpen;
    closePops();
    state.ccOpen = n;
    render();
  });
  document.getElementById('btn-clock')?.addEventListener('click', (e) => {
    e.stopPropagation();
    const n = !state.clockOpen;
    closePops();
    state.clockOpen = n;
    if (n) { const now = new Date(); state.calYear = now.getFullYear(); state.calMonth = now.getMonth(); }
    render();
  });
  document.getElementById('btn-cal-prev')?.addEventListener('click', (e) => {
    e.stopPropagation();
    if (state.calMonth === 0) { state.calMonth = 11; state.calYear--; } else state.calMonth--;
    render();
  });
  document.getElementById('btn-cal-next')?.addEventListener('click', (e) => {
    e.stopPropagation();
    if (state.calMonth === 11) { state.calMonth = 0; state.calYear++; } else state.calMonth++;
    render();
  });
  document.getElementById('btn-cal-today')?.addEventListener('click', (e) => {
    e.stopPropagation();
    const now = new Date(); state.calYear = now.getFullYear(); state.calMonth = now.getMonth();
    render();
  });
  document.getElementById('btn-jobs')?.addEventListener('click', (e) => {
    e.stopPropagation();
    const n = !state.jobsOpen;
    closePops();
    state.jobsOpen = n;
    render();
    if (n) pollJobsNow();
  });
  bindJobsPopEvents();
  document.getElementById('btn-notif')?.addEventListener('click', (e) => { e.stopPropagation(); const n = !state.notifOpen; closePops(); state.notifOpen = n; render(); });
  document.getElementById('btn-cc')?.addEventListener('click', (e) => { e.stopPropagation(); const n = !state.ccOpen; closePops(); state.ccOpen = n; render(); });
  document.querySelectorAll('[data-cc-act]').forEach((btn) => btn.addEventListener('click', async (e) => {
    e.stopPropagation();
    const act = btn.dataset.ccAct;
    closePops();
    if (act === 'update') {
      await openWin('updatecenter');
      loadUpdateCenter(true);
    } else if (act === 'widget') {
      render();
      openWidgetModal();
    } else if (act === 'edit') {
      closeWin();
      toggleDesktopEdit(true);
    } else if (act === 'dockedit') {
      if (!state.isAdmin) return;
      closeWin();
      state.desktopEdit = true;
      state.dockEditOpen = true;
      render();
      requestAnimationFrame(() => document.getElementById('dock-editor')?.scrollIntoView({ block: 'nearest' }));
    } else if (act === 'settings') {
      await openWin('settings');
    } else if (act === 'profile') {
      render();
      openProfileModal();
    } else if (act === 'lock') {
      render();
      lockScreen();
    } else if (act === 'logout') {
      await logoutCurrentSession();
    }
  }));
  document.getElementById('btn-clear-act')?.addEventListener('click', () => { state.activity = []; render(); });
  document.querySelectorAll('[data-notif-go]').forEach((btn) => btn.addEventListener('click', async () => {
    const go = btn.dataset.notifGo || '';
    closePops();
    state.notifOpen = false;
    if (go === 'docker-stacks') {
      state.dockerTab = 'stacks';
      await openWin('docker');
    } else if (go === 'docker') {
      await openWin('docker');
    } else if (go === 'updatecenter') {
      await openWin('updatecenter');
    }
  }));
  document.getElementById('btn-cmd')?.addEventListener('click', openCommandPalette);
  document.getElementById('btn-top-cmd')?.addEventListener('click', openCommandPalette);
  document.querySelectorAll('[data-win-act]').forEach((btn) => btn.addEventListener('click', (e) => {
    e.stopPropagation();
    const act = btn.dataset.winAct;
    const winId = btn.dataset.winId || state.win;
    if (act === 'min') minimizeSpecificWin(winId);
    else if (act === 'close') closeSpecificWin(winId);
    else if (act === 'split') {
      if (isSplitMode()) exitSplitView(winId, false);
      else {
        state.win = winId;
        state.splitWin = null;
        state.winSnap = 'left';
        state.winMax = false;
        state.winPos = null;
        render();
        if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
      }
    } else if (act === 'max') {
      if (isSplitMode()) exitSplitView(winId, true);
      else {
        state.winMax = !state.winMax;
        state.winSnap = null;
        state.winPos = null;
        render();
        if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
      }
    }
  }));
  document.querySelectorAll('[data-split-pick]').forEach((btn) => btn.addEventListener('click', () => {
    openWinInSplit(btn.dataset.splitPick);
  }));
  document.getElementById('btn-split-exit')?.addEventListener('click', () => exitSplitView(state.win, false));
  bindSplitResizer();
  document.querySelectorAll('.win-bar').forEach((bar) => {
    bar.addEventListener('dblclick', (e) => {
      if (e.target.closest('.win-controls, button, a, input, select')) return;
      const winId = bar.dataset.winBar || state.win;
      if (isSplitMode()) exitSplitView(winId, true);
      else {
        state.winMax = !state.winMax;
        state.winSnap = null;
        state.winPos = null;
        render();
        if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
      }
    });
    bar.addEventListener('pointerdown', (e) => {
      if (e.button !== 0) return;
      if (e.target.closest('.win-controls, button, a, input, select')) return;
      if (window.innerWidth <= 760 || !state.win || state.splitWin) return;
      const winEl = bar.closest('.os-window');
      const wrapEl = document.getElementById('win-backdrop');
      if (!winEl || !wrapEl) return;

      const startX = e.clientX;
      const startY = e.clientY;
      const startRect = winEl.getBoundingClientRect();
      const wasDetached = state.winMax || !!state.winSnap;
      const floatW = Math.min(1200, Math.max(320, window.innerWidth - 48));
      const floatH = Math.min(820, Math.max(260, window.innerHeight - 140));
      let offsetX = startX - startRect.left;
      let offsetY = startY - startRect.top;
      let dragging = false;
      let snapZone = null;
      let lastX = startRect.left;
      let lastY = startRect.top;

      const onMove = (ev) => {
        const dx = ev.clientX - startX;
        const dy = ev.clientY - startY;
        if (!dragging) {
          if (Math.hypot(dx, dy) <= 6) return;
          dragging = true;
          document.body.classList.add('win-dragging');
          if (wasDetached) {
            const relX = Math.max(0.1, Math.min(0.9, (startX - startRect.left) / Math.max(1, startRect.width)));
            offsetX = relX * floatW;
            offsetY = Math.min(28, Math.max(10, startY - startRect.top));
            wrapEl.classList.remove('maximized', 'split-view', 'snap-left', 'snap-right', 'with-rail', 'compact-rail');
            wrapEl.querySelector('.split-picker')?.remove();
            winEl.classList.remove('maximized', 'is-split');
          }
          winEl.classList.add('is-positioned');
          winEl.style.width = `${floatW}px`;
          winEl.style.height = `${floatH}px`;
        }
        ev.preventDefault();
        lastX = ev.clientX - offsetX;
        lastY = Math.max(44, ev.clientY - offsetY);
        winEl.style.left = `${Math.round(lastX)}px`;
        winEl.style.top = `${Math.round(lastY)}px`;
        snapZone = detectSnapZone(ev.clientX, ev.clientY);
        showSnapGhost(snapZone);
      };

      const finish = () => {
        window.removeEventListener('pointermove', onMove);
        window.removeEventListener('pointerup', finish);
        window.removeEventListener('pointercancel', finish);
        removeSnapGhost();
        document.body.classList.remove('win-dragging');
        if (!dragging) return;
        suppressBackdropClick = true;
        setTimeout(() => { suppressBackdropClick = false; }, 0);
        if (snapZone === 'top') {
          state.winMax = true;
          state.winSnap = null;
          state.winPos = null;
        } else if (snapZone === 'left' || snapZone === 'right') {
          state.winSnap = snapZone;
          state.winMax = false;
          state.winPos = null;
        } else {
          state.winMax = false;
          state.winSnap = null;
          state.winPos = clampWinPos(lastX, lastY, floatW, floatH);
        }
        render();
        if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
      };

      window.addEventListener('pointermove', onMove);
      window.addEventListener('pointerup', finish);
      window.addEventListener('pointercancel', finish);
    });
  });
  document.getElementById('win-backdrop')?.addEventListener('click', (e) => {
    if (e.target.id !== 'win-backdrop' || suppressBackdropClick || isSplitMode()) return;
    closeWin();
  });
  const dockWrap = document.getElementById('dock-wrap');
  const dockHotzone = document.getElementById('dock-hotzone');
  if (dockRevealTimer) { clearTimeout(dockRevealTimer); dockRevealTimer = null; }
  const showDock = () => {
    if (dockRevealTimer) { clearTimeout(dockRevealTimer); dockRevealTimer = null; }
    if (dockWrap?.classList.contains('hidden-dock')) dockWrap.classList.add('revealed');
  };
  const hideDockSoon = () => {
    if (dockRevealTimer) clearTimeout(dockRevealTimer);
    dockRevealTimer = setTimeout(() => {
      dockWrap?.classList.remove('revealed');
      dockRevealTimer = null;
    }, 320);
  };
  dockHotzone?.addEventListener('pointerenter', showDock);
  dockHotzone?.addEventListener('mouseenter', showDock);
  dockHotzone?.addEventListener('pointerleave', hideDockSoon);
  dockHotzone?.addEventListener('mouseleave', hideDockSoon);
  dockWrap?.addEventListener('pointerenter', showDock);
  dockWrap?.addEventListener('mouseenter', showDock);
  dockWrap?.addEventListener('pointerleave', hideDockSoon);
  dockWrap?.addEventListener('mouseleave', hideDockSoon);
  const more = document.getElementById('dock-more');
  if (more) more.addEventListener('click', () => {
    more.ariaExpanded = String(more.ariaExpanded !== 'true');
  });
  document.querySelectorAll('[data-dock]').forEach((b) => {
    b.addEventListener('click', () => {
      closePops();
      if (more && more.ariaExpanded === 'true') {
        if (b.closest('#dock-tools')) more.focus();
        more.ariaExpanded = 'false';
      }
      const d = b.dataset.dock;
      if (d === 'desktop') minimizeWin();
      else if (isWinVisible(d)) minimizeSpecificWin(d);
      else if (isSplitDesktop()) openWinInSplit(d);
      else openWin(d);
    });
    const d = b.dataset.dock;
    if (d && d !== 'desktop') {
      b.addEventListener('contextmenu', (e) => {
        e.preventDefault();
        e.stopPropagation();
        const isOpenOrMin = isWinVisible(d) || !!state.minimized[d] || (d === 'terminal' && !!runtime.termWS) || (d === 'vnc' && !!runtime.novncRFB);
        openCtxMenu(e.clientX, e.clientY, [
          { label: 'Aç', icon: 'play', onClick: () => { closePops(); openWin(d, false); } },
          { label: 'Tam Ekran Aç', icon: 'maximize', onClick: () => { closePops(); openWin(d, true); } },
          window.innerWidth > 760 ? { label: 'Sola Yasla (Yan Yana)', icon: 'columns', onClick: () => { closePops(); snapWin(d, 'left'); } } : null,
          window.innerWidth > 760 ? { label: 'Sağa Yasla (Yan Yana)', icon: 'columns', onClick: () => { closePops(); snapWin(d, 'right'); } } : null,
          isOpenOrMin ? { sep: true } : null,
          isOpenOrMin ? { label: 'Kapat', icon: 'close', danger: true, onClick: () => { closePops(); closeSpecificWin(d); } } : null,
        ]);
      });
    }
  });
  document.querySelectorAll('[data-open-win]').forEach((b) => b.addEventListener('click', () => { closePops(); openWin(b.dataset.openWin); }));
  document.querySelectorAll('[data-open-dock-edit]').forEach((b) => b.addEventListener('click', () => {
    closePops();
    closeWin();
    state.desktopEdit = true;
    state.dockEditOpen = true;
    render();
    requestAnimationFrame(() => document.getElementById('dock-editor')?.scrollIntoView({ block: 'nearest' }));
  }));
  document.getElementById('btn-refresh-app')?.addEventListener('click', async () => {
    await loadCoreData();
    if (state.win === 'docker') await loadResources();
    render();
    toast('Yenilendi');
  });
  document.getElementById('btn-lock')?.addEventListener('click', () => lockScreen());
  document.getElementById('btn-logout')?.addEventListener('click', () => logoutCurrentSession());
}

async function logoutCurrentSession() {
  try {
    await logoutOnServer();
  } catch (err) {
    toast('Çıkış yapılamadı: ' + (err?.message || 'sunucu yanıt vermedi') + ' — tekrar deneyin', 'err');
    return;
  }
  dropLocalSession();
}

let touchReorder = null;

function bindTouchReorder(el, kind, key) {
  if (!el || el.dataset.touchReorderBound === '1') return;
  el.dataset.touchReorderBound = '1';
  const selector = kind === 'app' ? '.app-tile[data-app-key]' : '.widget[data-widget-id]';
  const keyField = kind === 'app' ? 'appKey' : 'widgetId';

  const cleanup = (d = touchReorder) => {
    if (!d) return;
    if (d.timer) { clearTimeout(d.timer); d.timer = null; }
    if (d.ghost) { d.ghost.remove(); d.ghost = null; }
    if (d.blockTouch) { document.removeEventListener('touchmove', d.blockTouch, { passive: false }); d.blockTouch = null; }
    if (d.onMove) window.removeEventListener('pointermove', d.onMove, true);
    if (d.onUp) window.removeEventListener('pointerup', d.onUp, true);
    if (d.onCancel) window.removeEventListener('pointercancel', d.onCancel, true);
    if (d.onBlur) window.removeEventListener('blur', d.onBlur, true);
    document.querySelectorAll('.dragging, .drag-target').forEach((n) => n.classList.remove('dragging', 'drag-target'));
    document.body.classList.remove('touch-reordering');
    if (touchReorder === d) touchReorder = null;
  };
  const cancel = (d) => {
    if (!d) return;
    if (d.timer) { clearTimeout(d.timer); d.timer = null; }
    const ghost = d.ghost;
    const bt = d.blockTouch;
    const onMove = d.onMove, onUp = d.onUp, onCancel = d.onCancel, onBlur = d.onBlur;
    d.ghost = null; d.blockTouch = null; d.onMove = d.onUp = d.onCancel = d.onBlur = null;
    if (ghost) ghost.remove();
    if (bt) document.removeEventListener('touchmove', bt, { passive: false });
    if (onMove) window.removeEventListener('pointermove', onMove, true);
    if (onUp) window.removeEventListener('pointerup', onUp, true);
    if (onCancel) window.removeEventListener('pointercancel', onCancel, true);
    if (onBlur) window.removeEventListener('blur', onBlur, true);
    document.querySelectorAll('.dragging, .drag-target').forEach((n) => n.classList.remove('dragging', 'drag-target'));
    document.body.classList.remove('touch-reordering');
    if (touchReorder === d) touchReorder = null;
  };

  const animateReorder = (d, target) => {
    const parent = el.parentElement;
    if (!parent || !el.parentElement) return;
    const kids = [...parent.children].filter((k) => k === el || k.matches(selector));
    const firstRects = new Map(kids.map((k) => [k, k.getBoundingClientRect()]));
    const elIdx = kids.indexOf(el);
    const tIdx = kids.indexOf(target);
    if (elIdx < 0 || tIdx < 0) return;
    if (tIdx < elIdx) parent.insertBefore(el, target);
    else parent.insertBefore(el, target.nextSibling);
    for (const k of kids) {
      if (k === el) continue;
      const a = firstRects.get(k);
      const b = k.getBoundingClientRect();
      const dx = a.left - b.left;
      const dy = a.top - b.top;
      if (Math.abs(dx) < 0.5 && Math.abs(dy) < 0.5) continue;
      k.style.transition = 'none';
      k.style.transform = `translate(${dx}px, ${dy}px)`;
      k.classList.add('drag-shifting');
      requestAnimationFrame(() => requestAnimationFrame(() => { k.style.transform = ''; }));
      setTimeout(() => { k.classList.remove('drag-shifting'); k.style.transition = ''; }, 230);
    }
  };

  el.addEventListener('pointerdown', (e) => {
    if (!state.desktopEdit || touchReorder) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    const inner = e.target.closest('button, input, select, textarea');
    if (inner && inner !== el && !inner.classList.contains('tile-main')) return;
    el.dataset.touchEditTs = String(Date.now());
    const rect = el.getBoundingClientRect();
    const d = {
      kind, key, el, pointerId: e.pointerId, pointerType: e.pointerType,
      x: e.clientX, y: e.clientY, baseX: rect.left, baseY: rect.top,
      grabX: e.clientX - rect.left, grabY: e.clientY - rect.top,
      active: false, lastTargetKey: '', timer: null, ghost: null, blockTouch: null,
      onMove: null, onUp: null, onCancel: null, onBlur: null,
    };
    touchReorder = d;

    d.onMove = (ev) => {
      if (touchReorder !== d || ev.pointerId !== d.pointerId) return;
      if (!d.active) {
        if (Math.hypot(ev.clientX - d.x, ev.clientY - d.y) > 12) cancel(d);
        return;
      }
      ev.preventDefault();
      if (d.ghost) {
        const tx = ev.clientX - d.grabX - d.baseX;
        const ty = ev.clientY - d.grabY - d.baseY;
        d.ghost.style.transform = `translate(${tx}px, ${ty}px) scale(1.04)`;
      }
      const under = document.elementFromPoint(ev.clientX, ev.clientY);
      const target = under?.closest(selector);
      if (target && target !== el) {
        const tk = target.dataset[keyField];
        if (tk && tk !== d.lastTargetKey) {
          animateReorder(d, target);
          d.lastTargetKey = tk;
        }
      }
    };

    const finish = (ev, commit) => {
      if (!touchReorder || touchReorder !== d) return;
      if (ev && ev.pointerId !== undefined && ev.pointerId !== d.pointerId) return;
      const wasActive = d.active;
      const targetKey = d.lastTargetKey;
      cleanup(d);
      if (!wasActive) return;
      if (!commit || !targetKey || targetKey === key) return;
      el.dataset.touchDraggedAt = String(Date.now());
      if (kind === 'app') {
        const fullKeys = allDesktopAppItems().map((it) => it.key);
        persistPrefs({ app_order: reorderList(fullKeys, key, targetKey) });
      } else {
        persistPrefs({ widget_order: reorderList(orderedWidgetIds(), key, targetKey) });
      }
    };
    d.onUp = (ev) => finish(ev, true);
    d.onCancel = (ev) => { if (ev.pointerId === d.pointerId) finish(ev, false); };
    d.onBlur = () => finish(null, false);

    window.addEventListener('pointermove', d.onMove, { capture: true, passive: false });
    window.addEventListener('pointerup', d.onUp, true);
    window.addEventListener('pointercancel', d.onCancel, true);
    window.addEventListener('blur', d.onBlur, true);

    const activate = () => {
      if (touchReorder !== d) return;
      d.active = true;
      el.classList.add('dragging');
      document.body.classList.add('touch-reordering');
      const ghost = el.cloneNode(true);
      ghost.classList.remove('dragging', 'drag-target', 'is-editing');
      ghost.classList.add('touch-drag-ghost');
      ghost.style.width = `${rect.width}px`;
      ghost.style.height = `${rect.height}px`;
      ghost.style.left = `${rect.left}px`;
      ghost.style.top = `${rect.top}px`;
      document.body.appendChild(ghost);
      d.ghost = ghost;
      d.blockTouch = (ev) => { if (d.active) ev.preventDefault(); };
      document.addEventListener('touchmove', d.blockTouch, { passive: false });
      if (navigator.vibrate) navigator.vibrate(15);
    };
    if (e.pointerType === 'mouse') activate();
    else d.timer = setTimeout(activate, 320);
  });

  el.addEventListener('dragstart', (e) => {
    if (state.desktopEdit) { e.preventDefault(); e.stopImmediatePropagation(); }
  }, true);
  el.addEventListener('contextmenu', (e) => {
    if (state.desktopEdit && (touchReorder?.el === el || Date.now() - Number(el.dataset.touchEditTs || 0) < 900)) {
      e.preventDefault();
      e.stopImmediatePropagation();
    }
  }, true);
  el.addEventListener('click', (e) => {
    const at = Number(el.dataset.touchDraggedAt || 0);
    if (at && Date.now() - at < 400) { e.preventDefault(); e.stopImmediatePropagation(); }
  }, true);
}

let desktopEditGuardsBound = false;
function bindDesktopEditGuards() {
  if (desktopEditGuardsBound) return;
  desktopEditGuardsBound = true;
  const allowed = (e) => e.target.closest('.edit-mode-bar, #btn-restore-widgets, [data-hide-widget], [data-fav-key]');
  const interactive = (e) => e.target.closest('#desktop-canvas .app-tile[data-app-key], #desktop-canvas .widget, .app-tile[data-app-key], .widget');
  document.addEventListener('click', (e) => {
    if (!state.desktopEdit || allowed(e) || !interactive(e)) return;
    e.preventDefault();
    e.stopPropagation();
  }, true);
  document.addEventListener('contextmenu', (e) => {
    if (!state.desktopEdit || allowed(e) || !interactive(e)) return;
    e.preventDefault();
    e.stopPropagation();
  }, true);
}

function saveDockLayout(layout, mobileView) {
  persistPrefs(mobileView ? { dock_order: layout.bar, dock_hub: layout.hub } : { dock_order: layout.bar, dock_hub: [] });
}

function moveDockItem(section, id, dir) {
  const mobileView = window.matchMedia('(max-width: 760px)').matches;
  const layout = resolveDockLayout(state.prefs, state.isAdmin, mobileView);
  const list = section === 'hub' ? layout.hub : layout.bar;
  const idx = list.indexOf(id);
  if (idx < 0) return;
  const swap = idx + dir;
  if (swap < 0 || swap >= list.length) return;
  if (section === 'bar' && swap === 0) return;
  [list[idx], list[swap]] = [list[swap], list[idx]];
  saveDockLayout(layout, mobileView);
}

function transferDockItem(id, fromSection, targetSection) {
  const mobileView = window.matchMedia('(max-width: 760px)').matches;
  const layout = resolveDockLayout(state.prefs, state.isAdmin, mobileView);
  if (id === 'desktop') return;
  const from = fromSection === 'hub' ? layout.hub : layout.bar;
  const to = targetSection === 'hub' ? layout.hub : layout.bar;
  if (from.indexOf(id) < 0) return;
  if (targetSection === 'bar' && layout.bar.length >= DOCK_MOBILE_BAR_MAX) {
    toast(`Alt barda en fazla ${DOCK_MOBILE_BAR_MAX} simge olabilir`);
    return;
  }
  from.splice(from.indexOf(id), 1);
  if (!to.includes(id)) to.push(id);
  saveDockLayout(layout, mobileView);
}

function dropDockItem(source, target) {
  if (!source || !target || source.section !== target.section || source.id === target.id) return;
  const mobileView = window.matchMedia('(max-width: 760px)').matches;
  const layout = resolveDockLayout(state.prefs, state.isAdmin, mobileView);
  const list = source.section === 'hub' ? layout.hub : layout.bar;
  const from = list.indexOf(source.id);
  const to = list.indexOf(target.id);
  if (from < 0 || to < 0) return;
  if (source.section === 'bar' && (source.id === 'desktop' || target.id === 'desktop')) return;
  const [moved] = list.splice(from, 1);
  const insertAt = list.indexOf(target.id);
  list.splice(insertAt < 0 ? to : insertAt, 0, moved);
  saveDockLayout(layout, mobileView);
}

function bindDesktopEvents() {
  bindDesktopEditGuards();
  // ---- Desktop Edit Mode controls & Drag-and-Drop ----
  const $desktopCanvas = document.getElementById('desktop-canvas');
  if (state.desktopEdit && $desktopCanvas) {
    $desktopCanvas.addEventListener('click', (e) => {
      if (e.target.closest('[data-hide-widget], .edit-mode-bar, #btn-restore-widgets, [data-fav-key]')) return;
      if (e.target.closest('.widget, .app-tile[data-app-key]')) {
        e.preventDefault();
        e.stopPropagation();
      }
    }, true);
  }
  document.querySelectorAll('.edit-mode-bar [data-set-desktop-iconsize]').forEach((b) => b.addEventListener('click', (e) => {
    e.preventDefault(); e.stopPropagation();
    const sz = b.dataset.setDesktopIconsize || 'md';
    persistPrefs({ desktop_icon_size: sz });
    toast(`Uygulama boyutu: ${sz === 'sm' ? 'Küçük (4 sütun)' : (sz === 'lg' ? 'Büyük (2 sütun)' : 'Normal (3 sütun)')}`);
  }));
  document.getElementById('btn-edit-done')?.addEventListener('click', () => toggleDesktopEdit(false));
  document.getElementById('btn-edit-add-widget')?.addEventListener('click', () => openWidgetModal());
  document.getElementById('btn-edit-dock')?.addEventListener('click', () => {
    state.dockEditOpen = !state.dockEditOpen;
    render();
  });
  document.getElementById('btn-dock-reset')?.addEventListener('click', () => {
    const mobileView = window.matchMedia('(max-width: 760px)').matches;
    persistPrefs(mobileView ? { dock_order: [], dock_hub: [] } : { dock_order: [], dock_hub: [] });
    toast('Dock düzeni varsayılana döndü');
  });
  document.querySelectorAll('#dock-editor .dock-edit-item').forEach((el) => {
    const id = el.dataset.dockId;
    const section = el.dataset.dockSection;
    el.querySelectorAll('[data-dock-move]').forEach((btn) => btn.addEventListener('click', (e) => {
      e.preventDefault(); e.stopPropagation();
      moveDockItem(section, id, btn.dataset.dockMove === 'up' ? -1 : 1);
    }));
    el.querySelector('[data-dock-transfer]')?.addEventListener('click', (e) => {
      e.preventDefault(); e.stopPropagation();
      transferDockItem(id, section, e.currentTarget.dataset.dockTransfer);
    });
    if (el.getAttribute('draggable') !== 'true') return;
    el.addEventListener('dragstart', (e) => {
      dockEditDrag = { id, section };
      e.dataTransfer.effectAllowed = 'move';
      try { e.dataTransfer.setData('text/plain', `dock:${id}`); } catch {}
      el.classList.add('dragging');
    });
    el.addEventListener('dragend', () => { dockEditDrag = null; el.classList.remove('dragging'); });
    el.addEventListener('dragover', (e) => {
      if (!dockEditDrag || dockEditDrag.section !== section || dockEditDrag.id === id) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
      el.classList.add('drag-target');
    });
    el.addEventListener('dragleave', () => el.classList.remove('drag-target'));
    el.addEventListener('drop', (e) => {
      if (!dockEditDrag || dockEditDrag.section !== section || dockEditDrag.id === id) return;
      e.preventDefault();
      const source = dockEditDrag;
      dockEditDrag = null;
      document.querySelectorAll('.dock-edit-item .drag-target, .dock-edit-item.dragging').forEach((x) => x.classList.remove('drag-target', 'dragging'));
      dropDockItem(source, { id, section });
    });
  });
  document.getElementById('btn-widgets-expand')?.addEventListener('click', () => {
    state.widgetsExpanded = !state.widgetsExpanded;
    try { localStorage.setItem('hc-widgets-expanded', state.widgetsExpanded ? '1' : '0'); } catch {}
    render();
    requestAnimationFrame(() => document.getElementById('btn-widgets-expand')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }));
  });
  document.getElementById('btn-edit-reset')?.addEventListener('click', () => {
    persistPrefs({ widget_order: [], hidden_widgets: [], app_order: [], show_widgets: true });
    toast('Masaüstü düzeni sıfırlandı');
  });
  document.getElementById('btn-edit-show-hidden')?.addEventListener('click', () => {
    persistPrefs({ hidden_widgets: [], show_widgets: true });
    toast('Tüm widget’lar geri getirildi');
  });
  document.getElementById('btn-restore-widgets')?.addEventListener('click', () => {
    persistPrefs({ hidden_widgets: [], show_widgets: true });
    toast('Tüm widget’lar geri getirildi');
  });
  // Avoid duplicate hide/drag listeners on custom widgets (handled inside bindCustomWidgetCardEvents)
  document.querySelectorAll('.widget[data-widget-id]:not([data-custom-widget-id]) [data-hide-widget]').forEach((btn) => {
    btn.addEventListener('click', (e) => {
      e.preventDefault(); e.stopPropagation();
      const wid = btn.dataset.hideWidget;
      const nextHidden = Array.from(new Set([...(state.prefs.hidden_widgets || []), wid]));
      persistPrefs({ hidden_widgets: nextHidden });
      toast('Widget gizlendi');
    });
  });

  if (state.desktopEdit) {
    const clearDragVisuals = () => {
      document.querySelectorAll('.dragging, .drag-target').forEach((el) => el.classList.remove('dragging', 'drag-target'));
    };
    document.querySelectorAll('.widget[data-widget-id]:not([data-custom-widget-id])').forEach((el) => {
      const wid = el.dataset.widgetId;
      el.addEventListener('dragstart', (e) => {
        dragState = { kind: 'widget', key: wid };
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', `widget:${wid}`); } catch {}
        el.classList.add('dragging');
      });
      el.addEventListener('dragend', () => { dragState = null; clearDragVisuals(); });
      el.addEventListener('dragover', (e) => {
        if (dragState?.kind !== 'widget' || dragState.key === wid) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        el.classList.add('drag-target');
      });
      el.addEventListener('dragleave', (e) => {
        if (!el.contains(e.relatedTarget)) el.classList.remove('drag-target');
      });
      el.addEventListener('drop', (e) => {
        if (dragState?.kind !== 'widget' || dragState.key === wid) return;
        e.preventDefault();
        const nextOrder = reorderList(orderedWidgetIds(), dragState.key, wid);
        dragState = null;
        clearDragVisuals();
        persistPrefs({ widget_order: nextOrder });
      });
    });

    document.querySelectorAll('.app-tile[data-app-key]').forEach((el) => {
      const key = el.dataset.appKey;
      el.addEventListener('dragstart', (e) => {
        dragState = { kind: 'app', key };
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', `app:${key}`); } catch {}
        el.classList.add('dragging');
      });
      el.addEventListener('dragend', () => { dragState = null; clearDragVisuals(); });
      el.addEventListener('dragover', (e) => {
        if (dragState?.kind !== 'app' || dragState.key === key) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        el.classList.add('drag-target');
      });
      el.addEventListener('dragleave', (e) => {
        if (!el.contains(e.relatedTarget)) el.classList.remove('drag-target');
      });
      el.addEventListener('drop', (e) => {
        if (dragState?.kind !== 'app' || dragState.key === key) return;
        e.preventDefault();
        const fullKeys = allDesktopAppItems().map((it) => it.key);
        const nextOrder = reorderList(fullKeys, dragState.key, key);
        dragState = null;
        clearDragVisuals();
        persistPrefs({ app_order: nextOrder });
      });
    });

    // Dokunmatik: uzun basıp sürükleyerek sıralama (mobil/tablet).
    document.querySelectorAll('.widget[data-widget-id]').forEach((el) => bindTouchReorder(el, 'widget', el.dataset.widgetId));
    document.querySelectorAll('.app-tile[data-app-key]').forEach((el) => bindTouchReorder(el, 'app', el.dataset.appKey));
  }

  // ---- Comprehensive Right-Click Context Menus ----
  // 0. Desktop Widgets (system & custom)
  document.querySelectorAll('.widget[data-custom-widget-id]').forEach((el) => bindCustomWidgetCardEvents(el));
  document.querySelectorAll('.widget[data-widget-id]:not([data-custom-widget-id])').forEach((wEl) => {
    wEl.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const wid = wEl.dataset.widgetId;
      openCtxMenu(e.clientX, e.clientY, [
        { label: 'Detayları Aç', icon: 'activity', onClick: () => openWin(WIDGET_DETAIL_WIN[wid] || 'system') },
        { label: state.desktopEdit ? 'Düzenleme Modunu Bitir' : 'Konumları Düzenle', icon: 'sliders', onClick: () => toggleDesktopEdit() },
        { sep: true },
        { label: 'Bu Widget’ı Gizle', icon: 'eye', onClick: () => {
          const nextHidden = Array.from(new Set([...(state.prefs.hidden_widgets || []), wid]));
          persistPrefs({ hidden_widgets: nextHidden });
          toast('Widget gizlendi');
        } },
        { label: 'Tüm Widget’ları Gizle', icon: 'trash', danger: true, onClick: () => persistPrefs({ show_widgets: false }) },
      ]);
    });
  });
  // 1. Desktop Docker app tiles
  document.querySelectorAll('[data-ctx-cid]').forEach((tile) => {
    tile.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      if (!state.isAdmin) return;
      const c = state.containers.find((x) => x.id === tile.dataset.ctxCid);
      if (!c) return;
      const key = `docker:${c.name}`;
      const label = ((state.prefs.app_overrides || {})[key]?.name) || c.name;
      const items = containerCtxItems(c, { desktop: true, onEdit: () => openAppEditModal(key, { name: c.name, url: c.proxy_url || (c.web_port ? appURL(c.web_port, c) : ''), ...guessContainerMeta(c.name, c.image) }) });
      openCtxMenu(e.clientX, e.clientY, [favoriteCtxItem(key, label), hideAppCtxItem(key, label), ...items]);
    });
  });
  // 2. Desktop built-in OS app tiles
  document.querySelectorAll('.app-tile[data-app-key^="os:"]').forEach((tile) => {
    tile.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const key = tile.dataset.appKey;
      const w = key.slice(3);
      const label = tile.dataset.ovLabel || w;
      openCtxMenu(e.clientX, e.clientY, [
        favoriteCtxItem(key, label),
        hideAppCtxItem(key, label),
        { label: 'Aç', icon: 'play', onClick: () => openWin(w, false) },
        { label: 'Tam Ekran Aç', icon: 'maximize', onClick: () => openWin(w, true) },
        { label: 'Uygulamayı Düzenle', icon: 'edit', onClick: () => openAppEditModal(key, { name: tile.dataset.ovLabel, icon: tile.dataset.ovIc, tone: tile.dataset.ovTone }) },
        { sep: true },
        { label: state.desktopEdit ? 'Düzenleme Modunu Bitir' : 'Konumları Düzenle', icon: 'sliders', onClick: () => toggleDesktopEdit() },
      ]);
    });
  });
  // 2b. NPM external app tiles
  document.querySelectorAll('.app-tile[data-app-key^="npm:"]').forEach((tile) => {
    tile.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const domain = tile.dataset.npmDomain || tile.dataset.appKey.slice(4);
      const label = tile.dataset.ovLabel || domain;
      openCtxMenu(e.clientX, e.clientY, [
        favoriteCtxItem(tile.dataset.appKey, label),
        hideAppCtxItem(tile.dataset.appKey, label),
        { label: 'Aç', icon: 'external', href: `https://${domain}` },
        { label: 'Uygulamayı Düzenle', icon: 'edit', onClick: () => openAppEditModal(tile.dataset.appKey, { name: label, url: `https://${domain}`, icon: tile.dataset.ovIc, tone: tile.dataset.ovTone }) },
        { label: 'URL Kopyala', icon: 'copy', onClick: () => { navigator.clipboard?.writeText(`https://${domain}`); toast('URL kopyalandı'); } },
        { label: state.desktopEdit ? 'Düzenleme Modunu Bitir' : 'Konumları Düzenle', icon: 'sliders', onClick: () => toggleDesktopEdit() },
      ]);
    });
  });
  // 3. Desktop Bookmark tiles
  document.querySelectorAll('[data-ctx-bm]').forEach((tile) => {
    tile.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const bm = state.bookmarks.find((x) => x.id === tile.dataset.ctxBm);
      if (!bm) return;
      const key = `bm:${bm.id}`;
      const label = ((state.prefs.app_overrides || {})[key]?.name) || bm.name;
      openCtxMenu(e.clientX, e.clientY, [
        favoriteCtxItem(key, label),
        hideAppCtxItem(key, label),
        { label: 'Yeni Sekmede Aç', icon: 'external', href: bm.url },
        { label: 'Düzenle', icon: 'edit', onClick: () => openBookmarkModal(bm) },
        { label: 'URL Kopyala', icon: 'copy', onClick: () => { navigator.clipboard?.writeText(bm.url); toast('URL kopyalandı'); } },
        { label: state.desktopEdit ? 'Düzenleme Modunu Bitir' : 'Konumları Düzenle', icon: 'sliders', onClick: () => toggleDesktopEdit() },
        { sep: true },
        { label: 'Sil', icon: 'trash', danger: true, onClick: async () => {
          try { await api(`/api/bookmarks/${encodeURIComponent(bm.id)}`, { method: 'DELETE' }); toast('Kısayol silindi'); await loadCoreData(); render(); }
          catch (err) { toast(err.message, 'err'); }
        } },
      ]);
    });
  });
  // 4. Desktop empty canvas
  $desktopCanvas?.addEventListener('contextmenu', (e) => {
    if (e.target.closest('.app-tile, .widget, input, button, a, .edit-mode-bar, .widget-restore-bar')) return;
    e.preventDefault(); e.stopPropagation();
    openDesktopCtxMenu(e.clientX, e.clientY);
  });
  document.querySelectorAll('[data-dfilter]').forEach((b) => b.addEventListener('click', () => {
    state.desktopFilter = b.dataset.dfilter;
    state.appQuery = '';
    render();
  }));
  const appsCatTrigger = document.getElementById('apps-cat-trigger');
  const appsCatDialog = document.getElementById('apps-cat-dialog');
  appsCatTrigger?.addEventListener('click', () => {
    if (!appsCatDialog || appsCatDialog.open) return;
    appsCatDialog.showModal();
    appsCatTrigger.setAttribute('aria-expanded', 'true');
    appsCatDialog.querySelector('.apps-sheet-item.is-active')?.focus();
  });
  appsCatDialog?.addEventListener('click', (e) => {
    if (e.target === appsCatDialog) appsCatDialog.close();
  });
  appsCatDialog?.querySelector('[data-apps-cat-close]')?.addEventListener('click', () => appsCatDialog.close());
  appsCatDialog?.addEventListener('close', () => appsCatTrigger?.setAttribute('aria-expanded', 'false'));
  document.querySelectorAll('[data-fav-key]').forEach((b) => b.addEventListener('click', (e) => {
    e.preventDefault();
    e.stopPropagation();
    toggleFavoriteApp(b.dataset.favKey, b.dataset.favLabel || '');
  }));
  const appsSearch = document.getElementById('apps-search');
  if (appsSearch) {
    appsSearch.addEventListener('input', () => {
      state.appQuery = appsSearch.value;
      render();
      requestAnimationFrame(() => {
        const el = document.getElementById('apps-search');
        if (!el) return;
        el.focus();
        try { el.setSelectionRange(el.value.length, el.value.length); } catch {}
      });
    });
    appsSearch.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && state.appQuery) {
        e.preventDefault();
        e.stopPropagation();
        state.appQuery = '';
        render();
      }
    });
  }
  document.querySelectorAll('[data-apps-search-clear]').forEach((b) => b.addEventListener('click', (e) => {
    e.preventDefault();
    e.stopPropagation();
    state.appQuery = '';
    render();
  }));
  document.querySelectorAll('[data-apps-sort]').forEach((b) => b.addEventListener('click', () => {
    const alpha = b.dataset.appsSort === 'alpha';
    if (state.appAlphaSort === alpha) return;
    state.appAlphaSort = alpha;
    try { localStorage.setItem('hc-apps-alpha', alpha ? '1' : '0'); } catch {}
    render();
  }));
  document.getElementById('btn-hidden-apps')?.addEventListener('click', () => {
    state.hiddenAppsOpen = !state.hiddenAppsOpen;
    render();
  });
  document.getElementById('btn-close-hidden-apps')?.addEventListener('click', () => {
    state.hiddenAppsOpen = false;
    render();
  });
  document.getElementById('btn-show-all-apps')?.addEventListener('click', () => {
    state.hiddenAppsOpen = false;
    persistPrefs({ hidden_apps: [] });
    toast('Gizli uygulamalar gösterildi');
  });
}

export { $toastRoot, $wpLayer, bindDesktopEvents, bindShellEvents, closeSpecificWin, deleteCustomWidget, dockItem, loadVisibleWidgetData, normalizeIdList, normalizeWidgetIdList, openBookmarkModal, openCommandPalette, openCtxMenu, openDesktopCtxMenu, openTextCtxMenu, openWidgetModal, openWin, removeCtxMenu, renderAccountMenu, renderClockPopover, renderControlCenter, renderDesktop, renderNotifCenter, renderOSWindow, renderTopbarAppMenu, startPolling, stopPolling, toggleDesktopEdit };
