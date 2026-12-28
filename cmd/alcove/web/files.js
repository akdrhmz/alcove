import { api, choiceDialog, closeModal, confirmDialog, copyText, dropLocalSession, pollJobsNow, promptDialog, render, showModal, startFastJobPoll, toast, trimLocalJobs, updateJobsUI } from "./app.js?v=pkg232";
import { deleteCloudRemote, openAddCloudModal, openCloudManagerModal, openEditCloudModal, openOpenlistVisibilityModal, renameCloudRemote } from "./cloud.js?v=pkg232";
import { openCtxMenu, openWin, stopPolling } from "./desktop.js?v=pkg232";
import { disconnectTerminalWS, disposeXterm } from "./remote.js?v=pkg232";
import { persistPrefs } from "./settings.js?v=pkg232";
import { esc, fmtBytes, fmtDate, fmtRate, isWinVisible, meterCls, runtime, state, t, uiLocale } from "./state.js?v=pkg232";
import { fileVisualIcon, icon } from "/icons.js?v=pkg232";
import { qrSVG } from "/qr.js?v=pkg232";

function toggleFilesView() {
  const view = state.filesView === 'grid' ? 'list' : 'grid';
  state.filesView = view;
  persistPrefs({ files_view: view });
}

function applyFilesIconSizeCSS(px) {
  const sz = Math.max(44, Math.min(96, Number(px) || 60));
  const cardMin = Math.max(96, Math.round(sz + 58));
  document.documentElement.style.setProperty('--files-icon-size', `${sz}px`);
  document.documentElement.style.setProperty('--files-card-min', `${cardMin}px`);
}

function isCloudFiles() {
  return state.filesSource?.type === 'cloud' && !!state.filesSource.remote;
}

function diskLabel(mount) {
  if (!mount || mount === '/') return 'Sistem (/)';
  const parts = String(mount).split('/').filter(Boolean);
  return parts.pop() || mount;
}

function activeMount() {
  return isCloudFiles() ? '' : (state.filesSource?.mount || '');
}

function isExternalMount(mount = activeMount()) {
  if (!mount) return false;
  const root = (state.filesRoot || '').replace(/\/+$/, '');
  return !root || mount.replace(/\/+$/, '') !== root;
}

function isSysUnlocked() {
  if (!state.sysUnlockedUntil) return false;
  if (Date.now() >= state.sysUnlockedUntil) {
    state.sysUnlockedUntil = 0;
    return false;
  }
  return true;
}

function sysUnlockRemainingMin() {
  return Math.max(1, Math.ceil(((state.sysUnlockedUntil || 0) - Date.now()) / 60000));
}

function isReadOnlyMount(mount = activeMount()) {
  return !isCloudFiles() && mount === '/' && !isSysUnlocked();
}

function toggleSidebarSection(key) {
  if (!state.filesSidebarCollapsed) {
    state.filesSidebarCollapsed = { places: false, recent: false, cloud: false, devices: false };
  }
  state.filesSidebarCollapsed[key] = !state.filesSidebarCollapsed[key];
  try { localStorage.setItem('hc_files_sb_collapsed', JSON.stringify(state.filesSidebarCollapsed)); } catch {}
  render();
}

function normPlacePath(raw) {
  const s = String(raw || '').replaceAll('\\', '/').trim();
  if (!s || s.includes('\0')) return '';
  if (s.split('/').some((seg) => seg === '..')) return '';
  const clean = s.replace(/^\/+|\/+$/g, '');
  return (clean === '.' ? '' : clean);
}

function buildOrderedPlaces() {
  const hiddenSet = new Set((state.prefs.hidden_places || []).map(normPlacePath).filter(Boolean));
  const seen = new Set();
  const combined = [];
  for (const pl of (Array.isArray(state.filesPlaces) ? state.filesPlaces : [])) {
    const p = normPlacePath(pl?.path);
    if (!p || seen.has(p) || hiddenSet.has(p)) continue;
    seen.add(p);
    combined.push({ path: p, name: pl.name || p.split('/').pop() || p, icon: pl.icon || 'folder', isPinned: false });
  }
  for (const raw of (Array.isArray(state.prefs.pinned_folders) ? state.prefs.pinned_folders : [])) {
    const p = normPlacePath(raw);
    if (!p || seen.has(p) || hiddenSet.has(p)) continue;
    seen.add(p);
    combined.push({ path: p, name: p.split('/').filter(Boolean).pop() || p, icon: 'pin', isPinned: true });
  }
  const order = (Array.isArray(state.prefs.places_order) ? state.prefs.places_order : []).map(normPlacePath).filter(Boolean);
  if (!order.length) return combined;
  const idxMap = new Map(order.map((p, i) => [p, i]));
  return combined
    .map((item, origIdx) => ({ item, origIdx, rank: idxMap.has(item.path) ? idxMap.get(item.path) : (10000 + origIdx) }))
    .sort((a, b) => a.rank - b.rank || a.origIdx - b.origIdx)
    .map((x) => x.item);
}

async function readTextCapped(resp, maxBytes) {
  // Stream the response and stop at maxBytes so an unbounded body is never
  // buffered in memory (server also caps with ?max=).
  if (!resp.body || typeof resp.body.getReader !== 'function') {
    const t = await resp.text();
    const sliced = t.slice(0, maxBytes);
    return { text: sliced, truncated: t.length > maxBytes };
  }
  const reader = resp.body.getReader();
  const chunks = [];
  let total = 0;
  let truncated = false;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if (total + value.length > maxBytes) {
        chunks.push(value.subarray(0, maxBytes - total));
        total = maxBytes;
        truncated = true;
        try { await reader.cancel(); } catch (_) {}
        break;
      }
      chunks.push(value);
      total += value.length;
    }
  } catch (_) {
    // Keep whatever was already read (e.g. stream cancelled by the limit).
  }
  const buf = new Uint8Array(total);
  let off = 0;
  for (const c of chunks) { buf.set(c, off); off += c.length; }
  return { text: new TextDecoder().decode(buf), truncated };
}

async function savePlacesOrder(orderedVisiblePaths) {
  const visibleSet = new Set(orderedVisiblePaths);
  const existingRest = (Array.isArray(state.prefs.places_order) ? state.prefs.places_order : [])
    .map(normPlacePath)
    .filter((p) => p && !visibleSet.has(p));
  const nextOrder = [...orderedVisiblePaths, ...existingRest].slice(0, 40);
  await persistPrefs({ places_order: nextOrder });
}

async function movePlaceItem(placePath, delta) {
  const list = buildOrderedPlaces().map((x) => x.path);
  const idx = list.indexOf(placePath);
  const target = idx + delta;
  if (idx < 0 || target < 0 || target >= list.length) return;
  const [moved] = list.splice(idx, 1);
  list.splice(target, 0, moved);
  await savePlacesOrder(list);
}

async function hidePlaceItem(item) {
  if (!item?.path) return;
  if (item.isPinned) {
    const nextPinned = (state.prefs.pinned_folders || []).filter((p) => normPlacePath(p) !== item.path);
    await persistPrefs({ pinned_folders: nextPinned });
    toast(`"${item.name}" hızlı erişimden kaldırıldı`);
    return;
  }
  const curHidden = (state.prefs.hidden_places || []).map(normPlacePath).filter(Boolean);
  if (!curHidden.includes(item.path)) {
    await persistPrefs({ hidden_places: [...curHidden, item.path].slice(0, 30) });
  }
  toast(`"${item.name}" gizlendi`);
}

async function addPlacePath(raw) {
  const p = normPlacePath(raw);
  if (!p) { toast('Geçerli bir göreli klasör yolu girin (.. kullanılamaz)', 'err'); return; }
  const autoExists = (state.filesPlaces || []).some((pl) => normPlacePath(pl?.path) === p);
  const curHidden = (state.prefs.hidden_places || []).map(normPlacePath).filter(Boolean);
  const nextHidden = curHidden.filter((x) => x !== p);
  const curPinned = (state.prefs.pinned_folders || []).map(normPlacePath).filter(Boolean);
  const nextPinned = (!autoExists && !curPinned.includes(p)) ? [...curPinned, p].slice(0, 20) : curPinned;
  await persistPrefs({ hidden_places: nextHidden, pinned_folders: nextPinned });
  toast(`"${p}" Yerler listesine eklendi`);
}

async function promptAddPlace() {
  const def = (!isCloudFiles() && !activeMount() && state.filesPath) ? state.filesPath : '';
  const raw = await promptDialog('Hızlı erişime eklenecek göreli klasör yolu (Ana Klasör içine göre):', def, { title: 'Hızlı erişime ekle' });
  if (raw === null) return;
  await addPlacePath(raw);
}

function mountQuery(mount = activeMount()) {
  return mount ? `&mount=${encodeURIComponent(mount)}` : '';
}

function recordRecentLocation(entry) {
  const mnt = entry.sourceType === 'local' ? (entry.mount || '') : '';
  const key = `${entry.sourceType}:${entry.remote || ''}:${mnt}:${entry.path || ''}`;
  const filtered = (state.filesRecent || []).filter(
    (x) => `${x.sourceType}:${x.remote || ''}:${x.sourceType === 'local' ? (x.mount || '') : ''}:${x.path || ''}` !== key
  );
  filtered.unshift({
    label: entry.label || (entry.sourceType === 'cloud' ? `${entry.remote}:${entry.path || '/'}` : (entry.path || (mnt ? (entry.mountLabel || diskLabel(mnt)) : 'Ana Klasör'))),
    sourceType: entry.sourceType,
    remote: entry.remote || '',
    remoteType: entry.remoteType || '',
    mount: mnt,
    mountLabel: entry.mountLabel || (mnt ? diskLabel(mnt) : ''),
    path: entry.path || '',
  });
  state.filesRecent = filtered.slice(0, 5);
}

let filesMetaSeq = 0;

async function loadOpenlistChildren(name) {
  const lists = state.cloudOpenlistLists;
  const previous = lists.get(name);
  const result = { children: previous?.children || [], status: ['error', 'retrying'].includes(previous?.status) ? 'retrying' : 'loading' };
  lists.set(name, result);
  try {
    const listing = await api(`/api/cloud/list?remote=${encodeURIComponent(name)}&path=`);
    if (!Array.isArray(listing.entries)) throw new Error('Invalid cloud listing');
    result.children = listing.entries.filter((entry) => entry.is_dir)
      .sort((a, b) => a.name.localeCompare(b.name, 'tr'));
    result.status = 'ready';
  } catch {
    result.status = 'error';
  }
  // Superseded requests mutate only their detached result, never a newer list.
  return result;
}

async function loadFilesMeta() {
  const seq = ++filesMetaSeq;
  const lists = state.cloudOpenlistLists;
  const isCurrent = () => seq === filesMetaSeq && lists === state.cloudOpenlistLists;
  const places = await api('/api/files/places').catch(() => null);
  if (!isCurrent()) return;
  if (places) {
    state.filesPlaces = Array.isArray(places.places) ? places.places : [];
    state.filesDisks = Array.isArray(places.disks) ? places.disks : [];
    if (typeof places.files_root === 'string') state.filesRoot = places.files_root;
  }
  if (!state.isAdmin) {
    state.cloudStatus = { available: false, version: '', binary: '', config_path: '', managed: false, supported_arch: true };
    state.cloudRemotes = [];
    lists.clear();
    return;
  }
  const cloud = await api('/api/cloud/remotes').catch(() => null);
  if (!isCurrent()) return;
  const previous = state.cloudRemotes;
  const remotes = (Array.isArray(cloud?.items) ? cloud.items : previous).map((r) => ({ ...r }));
  const webdavRemotes = remotes.filter((r) => (r.type || '').toLowerCase() === 'webdav');
  await Promise.all(webdavRemotes.map(async (r) => {
    if (isOpenlistRemote(r)) { r.openlist = true; return; }
    if (r.source === 'system') return;
    try {
      const detail = await api(`/api/cloud/remotes/${encodeURIComponent(r.name)}`);
      const u = String(detail?.url || '');
      r.openlist = /openlist|alist/i.test(u) || /:5244(?:\/|$)/.test(u) || /\/5244(?:\/|$)/.test(u);
    } catch {
      r.openlist = previous.some((old) => old.name === r.name && old.source === r.source && isOpenlistRemote(old));
    }
  }));
  if (!isCurrent()) return;
  if (cloud?.status) state.cloudStatus = cloud.status;
  state.cloudRemotes = remotes;
  const names = new Set(webdavRemotes.filter(isOpenlistRemote).map((r) => r.name));
  for (const name of lists.keys()) if (!names.has(name)) lists.delete(name);
  await Promise.all([...names].map(loadOpenlistChildren));
}

function isOpenlistRemote(r) {
  return (r.type || '').toLowerCase() === 'webdav' && (r.openlist === true || /openlist|alist/i.test(r.name || ''));
}

const OPENLIST_CHILD_META = {
  gdrive: { label: 'Google Drive', icon: 'cloud' },
  onedrive: { label: 'OneDrive', icon: 'cloud' },
  mega: { label: 'MEGA', icon: 'lock' },
  yandex: { label: 'Yandex Disk', icon: 'cloud' },
  mediafire: { label: 'MediaFire', icon: 'cloud' },
  github: { label: 'GitHub', icon: 'terminal' },
};
function openlistChildMeta(name) {
  const m = OPENLIST_CHILD_META[String(name || '').toLowerCase()];
  if (m) return m;
  const n = String(name || '');
  return { label: n ? n.charAt(0).toLocaleUpperCase('tr-TR') + n.slice(1) : n, icon: 'cloud' };
}

let filesPreviewSeq = 0;
let filesListingSeq = 0;

let lastFileClick = { path: '', ts: 0 };

function fileExtLower(name, ext = '') {
  if (ext) {
    const e = String(ext).toLowerCase();
    return e.startsWith('.') ? e : `.${e}`;
  }
  const n = String(name || '');
  const idx = n.lastIndexOf('.');
  if (idx <= 0) return '';
  return n.slice(idx).toLowerCase();
}

function isPdfEntry(name, kind = '', ext = '') {
  return kind === 'pdf' || fileExtLower(name, ext) === '.pdf';
}

function isDocPreviewEntry(name, ext = '') {
  const e = fileExtLower(name, ext);
  return e === '.docx' || e === '.odt';
}

function isSheetPreviewEntry(name, ext = '') {
  const e = fileExtLower(name, ext);
  return e === '.xlsx' || e === '.ods' || e === '.csv';
}

function isNumericSheetCell(val) {
  const s = String(val ?? '').trim();
  if (!s) return false;
  return /^-?\d[\d.,\s]*%?$/.test(s);
}

function renderSheetPreviewHTML(sheetPreview, activeIdx = 0, tabAttr = 'data-sheet-tab') {
  const sheets = Array.isArray(sheetPreview?.sheets) ? sheetPreview.sheets : [];
  if (!sheets.length) {
    return `<div class="preview-stage-empty">Tabloda görüntülenecek veri bulunamadı.</div>`;
  }
  const idx = Math.max(0, Math.min(sheets.length - 1, Number(activeIdx) || 0));
  const cur = sheets[idx];
  const rows = Array.isArray(cur?.rows) ? cur.rows : [];
  const tabsHtml = sheets.length > 1
    ? `<div class="preview-sheet-tabs" role="tablist">${sheets.map((sh, i) => `<button type="button" class="preview-sheet-tab${i === idx ? ' active' : ''}" role="tab" aria-selected="${i === idx ? 'true' : 'false'}" ${tabAttr}="${i}">${esc(sh?.name || `Sayfa ${i + 1}`)}</button>`).join('')}</div>`
    : '';
  if (!rows.length) {
    return `${tabsHtml}<div class="preview-stage-empty">Bu sayfa boş.</div>`;
  }
  const head = rows[0] || [];
  const body = rows.slice(1);
  const theadHtml = `<thead><tr><th class="sheet-rn">#</th>${head.map((c) => `<th title="${esc(c)}">${esc(c)}</th>`).join('')}</tr></thead>`;
  const tbodyHtml = body.length
    ? `<tbody>${body.map((r, ri) => `<tr><td class="sheet-rn">${ri + 2}</td>${r.map((c) => `<td class="${isNumericSheetCell(c) ? 'is-num' : ''}" title="${esc(c)}">${esc(c)}</td>`).join('')}</tr>`).join('')}</tbody>`
    : '';
  const truncHtml = sheetPreview?.truncated
    ? `<div class="preview-trunc-note">Önizleme ilk 80 satır, 20 sütun ve 8 sayfa ile sınırlıdır.</div>`
    : '';
  return `${tabsHtml}<div class="preview-sheet-wrap"><table class="preview-sheet-table">${theadHtml}${tbodyHtml}</table></div>${truncHtml}`;
}

function isTextPreviewEntry(entry) {
  if (!entry || entry.is_dir) return false;
  if (entry.kind === 'text') return true;
  const e = fileExtLower(entry.name, entry.ext);
  return ['.txt', '.md', '.yml', '.yaml', '.json', '.toml', '.ini', '.conf', '.cfg', '.env', '.sh', '.go', '.py', '.js', '.mjs', '.ts', '.css', '.html', '.xml', '.log', '.csv', '.sql'].includes(e);
}

function shouldUsePreviewPane() {
  return state.filesPreviewOpen && window.innerWidth > 860;
}

function isFilesDoubleClickMode() {
  return window.innerWidth > 760 && !!state.prefs.files_double_click;
}

function selectEntryOnly(el, path) {
  state.filesSelected = path ? [path] : [];
  document.querySelectorAll('.file-card.selected, .tbl tr.selected').forEach((node) => node.classList.remove('selected'));
  document.querySelectorAll('[data-fsel]').forEach((cb) => { cb.checked = !!path && cb.dataset.fsel === path; });
  const card = el?.closest?.('.file-card');
  if (card) card.classList.add('selected');
  const row = el?.closest?.('tr');
  if (row) row.classList.add('selected');
}

function clearFilesPreview() {
  filesPreviewSeq++;
  state.filesPreviewItem = null;
  state.filesPreviewText = '';
  state.filesPreviewSheet = null;
  state.filesPreviewSheetIdx = 0;
  state.filesPreviewTruncated = false;
  state.filesPreviewLoading = false;
  state.filesPreviewErr = '';
}

// resetFilesState drops every per-user Files cache (listing, selected path,
// preview, recent list, clipboard, cloud remotes) so a new identity in the
// same tab never sees the previous user's files.
function resetFilesState() {
  filesListingSeq++;
  clearFilesPreview();
  state.filesSource = { type: 'local', remote: '', remoteType: '', mount: '', mountLabel: '' };
  state.filesPlaces = [];
  state.filesDisks = [];
  state.filesRoot = '';
  state.filesRecent = [];
  state.cloudRemotes = [];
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
  state.deleting = false;
}

function persistFilesPreviewOpen() {
  try { localStorage.setItem('hc_files_preview_open', state.filesPreviewOpen ? '1' : '0'); } catch {}
}

function fileDlUrl(p, cloudMode = isCloudFiles(), remote = state.filesSource.remote, mount = activeMount()) {
  return cloudMode
    ? `/api/cloud/download?remote=${encodeURIComponent(remote)}&path=${encodeURIComponent(p)}`
    : `/api/files/download?path=${encodeURIComponent(p)}${mountQuery(mount)}`;
}

function isPreviewActiveEntry(e, cloudMode = isCloudFiles(), remote = state.filesSource.remote, mount = activeMount()) {
  const it = state.filesPreviewItem;
  if (!it || !e) return false;
  const srcType = cloudMode ? 'cloud' : 'local';
  return it.path === e.path && it.sourceType === srcType && (cloudMode ? it.remote === remote : (it.mount || '') === (mount || ''));
}

async function selectFileForPreview(entry) {
  if (!entry || entry.is_dir) return;
  const cloudMode = isCloudFiles();
  const remote = cloudMode ? state.filesSource.remote : '';
  const mount = cloudMode ? '' : activeMount();
  const item = {
    path: entry.path,
    name: entry.name || entry.path.split('/').pop() || entry.path,
    kind: entry.kind || 'file',
    ext: fileExtLower(entry.name, entry.ext),
    size: entry.size || 0,
    mod_time: entry.mod_time || 0,
    is_dir: false,
    sourceType: cloudMode ? 'cloud' : 'local',
    remote,
    mount,
  };
  const seq = ++filesPreviewSeq;
  state.filesPreviewItem = item;
  state.filesPreviewText = '';
  state.filesPreviewSheet = null;
  state.filesPreviewSheetIdx = 0;
  state.filesPreviewTruncated = false;
  state.filesPreviewErr = '';
  const needSheet = !cloudMode && isSheetPreviewEntry(item.name, item.ext);
  const needDoc = !cloudMode && !needSheet && isDocPreviewEntry(item.name, item.ext);
  const needText = !needSheet && !needDoc && isTextPreviewEntry(item);
  state.filesPreviewLoading = needSheet || needDoc || needText;
  render();

  if (!needSheet && !needDoc && !needText) return;
  try {
    if (needSheet) {
      const res = await api(`/api/files/sheet-preview?path=${encodeURIComponent(item.path)}${mountQuery(mount)}`);
      if (seq !== filesPreviewSeq) return;
      state.filesPreviewSheet = res;
      state.filesPreviewSheetIdx = 0;
      state.filesPreviewTruncated = !!res.truncated;
    } else if (needDoc) {
      const res = await api(`/api/files/doc-preview?path=${encodeURIComponent(item.path)}${mountQuery(mount)}`);
      if (seq !== filesPreviewSeq) return;
      state.filesPreviewText = res.text || '';
      state.filesPreviewTruncated = !!res.truncated;
    } else if (cloudMode) {
      const maxBytes = 64 * 1024;
      const url = `${fileDlUrl(item.path, true, remote)}&inline=1&max=${maxBytes}`;
      const resp = await fetch(url, { credentials: 'include' });
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
      const { text: raw, truncated } = await readTextCapped(resp, maxBytes);
      if (seq !== filesPreviewSeq) return;
      if (truncated) {
        state.filesPreviewTruncated = true;
      }
      state.filesPreviewText = raw;
    } else {
      const res = await api(`/api/files/preview?path=${encodeURIComponent(item.path)}${mountQuery(mount)}`);
      if (seq !== filesPreviewSeq) return;
      const raw = res.content || '';
      const maxChars = 64 * 1024;
      if (raw.length > maxChars) {
        state.filesPreviewText = raw.slice(0, maxChars);
        state.filesPreviewTruncated = true;
      } else {
        state.filesPreviewText = raw;
      }
    }
  } catch (err) {
    if (seq !== filesPreviewSeq) return;
    state.filesPreviewErr = err.message || 'Önizleme yüklenemedi';
  } finally {
    if (seq === filesPreviewSeq) {
      state.filesPreviewLoading = false;
      render();
    }
  }
}

async function loadFiles(path = '', mount = undefined, mountLabel = undefined) {
  const seq = ++filesListingSeq;
  const prevMount = state.filesSource.type === 'local' ? (state.filesSource.mount || '') : '';
  const prevLabel = state.filesSource.type === 'local' ? (state.filesSource.mountLabel || '') : '';
  const nextMount = mount !== undefined ? (mount || '') : prevMount;
  const nextLabel = nextMount
    ? (mount !== undefined ? (mountLabel || diskLabel(nextMount)) : (prevLabel || diskLabel(nextMount)))
    : '';
  const pathChanged = state.filesSource.type !== 'local' || (state.filesSource.mount || '') !== nextMount || state.filesPath !== path;
  state.filesSource = { type: 'local', remote: '', remoteType: '', mount: nextMount, mountLabel: nextLabel };
  state.filesPath = path;
  if (pathChanged) {
    clearFilesPreview();
    state.filesListing = null;
  }
  state.filesLoading = true;
  state.filesErr = '';
  render();
  try {
    const listing = await api(`/api/files?path=${encodeURIComponent(path)}${mountQuery(nextMount)}`);
    if (seq !== filesListingSeq) return;
    state.filesListing = listing;
    if (!nextMount && state.filesListing?.root) state.filesRoot = state.filesListing.root;
    const label = path
      ? path.split('/').filter(Boolean).pop() || path
      : (nextMount ? nextLabel : 'Ana Klasör');
    recordRecentLocation({ label, sourceType: 'local', remote: '', remoteType: '', mount: nextMount, mountLabel: nextLabel, path });
  } catch (err) {
    if (seq === filesListingSeq) state.filesErr = err.message;
  } finally {
    if (seq === filesListingSeq) {
      state.filesLoading = false;
      state.filesOpeningPath = '';
      render();
    }
  }
}

async function loadCloudFiles(remote, subPath = '', remoteType = '') {
  if (!remote) return loadFiles('', '');
  const seq = ++filesListingSeq;
  const known = state.cloudRemotes.find((r) => r.name === remote);
  const rType = remoteType || known?.type || '';
  const pathChanged = state.filesSource.type !== 'cloud' || state.filesSource.remote !== remote || state.filesPath !== (subPath || '');
  state.filesSource = { type: 'cloud', remote, remoteType: rType, mount: '', mountLabel: '' };
  state.filesPath = subPath || '';
  if (pathChanged) {
    clearFilesPreview();
    state.filesListing = null;
  }
  state.filesLoading = true;
  state.filesErr = '';
  state.filesFilter = '';
  state.filesSelected = [];
  render();
  try {
    const res = await api(`/api/cloud/list?remote=${encodeURIComponent(remote)}&path=${encodeURIComponent(subPath || '')}`);
    if (seq !== filesListingSeq) return;
    state.filesListing = {
      root: '',
      path: res.path || '',
      parent: res.parent || '',
      entries: Array.isArray(res.entries) ? res.entries : [],
      is_cloud: true,
      remote,
    };
    const label = res.path ? `${remote}: ${res.path.split('/').filter(Boolean).pop()}` : remote;
    recordRecentLocation({ label, sourceType: 'cloud', remote, remoteType: rType, path: res.path || '' });
  } catch (err) {
    if (seq === filesListingSeq) {
      state.filesErr = err.message;
      state.filesListing = { root: '', path: subPath || '', parent: '', entries: [], is_cloud: true, remote };
    }
  } finally {
    if (seq === filesListingSeq) {
      state.filesLoading = false;
      state.filesOpeningPath = '';
      render();
    }
  }
}

function refreshCurrentFiles() {
  if (isCloudFiles()) {
    return loadCloudFiles(state.filesSource.remote, state.filesPath, state.filesSource.remoteType);
  }
  return loadFiles(state.filesPath);
}

function fmtTrashDate(raw) {
  const d = new Date(raw);
  return Number.isNaN(d.getTime()) ? '—' : d.toLocaleString(uiLocale(), { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
}

function renderTrashItems(items) {
  if (!items.length) {
    return `<div class="empty-state" style="padding:24px 8px">${icon('trash', 26)}<h3>Geri dönüşüm kutusu boş</h3><p>Silinen dosya ve klasörler burada bekler.</p></div>`;
  }
  return `<div class="trash-list">${items.map((it) => `
    <div class="trash-item" data-trash-id="${esc(it.id)}" style="display:flex;gap:10px;align-items:center;justify-content:space-between;flex-wrap:wrap;padding:10px 0;border-bottom:1px solid var(--border)">
      <div style="min-width:180px;flex:1">
        <div style="font-weight:600;overflow-wrap:anywhere">${icon(it.is_dir ? 'folder' : 'file', 14)} ${esc(it.name)}</div>
        <div class="mono" style="font-size:12px;color:var(--fg-3);overflow-wrap:anywhere">${esc(it.mount || 'yerel')} · /${esc(it.original_path)} · ${esc(fmtTrashDate(it.deleted_at))}</div>
      </div>
      <div style="display:flex;gap:6px;flex:none">
        <button type="button" class="btn btn-sm" data-trash-restore="${esc(it.id)}">${icon('refresh', 13)} Geri Yükle</button>
        <button type="button" class="btn btn-danger btn-sm" data-trash-purge="${esc(it.id)}">${icon('trash', 13)} Kalıcı Sil</button>
      </div>
    </div>`).join('')}</div>`;
}

async function loadTrashModal() {
  const box = document.getElementById('trash-modal-body');
  if (!box) return;
  box.innerHTML = `<div style="padding:24px;text-align:center"><div class="boot-spinner" style="margin:0 auto"></div></div>`;
  try {
    const data = await api('/api/files/trash');
    const cur = document.getElementById('trash-modal-body');
    if (!cur) return;
    const items = Array.isArray(data.items) ? data.items : [];
    cur.innerHTML = renderTrashItems(items);
    cur.querySelectorAll('[data-trash-restore]').forEach((btn) => btn.addEventListener('click', async () => {
      const id = btn.dataset.trashRestore;
      btn.disabled = true;
      try {
        const res = await api('/api/files/trash/restore', { method: 'POST', body: { id } });
        toast(`Geri yüklendi: ${res.path || ''}`);
        await refreshCurrentFiles();
        await loadTrashModal();
      } catch (err) {
        toast(err.message, 'err');
        btn.disabled = false;
      }
    }));
    cur.querySelectorAll('[data-trash-purge]').forEach((btn) => btn.addEventListener('click', async () => {
      const id = btn.dataset.trashPurge;
      const item = items.find((x) => x.id === id);
      if (!(await confirmDialog(`"${item?.name || 'öğe'}" kalıcı olarak silinsin mi? Bu işlem geri alınamaz.`, { title: 'Kalıcı olarak sil', confirmText: 'Kalıcı Sil' }))) return;
      btn.disabled = true;
      try {
        await api(`/api/files/trash?id=${encodeURIComponent(id)}`, { method: 'DELETE' });
        toast('Kalıcı olarak silindi');
        await loadTrashModal();
      } catch (err) {
        toast(err.message, 'err');
        btn.disabled = false;
      }
    }));
  } catch (err) {
    const cur = document.getElementById('trash-modal-body');
    if (cur) cur.innerHTML = `<div class="empty-state" style="padding:20px 8px;color:var(--err)">${esc(err.message)}</div>`;
  }
}

function openTrashModal() {
  showModal(
    'Geri Dönüşüm Kutusu',
    `<div id="trash-modal-body"><div style="padding:24px;text-align:center"><div class="boot-spinner" style="margin:0 auto"></div></div></div>`,
    `<button type="button" class="btn btn-sm" id="btn-trash-refresh">${icon('refresh', 13)} Yenile</button><button type="button" class="btn btn-sm" id="btn-trash-close">Kapat</button>`,
    true
  );
  document.getElementById('btn-trash-close')?.addEventListener('click', () => closeModal());
  document.getElementById('btn-trash-refresh')?.addEventListener('click', () => loadTrashModal());
  loadTrashModal();
}

function setFileClipboard(mode, items) {
  if (!items || !items.length) return;
  const clean = items.map((it) => ({
    path: it.path,
    name: it.name || it.path.split('/').pop() || it.path,
    is_dir: !!it.is_dir,
  }));
  state.fileClipboard = {
    mode: mode === 'cut' ? 'cut' : 'copy',
    sourceType: isCloudFiles() ? 'cloud' : 'local',
    remote: isCloudFiles() ? state.filesSource.remote : '',
    mount: isCloudFiles() ? '' : activeMount(),
    mountLabel: isCloudFiles() ? '' : (state.filesSource?.mountLabel || ''),
    items: clean,
  };
  toast(`${clean.length} öğe ${mode === 'cut' ? 'kesildi (taşımaya hazır)' : 'kopyalandı'}`);
  render();
}

async function pasteClipboardHere() {
  const cb = state.fileClipboard;
  if (!cb || !cb.items?.length) return;
  const dstType = isCloudFiles() ? 'cloud' : 'local';
  const dstRemote = dstType === 'cloud' ? state.filesSource.remote : '';
  const dstMount = dstType === 'local' ? activeMount() : '';
  const srcMount = cb.sourceType === 'local' ? (cb.mount || '') : '';
  const dstPath = state.filesPath || '';
  const srcPaths = cb.items.map((x) => x.path);

  const isLocalToLocal = cb.sourceType === 'local' && dstType === 'local';
  state.activeJobRequests++;
  startFastJobPoll();
  try {
    if (isLocalToLocal) {
      const endpoint = cb.mode === 'cut' ? '/api/files/move' : '/api/files/copy';
      await api(endpoint, { method: 'POST', body: { paths: srcPaths, dest: dstPath, src_mount: srcMount, dst_mount: dstMount } });
      toast(`${srcPaths.length} öğe ${cb.mode === 'cut' ? 'taşındı' : 'kopyalandı'}`);
    } else {
      await api('/api/cloud/transfer', {
        method: 'POST',
        body: {
          mode: cb.mode === 'cut' ? 'move' : 'copy',
          src_type: cb.sourceType,
          src_remote: cb.remote || '',
          src_mount: srcMount,
          src_paths: srcPaths,
          dst_type: dstType,
          dst_remote: dstRemote,
          dst_mount: dstMount,
          dst_path: dstPath,
        },
      });
      toast(`${srcPaths.length} öğe ${cb.mode === 'cut' ? 'taşındı' : 'kopyalandı'}`);
    }
    if (cb.mode === 'cut') state.fileClipboard = null;
    await refreshCurrentFiles();
  } catch (err) {
    toast(err.message, 'err');
  } finally {
    state.activeJobRequests = Math.max(0, state.activeJobRequests - 1);
    pollJobsNow();
  }
}

async function togglePinFolder(relPath) {
  const norm = String(relPath || '').replace(/^\/+|\/+$/g, '');
  if (!norm) return;
  const cur = Array.isArray(state.prefs.pinned_folders) ? [...state.prefs.pinned_folders] : [];
  const idx = cur.indexOf(norm);
  const next = idx >= 0 ? cur.filter((x) => x !== norm) : [...cur, norm];
  toast(idx >= 0 ? 'Hızlı erişimden kaldırıldı' : 'Hızlı erişime sabitlendi');
  await persistPrefs({ pinned_folders: next });
}

async function extractZipFile(relPath, destDir) {
  state.activeJobRequests++;
  startFastJobPoll();
  try {
    const res = await api('/api/files/extract', { method: 'POST', body: { path: relPath, dest: destDir || '', mount: activeMount() } });
    toast(`${Number(res.extracted) || 0} dosya çıkarıldı`);
    await loadFiles(state.filesPath);
  } catch (err) {
    toast(err.message, 'err');
  } finally {
    state.activeJobRequests = Math.max(0, state.activeJobRequests - 1);
    pollJobsNow();
  }
}

const UPLOAD_CHUNK_BYTES = 4 * 1024 * 1024;
const UPLOAD_MAX_BYTES = 256 * 1024 * 1024;
const UPLOAD_RETRY_MS = 3000;

function uploadWait(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// putUploadChunk: tek parçayı XHR ile yükler (ilerleme için upload.onprogress).
function putUploadChunk(url, blob, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('PUT', url);
    xhr.withCredentials = true;
    xhr.setRequestHeader('Content-Type', 'application/octet-stream');
    if (state.csrf) xhr.setRequestHeader('X-CSRF-Token', state.csrf);
    xhr.upload.onprogress = (ev) => onProgress?.(ev.loaded);
    xhr.onload = () => {
      let data = {};
      try { data = JSON.parse(xhr.responseText || '{}'); } catch {}
      if (xhr.status >= 200 && xhr.status < 300) { resolve(data); return; }
      const err = new Error(data.error || `HTTP ${xhr.status}`);
      err.status = xhr.status;
      err.data = data;
      err.offset = typeof data.offset === 'number' ? data.offset : undefined;
      reject(err);
    };
    xhr.onerror = () => { const err = new Error('Yükleme bağlantısı kesildi'); err.network = true; reject(err); };
    xhr.onabort = () => { const err = new Error('Yükleme iptal edildi'); err.aborted = true; reject(err); };
    xhr.send(blob);
  });
}

// Bulut yüklemeleri parçalar birleştikten sonra sunucuda arka plan işi olarak
// sürer; iş bitince listeyi tazele ve bildir.
function watchCloudUploadJob(jobId, remote, targetPath) {
  (async () => {
    for (let tries = 0; tries < 1440; tries++) {
      await uploadWait(2500);
      let jobs = [];
      try { jobs = (await api('/api/jobs')).items || []; } catch { continue; }
      const job = jobs.find((j) => j.id === jobId);
      if (!job || job.status === 'running') continue;
      if (job.status === 'error') {
        toast(`Buluta yüklenemedi: ${job.error || 'bilinmeyen hata'}`, 'err');
        return;
      }
      toast('Buluta yüklendi');
      if (isCloudFiles() && state.filesSource.remote === remote && (state.filesPath || '') === (targetPath || '')) {
        loadCloudFiles(remote, state.filesPath, state.filesSource.remoteType);
      }
      return;
    }
  })();
}

// uploadWithProgress: parçalı ve devam ettirilebilir yükleme. Telefon ekranı
// kapanınca bağlantı kopsa bile sunucudaki yükleme oturumu korunur; istemci
// yeniden bağlandığında istek kaldığı ofsetten sürer.
function uploadWithProgress(fileList, targetPath, cloudRemote = '', mount = '', resolution = '') {
  const files = Array.from(fileList || []).filter((f) => f && f.name);
  if (files.length === 0) return;
  const isCloud = !!cloudRemote;
  const totalBytes = files.reduce((sum, f) => sum + (f.size || 0), 0);
  const startMs = Date.now();
  const job = {
    id: `local-${startMs}-${Math.random().toString(36).slice(2, 7)}`,
    kind: isCloud ? 'cloud-upload' : 'upload',
    local: true,
    title: isCloud
      ? (files.length === 1 ? `${cloudRemote}: ${files[0].name}` : `${cloudRemote}: ${files.length} dosya yükleniyor`)
      : (files.length === 1 ? files[0].name : `${files.length} dosya yükleniyor`),
    target: isCloud ? `${cloudRemote}:${targetPath || '/'}` : (targetPath || '/'),
    status: 'running',
    progress: 0,
    detail: `0 B / ${fmtBytes(totalBytes)}`,
    output: '',
    error: '',
    started_at: new Date(startMs).toISOString(),
    finished_at: '',
  };
  state.localJobs.unshift(job);
  trimLocalJobs();
  updateJobsUI();

  const base = isCloud ? '/api/cloud/upload' : '/api/files/upload';
  const targetQuery = isCloud
    ? `remote=${encodeURIComponent(cloudRemote)}&path=${encodeURIComponent(targetPath || '')}`
    : `path=${encodeURIComponent(targetPath || '')}${mountQuery(mount)}`;
  let conflict = resolution || '';

  const setProgress = (bytes) => {
    job.progress = totalBytes > 0 ? Math.min(99, Math.round((bytes / totalBytes) * 100)) : 0;
    job.detail = `${fmtBytes(bytes)} / ${fmtBytes(totalBytes)}`;
    updateJobsUI();
  };
  const failJob = (msg) => {
    job.status = 'error';
    job.progress = 100;
    job.error = msg;
    job.finished_at = new Date().toISOString();
    updateJobsUI();
    toast(msg, 'err');
  };

  (async () => {
    let doneBytes = 0;
    let uploadedCount = 0;
    const skipped = [];
    const cloudJobs = [];
    try {
      for (const file of files) {
        if (file.size > UPLOAD_MAX_BYTES) throw new Error(`${file.name}: 256 MB sınırını aşıyor`);
        const init = await api(`${base}/init?${targetQuery}&name=${encodeURIComponent(file.name)}&size=${file.size}`, { method: 'POST' });
        const id = init.id;
        const size = Number(init.size ?? file.size);
        let offset = Number(init.offset) || 0;
        setProgress(doneBytes + offset);
        while (offset < size) {
          const end = Math.min(offset + UPLOAD_CHUNK_BYTES, size);
          const blob = file.slice(offset, end);
          try {
            const res = await putUploadChunk(`${base}/chunk?id=${encodeURIComponent(id)}&offset=${offset}`, blob, (loaded) => setProgress(doneBytes + offset + Math.min(loaded, blob.size)));
            offset = Number(res.offset) || end;
            setProgress(doneBytes + offset);
          } catch (err) {
            if (err.aborted) throw err;
            if (!state.authenticated || state.locked) throw err;
            if (err.status === 409 && Number.isFinite(err.offset)) { offset = err.offset; continue; }
            if (err.status && err.status < 500 && err.status !== 408 && err.status !== 429) throw err;
            // Ağ koptu / ekran kapandı: sunucudaki oturum duruyor, kaldığı yerden devam et.
            job.detail = `Bağlantı bekleniyor · ${fmtBytes(doneBytes + offset)} / ${fmtBytes(totalBytes)}`;
            updateJobsUI();
            await uploadWait(UPLOAD_RETRY_MS);
            if (!state.authenticated || state.locked) throw err;
            try {
              const st = await api(`${base}/status?id=${encodeURIComponent(id)}`);
              offset = Number(st.offset) || offset;
            } catch { /* sonraki turda tekrar dene */ }
          }
        }
        // Tamamla; isim çakışırsa kullanıcıya sor.
        let res = null;
        for (;;) {
          try {
            res = await api(`${base}/complete?id=${encodeURIComponent(id)}${conflict ? `&conflict=${conflict}` : ''}`, { method: 'POST' });
            break;
          } catch (err) {
            if (err.status === 409 && Array.isArray(err.data?.conflicts) && err.data.conflicts.length && !conflict) {
              const names = err.data.conflicts.join('\n');
              const choice = await choiceDialog(`Bu dosyalar zaten var:\n${names}\n\nNe yapılsın?`, [
                { label: 'Üzerine Yaz', value: 'overwrite', primary: true },
                { label: 'Atla', value: 'skip' },
                { label: 'Yeniden Adlandır', value: 'rename' },
              ], { title: 'Dosyalar zaten mevcut', icon: 'upload' });
              if (choice) { conflict = choice; continue; }
              try { await api(`${base}?id=${encodeURIComponent(id)}`, { method: 'DELETE' }); } catch {}
              throw new Error('İsim çakışması: yükleme iptal edildi');
            }
            // Yanıt kaybolduysa (sunucu tamamlamış olabilir) durum sorgusuyla karar ver.
            if (!err.status || err.status >= 500) {
              await uploadWait(UPLOAD_RETRY_MS);
              try {
                await api(`${base}/status?id=${encodeURIComponent(id)}`);
                continue;
              } catch {
                res = { ok: true, items: [], skipped: [] };
                break;
              }
            }
            throw err;
          }
        }
        if (isCloud && res?.uploading) {
          cloudJobs.push({ job_id: res.job_id, remote: cloudRemote });
          uploadedCount += 1;
        } else if (Array.isArray(res?.skipped) && res.skipped.length) {
          skipped.push(...res.skipped);
        } else {
          uploadedCount += 1;
        }
        doneBytes += size;
        setProgress(doneBytes);
      }
      job.status = 'done';
      job.finished_at = new Date().toISOString();
      job.progress = 100;
      if (isCloud && cloudJobs.length) {
        job.detail = `${uploadedCount} dosya sunucuya alındı — buluta yükleniyor`;
        updateJobsUI();
        toast(`${uploadedCount} dosya sunucuya alındı, buluta yükleniyor`);
        startFastJobPoll();
        for (const cj of cloudJobs) watchCloudUploadJob(cj.job_id, cj.remote, targetPath);
      } else {
        job.detail = skipped.length
          ? `${uploadedCount} yüklendi${uploadedCount ? ' · ' : ''}${skipped.length} atlandı`
          : `${fmtBytes(totalBytes)} yüklendi`;
        updateJobsUI();
        if (!uploadedCount && skipped.length) toast(`${skipped.length} dosya zaten vardı, atlandı`);
        else toast(`${uploadedCount} dosya ${isCloud ? 'buluta ' : ''}yüklendi${skipped.length ? `, ${skipped.length} atlandı` : ''}`);
        if (isCloud) {
          if (isCloudFiles() && state.filesSource.remote === cloudRemote) {
            loadCloudFiles(cloudRemote, state.filesPath, state.filesSource.remoteType);
          }
        } else if (!isCloudFiles() && activeMount() === (mount || '')) {
          loadFiles(state.filesPath);
        }
      }
    } catch (err) {
      failJob(err?.message || 'yükleme başarısız');
    }
  })();
}

// ---- Window 2: Built-in Web File Manager ("Dosyalar" — Dolphin + Cloud) ----
function syncFilesDrawerPortal() {
  if (!window.matchMedia('(max-width: 820px)').matches) return;
  const sb = document.querySelector('#app #files-sidebar');
  const bd = document.querySelector('#app #files-drawer-backdrop');
  if (sb && sb.parentElement !== document.body) document.body.appendChild(sb);
  if (bd && bd.parentElement !== document.body) document.body.appendChild(bd);
}

function renderFilesSidebar() {
  const isCloud = isCloudFiles();
  const curMount = activeMount();
  const activeLocal = (p) => !isCloud && !curMount && (state.filesPath || '') === (p || '');
  const orderedPlaces = buildOrderedPlaces();
  const recent = (Array.isArray(state.filesRecent) ? state.filesRecent : []).slice(0, 4);
  const showRecentSection = !state.prefs.hide_recent_files && recent.length > 0;
  const remotes = Array.isArray(state.cloudRemotes) ? state.cloudRemotes : [];
  const olHidden = new Set(Array.isArray(state.prefs.openlist_hidden) ? state.prefs.openlist_hidden : []);
  const olCollapsed = !!state.prefs.openlist_collapsed;
  const disks = state.isAdmin ? (state.filesDisks && state.filesDisks.length ? state.filesDisks : (state.system?.disks || [])) : [];
  const shareCount = (state.shares || []).length;
  const oddPlaceTiles = (2 + orderedPlaces.length) % 2 === 1;
  const col = state.filesSidebarCollapsed || { places: false, recent: false, cloud: false, devices: false };

  return `
    <div class="files-drawer-backdrop${state.filesDrawerOpen ? ' open' : ''}" id="files-drawer-backdrop"></div>
    <aside class="files-sidebar${state.filesSidebarOpen ? ' open' : ''}${state.filesDrawerOpen ? ' drawer-open' : ''}" id="files-sidebar" aria-label="Hızlı Erişim">
      <div class="files-drawer-head">
        <div class="files-drawer-heading">
          <span class="files-drawer-heading-icon">${icon('folder', 18)}</span>
          <span class="files-drawer-heading-text"><strong>Dosyalar</strong><span>Hızlı Erişim</span></span>
        </div>
        <button type="button" class="files-drawer-close" id="btn-f-drawer-close" aria-label="Menüyü Kapat">${icon('close', 18)}</button>
      </div>
      <button type="button" class="files-sidebar-toggle" id="btn-f-sidebar-toggle" aria-expanded="${state.filesSidebarOpen ? 'true' : 'false'}">
        <span style="display:flex;align-items:center;gap:6px">${icon('folder', 14)} Hızlı Erişim${state.isAdmin ? ' &amp; Bulut' : ''}</span>
        ${icon(state.filesSidebarOpen ? 'chevronDown' : 'chevronRight', 14)}
      </button>
      <div class="files-sidebar-sections">
        <div class="sidebar-section" data-sb-section="places">
          <div class="sidebar-title-row" data-ctx-sb-places-head="1">
            <button type="button" class="sidebar-title-btn" data-sb-toggle="places" aria-expanded="${!col.places}">
              <span class="sidebar-title-label"><span class="sidebar-title-icon">${icon('home', 13)}</span>Yerler</span>
              ${icon(col.places ? 'chevronRight' : 'chevronDown', 12)}
            </button>
            <div class="sidebar-title-actions">
              <button type="button" class="sidebar-add-btn" id="btn-add-place" title="Yerler’e Klasör Ekle" aria-label="Yerler’e Klasör Ekle">${icon('plus', 13)}</button>
            </div>
          </div>
          ${!col.places ? `
            <button type="button" class="sidebar-item${activeLocal('') ? ' active' : ''}" data-fsb-local="">
              ${icon('home', 15)}
              <span class="sidebar-item-label">Ana Klasör</span>
            </button>
            ${orderedPlaces.map((pl, idx) => `
              <div role="button" tabindex="0" class="sidebar-item sidebar-place-item${activeLocal(pl.path) ? ' active' : ''}" draggable="true" data-place-drag="${esc(pl.path)}" data-fsb-local="${esc(pl.path)}" data-ctx-place="${esc(pl.path)}" data-ctx-place-name="${esc(pl.name)}" data-ctx-place-pinned="${pl.isPinned ? '1' : '0'}" data-ctx-place-idx="${idx}" data-ctx-place-len="${orderedPlaces.length}" title="${esc(pl.path)} (sürükleyip sırala · sağ tık: yönet)">
                ${icon(pl.icon || 'folder', 15)}
                <span class="sidebar-item-label">${esc(pl.name)}</span>
                <span class="sidebar-drag-grip" aria-hidden="true">⋮⋮</span>
              </div>
            `).join('')}
            <button type="button" class="sidebar-item${oddPlaceTiles ? ' sidebar-item-wide' : ''}" id="btn-fsb-shares">
              ${icon('link', 15)}
              <span class="sidebar-item-label">Paylaşılanlar</span>
              ${shareCount > 0 ? `<span class="sidebar-badge">${shareCount}</span>` : ''}
            </button>
          ` : ''}
        </div>

        ${showRecentSection ? `
          <div class="sidebar-section" data-sb-section="recent">
            <div class="sidebar-title-row" data-ctx-sb-recent-head="1">
              <button type="button" class="sidebar-title-btn" data-sb-toggle="recent" aria-expanded="${!col.recent}">
                <span class="sidebar-title-label"><span class="sidebar-title-icon">${icon('clock', 13)}</span>Son Gidilenler</span>
                ${icon(col.recent ? 'chevronRight' : 'chevronDown', 12)}
              </button>
              <div class="sidebar-title-actions">
                <button type="button" class="sidebar-add-btn" id="btn-clear-recent" title="Son Gidilenleri Temizle" aria-label="Son Gidilenleri Temizle">${icon('close', 12)}</button>
              </div>
            </div>
            ${!col.recent ? recent.map((r) => {
              const isActive = r.sourceType === 'cloud'
                ? (isCloud && state.filesSource.remote === r.remote && (state.filesPath || '') === (r.path || ''))
                : (!isCloud && (r.mount || '') === curMount && (state.filesPath || '') === (r.path || ''));
              return `
                <button type="button" class="sidebar-item${isActive ? ' active' : ''}" data-fsb-recent-type="${esc(r.sourceType)}" data-fsb-recent-remote="${esc(r.remote || '')}" data-fsb-recent-rtype="${esc(r.remoteType || '')}" data-fsb-recent-mount="${esc(r.mount || '')}" data-fsb-recent-mlabel="${esc(r.mountLabel || '')}" data-fsb-recent-path="${esc(r.path || '')}" title="${esc(r.sourceType === 'cloud' ? `${r.remote}:${r.path || '/'}` : (r.mount ? `${r.mount}${r.path ? '/' + r.path : ''}` : (r.path || '/')))}">
                  ${icon(r.sourceType === 'cloud' ? 'cloud' : 'folder', 14)}
                  <span class="sidebar-item-label">${esc(r.label)}</span>
                </button>
              `;
            }).join('') : ''}
          </div>
        ` : ''}

        ${state.isAdmin ? `<div class="sidebar-section" data-sb-section="cloud">
          <div class="sidebar-title-row">
            <button type="button" class="sidebar-title-btn" data-sb-toggle="cloud" aria-expanded="${!col.cloud}">
              <span class="sidebar-title-label"><span class="sidebar-title-icon">${icon('cloud', 13)}</span>Bulut Depolama</span>
              ${icon(col.cloud ? 'chevronRight' : 'chevronDown', 12)}
            </button>
            <div class="sidebar-title-actions">
              <button type="button" class="sidebar-add-btn" id="btn-manage-cloud" title="Bulut Bağlantılarını Yönet" aria-label="Bulut Bağlantılarını Yönet">${icon('sliders', 13)}</button>
              <button type="button" class="sidebar-add-btn" id="btn-add-cloud" title="Bulut Ekle" aria-label="Bulut Ekle">${icon('plus', 13)}</button>
            </div>
          </div>
          ${!col.cloud ? (remotes.length === 0 ? `
            <button type="button" class="sidebar-item" data-open-add-cloud="1">
              ${icon('plus', 14)}
              <span class="sidebar-item-label">Bulut Sürücüsü Bağla</span>
            </button>
          ` : remotes.map((r) => {
            const isOpenlist = isOpenlistRemote(r);
            const isActive = isCloud && state.filesSource.remote === r.name && (!isOpenlist || !(state.filesPath || ''));
            const list = isOpenlist ? state.cloudOpenlistLists.get(r.name) : null;
            const children = list?.children || [];
            const visibleChildren = children.filter((c) => !olHidden.has(c.name));
            const remoteBtn = (withTag = true) => `<button type="button" class="sidebar-item${isActive ? ' active' : ''}" data-fsb-cloud="${esc(r.name)}" data-fsb-cloud-type="${esc(r.type || '')}" data-ctx-cloud="${esc(r.name)}" data-ctx-cloud-src="${esc(r.source || '')}" data-ctx-cloud-type="${esc(r.type || '')}" title="${esc(r.name)} (${esc(r.type || 'remote')})">
                ${icon('cloud', 15)}
                <span class="sidebar-item-label">${esc(r.name)}</span>
                ${withTag && r.type ? `<span class="cloud-remote-tag">${esc(r.type)}</span>` : ''}
              </button>`;
            if (!isOpenlist) return remoteBtn();
            return `
              <div class="cloud-remote-wrap">
                ${remoteBtn(false)}
                <button type="button" class="cloud-expand-inline" data-ol-toggle="${esc(r.name)}" aria-expanded="${!olCollapsed}" aria-label="${olCollapsed ? 'Alt bulutları aç' : 'Alt bulutları daralt'}" title="${olCollapsed ? 'Alt bulutları aç' : 'Alt bulutları daralt'}">${icon(olCollapsed ? 'chevronRight' : 'chevronDown', 14)}</button>
                ${r.type ? `<span class="cloud-remote-tag">${esc(r.type)}</span>` : ''}
              </div>
              ${list?.status === 'error' || list?.status === 'retrying' ? `<div class="cloud-openlist-status">
                <div role="status">Alt bulutlar yüklenemedi.</div>
                <button type="button" class="btn btn-sm" data-ol-retry="${esc(r.name)}" ${list.status === 'retrying' ? 'aria-disabled="true"' : ''}>Tekrar dene</button>
              </div>` : ''}
              ${!olCollapsed && list?.status === 'ready' && children.length === 0 ? `<div class="cloud-openlist-status" data-ol-empty="${esc(r.name)}">Alt bulut yok.</div>` : ''}
              ${(!olCollapsed && visibleChildren.length) ? `<div class="cloud-openlist-children" aria-label="${esc(r.name)} bulutları">
                ${visibleChildren.map((c) => {
                  const meta = openlistChildMeta(c.name);
                  const childPath = state.filesPath || '';
                  const childActive = isCloud && state.filesSource.remote === r.name && (childPath === c.name || childPath.startsWith(`${c.name}/`));
                  return `<button type="button" class="sidebar-item cloud-child-row${childActive ? ' active' : ''}" data-fsb-cloud="${esc(r.name)}" data-fsb-cloud-path="${esc(c.name)}" data-fsb-cloud-type="${esc(r.type || 'webdav')}" title="${esc(meta.label)} — ${esc(r.name)}/${esc(c.name)}">
                    ${icon(meta.icon, 14)}
                    <span class="sidebar-item-label">${esc(meta.label)}</span>
                  </button>`;
                }).join('')}
              </div>` : ''}
              ${(!olCollapsed && children.length > 0 && visibleChildren.length === 0) ? `<button type="button" class="sidebar-item cloud-openlist-empty-btn" data-open-ol-vis="${esc(r.name)}" title="Gizli OpenList bulutlarını seç"><span class="sidebar-item-label">Görünecek bulutları seç</span></button>` : ''}
            `;
          }).join('')) : ''}
        </div>` : ''}

        ${disks.length > 0 ? `
          <div class="sidebar-section" data-sb-section="devices">
            <div class="sidebar-title-row">
              <button type="button" class="sidebar-title-btn" data-sb-toggle="devices" aria-expanded="${!col.devices}">
                <span class="sidebar-title-label"><span class="sidebar-title-icon">${icon('harddrive', 13)}</span>Aygıtlar</span>
                ${icon(col.devices ? 'chevronRight' : 'chevronDown', 12)}
              </button>
            </div>
            ${!col.devices ? disks.map((d) => {
              const mnt = d.mount || '/';
              const lbl = diskLabel(mnt);
              const pct = Number(d.used_pct) || (d.total > 0 ? ((d.used || 0) * 100 / d.total) : 0);
              const freeText = d.free != null ? fmtBytes(d.free) : '';
              const isActive = !isCloud && curMount === mnt;
              return `
                <button type="button" class="sidebar-disk${isActive ? ' active' : ''}" data-fsb-disk="${esc(mnt)}" data-fsb-disk-label="${esc(lbl)}" data-ctx-disk="${esc(mnt)}" data-ctx-disk-label="${esc(lbl)}" data-ctx-disk-free="${esc(freeText)}" title="${esc(mnt)} — ${esc(freeText)} boş (${pct.toFixed(0)}% dolu)">
                  <span class="sidebar-disk-top">
                    ${icon('harddrive', 14)}
                    <span class="sidebar-item-label">${esc(lbl)}</span>
                    ${freeText ? `<span class="sidebar-disk-free mono">${esc(freeText)}</span>` : ''}
                  </span>
                  <span class="sidebar-disk-bar">
                    <span class="sidebar-disk-fill ${meterCls(pct)}" style="width:${Math.max(2, Math.min(100, pct)).toFixed(1)}%"></span>
                  </span>
                </button>
              `;
            }).join('') : ''}
          </div>
        ` : ''}
      </div>
    </aside>
  `;
}

function renderFilesPreviewPane() {
  const it = state.filesPreviewItem;
  if (!it) {
    return `
      <aside class="files-preview-pane" aria-label="Dosya Önizleme">
        <div class="preview-pane-head">
          <span class="preview-pane-title">Önizleme</span>
          <button type="button" class="btn btn-ghost btn-icon" id="btn-fpane-close" title="Önizleme Panelini Kapat">${icon('close', 14)}</button>
        </div>
        <div class="preview-stage">
          <div class="preview-stage-empty">
            ${icon('eye', 28)}
            <div>Önizlemek için bir dosyaya tıklayın<br /><span>(Resim, PDF, Word, Excel, Video, Ses, Metin)</span></div>
          </div>
        </div>
      </aside>
    `;
  }

  const cloudMode = it.sourceType === 'cloud';
  const extMount = !cloudMode && isExternalMount(it.mount || '');
  const dl = fileDlUrl(it.path, cloudMode, it.remote, it.mount || '');
  const inlineUrl = `${dl}&inline=1`;
  const ext = fileExtLower(it.name, it.ext);
  const isPdf = isPdfEntry(it.name, it.kind, ext);
  const isSheet = !cloudMode && isSheetPreviewEntry(it.name, ext);
  const isDoc = !cloudMode && !isSheet && isDocPreviewEntry(it.name, ext);
  const isText = !isSheet && !isDoc && isTextPreviewEntry(it);
  const typeLabel = ext ? ext.slice(1).toUpperCase() : (it.kind || 'DOSYA').toUpperCase();

  let stageHtml = '';
  if (it.kind === 'image') {
    stageHtml = `<img src="${inlineUrl}" alt="${esc(it.name)}" />`;
  } else if (isPdf) {
    stageHtml = `<iframe class="preview-iframe" src="${inlineUrl}" title="${esc(it.name)}"></iframe>`;
  } else if (it.kind === 'video') {
    stageHtml = `<video controls preload="metadata" src="${inlineUrl}"></video>`;
  } else if (it.kind === 'audio') {
    stageHtml = `<div class="preview-audio-wrap">${fileVisualIcon(it, 64)}<audio controls src="${inlineUrl}"></audio></div>`;
  } else if (isSheet || isDoc || isText) {
    if (state.filesPreviewLoading) {
      stageHtml = `<div class="preview-stage-empty"><div class="boot-spinner" style="width:24px;height:24px"></div><div>Önizleme yükleniyor...</div></div>`;
    } else if (state.filesPreviewErr) {
      stageHtml = `<div class="preview-stage-empty" style="color:var(--err)">${esc(state.filesPreviewErr)}</div>`;
    } else if (isSheet) {
      stageHtml = renderSheetPreviewHTML(state.filesPreviewSheet, state.filesPreviewSheetIdx, 'data-fpane-sheet-tab');
    } else if (isDoc) {
      stageHtml = `<div class="preview-doc-paper">${esc(state.filesPreviewText)}</div>${state.filesPreviewTruncated ? '<div class="preview-trunc-note">Önizleme ilk 24.000 karakterle sınırlıdır.</div>' : ''}`;
    } else {
      stageHtml = `<pre class="preview-code">${esc(state.filesPreviewText)}</pre>${state.filesPreviewTruncated ? '<div class="preview-trunc-note">Önizleme ilk 64 KB ile sınırlıdır.</div>' : ''}`;
    }
  } else {
    stageHtml = `<div class="preview-stage-empty">${fileVisualIcon(it, 72)}<div class="mono" style="font-weight:600;color:var(--fg-2)">${esc(typeLabel)}</div><div>Bu dosya türü doğrudan önizlenemiyor.</div></div>`;
  }

  return `
    <aside class="files-preview-pane" aria-label="Dosya Önizleme">
      <div class="preview-pane-head">
        <span class="preview-pane-title" title="${esc(it.name)}">${esc(it.name)}</span>
        <button type="button" class="btn btn-ghost btn-icon" id="btn-fpane-close" title="Önizleme Panelini Kapat">${icon('close', 14)}</button>
      </div>
      <div class="preview-stage">${stageHtml}</div>
      <div class="preview-meta">
        <div class="preview-meta-row"><span class="preview-meta-k">Boyut</span><span class="preview-meta-v mono">${esc(fmtBytes(it.size || 0))}</span></div>
        <div class="preview-meta-row"><span class="preview-meta-k">Değiştirildi</span><span class="preview-meta-v">${it.mod_time ? esc(fmtDate(it.mod_time)) : '—'}</span></div>
        <div class="preview-meta-row"><span class="preview-meta-k">Tür</span><span class="preview-meta-v mono">${esc(typeLabel)}</span></div>
      </div>
      <div class="preview-actions">
        <button type="button" class="btn btn-primary btn-sm btn-span-2" id="btn-fpane-open">${icon(!cloudMode && isText ? 'edit' : 'maximize', 14)} ${!cloudMode && isText ? 'Düzenle' : 'Büyük Aç'}</button>
        <a class="btn btn-sm" href="${dl}">${icon('download', 14)} İndir</a>
        ${!extMount ? `<button type="button" class="btn btn-sm" id="btn-fpane-share">${icon('qr', 14)} Paylaş (QR)</button>` : ''}
        ${!cloudMode && !isReadOnlyMount(it.mount || '') ? `<button type="button" class="btn btn-sm" id="btn-fpane-rename">${icon('edit', 14)} Ad Değiştir</button>` : ''}
        ${!isReadOnlyMount(it.mount || '') ? `<button type="button" class="btn btn-danger btn-sm" id="btn-fpane-del">${icon('trash', 14)} Sil</button>` : ''}
      </div>
    </aside>
  `;
}

function renderFilesWindow() {
  const isCloud = isCloudFiles();
  const cloudRemote = isCloud ? state.filesSource.remote : '';
  const cloudType = isCloud ? state.filesSource.remoteType : '';
  const curMount = activeMount();
  const curMountLabel = curMount ? (state.filesSource.mountLabel || diskLabel(curMount)) : '';
  const extMount = !isCloud && isExternalMount(curMount);
  const readOnly = isReadOnlyMount(curMount);
  const lst = state.filesListing;
  const parts = (state.filesPath || '').split('/').filter(Boolean);
  const crumbs = parts.map((p, idx) => ({ label: p, path: parts.slice(0, idx + 1).join('/') }));
  const allEntries = lst?.entries || [];
  const hiddenCount = allEntries.filter((e) => e.name.startsWith('.')).length;
  const fq = state.filesFilter.trim().toLowerCase();

  const entries = allEntries
    .filter((e) => {
      if (!state.filesShowHidden && e.name.startsWith('.')) return false;
      if (fq && !e.name.toLowerCase().includes(fq)) return false;
      return true;
    })
    .slice()
    .sort((a, b) => {
      if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1;
      if (state.filesSort === 'size') return (b.size || 0) - (a.size || 0);
      if (state.filesSort === 'date') return (b.mod_time || 0) - (a.mod_time || 0);
      return a.name.toLowerCase().localeCompare(b.name.toLowerCase());
    });

  const diskPct = !isCloud && lst?.disk_total > 0 ? ((lst.disk_total - lst.disk_free) * 100 / lst.disk_total) : 0;
  const selSet = new Set(state.filesSelected);
  const cb = state.fileClipboard;
  const cbSourceLabel = cb ? (cb.sourceType === 'cloud' ? `Bulut: ${cb.remote}` : (cb.mount ? `Disk: ${cb.mountLabel || diskLabel(cb.mount)}` : 'Yerel')) : '';
  const dlUrl = (p) => fileDlUrl(p, isCloud, cloudRemote, curMount);

  const selectedCount = state.filesSelected.length;
  const allVisibleSelected = entries.length > 0 && entries.every((e) => selSet.has(e.path));
  const selectionBar = selectedCount > 0 ? `
          <div class="files-selection-bar" role="region" aria-label="Seçim işlemleri">
            <div class="files-sel-head">
              <span class="file-sel-count" role="status" aria-live="polite">${icon('check', 14)} <strong>${selectedCount}</strong> öğe seçildi</span>
              <div class="files-sel-head-actions">
                <button type="button" class="btn btn-ghost btn-sm" id="btn-f-selectall" ${entries.length ? '' : 'disabled'}>${allVisibleSelected ? 'Tümünü bırak' : 'Tümünü seç'}</button>
                <button type="button" class="btn btn-ghost btn-icon" id="btn-f-clearsel" title="Seçimi temizle" aria-label="Seçimi temizle">${icon('close', 16)}</button>
              </div>
            </div>
            <div class="files-sel-actions">
              <button type="button" class="btn btn-sm file-sel-btn" id="btn-f-copy" title="Kopyala" ${state.deleting ? 'disabled' : ''}>${icon('copy', 16)}<span>Kopyala</span></button>
              ${!readOnly ? `<button type="button" class="btn btn-sm file-sel-btn" id="btn-f-cut" title="Kes" ${state.deleting ? 'disabled' : ''}>${icon('scissors', 16)}<span>Kes</span></button>` : ''}
              ${!isCloud ? `<button type="button" class="btn btn-sm file-sel-btn" id="btn-f-zipdl" title="Seçilenleri .zip indir" aria-label="Seçilenleri .zip indir" ${state.deleting ? 'disabled' : ''}>${icon('download', 16)}<span>İndir</span></button>${!extMount ? `<button type="button" class="btn btn-sm file-sel-btn is-share" id="btn-f-zipshare" title="Seçilenlerden .zip oluştur ve paylaş" aria-label="Seçilenlerden .zip oluştur ve paylaş" ${state.deleting ? 'disabled' : ''}>${icon('archive', 16)}<span>Paylaş</span></button>` : ''}` : ''}
              ${!readOnly ? `<button type="button" class="btn btn-sm file-sel-btn is-danger" id="btn-f-bulkdel" title="Seçilenleri sil (${selectedCount})" ${state.deleting ? 'disabled' : ''}>${icon('trash', 16)}<span>Sil (${selectedCount})</span></button>` : ''}
            </div>
          </div>
  ` : '';

  return `
    <div class="files-layout${state.filesPreviewOpen ? '' : ' no-preview'}" data-location="${esc(JSON.stringify([isCloud, cloudRemote, curMount, state.filesPath]))}">
      ${renderFilesSidebar()}
      <div class="files-main">
        <div class="files-bar${selectedCount ? ' is-selecting' : ''}">
          <div class="files-nav-row">
          <button type="button" class="btn btn-icon files-drawer-btn" id="btn-f-drawer" aria-label="Hızlı erişim menüsü" title="Hızlı Erişim">${icon('menu', 18)}</button>
          <div class="breadcrumbs">
            ${isCloud
              ? `<button class="crumb ${parts.length === 0 ? 'active' : ''}" data-fdir="">${icon('cloud', 14)} ${esc(cloudRemote)}${cloudType ? ` <span class="cloud-remote-tag">${esc(cloudType)}</span>` : ''}</button>`
              : `<button class="crumb ${parts.length === 0 ? 'active' : ''}" data-fdir="">${icon('harddrive', 14)} ${esc(curMount ? curMountLabel : 'Kök')}</button>`
            }
            ${crumbs.map((c, i) => `${icon('chevronRight', 14)}<button class="crumb ${i === crumbs.length - 1 ? 'active' : ''}" data-fdir="${esc(c.path)}">${esc(c.label)}</button>`).join('')}
            <button class="btn btn-ghost btn-icon" id="btn-f-copypath" title="Yolu Kopyala">${icon('copy', 13)}</button>
            ${state.filesLoading && !state.filesOpeningPath ? `<span class="badge files-loading-chip" role="status" aria-live="polite">${icon('refresh', 12)} Yükleniyor…</span>` : ''}
            ${!isCloud && curMount === '/' ? (
              isSysUnlocked()
                ? `<span class="badge sys-unlocked-badge" title="Sistem (/) diski geçici olarak yazılabilir">${icon('shield', 12)} Sistem Kilidi Açık (${sysUnlockRemainingMin()} dk)</span><button type="button" class="btn btn-sm" id="btn-sys-lock">${icon('lock', 13)} Kilitle</button>`
                : `<span class="badge warn" title="Sistem dosyalarını kazara silmeye karşı koruma etkin">${icon('shield', 12)} Sistem Koruması · Salt Okunur</span><button type="button" class="btn btn-sm sys-unlock-btn" id="btn-sys-unlock">${icon('lock', 13)} Kilidi Aç (Parola)</button>`
            ) : ''}
          </div>
          </div>
          ${selectedCount > 0 ? selectionBar : `
          <div class="files-primary-actions">
            <input class="input" id="files-filter" placeholder="Klasörde ara..." value="${esc(state.filesFilter)}" style="width:154px;min-height:32px;padding:4px 10px" />
            <select class="select" id="files-sort" style="width:auto;min-height:32px;padding:4px 10px" title="Sırala">
              <option value="name" ${state.filesSort === 'name' ? 'selected' : ''}>Ada Göre</option>
              <option value="date" ${state.filesSort === 'date' ? 'selected' : ''}>En Yeni</option>
              <option value="size" ${state.filesSort === 'size' ? 'selected' : ''}>Boyuta Göre</option>
            </select>
            ${!readOnly ? `<button class="btn btn-primary btn-sm files-upload" id="btn-f-upload" aria-label="Dosya seç ve yükle" title="Dosya seç ve yükle">${icon('upload', 15)}<span>${esc(t('uploadFile'))}</span></button><input type="file" id="inp-f-upload" multiple hidden />` : ''}
            <button class="btn btn-icon files-action-summary" id="btn-f-actions" aria-controls="files-action-items" aria-expanded="${document.getElementById('btn-f-actions')?.ariaExpanded === 'true'}" aria-label="Diğer dosya işlemleri" title="Diğer dosya işlemleri">⋯</button>
          </div>
          <div class="files-action-items" id="files-action-items">
            <button class="btn btn-sm ${state.filesShowHidden ? 'active' : ''}" id="btn-f-hidden" title="Gizli (.dot) dosya ve klasörleri göster/gizle (Ctrl+H)">
              ${icon('eye', 13)} Gizliler${hiddenCount ? ` (${hiddenCount})` : ''}
            </button>
            <button class="btn btn-sm" id="btn-f-shares">${icon('link', 14)} Paylaşımlar (${state.shares.length})</button>
            ${!isCloud ? `
              <button class="btn btn-sm" id="btn-f-trash">${icon('trash', 14)} Geri Dönüşüm Kutusu</button>
              ${!readOnly ? `<button class="btn btn-sm" id="btn-f-newfile">${icon('file', 14)} Yeni Dosya</button>` : ''}
            ` : ''}
            ${!readOnly ? `
              <button class="btn btn-sm" id="btn-f-mkdir">${icon('folderPlus', 15)} ${esc(t('newFolder'))}</button>
            ` : ''}
            <button class="btn btn-sm${state.filesPreviewOpen ? ' active' : ''}" id="btn-f-preview-toggle" title="Sağ Önizleme Panelini Aç/Kapat">
              ${icon('eye', 14)} Önizleme
            </button>
            <div class="files-view-opts">
              ${state.filesView === 'grid' ? `
                <div class="files-size-ctrl" title="Simge Boyutu (${state.prefs.files_icon_size || 60}px)">
                  <button type="button" id="btn-f-sz-dec" aria-label="Simgeleri Küçült">−</button>
                  <input type="range" id="rng-f-icon-size" min="44" max="96" step="4" value="${state.prefs.files_icon_size || 60}" aria-label="Dosya Simge Boyutu" />
                  <button type="button" id="btn-f-sz-inc" aria-label="Simgeleri Büyüt">+</button>
                </div>
              ` : ''}
              <button class="btn btn-ghost btn-icon" id="btn-f-view" title="Görünüm Değiştir">${icon(state.filesView === 'grid' ? 'list' : 'grid', 16)}</button>
            </div>
          </div>
          `}
        </div>

        ${cb && cb.items?.length && !readOnly ? `
          <div class="clipboard-bar" id="files-clipboard-bar">
            <div class="clipboard-bar-info">
              ${icon(cb.mode === 'cut' ? 'scissors' : 'clipboard', 15)}
              <span><strong>${cb.items.length} öğe</strong> ${cb.mode === 'cut' ? 'kesildi' : 'kopyalandı'} (${esc(cbSourceLabel)})</span>
            </div>
            <div class="clipboard-bar-actions">
              <button type="button" class="btn btn-primary btn-sm" id="btn-f-paste">${icon('clipboard', 14)} Buraya Yapıştır</button>
              <button type="button" class="btn btn-ghost btn-sm" id="btn-f-paste-cancel">İptal</button>
            </div>
          </div>
        ` : ''}

        ${!readOnly ? `<div class="dropzone-banner" id="files-dropzone">
          <span>${icon('upload', 15)} ${isCloud ? `Dosyaları doğrudan <strong>${esc(cloudRemote)}</strong> bulut depolamasına yüklemek için buraya sürükleyip bırakın` : esc(t('dropHint'))}</span>
          <div style="display:flex;align-items:center;gap:10px">
            ${!isCloud && lst?.disk_total ? `<div style="min-width:130px"><div style="display:flex;justify-content:space-between;font-size:12px"><span>${esc(fmtBytes(lst.disk_free))} boş</span><span class="mono">${diskPct.toFixed(0)}%</span></div><div class="meter"><div class="meter-fill ${meterCls(diskPct)}" style="width:${Math.min(100, diskPct)}%"></div></div></div>` : ''}
          </div>
        </div>` : ''}

        ${state.filesErr ? `<div class="empty-state"><h3>Hata</h3><p>${esc(state.filesErr)}</p></div>` : ''}
        ${state.filesLoading && !lst ? `<div class="empty-state"><div class="boot-spinner" style="margin:0 auto"></div></div>` : ''}

        ${lst ? (state.filesView === 'grid' ? `
          <div class="files-grid${state.filesSelected.length ? ' selection-mode' : ''}">
            ${lst.path ? `
              <button type="button" class="file-card" data-fdir="${esc(lst.parent)}">
                <div class="file-thumb">${fileVisualIcon({ up: true }, 60)}</div>
                <div class="file-name">..</div>
              </button>
            ` : ''}
            ${entries.map((e) => `
              <div class="file-card${selSet.has(e.path) ? ' selected' : ''}${isPreviewActiveEntry(e, isCloud, cloudRemote, curMount) ? ' preview-active' : ''}${state.filesOpeningPath === e.path ? ' is-opening' : ''}" data-ctx-fpath="${esc(e.path)}" data-ctx-fname="${esc(e.name)}" data-ctx-fdir="${e.is_dir ? '1' : '0'}" data-ctx-fkind="${esc(e.kind)}" ${e.is_dir ? `data-fdir="${esc(e.path)}"` : `data-fopen="${esc(e.path)}" data-fkind="${esc(e.kind)}" data-fname="${esc(e.name)}"`}>
                <label class="file-card-check" data-stop-prop="1" title="Seç">
                  <input type="checkbox" data-fsel="${esc(e.path)}" ${state.deleting ? 'disabled' : ''} ${selSet.has(e.path) ? 'checked' : ''} aria-label="${esc(e.name)} seç" />
                </label>
                <div class="file-thumb${e.kind === 'image' ? ' has-img' : ''}">
                  ${state.filesOpeningPath === e.path
                    ? `<span class="file-open-spinner" role="status" aria-label="Açılıyor"></span>`
                    : e.kind === 'image'
                      ? `<img src="${dlUrl(e.path)}&inline=1" alt="" loading="lazy" />`
                      : fileVisualIcon(e, 60)
                  }
                </div>
                <div class="file-name" title="${esc(e.name)}">${esc(e.name)}</div>
                ${e.is_dir ? '' : `<div class="file-meta mono">${esc(fmtBytes(e.size))}</div>`}
              </div>
            `).join('')}
          </div>
        ` : `
          <div class="panel table-wrap">
            <table class="tbl">
              <thead><tr><th style="width:32px"></th><th>Ad</th><th>Boyut</th><th>Değiştirildi</th><th style="text-align:right">İşlem</th></tr></thead>
              <tbody>
                ${lst.path ? `<tr class="parent-row"><td colspan="5"><button class="btn btn-ghost btn-sm" data-fdir="${esc(lst.parent)}">${icon('arrowUp', 14)} Üst Klasör (..)</button></td></tr>` : ''}
                ${entries.map((e) => `
                  <tr class="${selSet.has(e.path) ? 'selected' : ''}${isPreviewActiveEntry(e, isCloud, cloudRemote, curMount) ? ' preview-active' : ''}${state.filesOpeningPath === e.path ? ' is-opening' : ''}" data-ctx-fpath="${esc(e.path)}" data-ctx-fname="${esc(e.name)}" data-ctx-fdir="${e.is_dir ? '1' : '0'}" data-ctx-fkind="${esc(e.kind)}">
                    <td><input type="checkbox" data-fsel="${esc(e.path)}" ${state.deleting ? 'disabled' : ''} ${selSet.has(e.path) ? 'checked' : ''} aria-label="${esc(e.name)} seç" /></td>
                    <td>
                      <button class="btn btn-ghost btn-sm" style="padding:2px 6px" ${e.is_dir ? `data-fdir="${esc(e.path)}"` : `data-fopen="${esc(e.path)}" data-fkind="${esc(e.kind)}" data-fname="${esc(e.name)}"`}>
                        ${state.filesOpeningPath === e.path ? `<span class="file-open-spinner" role="status" aria-label="Açılıyor"></span>` : fileVisualIcon(e, 22)} <span class="cell-main">${esc(e.name)}</span>
                      </button>
                    </td>
                    <td class="mono cell-sub">${e.is_dir ? '—' : esc(fmtBytes(e.size))}</td>
                    <td class="cell-sub">${esc(fmtDate(e.mod_time))}</td>
                    <td>
                      <div class="row-actions">
                        ${!extMount ? `<button class="btn btn-ghost btn-icon" data-fshare="${esc(e.path)}" data-fname="${esc(e.name)}" data-fshare-dir="${e.is_dir ? '1' : '0'}" title="${e.is_dir ? 'Klasörü Paylaş (Link Oluştur)' : 'Paylaş (Link Oluştur)'}">${icon('link', 14)}</button>` : ''}
                        ${!e.is_dir ? `<a class="btn btn-ghost btn-icon" href="${dlUrl(e.path)}">${icon('download', 14)}</a>` : ''}
                        ${!isCloud && !readOnly ? `<button class="btn btn-ghost btn-icon" data-frename="${esc(e.path)}" data-fname="${esc(e.name)}">${icon('edit', 14)}</button>` : ''}
                        ${!readOnly ? `<button class="btn btn-ghost btn-icon" style="color:var(--err)" data-fdel="${esc(e.path)}" data-fname="${esc(e.name)}" data-fdir="${e.is_dir ? '1' : '0'}">${icon('trash', 14)}</button>` : ''}
                      </div>
                      <button type="button" class="btn btn-icon file-row-more" data-fmore="${esc(e.path)}" data-fname="${esc(e.name)}" data-fdir="${e.is_dir ? '1' : '0'}" data-fkind="${esc(e.kind)}" aria-label="${esc(e.name)} işlemleri">⋯</button>
                    </td>
                  </tr>
                `).join('')}
              </tbody>
            </table>
          </div>
        `) : ''}
        ${lst && !state.filesLoading && entries.length === 0 && !state.filesErr ? `
          <div class="empty-state">${icon(isCloud ? 'cloud' : 'folder', 28)}<h3>${fq ? 'Eşleşen dosya yok' : (hiddenCount > 0 && !state.filesShowHidden ? `Yalnızca ${hiddenCount} gizli (.dot) öğe var` : 'Bu klasör boş')}</h3><p>${hiddenCount > 0 && !state.filesShowHidden ? 'Yukarıdaki "Gizliler" düğmesiyle veya Ctrl+H ile gizli öğeleri gösterebilirsin.' : 'Yukarıdan yeni klasör oluşturabilir veya dosya sürükleyip bırakabilirsin.'}</p></div>
        ` : ''}
      </div>
      ${state.filesPreviewOpen ? renderFilesPreviewPane() : ''}
    </div>
  `;
}

function openSysUnlockModal() {
  showModal(
    `${icon('lock', 16)} Sistem (/) Kilidini Aç`,
    `
      <p style="margin:0 0 12px;color:var(--fg-2);font-size:var(--t-sm)">
        Sistem diski (<code>/</code>) üzerinde geçici yazma erişimi <strong>10 dakikalığına</strong> açılacak.
        Çekirdek sistem klasörleri silinemez; silme işlemlerinde parola tekrar sorulur.
      </p>
      <form id="sys-unlock-form">
        <div class="field" style="margin-bottom:8px">
          <label for="sys-unlock-pw">Yönetici Parolası</label>
          <input type="password" class="input" id="sys-unlock-pw" autocomplete="current-password" placeholder="Parolanızı girin" required />
        </div>
        <div id="sys-unlock-err" style="color:var(--err);font-size:var(--t-xs);min-height:16px"></div>
      </form>
    `,
    `<button type="button" class="btn" id="sys-unlock-cancel">İptal</button><button type="button" class="btn btn-primary" id="sys-unlock-submit">${icon('lock', 14)} Kilidi Aç</button>`
  );
  const inp = document.getElementById('sys-unlock-pw');
  const errEl = document.getElementById('sys-unlock-err');
  const submitBtn = document.getElementById('sys-unlock-submit');
  const doUnlock = async () => {
    const password = inp?.value || '';
    if (!password) { if (errEl) errEl.textContent = 'Parola gerekli'; inp?.focus(); return; }
    if (errEl) errEl.textContent = '';
    if (submitBtn) submitBtn.disabled = true;
    try {
      const res = await api('/api/files/sys-unlock', { method: 'POST', body: { password }, ignoreAuthLogout: true });
      state.sysUnlockedUntil = res.unlocked_until ? (Date.parse(res.unlocked_until) || (Date.now() + 600000)) : (Date.now() + 600000);
      closeModal();
      toast('Sistem (/) yazma erişimi 10 dakikalığına açıldı');
      render();
    } catch (err) {
      if (errEl) errEl.textContent = err.message || 'Parola doğrulanamadı';
      if (submitBtn) submitBtn.disabled = false;
      inp?.select();
      inp?.focus();
    }
  };
  document.getElementById('sys-unlock-cancel')?.addEventListener('click', closeModal);
  submitBtn?.addEventListener('click', doUnlock);
  document.getElementById('sys-unlock-form')?.addEventListener('submit', (e) => { e.preventDefault(); doUnlock(); });
  setTimeout(() => inp?.focus(), 40);
}

function openConfirmPasswordModal(title, desc, onConfirm) {
  showModal(
    `${icon('shield', 16)} ${esc(title)}`,
    `
      <p style="margin:0 0 12px;color:var(--fg-2);font-size:var(--t-sm)">${esc(desc)}</p>
      <form id="cpw-form">
        <div class="field" style="margin-bottom:8px">
          <label for="cpw-input">Yönetici Parolası</label>
          <input type="password" class="input" id="cpw-input" autocomplete="current-password" placeholder="Onaylamak için yönetici parolanızı girin" required />
        </div>
        <div id="cpw-err" style="color:var(--err);font-size:var(--t-xs);min-height:16px"></div>
      </form>
    `,
    `<button type="button" class="btn" id="cpw-cancel">İptal</button><button type="button" class="btn btn-danger" id="cpw-submit">${icon('trash', 14)} Geri Dönüşüm Kutusuna Taşı</button>`
  );
  const inp = document.getElementById('cpw-input');
  const errEl = document.getElementById('cpw-err');
  const submitBtn = document.getElementById('cpw-submit');
  const doConfirm = async () => {
    const pw = inp?.value || '';
    if (!pw) { if (errEl) errEl.textContent = 'Parola gerekli'; inp?.focus(); return; }
    if (errEl) errEl.textContent = '';
    if (submitBtn) submitBtn.disabled = true;
    try {
      await onConfirm(pw);
      closeModal();
    } catch (err) {
      if (errEl) errEl.textContent = err.message || 'İşlem başarısız';
      if (submitBtn) submitBtn.disabled = false;
      inp?.select();
      inp?.focus();
    }
  };
  document.getElementById('cpw-cancel')?.addEventListener('click', closeModal);
  submitBtn?.addEventListener('click', doConfirm);
  document.getElementById('cpw-form')?.addEventListener('submit', (e) => { e.preventDefault(); doConfirm(); });
  setTimeout(() => inp?.focus(), 40);
}

async function openFilePreview(path, kind, name, opts = {}) {
  const cloudMode = opts.isCloud !== undefined ? !!opts.isCloud : isCloudFiles();
  const remote = opts.remote || (cloudMode ? state.filesSource.remote : '');
  const mount = cloudMode ? '' : (opts.mount !== undefined ? opts.mount : activeMount());
  const baseDl = cloudMode
    ? `/api/cloud/download?remote=${encodeURIComponent(remote)}&path=${encodeURIComponent(path)}`
    : `/api/files/download?path=${encodeURIComponent(path)}${mountQuery(mount)}`;
  const inlineUrl = `${baseDl}&inline=1`;
  const isPdf = kind === 'pdf' || /\.pdf$/i.test(name || path);

  if (kind === 'image') {
    showModal(
      `${icon('image', 17)} ${esc(name)}`,
      `<div style="text-align:center"><img src="${inlineUrl}" alt="${esc(name)}" style="max-width:100%;max-height:66vh;border-radius:12px" /></div>`,
      `<a class="btn btn-primary" href="${baseDl}">${icon('download', 14)} İndir</a><button class="btn" id="fp-close">Kapat</button>`,
      true
    );
    document.getElementById('fp-close').addEventListener('click', closeModal);
    return;
  }
  if (kind === 'video') {
    showModal(
      `${icon('video', 17)} ${esc(name)}`,
      `<div style="text-align:center"><video controls preload="metadata" style="max-width:100%;max-height:66vh;border-radius:12px" src="${inlineUrl}"></video></div>`,
      `<a class="btn btn-primary" href="${baseDl}">${icon('download', 14)} İndir</a><button class="btn" id="fp-close">Kapat</button>`,
      true
    );
    document.getElementById('fp-close').addEventListener('click', closeModal);
    return;
  }
  if (kind === 'audio') {
    showModal(
      `${icon('music', 17)} ${esc(name)}`,
      `<div style="padding:18px 8px"><audio controls style="width:100%" src="${inlineUrl}"></audio></div>`,
      `<a class="btn btn-primary" href="${baseDl}">${icon('download', 14)} İndir</a><button class="btn" id="fp-close">Kapat</button>`,
      false
    );
    document.getElementById('fp-close').addEventListener('click', closeModal);
    return;
  }
  if (isPdf) {
    showModal(
      `${icon('file', 17)} ${esc(name)}`,
      `<iframe src="${inlineUrl}" style="width:100%;height:68vh;border:none;border-radius:10px;background:#fff" title="${esc(name)}"></iframe>`,
      `<a class="btn btn-primary" href="${baseDl}">${icon('download', 14)} İndir</a><button class="btn" id="fp-close">Kapat</button>`,
      true
    );
    document.getElementById('fp-close').addEventListener('click', closeModal);
    return;
  }
  if (!cloudMode && isSheetPreviewEntry(name || path)) {
    showModal(
      `${icon('file', 17)} ${esc(name)}`,
      '<div class="cell-sub">Tablo okunuyor...</div>',
      `<a class="btn btn-primary" href="${baseDl}">${icon('download', 14)} İndir</a><button class="btn" id="fp-close">Kapat</button>`,
      true
    );
    document.getElementById('fp-close').addEventListener('click', closeModal);
    try {
      const res = await api(`/api/files/sheet-preview?path=${encodeURIComponent(path)}${mountQuery(mount)}`);
      const renderModalSheet = (idx) => {
        const mb = document.querySelector('.modal-body');
        if (!mb) return;
        mb.innerHTML = `<div class="preview-sheet-modal">${renderSheetPreviewHTML(res, idx, 'data-modal-sheet-tab')}</div>`;
        mb.querySelectorAll('[data-modal-sheet-tab]').forEach((btn) => {
          btn.addEventListener('click', () => renderModalSheet(Number(btn.dataset.modalSheetTab) || 0));
        });
      };
      renderModalSheet(0);
    } catch (err) {
      const mb = document.querySelector('.modal-body');
      if (mb) mb.innerHTML = `<div style="color:var(--err)">${esc(err.message)}</div>`;
    }
    return;
  }
  if (!cloudMode && isDocPreviewEntry(name || path)) {
    showModal(
      `${icon('file', 17)} ${esc(name)}`,
      '<div class="cell-sub">Belge okunuyor...</div>',
      `<a class="btn btn-primary" href="${baseDl}">${icon('download', 14)} İndir</a><button class="btn" id="fp-close">Kapat</button>`,
      true
    );
    document.getElementById('fp-close').addEventListener('click', closeModal);
    try {
      const res = await api(`/api/files/doc-preview?path=${encodeURIComponent(path)}${mountQuery(mount)}`);
      const mb = document.querySelector('.modal-body');
      if (mb) {
        mb.innerHTML = `<div class="preview-doc-paper" style="max-height:66vh">${esc(res.text || '')}</div>${res.truncated ? '<div class="preview-trunc-note">Önizleme ilk 24.000 karakterle sınırlıdır.</div>' : ''}`;
      }
    } catch (err) {
      const mb = document.querySelector('.modal-body');
      if (mb) mb.innerHTML = `<div style="color:var(--err)">${esc(err.message)}</div>`;
    }
    return;
  }
  if (kind === 'text' || isTextPreviewEntry({ name: name || path, kind })) {
    if (cloudMode) {
      showModal(
        `${icon('eye', 17)} ${esc(name)}`,
        '<div class="cell-sub">Okunuyor...</div>',
        `<a class="btn btn-primary" href="${baseDl}">${icon('download', 14)} İndir</a><button class="btn" id="fp-close">Kapat</button>`,
        true
      );
      document.getElementById('fp-close').addEventListener('click', closeModal);
      try {
        const cap = 512 * 1024;
        const resp = await fetch(`${inlineUrl}&max=${cap}`, { credentials: 'include' });
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        const { text } = await readTextCapped(resp, cap);
        const mb = document.querySelector('.modal-body');
        if (mb) mb.innerHTML = `<pre class="log-view" style="max-height:60vh;overflow:auto">${esc(text)}</pre>`;
      } catch (err) {
        const mb = document.querySelector('.modal-body');
        if (mb) mb.innerHTML = `<div style="color:var(--err)">${esc(err.message)}</div>`;
      }
      return;
    }
    showModal(
      `${icon('edit', 17)} ${esc(name)}`,
      '<div class="cell-sub">Okunuyor...</div>',
      `<a class="btn" href="${baseDl}">${icon('download', 14)} İndir</a><button class="btn" id="fp-close">Kapat</button><button class="btn btn-primary" id="fp-save">${icon('check', 14)} Kaydet (Ctrl+S)</button>`,
      true
    );
    document.getElementById('fp-close').addEventListener('click', closeModal);
    try {
      const res = await api(`/api/files/preview?path=${encodeURIComponent(path)}${mountQuery(mount)}`);
      const mb = document.querySelector('.modal-body');
      if (!mb) return;
      mb.innerHTML = `<textarea class="textarea" id="fp-editor" style="min-height:54vh">${esc(res.content)}</textarea>`;
      const ed = document.getElementById('fp-editor');
      const doSave = async () => {
        try {
          await api('/api/files/content', { method: 'PUT', body: { path, content: ed.value, mount } });
          toast(`${name} kaydedildi`);
          loadFiles(state.filesPath);
        } catch (err) { toast(err.message, 'err'); }
      };
      document.getElementById('fp-save')?.addEventListener('click', doSave);
      ed?.addEventListener('keydown', (ev) => { if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 's') { ev.preventDefault(); doSave(); } });
    } catch (err) {
      const mb = document.querySelector('.modal-body');
      if (mb) mb.innerHTML = `<div style="color:var(--err)">${esc(err.message)}</div>`;
    }
    return;
  }
  window.location.href = baseDl;
}

function renderQRMarkup(text, size = 168) {
  try {
    return `<div class="share-qr-frame">${qrSVG(text, size)}</div>`;
  } catch (err) {
    return `<div class="share-qr-err">${esc(err.message || 'QR oluşturulamadı')}</div>`;
  }
}

function shareBaseOptions() {
  const opts = [];
  const seen = new Set();
  const pub = String(state.prefs?.public_url || '').trim().replace(/\/+$/, '');
  if (pub && (pub.startsWith('http://') || pub.startsWith('https://'))) {
    seen.add(pub);
    opts.push({ id: 'public', label: 'Özel Alan Adı', base: pub });
  }
  if (!seen.has(location.origin)) {
    seen.add(location.origin);
    opts.push({ id: 'current', label: 'Mevcut Adres', base: location.origin });
  }
  const portPart = location.port ? `:${location.port}` : '';
  const ips = (state.system?.ips || []).map((raw) => String(raw).split(' ')[0].trim()).filter(Boolean);
  const tsIP = ips.find((ip) => ip.startsWith('100.'));
  if (tsIP) {
    const base = `http://${tsIP}${portPart}`;
    if (!seen.has(base)) { seen.add(base); opts.push({ id: 'tailscale', label: `Tailscale (${tsIP})`, base }); }
  }
  const lanIP = ips.find((ip) => ip.startsWith('192.168.') || ip.startsWith('10.') || /^172\.(1[6-9]|2\d|3[0-1])\./.test(ip));
  if (lanIP) {
    const base = `http://${lanIP}${portPart}`;
    if (!seen.has(base)) { seen.add(base); opts.push({ id: 'lan', label: `Yerel Ağ (${lanIP})`, base }); }
  }
  return opts;
}

function shareBaseDisplay(b) {
  if (b?.id === 'tailscale') return { label: 'Tailscale', icon: 'cloud' };
  if (b?.id === 'lan') return { label: 'Yerel Ağ', icon: 'globe' };
  if (b?.id === 'public') return { label: 'Alan Adı', icon: 'globe' };
  return { label: 'Mevcut Adres', icon: 'link' };
}
function shareBasePill(b, attr, active, extra='') {
  const d = shareBaseDisplay(b);
  return `<button type="button" class="pill ${active ? 'active' : ''}" ${attr} ${extra} title="${esc(b.label)}">${icon(d.icon, 13)} ${esc(d.label)}</button>`;
}

function openShareQRModal(token, fileName, selectedBaseIdx = 0) {
  const bases = shareBaseOptions();
  let baseIdx = Math.min(selectedBaseIdx, Math.max(0, bases.length - 1));
  const currentURL = () => `${bases[baseIdx]?.base || location.origin}/s/${token}`;

  showModal(
    `${icon('qr', 17)} QR Kod — ${esc(fileName)}`,
    `
      <div class="share-qr-modal">
        ${bases.length > 1 ? `
          <div class="pills share-base-pills">
            ${bases.map((b, i) => shareBasePill(b, `data-qrm-base="${i}"`, i === baseIdx)).join('')}
          </div>
        ` : ''}
        <div id="share-qr-modal-box">${renderQRMarkup(currentURL(), 220)}</div>
        <div class="share-link-box" style="width:100%">
          <input class="input mono" id="share-qr-modal-url" type="text" readonly value="${esc(currentURL())}" />
          <button class="btn btn-primary btn-sm" id="share-qr-modal-copy">${icon('copy', 14)} Kopyala</button>
        </div>
        <span class="share-qr-hint">Telefon kamerasıyla tarayarak dosyayı doğrudan açabilirsin.</span>
      </div>
    `,
    `<button class="btn" id="share-qr-back">${icon('chevronLeft', 14)} Tüm Paylaşımlar</button><button class="btn btn-primary" id="share-qr-done">Tamam</button>`
  );
  document.getElementById('share-qr-done')?.addEventListener('click', closeModal);
  document.getElementById('share-qr-back')?.addEventListener('click', () => openSharesManagerModal(baseIdx));
  document.querySelectorAll('[data-qrm-base]').forEach((b) => b.addEventListener('click', () => {
    baseIdx = Number(b.dataset.qrmBase) || 0;
    document.querySelectorAll('[data-qrm-base]').forEach((x) => x.classList.toggle('active', x === b));
    const url = currentURL();
    const out = document.getElementById('share-qr-modal-url');
    const qrBox = document.getElementById('share-qr-modal-box');
    if (out) out.value = url;
    if (qrBox) qrBox.innerHTML = renderQRMarkup(url, 220);
  }));
  document.getElementById('share-qr-modal-copy')?.addEventListener('click', async () => {
    const url = currentURL();
    try { await navigator.clipboard.writeText(url); toast('Paylaşım linki kopyalandı'); }
    catch {
      document.getElementById('share-qr-modal-url')?.select();
      toast('Link seçildi — Ctrl+C ile kopyalayabilirsin');
    }
  });
}

function formatShareRemaining(expStr) {
  if (!expStr) return 'Süresiz';
  const ms = new Date(expStr).getTime() - Date.now();
  if (Number.isNaN(ms) || ms <= 0) return 'Süresi doldu';
  const mins = Math.floor(ms / 60000);
  if (mins < 60) return `${Math.max(1, mins)} dk kaldı`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs} sa kaldı`;
  return `${Math.floor(hrs / 24)} gün kaldı`;
}

async function downloadZipSelection(paths, archiveName = 'alcove-arsiv.zip', mount = activeMount()) {
  const list = Array.isArray(paths) ? paths.filter(Boolean) : [];
  if (!list.length) return;
  let finalName = String(archiveName || 'alcove-arsiv.zip').trim() || 'alcove-arsiv.zip';
  if (!finalName.toLowerCase().endsWith('.zip')) finalName += '.zip';
  const startMs = Date.now();
  const job = {
    id: `local-zip-${startMs}-${Math.random().toString(36).slice(2, 7)}`,
    kind: 'archive',
    local: true,
    title: `${finalName} indiriliyor`,
    target: `${list.length} öğe`,
    status: 'running',
    progress: -1,
    detail: 'Arşiv akışı hazırlanıyor...',
    output: '',
    error: '',
    started_at: new Date(startMs).toISOString(),
    finished_at: '',
  };
  state.localJobs.unshift(job);
  trimLocalJobs();
  updateJobsUI();

  try {
    const res = await fetch('/api/files/zip-download', {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        'Content-Type': 'application/json',
        ...(state.csrf ? { 'X-CSRF-Token': state.csrf } : {}),
      },
      body: JSON.stringify({ paths: list, name: finalName, mount }),
    });
    if (!res.ok) {
      let msg = `İndirme başarısız (${res.status})`;
      try {
        const errData = await res.json();
        if (errData?.error) msg = errData.error;
      } catch {}
      throw new Error(msg);
    }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = finalName;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 5000);
    job.status = 'done';
    job.progress = 100;
    job.detail = fmtBytes(blob.size);
    job.finished_at = new Date().toISOString();
    updateJobsUI();
    toast(`${finalName} indirildi (${fmtBytes(blob.size)})`);
  } catch (err) {
    job.status = 'error';
    job.progress = 100;
    job.error = err.message || 'Arşiv indirilemedi';
    job.detail = job.error;
    job.finished_at = new Date().toISOString();
    updateJobsUI();
    toast(job.error, 'err');
  }
}

function openCreateZipShareModal(paths, destDir) {
  const list = Array.isArray(paths) ? paths.filter(Boolean) : [];
  if (!list.length) return;
  const defaultName = 'alcove-arsiv.zip';
  showModal(
    `${icon('archive', 17)} .zip Oluştur ve Paylaş`,
    `
      <div class="cell-sub" style="margin-bottom:12px">Seçili <strong style="color:var(--fg)">${list.length}</strong> öğe bu klasörde arşivlenip hemen paylaşım ekranına açılacak.</div>
      <div class="field" style="margin-bottom:0">
        <label for="zip-name-inp">Arşiv Dosya Adı</label>
        <input class="input mono" id="zip-name-inp" type="text" value="${esc(defaultName)}" maxlength="120" autocomplete="off" />
      </div>
    `,
    `<button class="btn" id="zip-create-cancel">İptal</button><button class="btn btn-primary" id="zip-create-go">${icon('archive', 14)} Oluştur &amp; Paylaş</button>`
  );
  const inp = document.getElementById('zip-name-inp');
  inp?.focus();
  inp?.select();
  const submit = async () => {
    const btn = document.getElementById('zip-create-go');
    const name = (inp?.value || '').trim() || defaultName;
    if (btn) { btn.disabled = true; btn.textContent = 'Arşivleniyor...'; }
    try {
      const res = await api('/api/files/zip-create', {
        method: 'POST',
        body: { dir: destDir || '', name, paths: list, mount: activeMount() },
      });
      await pollJobsNow().catch(() => {});
      state.filesSelected = [];
      await loadFiles(destDir || '');
      const entry = res?.entry;
      if (entry?.path) {
        toast(`${entry.name} oluşturuldu`);
        openCreateShareModal(entry.path, entry.name, false);
      } else {
        closeModal();
        toast('Arşiv oluşturuldu');
      }
    } catch (err) {
      toast(err.message, 'err');
      if (btn) { btn.disabled = false; btn.innerHTML = `${icon('archive', 14)} Oluştur &amp; Paylaş`; }
    }
  };
  document.getElementById('zip-create-cancel')?.addEventListener('click', closeModal);
  document.getElementById('zip-create-go')?.addEventListener('click', submit);
  inp?.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); submit(); } });
}

function openCreateShareModal(relPath, fileName, isDir = false, opts = {}) {
  let ttlHours = 24;
  let maxDownloads = 0;
  let baseIdx = 0;
  const bases = shareBaseOptions();
  const isCloudShare = opts.source === 'cloud';
  const cloudRemote = isCloudShare ? (opts.remote || '') : '';

  const renderForm = () => {
    showModal(
      `${icon('link', 17)} Paylaşım Linki Oluştur`,
      `
        <div class="cell-sub" style="margin-bottom:12px">
          ${isDir ? 'Klasör' : 'Dosya'}: <strong style="color:var(--fg)">${esc(fileName)}</strong>
          ${isCloudShare ? `<span class="badge" style="margin-left:6px">${icon('cloud', 12)} Bulut: ${esc(cloudRemote)}</span>` : ''}
          ${isDir ? '<div style="margin-top:4px;font-size:12px">Klasör (alıcı içeriği görüp .zip olarak indirebilir)</div>' : ''}
        </div>
        <div class="field">
          <label>Geçerlilik Süresi</label>
          <div class="pills" id="share-ttl-pills">
            ${[[1, '1 Saat'], [24, '24 Saat'], [168, '7 Gün'], [0, 'Süresiz']].map(([h, lbl]) => `<button type="button" class="pill ${ttlHours === h ? 'active' : ''}" data-share-ttl="${h}">${lbl}</button>`).join('')}
          </div>
        </div>
        <div class="field">
          <label for="share-limit-sel">İndirme Limiti</label>
          <select class="select" id="share-limit-sel">
            <option value="0" ${maxDownloads === 0 ? 'selected' : ''}>Sınırsız</option>
            <option value="1" ${maxDownloads === 1 ? 'selected' : ''}>Tek Seferlik (1)</option>
            <option value="5" ${maxDownloads === 5 ? 'selected' : ''}>5 İndirme</option>
            <option value="25" ${maxDownloads === 25 ? 'selected' : ''}>25 İndirme</option>
          </select>
        </div>
        <div class="field">
          <label for="share-alias-inp">Özel Kısa Ad (İsteğe bağlı)</label>
          <input class="input mono" id="share-alias-inp" type="text" placeholder="ör. sunum veya boş bırak (otomatik kısa kod)" maxlength="32" autocomplete="off" />
        </div>
        <div class="field" style="margin-bottom:0">
          <label for="share-pass-inp">Parola Koruması (İsteğe bağlı)</label>
          <input class="input" id="share-pass-inp" type="password" placeholder="Boş bırakırsan parolasız indirme kartı açılır" autocomplete="new-password" />
        </div>
      `,
      `<button class="btn" id="share-cancel">İptal</button><button class="btn btn-primary" id="share-go">${icon('link', 14)} Link Oluştur</button>`
    );
    document.getElementById('share-cancel')?.addEventListener('click', closeModal);
    document.querySelectorAll('[data-share-ttl]').forEach((b) => b.addEventListener('click', () => {
      ttlHours = Number(b.dataset.shareTtl);
      document.querySelectorAll('[data-share-ttl]').forEach((x) => x.classList.toggle('active', x === b));
    }));
    document.getElementById('share-limit-sel')?.addEventListener('change', (e) => {
      maxDownloads = Number(e.target.value) || 0;
    });
    document.getElementById('share-go')?.addEventListener('click', async (e) => {
      const btn = e.currentTarget;
      const password = document.getElementById('share-pass-inp')?.value || '';
      const alias = (document.getElementById('share-alias-inp')?.value || '').trim();
      btn.disabled = true;
      btn.textContent = 'Oluşturuluyor...';
      try {
        const created = await api('/api/shares', {
          method: 'POST',
          body: {
            path: relPath, ttl_hours: ttlHours, max_downloads: maxDownloads, password, alias,
            ...(isCloudShare ? { source: 'cloud', remote: cloudRemote } : {}),
          },
        });
        const listRes = await api('/api/shares').catch(() => null);
        if (listRes?.items) state.shares = listRes.items;
        render();
        renderResult(created);
      } catch (err) {
        toast(err.message, 'err');
        btn.disabled = false;
        btn.innerHTML = `${icon('link', 14)} Link Oluştur`;
      }
    });
  };

  const renderResult = (created) => {
    const shareURL = () => `${bases[baseIdx]?.base || location.origin}/s/${created.token}`;
    showModal(
      `${icon('check', 17)} Paylaşım Linki Hazır`,
      `
        <div class="share-result-grid">
          <div>
            <div class="cell-sub" style="margin-bottom:10px">
              <strong style="color:var(--fg)">${esc(created.name)}</strong>${created.is_dir ? ' <span class="badge">Klasör</span>' : ''} · ${esc(formatShareRemaining(created.expires_at))} · ${created.max_downloads ? `${created.max_downloads} indirme` : 'Sınırsız'}${created.has_password ? ' · Parolalı' : ''}
            </div>
            ${bases.length > 1 ? `
              <div class="field">
                <label>Adres Tabanı</label>
                <div class="pills share-base-pills">
                  ${bases.map((b, i) => shareBasePill(b, `data-share-base="${i}"`, i === baseIdx)).join('')}
                </div>
              </div>
            ` : ''}
            <div class="field" style="margin-bottom:0">
              <label for="share-url-out">Doğrudan Paylaşım Adresi</label>
              <div class="share-link-box">
                <input class="input mono" id="share-url-out" type="text" readonly value="${esc(shareURL())}" />
                <button class="btn btn-primary btn-sm" id="share-copy-btn">${icon('copy', 14)} Kopyala</button>
              </div>
            </div>
          </div>
          <div class="share-qr-card">
            <div id="share-qr-live">${renderQRMarkup(shareURL(), 168)}</div>
            <span class="share-qr-hint">Telefonla tara</span>
          </div>
        </div>
      `,
      `<button class="btn" id="share-open-all">${icon('list', 14)} Tüm Paylaşımları Gör</button><button class="btn btn-primary" id="share-done">Tamam</button>`,
      true
    );
    document.getElementById('share-done')?.addEventListener('click', closeModal);
    document.getElementById('share-open-all')?.addEventListener('click', () => openSharesManagerModal(baseIdx));
    document.querySelectorAll('[data-share-base]').forEach((b) => b.addEventListener('click', () => {
      baseIdx = Number(b.dataset.shareBase) || 0;
      document.querySelectorAll('[data-share-base]').forEach((x) => x.classList.toggle('active', x === b));
      const url = shareURL();
      const out = document.getElementById('share-url-out');
      const qrBox = document.getElementById('share-qr-live');
      if (out) out.value = url;
      if (qrBox) qrBox.innerHTML = renderQRMarkup(url, 168);
    }));
    document.getElementById('share-copy-btn')?.addEventListener('click', async () => {
      const url = shareURL();
      try { await navigator.clipboard.writeText(url); toast('Paylaşım linki kopyalandı'); }
      catch {
        const out = document.getElementById('share-url-out');
        out?.select();
        toast('Link seçildi — Ctrl+C ile kopyalayabilirsin');
      }
    });
  };

  renderForm();
}

async function openSharesManagerModal(selectedBaseIdx = 0) {
  try {
    const res = await api('/api/shares');
    state.shares = res.items || [];
  } catch (err) {
    toast(err.message, 'err');
  }
  const bases = shareBaseOptions();
  let baseIdx = Math.min(selectedBaseIdx, Math.max(0, bases.length - 1));
  const currentBase = () => bases[baseIdx]?.base || location.origin;

  showModal(
    `${icon('link', 17)} Aktif Dosya Paylaşımları (${state.shares.length})`,
    `
      ${bases.length > 1 ? `
        <div class="field">
          <label>Kopyalama Adres Tabanı</label>
          <div class="pills share-base-pills">
            ${bases.map((b, i) => shareBasePill(b, `data-mgr-base="${i}"`, i === baseIdx)).join('')}
          </div>
          <div class="share-base-note">${icon('check', 12)} Seçili: <strong id="share-base-current-label">${esc(shareBaseDisplay(bases[baseIdx]).label)}</strong></div>
        </div>
      ` : ''}
      ${state.shares.length === 0 ? `<div class="share-empty"><div class="share-empty-icon">${icon('link', 24)}</div><h3>Aktif paylaşım yok</h3><p>Dosyalar penceresindeki bir dosya veya klasöre tıklayıp paylaşım linki oluşturabilirsin.</p><button class="btn btn-sm" id="share-empty-files">${icon('folder', 14)} Dosyalara Git</button></div>` : `
        <div class="share-list">
          ${state.shares.map((sh) => `
            <div class="share-row">
              <div class="share-row-top">
                <div class="share-row-icon${sh.has_password ? ' locked' : ''}">${sh.has_password ? icon('lock', 18) : (sh.is_dir ? icon('folder', 18) : icon('file', 18))}</div>
                <div class="share-row-meta">
                  <div class="share-row-name">
                    <span title="${esc(sh.path)}">${esc(sh.name)}</span>
                    ${sh.is_dir ? '<span class="badge">Klasör</span>' : ''}
                    ${sh.source === 'cloud' ? `<span class="badge">${icon('cloud', 11)} ${esc(sh.remote || 'Bulut')}</span>` : ''}
                    ${sh.has_password ? '<span class="badge">Parolalı</span>' : ''}
                  </div>
                  <div class="cell-sub mono share-row-sub">
                    ${esc(formatShareRemaining(sh.expires_at))} · ${sh.downloads || 0}/${sh.max_downloads > 0 ? sh.max_downloads : '∞'} indirme
                  </div>
                </div>
              </div>
              <div class="share-row-actions">
                <button class="btn btn-sm" data-mgr-qr="${esc(sh.token)}" data-mgr-name="${esc(sh.name)}">${icon('qr', 13)} QR</button>
                <button class="btn btn-sm" data-mgr-copy="${esc(sh.token)}">${icon('copy', 13)} Kopyala</button>
                <button class="btn btn-danger btn-sm" data-mgr-del="${esc(sh.token)}">${icon('trash', 13)} İptal Et</button>
              </div>
            </div>
          `).join('')}
        </div>
      `}
    `,
    `<button class="btn" id="mgr-close">Kapat</button>`,
    true
  );
  document.getElementById('mgr-close')?.addEventListener('click', closeModal);
  document.getElementById('share-empty-files')?.addEventListener('click', closeModal);
  document.querySelectorAll('[data-mgr-base]').forEach((b) => b.addEventListener('click', () => {
    baseIdx = Number(b.dataset.mgrBase) || 0;
    document.querySelectorAll('[data-mgr-base]').forEach((x) => x.classList.toggle('active', x === b));
    const lbl = document.getElementById('share-base-current-label');
    if (lbl) lbl.textContent = shareBaseDisplay(bases[baseIdx]).label;
  }));
  document.querySelectorAll('[data-mgr-qr]').forEach((b) => b.addEventListener('click', () => {
    openShareQRModal(b.dataset.mgrQr, b.dataset.mgrName || 'Paylaşım', baseIdx);
  }));
  document.querySelectorAll('[data-mgr-copy]').forEach((b) => b.addEventListener('click', async () => {
    const url = `${currentBase()}/s/${b.dataset.mgrCopy}`;
    try { await navigator.clipboard.writeText(url); toast('Paylaşım linki kopyalandı'); }
    catch { toast(url); }
  }));
  document.querySelectorAll('[data-mgr-del]').forEach((b) => b.addEventListener('click', async () => {
    const tok = b.dataset.mgrDel;
    b.disabled = true;
    try {
      await api(`/api/shares/${encodeURIComponent(tok)}`, { method: 'DELETE' });
      toast('Paylaşım iptal edildi');
      await openSharesManagerModal(baseIdx);
      render();
    } catch (err) {
      toast(err.message, 'err');
      b.disabled = false;
    }
  }));
}

function bindFilesEvents() {
  document.querySelectorAll('[data-fpane-sheet-tab]').forEach((btn) => {
    btn.addEventListener('click', () => {
      state.filesPreviewSheetIdx = Number(btn.dataset.fpaneSheetTab) || 0;
      render();
    });
  });
  // 5. Files items (Grid cards & List rows — Local & Cloud)
  const openFileItemCtxMenu = (x, y, relPath, name, isDir, kind) => {
    const cloudMode = isCloudFiles();
    const remote = cloudMode ? state.filesSource.remote : '';
    const mount = cloudMode ? '' : activeMount();
    const extMount = !cloudMode && isExternalMount(mount);
    const readOnly = isReadOnlyMount(mount);
    const rootRaw = state.filesListing?.root || '';
    const rootDir = rootRaw === '/' ? '/' : rootRaw.replace(/\/+$/, '');
    const absPath = cloudMode ? `${remote}:${relPath}` : (rootDir === '/' ? `/${relPath}` : (rootDir ? `${rootDir}/${relPath}` : relPath));
    const isPinned = !cloudMode && !extMount && isDir && (state.prefs.pinned_folders || []).includes(relPath);
    const isZip = !cloudMode && !readOnly && !isDir && name.toLowerCase().endsWith('.zip');
    const dlHref = fileDlUrl(relPath, cloudMode, remote, mount);

    openCtxMenu(x, y, [
      { label: state.filesSelected.includes(relPath) ? 'Seçimi Kaldır' : 'Seç', icon: state.filesSelected.includes(relPath) ? 'close' : 'check', onClick: () => {
        const next = new Set(state.filesSelected);
        if (next.has(relPath)) next.delete(relPath); else next.add(relPath);
        state.filesSelected = [...next];
        render();
      } },
      { sep: true },
      isDir
        ? { label: 'Klasörü Aç', icon: 'folder', onClick: () => {
          state.filesFilter = ''; state.filesSelected = [];
          if (cloudMode) loadCloudFiles(remote, relPath, state.filesSource.remoteType);
          else loadFiles(relPath);
        } }
        : { label: (!cloudMode && !readOnly && isTextPreviewEntry({ name, kind })) ? 'Düzenle / Büyük Aç' : 'Önizle / Büyük Aç', icon: (!cloudMode && !readOnly && isTextPreviewEntry({ name, kind })) ? 'edit' : 'eye', onClick: () => openFilePreview(relPath, kind, name, { isCloud: cloudMode, remote, mount }) },
      { label: 'Kopyala', icon: 'copy', onClick: () => setFileClipboard('copy', [{ path: relPath, name, is_dir: isDir }]) },
      !readOnly ? { label: 'Kes (Taşı)', icon: 'scissors', onClick: () => setFileClipboard('cut', [{ path: relPath, name, is_dir: isDir }]) } : null,
      !cloudMode && isZip
        ? { label: 'Buraya Çıkar (.zip)', icon: 'archive', onClick: () => extractZipFile(relPath, state.filesPath) }
        : null,
      !cloudMode && !extMount && isDir
        ? { label: isPinned ? 'Hızlı Erişimden Kaldır' : 'Hızlı Erişime Sabitle', icon: 'pin', onClick: () => togglePinFolder(relPath) }
        : null,
      !extMount
        ? (isDir
          ? { label: 'Klasörü Paylaş (Link)', icon: 'link', onClick: () => openCreateShareModal(relPath, name, true, cloudMode ? { source: 'cloud', remote } : {}) }
          : { label: 'Paylaş (Link Oluştur)', icon: 'link', onClick: () => openCreateShareModal(relPath, name, false, cloudMode ? { source: 'cloud', remote } : {}) })
        : null,
      !isDir
        ? { label: 'İndir', icon: 'download', href: dlHref, download: true }
        : (!cloudMode ? { label: '.zip Olarak İndir', icon: 'archive', onClick: () => downloadZipSelection([relPath], `${name}.zip`, mount) } : null),
      !cloudMode && isDir && state.isAdmin
        ? { label: 'Terminal’de Aç', icon: 'terminal', onClick: () => { state.termTarget = 'host'; state.termCwd = absPath; disposeXterm(); disconnectTerminalWS(); openWin('terminal'); } }
        : null,
      state.isAdmin ? { label: 'Yolu Kopyala', icon: 'copy', onClick: () => copyText(absPath, `Kopyalandı: ${absPath}`) } : null,
      !readOnly ? { sep: true } : null,
      !cloudMode && !readOnly ? { label: 'Ad Değiştir', icon: 'edit', onClick: async () => {
        const nn = await promptDialog('Yeni ad:', name, { title: 'Ad değiştir' });
        if (!nn || nn === name) return;
        try {
          await api('/api/files/rename', { method: 'POST', body: { path: relPath, new_name: nn, mount } });
          if (state.filesPreviewItem && state.filesPreviewItem.path === relPath && state.filesPreviewItem.sourceType === 'local' && (state.filesPreviewItem.mount || '') === mount) {
            clearFilesPreview();
          }
          toast('Ad değiştirildi');
          loadFiles(state.filesPath);
        } catch (err) { toast(err.message, 'err'); }
      } } : null,
      !readOnly ? { label: cloudMode ? 'Sil' : 'Geri Dönüşüm Kutusuna Taşı', icon: 'trash', danger: true, onClick: async () => {
        if (!cloudMode && mount === '/') {
          openConfirmPasswordModal(
            'Sistem Dosyasını Sil',
            `"${name}" Sistem (/) diskinden geri dönüşüm kutusuna taşınacak. Devam etmek için yönetici parolanızı tekrar girin.`,
            async (pw) => {
              await api(`/api/files?path=${encodeURIComponent(relPath)}${mountQuery(mount)}`, {
                method: 'DELETE',
                headers: { 'X-Confirm-Password': pw },
                ignoreAuthLogout: true,
              });
              if (state.filesPreviewItem && state.filesPreviewItem.path === relPath) clearFilesPreview();
              toast('Geri dönüşüm kutusuna taşındı');
              refreshCurrentFiles();
            }
          );
          return;
        }
        if (!(await confirmDialog(cloudMode ? `"${name}" kalıcı olarak silinsin mi?` : `"${name}" geri dönüşüm kutusuna taşınsın mı?`))) return;
        try {
          if (cloudMode) {
            await api(`/api/cloud/item?remote=${encodeURIComponent(remote)}&path=${encodeURIComponent(relPath)}&is_dir=${isDir ? '1' : '0'}`, { method: 'DELETE' });
          } else {
            await api(`/api/files?path=${encodeURIComponent(relPath)}${mountQuery(mount)}`, { method: 'DELETE' });
          }
          if (state.filesPreviewItem && state.filesPreviewItem.path === relPath) clearFilesPreview();
          toast(cloudMode ? 'Silindi' : 'Geri dönüşüm kutusuna taşındı');
          refreshCurrentFiles();
        } catch (err) { toast(err.message, 'err'); }
      } } : null,
    ]);
  };
  document.querySelectorAll('[data-ctx-fpath]').forEach((el) => {
    el.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      openFileItemCtxMenu(e.clientX, e.clientY, el.dataset.ctxFpath, el.dataset.ctxFname, el.dataset.ctxFdir === '1', el.dataset.ctxFkind);
    });
  });
  document.querySelectorAll('[data-fmore]').forEach((btn) => {
    btn.addEventListener('click', (e) => {
      e.preventDefault(); e.stopPropagation();
      const rect = btn.getBoundingClientRect();
      openFileItemCtxMenu(rect.left, rect.bottom + 4, btn.dataset.fmore, btn.dataset.fname, btn.dataset.fdir === '1', btn.dataset.fkind);
    });
  });
  // 5a2. Mobile long-press context menu for sidebar items (hamburger drawer)
  const sidebarEl = document.getElementById('files-sidebar');
  if (sidebarEl) {
    let lpTimer = null, lpX = 0, lpY = 0;
    const cancelLp = () => { if (lpTimer) { clearTimeout(lpTimer); lpTimer = null; } };
    sidebarEl.addEventListener('pointerdown', (e) => {
      runtime.sidebarLongPressTarget = null;
      if (e.pointerType === 'mouse') return;
      const target = e.target.closest('[data-ctx-place], [data-ctx-cloud], [data-ctx-disk], [data-ctx-sb-places-head], [data-ctx-sb-recent-head]');
      if (!target) return;
      lpX = e.clientX; lpY = e.clientY;
      cancelLp();
      lpTimer = setTimeout(() => {
        lpTimer = null;
        runtime.sidebarLongPressAt = Date.now();
        runtime.sidebarLongPressTarget = target;
        target.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: lpX, clientY: lpY, button: 2 }));
        try { navigator.vibrate?.(8); } catch {}
      }, 480);
    });
    sidebarEl.addEventListener('pointermove', (e) => {
      if (lpTimer && (Math.abs(e.clientX - lpX) > 10 || Math.abs(e.clientY - lpY) > 10)) cancelLp();
    });
    sidebarEl.addEventListener('pointerup', cancelLp);
    sidebarEl.addEventListener('pointercancel', cancelLp);
    sidebarEl.addEventListener('pointerleave', cancelLp);
    sidebarEl.addEventListener('contextmenu', (e) => {
      if (e.isTrusted && Date.now() - (runtime.sidebarLongPressAt || 0) < 800) { e.preventDefault(); e.stopPropagation(); }
    }, true);
    sidebarEl.addEventListener('click', (e) => {
      const lt = runtime.sidebarLongPressTarget;
      if (lt && Date.now() - (runtime.sidebarLongPressAt || 0) < 700 && (e.target === lt || lt.contains(e.target))) {
        e.preventDefault(); e.stopPropagation();
        runtime.sidebarLongPressTarget = null;
      }
    }, true);
  }
  // 5b. Files sidebar: places items context menu
  document.querySelectorAll('[data-ctx-place]').forEach((el) => {
    el.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const placePath = el.dataset.ctxPlace;
      const placeName = el.dataset.ctxPlaceName || placePath;
      const isPinned = el.dataset.ctxPlacePinned === '1';
      const idx = Number(el.dataset.ctxPlaceIdx);
      const len = Number(el.dataset.ctxPlaceLen);
      openCtxMenu(e.clientX, e.clientY, [
        { label: 'Klasörü Aç', icon: 'folder', onClick: () => { state.filesFilter = ''; state.filesSelected = []; loadFiles(placePath, ''); } },
        idx > 0 ? { label: 'Yukarı Taşı', icon: 'arrowUp', onClick: () => movePlaceItem(placePath, -1) } : null,
        idx < len - 1 ? { label: 'Aşağı Taşı', icon: 'chevronDown', onClick: () => movePlaceItem(placePath, 1) } : null,
        { sep: true },
        { label: 'Hızlı Erişimden Gizle', icon: 'trash', danger: true, onClick: () => hidePlaceItem({ path: placePath, name: placeName, isPinned }) },
      ]);
    });
  });
  // 5b2. Files sidebar: empty area / YERLER header / SON GİDİLENLER header context menu
  const openSidebarEmptyCtxMenu = (x, y) => {
    const canAddCurrent = !isCloudFiles() && !activeMount() && !!state.filesPath;
    const hiddenPlacesCount = (state.prefs.hidden_places || []).length;
    const hasRecent = (state.filesRecent || []).length > 0;
    openCtxMenu(x, y, [
      canAddCurrent ? { label: 'Mevcut Klasörü Hızlı Erişime Ekle', icon: 'plus', onClick: () => addPlacePath(state.filesPath) } : null,
      { label: state.prefs.hide_recent_files ? 'Son Gidilenleri Göster' : 'Son Gidilenleri Gizle', icon: 'eye', onClick: () => persistPrefs({ hide_recent_files: !state.prefs.hide_recent_files }) },
      hasRecent ? { label: 'Son Gidilenleri Temizle', icon: 'trash', onClick: () => { state.filesRecent = []; toast('Son gidilenler temizlendi'); render(); } } : null,
      hiddenPlacesCount > 0 ? { label: `Gizlenen Yerleri Geri Getir (${hiddenPlacesCount})`, icon: 'refresh', onClick: () => { persistPrefs({ hidden_places: [] }); toast('Gizlenen yerler geri getirildi'); } } : null,
      { sep: true },
      state.isAdmin ? { label: 'Bulut Sürücüsü Bağla', icon: 'cloud', onClick: () => openAddCloudModal() } : null,
    ]);
  };
  document.getElementById('files-sidebar')?.addEventListener('contextmenu', (e) => {
    if (e.target.closest('[data-ctx-place], [data-ctx-cloud], [data-ctx-disk], [data-ctx-sb-recent-head], input, .sidebar-item')) return;
    e.preventDefault(); e.stopPropagation();
    openSidebarEmptyCtxMenu(e.clientX, e.clientY);
  });
  document.querySelector('[data-ctx-sb-places-head]')?.addEventListener('contextmenu', (e) => {
    e.preventDefault(); e.stopPropagation();
    openSidebarEmptyCtxMenu(e.clientX, e.clientY);
  });
  document.querySelector('[data-ctx-sb-recent-head]')?.addEventListener('contextmenu', (e) => {
    e.preventDefault(); e.stopPropagation();
    openCtxMenu(e.clientX, e.clientY, [
      { label: 'Son Gidilenleri Temizle', icon: 'trash', onClick: () => { state.filesRecent = []; toast('Son gidilenler temizlendi'); render(); } },
      { label: 'Son Gidilenleri Gizle', icon: 'eye', onClick: () => persistPrefs({ hide_recent_files: true }) },
    ]);
  });
  // 5b3. Files sidebar: disks context menu
  document.querySelectorAll('[data-ctx-disk]').forEach((el) => {
    el.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const mnt = el.dataset.ctxDisk || '/';
      const lbl = el.dataset.ctxDiskLabel || mnt;
      const free = el.dataset.ctxDiskFree || '';
      openCtxMenu(e.clientX, e.clientY, [
        { label: 'Diski Aç', icon: 'folder', onClick: () => { state.filesFilter = ''; state.filesSelected = []; loadFiles('', mnt, lbl); } },
        { label: 'Yolu Kopyala', icon: 'copy', onClick: () => {
          navigator.clipboard?.writeText(mnt).then(() => toast('Disk yolu kopyalandı')).catch(() => toast('Yol kopyalanamadı', 'err'));
        } },
        { label: 'Bu Disk Kökünde Terminal Aç', icon: 'terminal', onClick: () => { state.termTarget = 'host'; state.termCwd = mnt; disposeXterm(); disconnectTerminalWS(); openWin('terminal'); } },
        { sep: true },
        { label: free ? `Boş Alan: ${free}` : 'Disk Bilgisi', icon: 'database', onClick: null },
        { label: 'Diskleri Yenile', icon: 'refresh', onClick: async () => { await loadFilesMeta(); render(); toast('Disk listesi yenilendi'); } },
      ]);
    });
  });
  // 5c. Files sidebar: cloud remotes context menu
  document.querySelectorAll('[data-ctx-cloud]').forEach((el) => {
    el.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const name = el.dataset.ctxCloud;
      const src = el.dataset.ctxCloudSrc;
      const rType = el.dataset.ctxCloudType || '';
      const editable = ['webdav', 's3', 'sftp', 'smb', 'mega'].includes((rType || '').toLowerCase());
      const remote = (state.cloudRemotes || []).find((r) => r.name === name);
      const isOl = rType.toLowerCase() === 'webdav' && (remote?.openlist === true || /openlist|alist/i.test(name || ''));
      openCtxMenu(e.clientX, e.clientY, [
        { label: 'Aç', icon: 'cloud', onClick: () => loadCloudFiles(name, '', rType) },
        src === 'alcove' && editable ? { label: 'Düzenle', icon: 'sliders', onClick: () => openEditCloudModal(name, rType) } : null,
        { label: 'Adını Değiştir', icon: 'edit', onClick: async () => { await renameCloudRemote(name); } },
        isOl ? { label: 'Yan Menüde Görünecekleri Seç…', icon: 'sliders', onClick: () => openOpenlistVisibilityModal(name) } : null,
        { sep: true },
        { label: 'Bağlantıyı Sil', icon: 'trash', danger: true, onClick: async () => {
          const deleted = await deleteCloudRemote(name, src || 'alcove');
          if (deleted && isOl) render();
        } },
      ]);
    });
  });
  // 6. Files empty area
  const filesWinBody = document.querySelector('[data-win-body="files"]');
  filesWinBody?.addEventListener('contextmenu', (e) => {
    if (e.target.closest('[data-ctx-fpath], [data-ctx-place], [data-ctx-cloud], .files-sidebar, input, select, button, a')) return;
    e.preventDefault(); e.stopPropagation();
    const cloudMode = isCloudFiles();
    const remote = cloudMode ? state.filesSource.remote : '';
    const rootRaw = state.filesListing?.root || '';
    const rootDir = rootRaw === '/' ? '/' : rootRaw.replace(/\/+$/, '');
    const curAbs = cloudMode ? `${remote}:${state.filesPath || '/'}` : (rootDir === '/' ? (state.filesPath ? `/${state.filesPath}` : '/') : (state.filesPath ? `${rootDir}/${state.filesPath}` : rootDir));
    const readOnly = isReadOnlyMount();
    openCtxMenu(e.clientX, e.clientY, [
      !readOnly && state.fileClipboard?.items?.length ? { label: `Buraya Yapıştır (${state.fileClipboard.items.length})`, icon: 'clipboard', onClick: () => pasteClipboardHere() } : null,
      !cloudMode && !readOnly ? { label: 'Yeni Dosya', icon: 'file', onClick: () => document.getElementById('btn-f-newfile')?.click() } : null,
      !readOnly ? { label: 'Yeni Klasör', icon: 'folderPlus', onClick: () => document.getElementById('btn-f-mkdir')?.click() } : null,
      !readOnly ? { sep: true } : null,
      { label: state.filesShowHidden ? 'Gizli Öğeleri Gizle' : 'Gizli Öğeleri Göster (Ctrl+H)', icon: 'eye', onClick: () => { state.filesShowHidden = !state.filesShowHidden; render(); } },
      { label: state.filesView === 'grid' ? 'Liste Görünümü' : 'Izgara Görünümü', icon: state.filesView === 'grid' ? 'list' : 'grid', onClick: () => toggleFilesView() },
      !cloudMode && curAbs && state.isAdmin ? { label: 'Bu Klasörde Terminal Aç', icon: 'terminal', onClick: () => { state.termTarget = 'host'; state.termCwd = curAbs; disposeXterm(); disconnectTerminalWS(); openWin('terminal'); } } : null,
      curAbs && state.isAdmin ? { label: 'Klasör Yolunu Kopyala', icon: 'copy', onClick: () => copyText(curAbs, `Yol kopyalandı: ${curAbs}`) } : null,
      { sep: true },
      { label: 'Yenile', icon: 'refresh', onClick: () => refreshCurrentFiles() },
    ]);
  });
  // Files sidebar events
  document.getElementById('btn-f-drawer')?.addEventListener('click', () => {
    state.filesDrawerOpen = true;
    render();
  });
  document.getElementById('btn-f-drawer-close')?.addEventListener('click', () => {
    state.filesDrawerOpen = false;
    render();
  });
  document.getElementById('files-drawer-backdrop')?.addEventListener('click', () => {
    if (state.filesDrawerOpen) { state.filesDrawerOpen = false; render(); }
  });
  document.getElementById('files-sidebar')?.addEventListener('click', (e) => {
    if (window.matchMedia('(max-width: 820px)').matches && e.target.closest('[data-fsb-local], [data-fsb-cloud], [data-fsb-recent-type], [data-fsb-disk], [data-open-add-cloud]')) {
      state.filesDrawerOpen = false;
    }
  }, true);
  document.getElementById('btn-f-sidebar-toggle')?.addEventListener('click', () => {
    state.filesSidebarOpen = !state.filesSidebarOpen;
    render();
  });
  document.querySelectorAll('[data-sb-toggle]').forEach((b) => b.addEventListener('click', () => {
    toggleSidebarSection(b.dataset.sbToggle);
  }));
  document.getElementById('btn-add-place')?.addEventListener('click', (e) => {
    e.stopPropagation();
    promptAddPlace();
  });
  document.getElementById('btn-clear-recent')?.addEventListener('click', (e) => {
    e.stopPropagation();
    state.filesRecent = [];
    toast('Son gidilenler temizlendi');
    render();
  });
  const clearPlaceDragClasses = () => {
    document.querySelectorAll('[data-place-drag]').forEach((n) => n.classList.remove('dragging', 'drag-over', 'drag-over-top', 'drag-over-bottom'));
  };
  document.querySelectorAll('[data-place-drag]').forEach((el) => {
    el.addEventListener('dragstart', (e) => {
      runtime.draggingPlacePath = el.dataset.placeDrag || '';
      el.classList.add('dragging');
      try {
        e.dataTransfer.setData('text/plain', runtime.draggingPlacePath);
        e.dataTransfer.effectAllowed = 'move';
      } catch {}
    });
    el.addEventListener('dragover', (e) => {
      if (!runtime.draggingPlacePath || runtime.draggingPlacePath === el.dataset.placeDrag) return;
      e.preventDefault();
      try { e.dataTransfer.dropEffect = 'move'; } catch {}
      const rect = el.getBoundingClientRect();
      const before = e.clientY < rect.top + rect.height / 2;
      el.classList.toggle('drag-over-top', before);
      el.classList.toggle('drag-over-bottom', !before);
    });
    el.addEventListener('dragleave', (e) => {
      if (!el.contains(e.relatedTarget)) el.classList.remove('drag-over', 'drag-over-top', 'drag-over-bottom');
    });
    el.addEventListener('drop', (e) => {
      e.preventDefault();
      e.stopPropagation();
      const targetPath = el.dataset.placeDrag || '';
      const rect = el.getBoundingClientRect();
      const before = e.clientY < rect.top + rect.height / 2;
      const srcPath = runtime.draggingPlacePath;
      runtime.draggingPlacePath = '';
      runtime.justDraggedPlaceAt = Date.now();
      clearPlaceDragClasses();
      if (!srcPath || !targetPath || srcPath === targetPath) return;
      const list = buildOrderedPlaces().map((x) => x.path);
      const from = list.indexOf(srcPath);
      if (from < 0) return;
      const [moved] = list.splice(from, 1);
      let to = list.indexOf(targetPath);
      if (to < 0) return;
      if (!before) to += 1;
      list.splice(to, 0, moved);
      savePlacesOrder(list);
    });
    el.addEventListener('dragend', () => {
      runtime.draggingPlacePath = '';
      runtime.justDraggedPlaceAt = Date.now();
      clearPlaceDragClasses();
    });
    el.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        el.click();
      }
    });
  });
  document.getElementById('btn-sys-unlock')?.addEventListener('click', () => openSysUnlockModal());
  document.getElementById('btn-sys-lock')?.addEventListener('click', async () => {
    try {
      await api('/api/files/sys-lock', { method: 'POST' });
      state.sysUnlockedUntil = 0;
      toast('Sistem (/) diski tekrar kilitlendi');
      render();
    } catch (err) { toast(err.message, 'err'); }
  });
  document.querySelectorAll('[data-fsb-local]').forEach((b) => b.addEventListener('click', () => {
    if (Date.now() - runtime.justDraggedPlaceAt < 250) return;
    state.filesFilter = '';
    state.filesSelected = [];
    state.filesSidebarOpen = false;
    loadFiles(b.dataset.fsbLocal || '', '');
  }));
  document.getElementById('btn-fsb-shares')?.addEventListener('click', () => {
    state.filesSidebarOpen = false;
    openSharesManagerModal();
  });
  document.querySelectorAll('[data-fsb-recent-type]').forEach((b) => b.addEventListener('click', () => {
    state.filesFilter = '';
    state.filesSelected = [];
    state.filesSidebarOpen = false;
    if (b.dataset.fsbRecentType === 'cloud') {
      loadCloudFiles(b.dataset.fsbRecentRemote, b.dataset.fsbRecentPath || '', b.dataset.fsbRecentRtype || '');
    } else {
      loadFiles(b.dataset.fsbRecentPath || '', b.dataset.fsbRecentMount || '', b.dataset.fsbRecentMlabel || '');
    }
  }));
  document.querySelectorAll('[data-fsb-cloud]').forEach((b) => b.addEventListener('click', () => {
    state.filesSidebarOpen = false;
    loadCloudFiles(b.dataset.fsbCloud, b.dataset.fsbCloudPath || '', b.dataset.fsbCloudType || '');
  }));
  document.querySelectorAll('[data-ol-retry]').forEach((b) => b.addEventListener('click', async () => {
    const name = b.dataset.olRetry;
    if (state.cloudOpenlistLists.get(name)?.status !== 'error') return;
    b.setAttribute('aria-disabled', 'true');
    const result = await loadOpenlistChildren(name);
    if (state.cloudOpenlistLists.get(name) !== result || !isWinVisible('files')) return;
    const restoreFocus = document.activeElement === b;
    render();
    if (restoreFocus) {
      const selector = result.status === 'error' ? 'data-ol-retry' : 'data-ol-toggle';
      document.querySelector(`[${selector}="${CSS.escape(name)}"]`)?.focus();
    }
  }));
  document.querySelectorAll('[data-ol-toggle]').forEach((b) => b.addEventListener('click', (e) => {
    e.preventDefault(); e.stopPropagation();
    persistPrefs({ openlist_collapsed: !state.prefs.openlist_collapsed });
  }));
  document.querySelectorAll('[data-open-ol-vis]').forEach((b) => b.addEventListener('click', (e) => {
    e.preventDefault(); e.stopPropagation();
    openOpenlistVisibilityModal(b.dataset.openOlVis || 'openlist');
  }));
  document.getElementById('btn-manage-cloud')?.addEventListener('click', () => openCloudManagerModal());
  document.getElementById('btn-add-cloud')?.addEventListener('click', () => openAddCloudModal());
  document.querySelectorAll('[data-open-add-cloud]').forEach((b) => b.addEventListener('click', () => openAddCloudModal()));
  document.querySelectorAll('[data-fsb-disk]').forEach((b) => b.addEventListener('click', () => {
    const mount = b.dataset.fsbDisk || '/';
    const label = b.dataset.fsbDiskLabel || diskLabel(mount);
    state.filesFilter = '';
    state.filesSelected = [];
    state.filesSidebarOpen = false;
    loadFiles('', mount, label);
  }));

  // Files events
  document.getElementById('files-filter')?.addEventListener('input', (e) => {
    state.filesFilter = e.target.value; const pos = e.target.selectionStart; render();
    const inp = document.getElementById('files-filter'); if (inp) { inp.focus(); inp.setSelectionRange(pos, pos); }
  });
  document.getElementById('files-sort')?.addEventListener('change', (e) => { state.filesSort = e.target.value; render(); });
  document.getElementById('btn-f-hidden')?.addEventListener('click', () => { state.filesShowHidden = !state.filesShowHidden; render(); });
  document.getElementById('btn-f-copypath')?.addEventListener('click', () => {
    const rootRaw = state.filesListing?.root || '';
    const rootDir = rootRaw === '/' ? '/' : rootRaw.replace(/\/+$/, '');
    const full = isCloudFiles()
      ? `${state.filesSource.remote}:${state.filesPath || '/'}`
      : (rootDir === '/' ? (state.filesPath ? `/${state.filesPath}` : '/') : (state.filesPath ? `${rootDir}/${state.filesPath}` : rootDir));
    copyText(full, `Yol kopyalandı: ${full}`);
  });
  document.querySelectorAll('[data-fsel]').forEach((cb) => cb.addEventListener('change', () => {
    const p = cb.dataset.fsel;
    if (cb.checked) { if (!state.filesSelected.includes(p)) state.filesSelected.push(p); }
    else state.filesSelected = state.filesSelected.filter((x) => x !== p);
    render();
  }));
  const selectedFileObjs = () => {
    const byPath = new Map((state.filesListing?.entries || []).map((e) => [e.path, e]));
    return state.filesSelected.map((p) => {
      const e = byPath.get(p);
      return { path: p, name: e?.name || p.split('/').pop() || p, is_dir: !!e?.is_dir };
    });
  };
  document.getElementById('btn-f-copy')?.addEventListener('click', () => setFileClipboard('copy', selectedFileObjs()));
  document.getElementById('btn-f-cut')?.addEventListener('click', () => setFileClipboard('cut', selectedFileObjs()));
  document.getElementById('btn-f-paste')?.addEventListener('click', () => pasteClipboardHere());
  document.getElementById('btn-f-paste-cancel')?.addEventListener('click', () => { state.fileClipboard = null; render(); });
  document.getElementById('btn-f-zipdl')?.addEventListener('click', () => {
    const paths = [...state.filesSelected];
    if (!paths.length) return;
    const baseName = paths.length === 1 ? `${paths[0].split('/').pop() || 'alcove-arsiv'}.zip` : 'alcove-arsiv.zip';
    downloadZipSelection(paths, baseName);
  });
  document.getElementById('btn-f-zipshare')?.addEventListener('click', () => {
    openCreateZipShareModal([...state.filesSelected], state.filesPath);
  });
  document.getElementById('btn-f-clearsel')?.addEventListener('click', () => {
    state.filesSelected = [];
    render();
  });
  document.getElementById('btn-f-selectall')?.addEventListener('click', () => {
    const all = [...document.querySelectorAll('[data-fsel]')].map((cb) => cb.dataset.fsel).filter(Boolean);
    if (!all.length) return;
    const allOn = all.every((p) => state.filesSelected.includes(p));
    state.filesSelected = allOn ? [] : all;
    render();
  });
  document.getElementById('btn-f-bulkdel')?.addEventListener('click', async () => {
    const paths = [...state.filesSelected];
    if (state.deleting || !paths.length) return;
    const cloudMode = isCloudFiles();
    const remote = cloudMode ? state.filesSource.remote : '';
    const mount = cloudMode ? '' : activeMount();
    const folder = state.filesPath;
    const byPath = new Map((state.filesListing?.entries || []).map((e) => [e.path, e]));

    const runBulkDelete = async (confirmPw = '') => {
      const failed = [];
      let lastErr = null;
      state.deleting = true;
      render();
      try {
        for (const path of paths) {
          try {
            if (cloudMode) {
              const isDir = byPath.get(path)?.is_dir ? '1' : '0';
              await api(`/api/cloud/item?remote=${encodeURIComponent(remote)}&path=${encodeURIComponent(path)}&is_dir=${isDir}`, { method: 'DELETE' });
            } else {
              const opts = { method: 'DELETE' };
              if (confirmPw) {
                opts.headers = { 'X-Confirm-Password': confirmPw };
                opts.ignoreAuthLogout = true;
              }
              await api(`/api/files?path=${encodeURIComponent(path)}${mountQuery(mount)}`, opts);
            }
          } catch (err) {
            failed.push(path);
            lastErr = err;
            if (confirmPw && /parola/i.test(String(err?.message || ''))) break;
          }
        }
      } finally {
        state.deleting = false;
      }
      if (confirmPw && failed.length && /parola/i.test(String(lastErr?.message || ''))) {
        render();
        throw lastErr;
      }
      const verb = cloudMode ? 'silindi' : 'geri dönüşüm kutusuna taşındı';
      toast(`${paths.length - failed.length} öğe ${verb}, ${failed.length} başarısız`, failed.length ? 'err' : 'ok');
      if (state.filesPath === folder && isCloudFiles() === cloudMode && (cloudMode ? state.filesSource.remote === remote : activeMount() === mount)) {
        state.filesSelected = failed;
        await refreshCurrentFiles();
      } else render();
    };

    if (!cloudMode && mount === '/') {
      openConfirmPasswordModal(
        'Sistem Dosyalarını Sil',
        `Seçili ${paths.length} öğe Sistem (/) diskinden geri dönüşüm kutusuna taşınacak. Devam etmek için yönetici parolanızı tekrar girin.`,
        (pw) => runBulkDelete(pw)
      );
      return;
    }
    if (!(await confirmDialog(cloudMode ? `Seçili ${paths.length} öğe kalıcı olarak silinsin mi?` : `Seçili ${paths.length} öğe geri dönüşüm kutusuna taşınsın mı?`))) return;
    await runBulkDelete('');
  });
  const openFolderFromEl = (b) => {
    state.filesOpeningPath = b.dataset.fdir || '';
    state.filesFilter = '';
    state.filesSelected = [];
    if (isCloudFiles()) loadCloudFiles(state.filesSource.remote, b.dataset.fdir, state.filesSource.remoteType);
    else loadFiles(b.dataset.fdir);
  };
  document.querySelectorAll('[data-fdir]:not([data-fmore])').forEach((b) => {
    const isContentItem = !!b.closest('.files-grid, .tbl tbody tr:not(.parent-row)');
    b.addEventListener('click', (e) => {
      if (isContentItem && isFilesDoubleClickMode() && e.detail > 0) {
        selectEntryOnly(b, b.dataset.fdir || '');
        return;
      }
      openFolderFromEl(b);
    });
    b.addEventListener('dblclick', (e) => {
      if (!isContentItem || !isFilesDoubleClickMode()) return;
      e.preventDefault();
      e.stopPropagation();
      openFolderFromEl(b);
    });
  });
  document.querySelectorAll('[data-fopen]').forEach((b) => {
    const findEntry = () => (state.filesListing?.entries || []).find((x) => x.path === b.dataset.fopen) || {
      path: b.dataset.fopen,
      name: b.dataset.fname,
      kind: b.dataset.fkind,
      is_dir: false,
      size: 0,
      mod_time: 0,
    };
    b.addEventListener('click', (e) => {
      const p = b.dataset.fopen;
      if (isFilesDoubleClickMode() && e.detail > 0) {
        if (shouldUsePreviewPane()) {
          state.filesSelected = [p];
          selectFileForPreview(findEntry());
        } else {
          selectEntryOnly(b, p);
          render();
        }
        return;
      }
      const now = Date.now();
      if (shouldUsePreviewPane()) {
        if (lastFileClick.path === p && now - lastFileClick.ts < 380) {
          lastFileClick = { path: '', ts: 0 };
          openFilePreview(p, b.dataset.fkind, b.dataset.fname);
          return;
        }
        lastFileClick = { path: p, ts: now };
        selectFileForPreview(findEntry());
      } else {
        openFilePreview(p, b.dataset.fkind, b.dataset.fname);
      }
    });
    b.addEventListener('dblclick', (e) => {
      e.preventDefault();
      lastFileClick = { path: '', ts: 0 };
      openFilePreview(b.dataset.fopen, b.dataset.fkind, b.dataset.fname);
    });
  });
  document.getElementById('btn-f-preview-toggle')?.addEventListener('click', () => {
    state.filesPreviewOpen = !state.filesPreviewOpen;
    persistFilesPreviewOpen();
    render();
  });
  document.getElementById('btn-fpane-close')?.addEventListener('click', () => {
    state.filesPreviewOpen = false;
    persistFilesPreviewOpen();
    render();
  });
  document.getElementById('btn-fpane-open')?.addEventListener('click', () => {
    const it = state.filesPreviewItem;
    if (!it) return;
    openFilePreview(it.path, it.kind, it.name, { isCloud: it.sourceType === 'cloud', remote: it.remote, mount: it.mount || '' });
  });
  document.getElementById('btn-fpane-share')?.addEventListener('click', () => {
    const it = state.filesPreviewItem;
    if (!it || isExternalMount(it.mount || '')) return;
    const cloud = it.sourceType === 'cloud';
    openCreateShareModal(it.path, it.name, false, cloud ? { source: 'cloud', remote: it.remote } : {});
  });
  document.getElementById('btn-fpane-rename')?.addEventListener('click', async () => {
    const it = state.filesPreviewItem;
    if (!it || it.sourceType === 'cloud') return;
    const nn = await promptDialog('Yeni ad:', it.name, { title: 'Ad değiştir' });
    if (!nn || nn === it.name) return;
    try {
      await api('/api/files/rename', { method: 'POST', body: { path: it.path, new_name: nn, mount: it.mount || '' } });
      clearFilesPreview();
      toast('Ad değiştirildi');
      loadFiles(state.filesPath);
    } catch (err) { toast(err.message, 'err'); }
  });
  document.getElementById('btn-fpane-del')?.addEventListener('click', async () => {
    const it = state.filesPreviewItem;
    if (!it) return;
    if (it.sourceType !== 'cloud' && (it.mount || '') === '/') {
      openConfirmPasswordModal(
        'Sistem Dosyasını Sil',
        `"${it.name}" Sistem (/) diskinden geri dönüşüm kutusuna taşınacak. Devam etmek için yönetici parolanızı tekrar girin.`,
        async (pw) => {
          await api(`/api/files?path=${encodeURIComponent(it.path)}${mountQuery(it.mount || '')}`, {
            method: 'DELETE',
            headers: { 'X-Confirm-Password': pw },
            ignoreAuthLogout: true,
          });
          clearFilesPreview();
          toast('Geri dönüşüm kutusuna taşındı');
          refreshCurrentFiles();
        }
      );
      return;
    }
    if (!(await confirmDialog(it.sourceType === 'cloud' ? `"${it.name}" kalıcı olarak silinsin mi?` : `"${it.name}" geri dönüşüm kutusuna taşınsın mı?`))) return;
    try {
      if (it.sourceType === 'cloud') {
        await api(`/api/cloud/item?remote=${encodeURIComponent(it.remote)}&path=${encodeURIComponent(it.path)}&is_dir=0`, { method: 'DELETE' });
      } else {
        await api(`/api/files?path=${encodeURIComponent(it.path)}${mountQuery(it.mount || '')}`, { method: 'DELETE' });
      }
      clearFilesPreview();
      toast(it.sourceType === 'cloud' ? 'Silindi' : 'Geri dönüşüm kutusuna taşındı');
      refreshCurrentFiles();
    } catch (err) { toast(err.message, 'err'); }
  });
  document.querySelectorAll('[data-fshare]').forEach((b) => b.addEventListener('click', (e) => {
    e.stopPropagation();
    const cloud = isCloudFiles();
    openCreateShareModal(b.dataset.fshare, b.dataset.fname, b.dataset.fshareDir === '1', cloud ? { source: 'cloud', remote: state.filesSource.remote } : {});
  }));
  document.getElementById('btn-f-shares')?.addEventListener('click', () => openSharesManagerModal());
  document.getElementById('btn-f-trash')?.addEventListener('click', () => openTrashModal());
  const rngFileSz = document.getElementById('rng-f-icon-size');
  const setFilesIconSize = (val, commit) => {
    const sz = Math.max(44, Math.min(96, Math.round(Number(val) / 4) * 4 || 60));
    if (rngFileSz) rngFileSz.value = String(sz);
    rngFileSz?.parentElement?.setAttribute('title', `Simge Boyutu (${sz}px)`);
    applyFilesIconSizeCSS(sz);
    state.prefs.files_icon_size = sz;
    if (commit) persistPrefs({ files_icon_size: sz }, { silentRender: true });
  };
  rngFileSz?.addEventListener('input', (e) => setFilesIconSize(e.target.value, false));
  rngFileSz?.addEventListener('change', (e) => setFilesIconSize(e.target.value, true));
  document.getElementById('btn-f-sz-dec')?.addEventListener('click', () => setFilesIconSize((Number(state.prefs.files_icon_size) || 60) - 8, true));
  document.getElementById('btn-f-sz-inc')?.addEventListener('click', () => setFilesIconSize((Number(state.prefs.files_icon_size) || 60) + 8, true));
  document.getElementById('btn-f-view')?.addEventListener('click', () => toggleFilesView());
  document.getElementById('btn-f-mkdir')?.addEventListener('click', async () => {
    const name = await promptDialog('Yeni klasör adı:', '', { title: 'Yeni klasör' });
    if (!name) return;
    try {
      if (isCloudFiles()) {
        await api('/api/cloud/mkdir', { method: 'POST', body: { remote: state.filesSource.remote, path: state.filesPath, name } });
      } else {
        await api('/api/files/mkdir', { method: 'POST', body: { path: state.filesPath, name, mount: activeMount() } });
      }
      toast('Klasör oluşturuldu');
      refreshCurrentFiles();
    } catch (err) { toast(err.message, 'err'); }
  });
  const uploadFiles = (fileList) => uploadWithProgress(fileList, state.filesPath, isCloudFiles() ? state.filesSource.remote : '', activeMount());
  document.getElementById('btn-f-actions')?.addEventListener('click', (e) => { e.currentTarget.ariaExpanded = String(e.currentTarget.ariaExpanded !== 'true'); });
  document.getElementById('btn-f-upload')?.addEventListener('click', () => document.getElementById('inp-f-upload')?.click());
  document.getElementById('inp-f-upload')?.addEventListener('change', (e) => uploadFiles(e.target.files));
  const dz = document.getElementById('files-dropzone');
  if (dz) {
    dz.addEventListener('dragover', (e) => { e.preventDefault(); dz.classList.add('dragover'); });
    dz.addEventListener('dragleave', () => dz.classList.remove('dragover'));
    dz.addEventListener('drop', (e) => { e.preventDefault(); dz.classList.remove('dragover'); uploadFiles(e.dataTransfer.files); });
  }
  document.querySelectorAll('[data-frename]').forEach((b) => b.addEventListener('click', async () => {
    const nn = await promptDialog('Yeni ad:', b.dataset.fname, { title: 'Ad değiştir' });
    if (!nn || nn === b.dataset.fname) return;
    const mount = activeMount();
    try {
      await api('/api/files/rename', { method: 'POST', body: { path: b.dataset.frename, new_name: nn, mount } });
      if (state.filesPreviewItem && state.filesPreviewItem.path === b.dataset.frename && state.filesPreviewItem.sourceType === 'local' && (state.filesPreviewItem.mount || '') === mount) clearFilesPreview();
      toast('Ad değiştirildi');
      loadFiles(state.filesPath);
    } catch (err) { toast(err.message, 'err'); }
  }));
  document.querySelectorAll('[data-fdel]').forEach((b) => b.addEventListener('click', async () => {
    const mount = activeMount();
    if (!isCloudFiles() && mount === '/') {
      openConfirmPasswordModal(
        'Sistem Dosyasını Sil',
        `"${b.dataset.fname}" Sistem (/) diskinden geri dönüşüm kutusuna taşınacak. Devam etmek için yönetici parolanızı tekrar girin.`,
        async (pw) => {
          await api(`/api/files?path=${encodeURIComponent(b.dataset.fdel)}${mountQuery(mount)}`, {
            method: 'DELETE',
            headers: { 'X-Confirm-Password': pw },
            ignoreAuthLogout: true,
          });
          if (state.filesPreviewItem && state.filesPreviewItem.path === b.dataset.fdel) clearFilesPreview();
          toast('Geri dönüşüm kutusuna taşındı');
          refreshCurrentFiles();
        }
      );
      return;
    }
    if (!(await confirmDialog(isCloudFiles() ? `"${b.dataset.fname}" kalıcı olarak silinsin mi?` : `"${b.dataset.fname}" geri dönüşüm kutusuna taşınsın mı?`))) return;
    try {
      if (isCloudFiles()) {
        await api(`/api/cloud/item?remote=${encodeURIComponent(state.filesSource.remote)}&path=${encodeURIComponent(b.dataset.fdel)}&is_dir=${b.dataset.fdir === '1' ? '1' : '0'}`, { method: 'DELETE' });
      } else {
        await api(`/api/files?path=${encodeURIComponent(b.dataset.fdel)}${mountQuery(mount)}`, { method: 'DELETE' });
      }
      if (state.filesPreviewItem && state.filesPreviewItem.path === b.dataset.fdel) clearFilesPreview();
      toast(isCloudFiles() ? 'Silindi' : 'Geri dönüşüm kutusuna taşındı');
      refreshCurrentFiles();
    } catch (err) { toast(err.message, 'err'); }
  }));
  document.getElementById('btn-f-newfile')?.addEventListener('click', async () => {
    const name = await promptDialog('Yeni dosya adı (ör. notlar.md, docker-compose.yml):', '', { title: 'Yeni dosya' });
    if (!name || name.includes('/') || name.includes('\\')) return;
    const rel = state.filesPath ? `${state.filesPath}/${name}` : name;
    try {
      await api('/api/files/content', { method: 'PUT', body: { path: rel, content: '', mount: activeMount() } });
      await loadFiles(state.filesPath);
      openFilePreview(rel, 'text', name);
    } catch (err) { toast(err.message, 'err'); }
  });
}

function filesHistorySteps() {
  const { mount, remote } = state.filesSource;
  const steps = isCloudFiles() ? [`cloud:${remote}`] : mount ? [`mount:${mount}`] : [];
  steps.push(...state.filesPath.split('/').filter(Boolean).map(part => `dir:${part}`));
  if (state.filesDrawerOpen) steps.push('drawer');
  return steps;
}

function restoreFilesHistory(steps) {
  const first = steps[0] || '';
  const remote = first.startsWith('cloud:') ? first.slice(6) : '';
  const mount = first.startsWith('mount:') ? first.slice(6) : '';
  const path = steps.filter(step => step.startsWith('dir:')).map(step => step.slice(4)).join('/');
  state.filesDrawerOpen = steps.includes('drawer');
  if (path === state.filesPath && remote === state.filesSource.remote && mount === activeMount() &&
      (state.filesListing || state.filesLoading || state.filesErr)) {
    render();
    return;
  }
  state.filesFilter = '';
  state.filesSelected = [];
  state.filesOpeningPath = '';
  if (remote) loadCloudFiles(remote, path);
  else loadFiles(path, mount);
}

function filesBackOnce() {
  if (!isWinVisible('files')) return false;
  if (state.filesDrawerOpen) {
    state.filesDrawerOpen = false;
    render();
    return true;
  }
  if (state.filesPath) {
    const parent = state.filesListing && state.filesListing.parent !== undefined
      ? state.filesListing.parent
      : state.filesPath.split('/').filter(Boolean).slice(0, -1).join('/');
    state.filesFilter = '';
    state.filesSelected = [];
    if (isCloudFiles()) loadCloudFiles(state.filesSource.remote, parent || '', state.filesSource.remoteType);
    else loadFiles(parent || '');
    return true;
  }
  return false;
}

export { applyFilesIconSizeCSS, bindFilesEvents, filesBackOnce, filesHistorySteps, loadCloudFiles, loadFiles, loadFilesMeta, openSharesManagerModal, pasteClipboardHere, renderFilesWindow, resetFilesState, restoreFilesHistory, setFileClipboard, syncFilesDrawerPortal };
