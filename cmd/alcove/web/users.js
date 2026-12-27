import { api, closeModal, confirmDialog, loadCoreData, render, showModal, toast } from "./app.js?v=pkg225";
import { AVATAR_PRESETS, avatarHTML, esc, isWinVisible, state } from "./state.js?v=pkg225";
import { readAvatarFile } from "./avatar-utils.js?v=pkg225";
import { icon } from "/icons.js?v=pkg225";

function fmtUserDate(value, empty = '—') {
  if (!value || String(value).startsWith('0001-01-01')) return empty;
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return empty;
  try { return d.toLocaleString('tr-TR', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' }); }
  catch { return d.toLocaleString(); }
}

let ownProfileDraft = null;

function resetOwnProfileDraft() {
  ownProfileDraft = {
    sourceUsername: state.username || '',
    avatar: state.avatar || '',
    username: state.username || '',
    displayName: state.displayName || '',
  };
}

function ownProfileState() {
  if (!ownProfileDraft || ownProfileDraft.sourceUsername !== (state.username || '')) resetOwnProfileDraft();
  return ownProfileDraft;
}

function selectedUser() {
  if (state.usersSelection === 'new') return null;
  return (state.users || []).find((u) => u.username === state.usersSelection) || null;
}

function pickUser(username) {
  state.usersSelection = username;
  state.userDetailTab = 'general';
  state.usersMobileDetail = true;
  state.userFolderCollapsed = null;
  if (username === state.username) resetOwnProfileDraft();
  const u = (state.users || []).find((x) => x.username === username);
  if (u) {
    const rules = splitFolderRules(u.folders);
    state.userDraftFolders = rules.includes;
    state.userDraftExcludedFolders = rules.excludes;
    state.userDraftApps = Array.isArray(u.apps) ? [...u.apps] : [];
  } else {
    state.userDraftFolders = [];
    state.userDraftExcludedFolders = [];
    state.userDraftApps = [];
  }
}

export async function loadUsers(force = false) {
  if (state.usersLoading) return;
  if (state.usersLoaded && !force) return;
  state.usersLoading = true;
  state.usersErr = '';
  try {
    const res = await api('/api/users');
    state.users = Array.isArray(res.items) ? res.items : [];
    state.userFolderOptions = Array.isArray(res.folders) ? res.folders : [];
    state.userAppOptions = Array.isArray(res.apps) ? res.apps : [];
    state.usersLoaded = true;
    if (state.usersSelection && state.usersSelection !== 'new' && !state.users.some((u) => u.username === state.usersSelection)) {
      state.usersSelection = '';
    }
    if (!state.usersSelection && state.users.length) {
      pickUser(state.users[0].username);
      state.usersMobileDetail = false;
    }
  } catch (err) {
    state.usersErr = err.message || 'Kullanıcılar okunamadı';
    if (state.usersLoaded) toast(state.usersErr, 'err');
  } finally {
    state.usersLoading = false;
    if (isWinVisible('settings') && state.settingsTab === 'users') render();
  }
}

function relabelOptions(options) {
  const out = [];
  const seen = new Set();
  for (const raw of (options || [])) {
    const path = typeof raw === 'string' ? raw : (raw?.path || '');
    const label = typeof raw === 'string' ? raw : (raw?.label || path);
    if (!path || seen.has(path)) continue;
    seen.add(path);
    out.push({ path, label });
  }
  return out;
}

function renderUserList() {
  const q = String(state.usersSearch || '').trim().toLocaleLowerCase('tr-TR');
  const users = (state.users || []).filter((u) => !q || `${u.username} ${u.display_name || ''} ${u.role === 'admin' ? 'yönetici' : 'aile'}`.toLocaleLowerCase('tr-TR').includes(q));
  const members = (state.users || []).filter((u) => u.role !== 'admin').length;
  const active = (state.users || []).filter((u) => !u.disabled).length;
  return `
    <section class="panel panel-pad users-side" aria-label="Kullanıcılar">
      <div class="users-side-head">
        <div>
          <h3>${icon('users', 16)} Kullanıcılar</h3>
          <div class="cell-sub">${esc(String(active))} etkin hesap${members ? ` · ${esc(String(members))} aile üyesi` : ' · henüz aile üyesi yok'}</div>
        </div>
        <button type="button" class="btn btn-ghost btn-icon" id="btn-users-refresh" title="Kullanıcıları yenile" aria-label="Kullanıcıları yenile">${icon('refresh', 16)}</button>
      </div>
      <div class="users-search">
        ${icon('search', 15)}
        <input class="input" id="users-search" type="search" placeholder="Kullanıcı ara…" value="${esc(state.usersSearch || '')}" autocomplete="off" spellcheck="false" aria-label="Kullanıcı ara" />
      </div>
      <button type="button" class="btn btn-primary users-new-btn" id="btn-user-new">${icon('userPlus', 15)} Yeni Kullanıcı</button>
      <div class="users-list" id="users-list">
        ${users.length ? users.map((u) => {
          const isAdmin = u.role === 'admin';
          const selected = state.usersSelection === u.username;
          const displayName = u.display_name || u.username;
          const sub = `${displayName !== u.username ? `@${u.username} · ` : ''}${isAdmin ? 'Yönetici hesabı' : (u.disabled ? 'Askıya alındı' : (u.must_change_password ? 'İlk giriş bekliyor' : 'Aile üyesi'))}`;
          return `
            <button type="button" class="user-row${selected ? ' is-active' : ''}${u.disabled ? ' is-disabled' : ''}" data-user-select="${esc(u.username)}" data-user-name="${esc(`${u.username} ${displayName}`.toLocaleLowerCase('tr-TR'))}" aria-current="${selected ? 'true' : 'false'}">
              ${avatarHTML(displayName, u.avatar || '', 38, 'user-avatar')}
              <span class="user-row-text">
                <strong>${esc(displayName)}</strong>
                <span class="cell-sub">${esc(sub)}</span>
              </span>
              <span class="user-row-badges">
                ${isAdmin ? '<span class="badge">Yönetici</span>' : `<span class="badge ${u.disabled ? 'err' : 'ok'}">${u.disabled ? 'Kapalı' : 'Etkin'}</span>`}
                ${icon('chevronRight', 15)}
              </span>
            </button>`;
        }).join('') : `<div class="users-empty-inline">${icon('user', 20)}<span>Aramayla eşleşen kullanıcı yok.</span></div>`}
      </div>
    </section>`;
}

function folderCovers(parent, child) {
  return parent === '.' || child === parent || child.startsWith(`${parent}/`);
}

function canonicalizeFolders(list) {
  const items = (Array.isArray(list) ? list : []).map((x) => String(x || '').trim()).filter(Boolean);
  if (items.includes('.')) return ['.'];
  const out = [];
  for (const item of items) {
    if (out.some((existing) => folderCovers(existing, item))) continue;
    for (let i = out.length - 1; i >= 0; i--) {
      if (folderCovers(item, out[i])) out.splice(i, 1);
    }
    if (!out.includes(item)) out.push(item);
  }
  return out;
}

// Sunucu tarafıyla aynı kural: "!yol" hariç tutulan alt klasördür. Hariç
// tutmalar yalnız seçili bir kökün altında anlam taşır; kapsayan hariç tutma
// varsa çocukları saklanmaz.
function normalizeFolderExclusions(includes, excludes) {
  const inc = canonicalizeFolders(includes);
  const out = [];
  for (const raw of (Array.isArray(excludes) ? excludes : [])) {
    const p = String(raw || '').trim().replace(/^\/+|\/+$/g, '');
    if (!p || p === '.') continue;
    const valid = inc.some((root) => (root === '.' ? p !== '.' : (p !== root && folderCovers(root, p))));
    if (!valid) continue;
    if (out.some((existing) => folderCovers(existing, p))) continue;
    for (let i = out.length - 1; i >= 0; i--) {
      if (folderCovers(p, out[i])) out.splice(i, 1);
    }
    out.push(p);
  }
  return out.sort();
}

function splitFolderRules(folders) {
  const includes = [];
  const excludes = [];
  for (const raw of (Array.isArray(folders) ? folders : [])) {
    const s = String(raw || '').trim();
    if (!s) continue;
    if (s.startsWith('!')) { const p = s.slice(1).trim(); if (p) excludes.push(p); }
    else includes.push(s);
  }
  const canonical = canonicalizeFolders(includes);
  return { includes: canonical, excludes: normalizeFolderExclusions(canonical, excludes) };
}

function folderRuleTokens() {
  const includes = canonicalizeFolders(state.userDraftFolders || []);
  const excludes = normalizeFolderExclusions(includes, state.userDraftExcludedFolders || []);
  return [...includes, ...excludes.map((p) => `!${p}`)];
}

function buildFolderTree(options) {
  const nodes = new Map();
  const ensure = (rawPath, rawLabel) => {
    const path = String(rawPath || '.').trim().replace(/^\/+|\/+$/g, '') || '.';
    if (nodes.has(path)) {
      const existing = nodes.get(path);
      if (rawLabel && rawLabel !== path) existing.label = rawLabel;
      return existing;
    }
    const isRoot = path === '.';
    const parts = isRoot ? [] : path.split('/');
    const name = isRoot ? (rawLabel || 'Tüm dosyalar (kök)') : (parts[parts.length - 1] || path);
    const node = {
      path,
      name,
      label: rawLabel || (isRoot ? 'Tüm dosyalar (kök)' : path),
      depth: isRoot ? 0 : parts.length,
      children: [],
      parent: null,
    };
    nodes.set(path, node);
    if (!isRoot) {
      const parentPath = parts.slice(0, -1).join('/') || '.';
      const parent = nodes.get(parentPath) || ensure(parentPath, parentPath === '.' ? 'Tüm dosyalar (kök)' : parentPath);
      parent.children.push(node);
      node.parent = parent;
    }
    return node;
  };
  ensure('.', 'Tüm dosyalar (kök)');
  (options || []).forEach((opt) => {
    const path = typeof opt === 'string' ? opt : (opt?.path || '');
    const label = typeof opt === 'string' ? opt : (opt?.label || path);
    if (path) ensure(path, label);
  });
  const sortTree = (node) => {
    node.children.sort((a, b) => a.name.localeCompare(b.name, 'tr', { numeric: true }));
    node.children.forEach(sortTree);
  };
  const root = nodes.get('.');
  sortTree(root);
  return root;
}

function hasSelectedDescendant(node, selectedSet) {
  for (const child of node.children) {
    if (selectedSet.has(child.path) || hasSelectedDescendant(child, selectedSet)) return true;
  }
  return false;
}

function folderNodeByPath(root, path) {
  if (!root || path === '.' || path === root.path) return root;
  let cur = root;
  for (const part of String(path).split('/')) {
    cur = cur?.children?.find((child) => child.name === part || child.path === path);
    if (!cur) return null;
  }
  return cur;
}

function defaultCollapsedFolders(root, selectedSet, excludedSet = new Set()) {
  const out = [];
  const visit = (node) => {
    if (!node.children.length) return;
    const containsSelected = !selectedSet.has(node.path) && hasSelectedDescendant(node, selectedSet);
    const containsExcluded = hasSelectedDescendant(node, excludedSet);
    if (!containsSelected && !containsExcluded) out.push(node.path);
    node.children.forEach(visit);
  };
  root.children.forEach(visit);
  return out;
}

function renderFolderNode(node, selectedSet, excludedSet, collapsed, inheritedFull = false, inheritedExcluded = false) {
  const explicitInclude = selectedSet.has(node.path);
  const explicitExclude = excludedSet.has(node.path);
  const baseIncluded = inheritedFull || explicitInclude;
  const excluded = inheritedExcluded || explicitExclude;
  const activeIncluded = baseIncluded && !excluded;
  const hasExcludedBelow = !excluded && hasSelectedDescendant(node, excludedSet);
  const selected = activeIncluded && !hasExcludedBelow;
  const partial = !selected && !excluded && (hasSelectedDescendant(node, selectedSet) || hasExcludedBelow);
  const hasChildren = node.children.length > 0;
  const folded = collapsed.has(node.path);
  const rowClass = `folder-row${node.depth === 0 ? ' is-root' : ''}`;
  const stateNote = inheritedExcluded ? ' — üst klasör hariç tutuldu' : explicitExclude ? ' — hariç tutuldu' : partial ? ' — kısmi seçim' : selected ? (explicitInclude ? ' — seçili' : ' — üst klasör seçili') : '';
  return `<div class="folder-node${folded ? ' is-collapsed' : ''}" data-folder-node="${esc(node.path)}">
    <div class="${rowClass}" style="--folder-depth:${node.depth}">
      ${hasChildren
        ? `<button type="button" class="folder-toggle" data-folder-toggle="${esc(node.path)}" aria-expanded="${!folded}" aria-label="${folded ? 'Alt klasörleri aç' : 'Alt klasörleri kapat'}">${icon(folded ? 'chevronRight' : 'chevronDown', 14)}</button>`
        : '<span class="folder-toggle-spacer" aria-hidden="true"></span>'}
      <label class="user-check folder-check${selected ? ' is-checked' : ''}${partial ? ' is-partial' : ''}${explicitExclude ? ' is-excluded' : ''}" title="${esc(node.label + stateNote)}">
        <input type="checkbox" data-user-folder value="${esc(node.path)}"${selected ? ' checked' : ''}${inheritedExcluded ? ' disabled' : ''}${partial ? ' data-folder-partial="1"' : ''} aria-label="${esc(node.label)}${partial ? ' (kısmi seçim)' : selected ? (explicitInclude ? ' (seçili)' : ' (üst klasör kapsıyor)') : explicitExclude ? ' (hariç tutuldu)' : ''}" />
        <span class="user-check-text"><strong>${icon('folder', 15)} <span class="folder-name">${esc(node.name)}</span></strong></span>
        ${partial ? `<span class="badge folder-state-badge">Kısmi</span>` : explicitExclude && !inheritedExcluded ? `<span class="badge folder-state-badge">Hariç</span>` : ''}
      </label>
    </div>
    ${hasChildren ? `<div class="folder-children">${node.children.map((child) => renderFolderNode(child, selectedSet, excludedSet, collapsed, activeIncluded, excluded)).join('')}</div>` : ''}
  </div>`;
}

function folderTreeHTML(options, selected, excluded = []) {
  const root = buildFolderTree(options);
  const canonical = canonicalizeFolders(selected);
  const excludedCanonical = normalizeFolderExclusions(canonical, excluded);
  const selectedSet = new Set(canonical);
  const excludedSet = new Set(excludedCanonical);
  if (!Array.isArray(state.userFolderCollapsed)) {
    state.userFolderCollapsed = defaultCollapsedFolders(root, selectedSet, excludedSet);
  }
  const collapsed = new Set(state.userFolderCollapsed);
  const pickedChips = canonical.map((path) => {
    const node = folderNodeByPath(root, path);
    const label = node?.label || (path === '.' ? 'Tüm dosyalar (kök)' : path);
    return `<span class="folder-pick-chip" title="${esc(label)}">
      <span class="folder-pick-label">${icon(path === '.' ? 'folder' : 'folder', 13)} <span>${esc(label)}</span></span>
      <button type="button" class="folder-pick-remove" data-user-folder-remove="${esc(path)}" aria-label="Seçimi kaldır: ${esc(label)}">${icon('close', 12)}</button>
    </span>`;
  }).join('');
  const excludedChips = excludedCanonical.map((path) => {
    const node = folderNodeByPath(root, path);
    const label = node?.label || path;
    return `<span class="folder-pick-chip is-excluded" title="Hariç tutuldu: ${esc(label)}">
      <span class="folder-pick-label">${icon('close', 13)} <span>Hariç: ${esc(label)}</span></span>
      <button type="button" class="folder-pick-remove" data-user-folder-unexclude="${esc(path)}" aria-label="Hariç tutmayı kaldır: ${esc(label)}">${icon('close', 12)}</button>
    </span>`;
  }).join('');
  const selectionLabel = !canonical.length ? 'Seçim yok' : `${canonical.includes('.') ? 'Tüm dosyalar' : `${canonical.length} klasör`}${excludedCanonical.length ? ` · ${excludedCanonical.length} hariç` : ''}`;
  return `<div class="folder-tree-wrap">
    <div class="folder-picks${canonical.length ? ' has-picks' : ''}">
      <div class="folder-picks-head">
        <span class="user-section-label">${icon('shield', 15)} Seçilen erişim <span class="badge${canonical.length ? '' : ' muted'}">${selectionLabel}</span></span>
        ${canonical.length ? `<button type="button" class="folder-picks-clear" data-user-folder-clear>Temizle</button>` : ''}
      </div>
      <div class="folder-picks-chips">
        ${canonical.length ? `${pickedChips}${excludedChips}` : `<span class="folder-picks-empty">${icon('info', 14)} <span>Klasör seçilmezse kullanıcı Dosyalar uygulamasında hiçbir klasöre erişemez.</span></span>`}
      </div>
    </div>
    <div class="folder-tree-legend">${icon('info', 13)} <span>Kutuyu işaretle: seçilen klasör ve alt klasörleri kapsar. Bir alt klasörün tikini kaldırırsan üst klasör seçili kalır, o alt klasör hariç tutulur.</span></div>
    <div class="folder-tree" role="group" aria-label="Klasör izin ağacı">${renderFolderNode(root, selectedSet, excludedSet, collapsed, false, false)}</div>
  </div>`;
}

function checkGrid(options, selected, kind, excluded = []) {
  if (kind === 'folders') return folderTreeHTML(options, selected, excluded);
  if (!options.length) {
    return `<div class="users-empty-inline">${icon('grid', 20)}<span>Atanabilir uygulama bulunamadı.</span></div>`;
  }
  const selectedSet = new Set(selected || []);
  return `<div class="user-check-grid">${options.map((opt) => {
    const value = typeof opt === 'string' ? opt : opt.path;
    const label = typeof opt === 'string' ? opt : (opt.label || opt.path);
    const checked = selectedSet.has(value);
    return `<label class="user-check${checked ? ' is-checked' : ''}">
      <input type="checkbox" data-user-app value="${esc(value)}" ${checked ? 'checked' : ''} />
      <span class="user-check-text">
        <strong>${icon('box', 15)} ${esc(label)}</strong>
      </span>
    </label>`;
  }).join('')}</div>`;
}

function folderToolsHTML() {
  return `
    <div class="user-folder-tools">
      <div class="user-inline-form">
        <input class="input" id="user-new-folder" type="text" maxlength="120" placeholder="Yeni klasör (örn. Aile/Ömer)" aria-label="Yeni klasör yolu" autocomplete="off" spellcheck="false" />
        <button type="button" class="btn btn-sm" id="btn-user-new-folder">${icon('folderPlus', 14)} Klasör Oluştur</button>
      </div>
      <button type="button" class="btn btn-sm" id="btn-user-disk-mount">${icon('database', 14)} Disk Bölümü Bağla</button>
    </div>`;
}

function splitFolderInput(raw) {
  const clean = String(raw || '').trim().replace(/\\/g, '/').replace(/\/+$/, '');
  if (!clean) return null;
  const parts = clean.split('/').map((p) => p.trim()).filter(Boolean);
  if (!parts.length) return null;
  const name = parts.pop();
  const dir = parts.join('/');
  return { dir, name, rel: dir ? `${dir}/${name}` : name };
}

function fmtDiskSize(bytes) {
  const n = Number(bytes) || 0;
  if (n <= 0) return '';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let v = n, i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return `${v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

async function createUserFolder(raw) {
  const parsed = splitFolderInput(raw);
  if (!parsed) { toast('Klasör adı girin', 'err'); return null; }
  collectDrafts();
  await api('/api/files/mkdir', { method: 'POST', body: { path: parsed.dir, name: parsed.name } });
  await loadUsers(true);
  const rel = parsed.rel;
  state.userDraftFolders = canonicalizeFolders([...(state.userDraftFolders || []), rel]);
  if (!(state.userFolderOptions || []).some((o) => (typeof o === 'string' ? o : o.path) === rel)) {
    state.userFolderOptions = [...(state.userFolderOptions || []), { path: rel, label: rel }];
  }
  render();
  toast('Klasör oluşturuldu — İzinleri Kaydet ile kaydet');
  return rel;
}

function diskRowHTML(d, picked) {
  const size = fmtDiskSize(d.size);
  const tags = [size, d.fstype, d.label].filter(Boolean).join(' · ');
  const name = `${d.name || d.path}${tags ? ` · ${tags}` : ''}`;
  const removable = !!(d.removable || String(d.transport || '').toLowerCase() === 'usb');
  const meta = [d.model, removable ? 'USB / çıkarılabilir' : ''].filter(Boolean).join(' · ');
  let note = d.reason || (d.mountpoint ? 'bağlı' : 'boş — bağlanabilir');
  if (d.folder) note = `${note} · ${d.folder}`;
  else if (d.mountpoint) note = `${note} · ${d.mountpoint}`;
  if (d.assignable && !d.mountpoint && !d.reason) note = 'Boş — bağlanabilir';
  const detail = [meta, note].filter(Boolean).join(' · ');
  const checked = d.assignable && picked && picked === d.path;
  return `<label class="user-check${d.assignable ? '' : ' is-disabled'}${checked ? ' is-checked' : ''}">
    <input type="radio" name="disk-pick" value="${esc(d.path)}" ${d.assignable ? '' : 'disabled'} ${checked ? 'checked' : ''} />
    <span class="user-check-text"><strong>${icon('database', 15)} ${esc(name)}</strong><span>${esc(detail)}</span></span>
  </label>`;
}

function diskPickGridHTML(items, picked) {
  if (!items.length) return '<div class="users-empty-inline">Disk bölümü bulunamadı. USB disk takıp Yenile’ye bas.</div>';
  return items.map((d) => diskRowHTML(d, picked)).join('');
}

async function openDiskMountModal() {
  const u = selectedUser();
  if (!u || u.role === 'admin') return;
  const defaultFolder = `Aile/${u.username}`;
  showModal(`${icon('database', 17)} Disk Bölümü Bağla`, `
    <div class="disk-pick-top">
      <div class="cell-sub">Boş ya da çıkarılabilir (otomatik bağlanmış) bir disk bölümü seç; bölüm dosya kökü altındaki klasöre bağlanır. Bağladıktan sonra klasörü kullanıcıya atamayı unutma.</div>
      <button type="button" class="btn btn-sm" id="btn-disk-refresh">${icon('refresh', 14)} Yenile</button>
    </div>
    <div class="user-check-grid" id="disk-pick-grid" aria-live="polite"><div class="users-empty-inline">Diskler taranıyor…</div></div>
    <div class="field" style="margin-top:14px"><label for="disk-folder-input">Hedef klasör (dosya köküne göre)</label>
      <input class="input" id="disk-folder-input" type="text" maxlength="120" value="${esc(defaultFolder)}" placeholder="Aile/Ömer" autocomplete="off" spellcheck="false" /></div>
    <div class="cell-sub" id="disk-mount-msg" role="status" style="margin-top:6px"></div>
  `, `<button type="button" class="btn" id="btn-disk-cancel">İptal</button><button type="button" class="btn btn-primary" id="btn-disk-mount-go">${icon('check', 14)} Bağla</button>`);

  const grid = document.getElementById('disk-pick-grid');
  const msg = document.getElementById('disk-mount-msg');
  const refreshBtn = document.getElementById('btn-disk-refresh');
  const mountBtn = document.getElementById('btn-disk-mount-go');
  let items = [];
  let loading = true;

  const renderGrid = (picked = '') => {
    if (grid) grid.innerHTML = diskPickGridHTML(items, picked);
  };
  const selectedDevice = () => document.querySelector('input[name="disk-pick"]:checked')?.value || '';
  const refreshDisks = async (initial = false) => {
    if (loading && !initial) return;
    loading = true;
    if (refreshBtn) refreshBtn.disabled = true;
    if (msg) msg.textContent = 'Diskler taranıyor…';
    const picked = selectedDevice();
    try {
      const res = await api('/api/users/disks');
      items = Array.isArray(res?.items) ? res.items : [];
      renderGrid(picked);
      if (msg) {
        const now = new Date().toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' });
        msg.textContent = items.length ? `Diskler yenilendi · ${now}` : `Disk bölümü bulunamadı · ${now}`;
      }
    } catch (err) {
      if (msg) msg.textContent = err.message || 'Diskler listelenemedi';
    } finally {
      loading = false;
      if (refreshBtn) refreshBtn.disabled = false;
    }
  };

  renderGrid('');
  refreshDisks(true);
  refreshBtn?.addEventListener('click', () => refreshDisks(false));
  grid?.addEventListener('change', (e) => {
    if (!(e.target instanceof HTMLInputElement) || !e.target.matches('input[name="disk-pick"]')) return;
    grid.querySelectorAll('.user-check').forEach((label) => {
      const input = label.querySelector('input[name="disk-pick"]');
      label.classList.toggle('is-checked', !!input?.checked);
    });
  });
  document.getElementById('btn-disk-cancel')?.addEventListener('click', () => closeModal());
  mountBtn?.addEventListener('click', async () => {
    const picked = selectedDevice();
    const folder = document.getElementById('disk-folder-input')?.value || '';
    if (!picked) { if (msg) msg.textContent = 'Önce bir disk bölümü seçin.'; return; }
    if (!folder.trim()) { if (msg) msg.textContent = 'Hedef klasör girin.'; return; }
    if (mountBtn) mountBtn.disabled = true;
    if (refreshBtn) refreshBtn.disabled = true;
    if (msg) msg.textContent = 'Bağlanıyor…';
    try {
      collectDrafts();
      const out = await api('/api/users/disks/mount', { method: 'POST', body: { device: picked, folder } });
      const rel = out?.folder || folder.trim();
      closeModal();
      await loadUsers(true);
      state.userDraftFolders = canonicalizeFolders([...(state.userDraftFolders || []), rel]);
      if (!(state.userFolderOptions || []).some((o) => (typeof o === 'string' ? o : o.path) === rel)) {
        state.userFolderOptions = [...(state.userFolderOptions || []), { path: rel, label: rel }];
      }
      render();
      toast(`${out?.rebound ? 'Bölüm taşındı' : 'Bölüm bağlandı'} — klasör seçili, İzinleri Kaydet ile kaydet`);
    } catch (err) {
      if (msg) msg.textContent = err.message;
      if (mountBtn) mountBtn.disabled = false;
      if (refreshBtn) refreshBtn.disabled = false;
    }
  });
}

function renderOwnProfileTab() {
  const d = ownProfileState();
  const name = d.displayName.trim() || d.username.trim() || '?';
  const avatar = d.avatar || '';
  const selfUser = (state.users || []).find((x) => x.username === state.username) || null;
  const sessionCount = Number(selfUser?.sessions_count ?? state.sessionsCount) || 0;
  return `
    <div class="user-own-profile">
      <div class="user-panel-head user-own-profile-head">
        <span class="user-panel-icon">${icon('user', 15)}</span>
        <div><h4>Hesabım ayarları</h4><span class="cell-sub">Kendi hesabın: profil bilgileri, resim ve oturum özeti.</span></div>
      </div>
      <form id="user-own-profile-form" class="profile-form" novalidate>
        <div class="profile-hero">
          <div class="profile-hero-avatar" id="user-own-profile-preview">${avatarHTML(name, avatar, 72)}</div>
          <div class="profile-hero-text">
            <h4>Profil resmi</h4>
            <p>Hazır bir resim seç ya da kendi fotoğrafını yükle. Yükleme kareye kırpılıp 256×256 boyutuna getirilir.</p>
            <div class="profile-upload-row">
              <input type="file" id="user-own-avatar-file" accept="image/png,image/jpeg" hidden />
              <button type="button" class="btn btn-sm" id="user-own-upload-btn">${icon('upload', 14)} Resim Yükle</button>
              <button type="button" class="btn btn-sm btn-ghost" id="user-own-avatar-clear"${avatar ? '' : ' hidden'}>${icon('trash', 14)} Resmi Kaldır</button>
              <span class="profile-upload-status" id="user-own-upload-status" role="status"></span>
            </div>
          </div>
        </div>
        <div class="profile-presets" role="group" aria-label="Hazır profil resimleri">
          <button type="button" class="avatar-tile${avatar === '' ? ' is-active' : ''}" data-user-own-avatar="" aria-pressed="${avatar === ''}" aria-label="Baş harfler" title="Baş harfler">${avatarHTML(name, '', 40)}</button>
          ${AVATAR_PRESETS.map((p) => {
            const value = `preset:${p.id}`;
            const active = avatar === value;
            return `<button type="button" class="avatar-tile${active ? ' is-active' : ''}" data-user-own-avatar="${esc(value)}" aria-pressed="${active}" aria-label="${esc(p.label)}" title="${esc(p.label)}">${avatarHTML(name, value, 40)}</button>`;
          }).join('')}
        </div>
        <div class="profile-fields">
          <div class="field">
            <label for="user-own-username">Kullanıcı adı</label>
            <input class="input" id="user-own-username" name="username" value="${esc(d.username)}" maxlength="32" minlength="2" autocomplete="username" spellcheck="false" autocapitalize="off" required />
            <span class="field-hint">Girişte ve paylaşımlarda kullanılır.</span>
          </div>
          <div class="field">
            <label for="user-own-display-name">Görünen ad</label>
            <input class="input" id="user-own-display-name" name="display_name" value="${esc(d.displayName)}" maxlength="48" placeholder="${esc(state.username)}" autocomplete="name" />
            <span class="field-hint">Menülerde görünür; boş bırakılırsa kullanıcı adın kullanılır.</span>
          </div>
        </div>
        <div class="field profile-password-field" id="user-own-password-field" hidden>
          <label for="user-own-current-password">Mevcut parola</label>
          <input class="input" id="user-own-current-password" name="current_password" type="password" autocomplete="current-password" />
          <span class="field-hint">Kullanıcı adını değiştirmek için mevcut parolan gerekir. Açık oturumların kapanmaz.</span>
        </div>
        <p class="form-err profile-err" id="user-own-profile-err" role="alert"></p>
      </form>
      <div class="users-save-row user-own-profile-save">
        <span class="cell-sub">${icon('info', 13)} Değişiklikler yalnız kendi hesabına uygulanır.</span>
        <button type="button" class="btn btn-primary btn-sm" id="btn-user-own-profile-save">${icon('check', 14)} Kaydet</button>
      </div>
      <div class="user-own-profile-session">
        <span class="cell-sub">${icon('activity', 14)} ${sessionCount} etkin oturum${selfUser?.last_login_at ? ` · son giriş ${esc(fmtUserDate(selfUser.last_login_at))}` : ''}</span>
        <button type="button" class="btn btn-ghost btn-sm" data-user-goto-tab="sessions">${icon('activity', 14)} Oturumları gör</button>
      </div>
    </div>`;
}

function renderUserDetail() {
  const isNew = state.usersSelection === 'new';
  const u = selectedUser();
  if (!isNew && !u) {
    return `<section class="panel panel-pad users-detail users-detail-empty">
      ${icon('users', 30)}
      <strong>Bir kullanıcı seçin</strong>
      <span class="cell-sub">Soldaki listeden hesabı seç veya yeni bir aile üyesi ekle.</span>
    </section>`;
  }
  const mobileBack = '';
  if (isNew) {
    return `
      <section class="panel panel-pad users-detail" aria-label="Yeni kullanıcı">
        <div class="user-detail-head">
          ${mobileBack}
          <span class="user-avatar is-admin">${icon('userPlus', 18)}</span>
          <div class="user-detail-title"><h3>Yeni Kullanıcı</h3><span class="cell-sub">Aile modu için yeni bir hesap oluştur</span></div>
        </div>
        <form class="user-form" id="user-create-form" autocomplete="off">
          <div class="form-grid-2">
            <div class="field"><label for="new-user-name">Kullanıcı Adı</label><input class="input" id="new-user-name" name="username" autocomplete="off" required minlength="2" maxlength="32" placeholder="Kullanıcı adı (2–32 karakter)" /></div>
            <div class="field"><label for="new-user-pass">Parola</label><input class="input" id="new-user-pass" name="password" type="password" autocomplete="new-password" required minlength="6" placeholder="En az 6 karakter" /></div>
          </div>
          <div class="user-section-label">${icon('folder', 15)} Klasör Erişimi</div>
          <div class="cell-sub" style="margin-bottom:10px">Yalnız seçilen klasörlere erişebilir; sistem diskleri ve bulut yöneticiye özeldir.</div>
          ${checkGrid(relabelOptions(state.userFolderOptions), state.userDraftFolders, 'folders', state.userDraftExcludedFolders)}
          <div class="user-section-label" style="margin-top:20px">${icon('grid', 15)} Uygulamalar</div>
          <div class="cell-sub" style="margin-bottom:10px">Yalnız bu uygulamalar ana ekranında görünür. Uygulamanın kendi girişi ve ters vekil ayarı değişmez.</div>
          ${checkGrid(state.userAppOptions || [], state.userDraftApps, 'apps')}
          <div class="users-form-foot">
            <button type="button" class="btn" id="btn-user-create-cancel">İptal</button>
            <button type="submit" class="btn btn-primary">${icon('userPlus', 15)} Kullanıcıyı Oluştur</button>
          </div>
        </form>
      </section>`;
  }
  const isAdmin = u.role === 'admin';
  const isSelf = u.username === state.username;
  const tabs = [
    ['general', 'Genel', 'user'],
    ...(isSelf ? [['profile', 'Hesabım', 'user']] : []),
    ['folders', 'Klasörler', 'folder'],
    ['apps', 'Uygulamalar', 'grid'],
    ['sessions', 'Oturumlar', 'activity'],
  ];
  const activeTab = state.userDetailTab === 'profile' && !isSelf ? 'general' : state.userDetailTab;
  let body = '';
  if (activeTab === 'general') {
    body = `
      <div class="user-facts" aria-label="Hesap bilgileri">
        <div class="user-fact user-fact-wide">
          <span class="user-fact-k">Kullanıcı Adı</span>
          <strong class="user-fact-v mono">${esc(u.username)}</strong>
        </div>
        <div class="user-fact">
          <span class="user-fact-k">Rol</span>
          <strong class="user-fact-v">${isAdmin ? 'Yönetici' : 'Aile üyesi'}</strong>
        </div>
        <div class="user-fact">
          <span class="user-fact-k">Durum</span>
          <span class="user-fact-v"><span class="badge ${isAdmin ? '' : (u.disabled ? 'err' : 'ok')}">${isAdmin ? 'Tam yetkili' : (u.disabled ? 'Devre dışı' : 'Etkin')}</span></span>
        </div>
        <div class="user-fact">
          <span class="user-fact-k">Oluşturma</span>
          <strong class="user-fact-v">${esc(fmtUserDate(u.created_at))}</strong>
        </div>
        <div class="user-fact">
          <span class="user-fact-k">Son Giriş</span>
          <strong class="user-fact-v">${esc(fmtUserDate(u.last_login_at, 'Hiç giriş yapmadı'))}</strong>
        </div>
      </div>
      ${isAdmin ? `<div class="settings-note user-admin-note">${icon('info', 13)} Yönetici hesabı tüm dosyalara ve uygulamalara erişir; buradan rolü değiştirilemez veya silinemez.</div>` : `
        <div class="user-panel-section">
          <div class="user-panel-head">
            <span class="user-panel-icon">${icon('key', 15)}</span>
            <div><h4>Geçici Parola Ata</h4><span class="cell-sub">Yeni parola yalnız ilk giriş için geçerlidir: kullanıcı giriş yapınca yeni parola belirlemek zorundadır, kurtarma kodları o zaman yenilenir. İşlem açık oturumları kapatır; senin oturumun etkilenmez.</span></div>
          </div>
          <div class="user-inline-form">
            <input class="input" id="user-reset-pass" type="password" autocomplete="new-password" minlength="6" placeholder="Geçici parola (en az 6 karakter)" aria-label="Geçici parola" />
            <button type="button" class="btn btn-primary btn-sm" data-user-reset-pass>${icon('key', 14)} Geçici Parola Ata</button>
          </div>
        </div>
        <div class="user-panel-section user-danger-zone">
          <div class="user-panel-head">
            <span class="user-panel-icon">${icon('shield', 15)}</span>
            <div><h4>Hesap Durumu</h4><span class="cell-sub">Askıya alınan hesap giriş yapamaz ve açık oturumları hemen kapanır. Silme işleminde kullanıcının paylaşımları da iptal edilir.</span></div>
          </div>
          <div class="user-danger-row">
            <button type="button" class="btn btn-sm" data-user-toggle-disabled>${icon(u.disabled ? 'check' : 'ban', 14)} ${u.disabled ? 'Hesabı Yeniden Etkinleştir' : 'Hesabı Askıya Al'}</button>
            <button type="button" class="btn btn-danger btn-sm" data-user-delete>${icon('trash', 14)} Kullanıcıyı Sil</button>
          </div>
        </div>`}`;
  } else if (activeTab === 'profile') {
    body = renderOwnProfileTab();
  } else if (activeTab === 'folders') {
    body = isAdmin
      ? `<div class="settings-note">${icon('info', 13)} Yönetici hesabı tüm dosya alanlarına sınırsız erişir.</div>`
      : `${folderToolsHTML()}
         ${checkGrid(relabelOptions(state.userFolderOptions), state.userDraftFolders, 'folders', state.userDraftExcludedFolders)}
         <div class="users-save-row"><span class="cell-sub">${icon('info', 13)} Atanmış klasör yoksa Dosyalar uygulaması erişim vermez.</span><button type="button" class="btn btn-primary btn-sm" data-user-save-perms>${icon('check', 14)} İzinleri Kaydet</button></div>`;
  } else if (activeTab === 'apps') {
    body = isAdmin
      ? `<div class="settings-note">${icon('info', 13)} Yönetici hesabı tüm uygulamaları görür.</div>`
      : `${checkGrid(state.userAppOptions || [], state.userDraftApps, 'apps')}
         <div class="users-save-row"><span class="cell-sub">${icon('info', 13)} Bu yalnız Alcove görünürlüğüdür; uygulamanın kendi girişi ve ters vekil ayarı değişmez.</span><button type="button" class="btn btn-primary btn-sm" data-user-save-perms>${icon('check', 14)} İzinleri Kaydet</button></div>`;
  } else {
    const sessionCount = Number(u.sessions_count) || 0;
    body = `
      <div class="user-sessions-card">
        <div class="user-sessions-hero${sessionCount ? ' is-active' : ''}">
          <span class="user-sessions-icon">${icon('activity', 22)}</span>
          <div class="user-sessions-summary">
            <strong>${sessionCount ? `${sessionCount} etkin oturum` : 'Etkin oturum yok'}</strong>
            <span class="cell-sub">${sessionCount ? 'Son 2 dakikada etkin olan tarayıcı oturumları gösterilir.' : 'Son 2 dakikada etkin bir tarayıcı oturumu bulunmuyor.'}</span>
          </div>
          <span class="badge mono ${sessionCount ? 'ok' : ''}">${sessionCount} açık</span>
        </div>
        <div class="user-session-meta">
          <span>${icon('clock', 14)} Son giriş</span>
          <strong>${esc(fmtUserDate(u.last_login_at, 'Hiç giriş yapmadı'))}</strong>
        </div>
        <div class="user-session-note">${icon('info', 13)} Parola sıfırlama, askıya alma ve silme tüm oturumları kapatır.</div>
        ${isAdmin
          ? `<div class="settings-note">${icon('info', 13)} Yönetici oturumlarını kapatmak için Ayarlar → Güvenlik bölümündeki “Tüm Cihazlardan Çıkış Yap” düğmesini kullan.</div>`
          : `<button type="button" class="btn btn-sm user-revoke-btn" data-user-revoke${sessionCount ? '' : ' disabled'}>${icon('logout', 14)} Tüm Oturumları Sonlandır</button>`}
      </div>`;
  }
  return `
    <section class="panel panel-pad users-detail" aria-label="${esc(u.username)} kullanıcı ayrıntıları">
      <div class="user-detail-head">
        ${mobileBack}
        ${avatarHTML(u.display_name || u.username, u.avatar || '', 38, 'user-avatar')}
        <div class="user-detail-title">
          <h3>${esc(u.display_name || u.username)}</h3>
          <span class="cell-sub">${u.display_name && u.display_name !== u.username ? `@${esc(u.username)} · ` : ''}${isAdmin ? 'Yönetici hesabı' : 'Aile üyesi'}${u.disabled ? ' · askıya alındı' : (u.must_change_password ? ' · ilk giriş bekliyor' : '')}</span>
        </div>
        <span class="badge ${isAdmin ? '' : (u.disabled ? 'err' : 'ok')}">${isAdmin ? 'Yönetici' : (u.disabled ? 'Kapalı' : 'Etkin')}</span>
      </div>
      <div class="user-detail-tabs" role="tablist" aria-label="Kullanıcı bölümleri">
        ${tabs.map(([id, label, ic]) => `<button type="button" class="user-detail-tab${activeTab === id ? ' is-active' : ''}" role="tab" aria-selected="${activeTab === id ? 'true' : 'false'}" data-user-tab="${id}">${icon(ic, 15)} ${label}</button>`).join('')}
      </div>
      <div class="user-detail-body" role="tabpanel">${body}</div>
    </section>`;
}

export function renderUsersPanel() {
  const mobile = window.matchMedia('(max-width: 760px)').matches;
  const detailOpen = state.usersMobileDetail;
  if (state.usersLoading && !state.usersLoaded) {
    return `<div class="settings-head"><h2>Kullanıcı Yönetimi</h2><span class="cell-sub">Aile hesapları ve izinler</span></div>
      <section class="panel panel-pad users-loading">${icon('refresh', 18)} Kullanıcılar yükleniyor…</section>`;
  }
  if (state.usersErr && !state.usersLoaded) {
    return `<div class="settings-head"><h2>Kullanıcı Yönetimi</h2><span class="cell-sub">Aile hesapları ve izinler</span></div>
      <section class="panel panel-pad users-loading">${icon('info', 18)} ${esc(state.usersErr)}<button type="button" class="btn btn-sm" id="btn-users-retry">${icon('refresh', 14)} Yeniden Dene</button></section>`;
  }
  const body = mobile
    ? (detailOpen ? renderUserDetail() : renderUserList())
    : `<div class="users-admin">${renderUserList()}${renderUserDetail()}</div>`;
  return `
    <div class="settings-head">
      <h2>Kullanıcı Yönetimi</h2>
      <span class="cell-sub">Aile üyeleri, klasör ve uygulama izinleri</span>
    </div>
    ${body}`;
}

function collectDrafts() {
  // Klasör kuralları state'te tutulur (seçim + "!" hariç tutma). Uygulama
  // kutuları görünürken DOM'dan okunur; sekme değişirken öteki taslak korunur.
  const appEls = [...document.querySelectorAll('[data-user-app]')];
  if (appEls.length) state.userDraftApps = appEls.filter((el) => el.checked).map((el) => el.value);
  return { folders: folderRuleTokens(), apps: state.userDraftApps };
}

async function afterUserChange(message, keepSelection = null) {
  await loadUsers(true);
  if (keepSelection && state.users.some((u) => u.username === keepSelection)) {
    pickUser(keepSelection);
    state.usersMobileDetail = true;
  }
  if (message) toast(message);
  render();
}

function bindOwnProfileEditor() {
  const form = document.getElementById('user-own-profile-form');
  if (!form) return;
  const d = ownProfileState();
  const usernameInput = document.getElementById('user-own-username');
  const displayInput = document.getElementById('user-own-display-name');
  const passwordField = document.getElementById('user-own-password-field');
  const passwordInput = document.getElementById('user-own-current-password');
  const errEl = document.getElementById('user-own-profile-err');
  const preview = document.getElementById('user-own-profile-preview');
  const uploadBtn = document.getElementById('user-own-upload-btn');
  const uploadInput = document.getElementById('user-own-avatar-file');
  const uploadStatus = document.getElementById('user-own-upload-status');
  const clearBtn = document.getElementById('user-own-avatar-clear');
  const saveBtn = document.getElementById('btn-user-own-profile-save');
  let saving = false;

  const currentName = () => displayInput.value.trim() || usernameInput.value.trim() || '?';
  const syncPreview = () => {
    preview.innerHTML = avatarHTML(currentName(), d.avatar || '', 72);
    const initialTile = form.querySelector('.avatar-tile[data-user-own-avatar=""]');
    if (initialTile) initialTile.innerHTML = avatarHTML(currentName(), '', 40);
    form.querySelectorAll('.avatar-tile[data-user-own-avatar]').forEach((btn) => {
      const value = btn.dataset.userOwnAvatar || '';
      if (value.startsWith('preset:') && d.avatar && value !== d.avatar) btn.innerHTML = avatarHTML(currentName(), value, 40);
    });
  };
  const syncTiles = () => {
    form.querySelectorAll('.avatar-tile[data-user-own-avatar]').forEach((btn) => {
      const active = (btn.dataset.userOwnAvatar || '') === (d.avatar || '');
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    });
    clearBtn.hidden = !d.avatar;
    syncPreview();
  };
  const syncPasswordField = () => {
    const changed = usernameInput.value.trim() !== state.username;
    passwordField.hidden = !changed;
    passwordInput.required = changed;
    if (!changed) passwordInput.value = '';
  };
  const fail = (msg) => { errEl.textContent = msg || ''; };

  form.querySelectorAll('.avatar-tile[data-user-own-avatar]').forEach((btn) => {
    btn.addEventListener('click', () => {
      d.avatar = btn.dataset.userOwnAvatar || '';
      uploadStatus.textContent = '';
      fail('');
      syncTiles();
    });
  });
  clearBtn.addEventListener('click', () => {
    d.avatar = '';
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
      d.avatar = await readAvatarFile(file);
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
  usernameInput.addEventListener('input', () => {
    d.username = usernameInput.value;
    fail('');
    syncPasswordField();
    syncPreview();
  });
  displayInput.addEventListener('input', () => {
    d.displayName = displayInput.value;
    fail('');
    syncPreview();
  });
  const submit = async () => {
    if (saving) return;
    fail('');
    const username = usernameInput.value.trim();
    const displayName = displayInput.value.trim();
    const password = passwordInput.value;
    if ([...username].length < 2 || [...username].length > 32 || !/^[\p{L}\p{N}._-]+$/u.test(username) || /^\.+$/.test(username)) {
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
          avatar: d.avatar || '',
          current_password: renaming ? password : '',
        },
      });
      state.username = res.username || username;
      state.displayName = res.display_name || '';
      state.avatar = res.avatar || '';
      resetOwnProfileDraft();
      render();
      try { await loadCoreData(); } catch {}
      state.usersSelection = state.username;
      await loadUsers(true);
      state.usersSelection = state.username;
      state.userDetailTab = 'profile';
      state.usersMobileDetail = true;
      toast('Profil güncellendi');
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
}

export function bindUsersEvents() {
  if (!isWinVisible('settings') || state.settingsTab !== 'users') return;
  bindOwnProfileEditor();
  document.querySelectorAll('[data-user-goto-tab]').forEach((b) => b.addEventListener('click', () => {
    state.userDetailTab = b.dataset.userGotoTab || 'sessions';
    if (state.userDetailTab === 'profile') resetOwnProfileDraft();
    render();
  }));
  document.querySelectorAll('[data-user-select]').forEach((b) => b.addEventListener('click', () => {
    pickUser(b.dataset.userSelect);
    render();
  }));
  document.getElementById('btn-user-new')?.addEventListener('click', () => {
    state.usersSelection = 'new';
    state.userDetailTab = 'general';
    state.userDraftFolders = [];
    state.userDraftExcludedFolders = [];
    state.userFolderCollapsed = null;
    state.userDraftApps = [];
    state.usersMobileDetail = true;
    render();
  });
  document.getElementById('btn-users-back')?.addEventListener('click', () => { state.usersMobileDetail = false; render(); });
  document.getElementById('btn-user-new-cancel')?.addEventListener('click', () => { state.usersSelection = ''; state.usersMobileDetail = false; render(); });
  document.getElementById('btn-user-create-cancel')?.addEventListener('click', () => { state.usersSelection = ''; state.usersMobileDetail = false; render(); });
  document.getElementById('btn-users-refresh')?.addEventListener('click', () => loadUsers(true));
  const newFolderBtn = document.getElementById('btn-user-new-folder');
  const newFolderInput = document.getElementById('user-new-folder');
  newFolderBtn?.addEventListener('click', async () => {
    newFolderBtn.disabled = true;
    try { await createUserFolder(newFolderInput?.value || ''); }
    catch (err) { toast(err.message, 'err'); newFolderBtn.disabled = false; }
  });
  newFolderInput?.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); newFolderBtn?.click(); }
  });
  document.getElementById('btn-user-disk-mount')?.addEventListener('click', () => { openDiskMountModal(); });
  document.getElementById('btn-users-retry')?.addEventListener('click', () => { state.usersLoaded = false; state.usersErr = ''; loadUsers(true); });
  document.querySelectorAll('[data-user-tab]').forEach((b) => b.addEventListener('click', () => {
    state.userDetailTab = b.dataset.userTab;
    if (state.userDetailTab === 'profile') resetOwnProfileDraft();
    render();
  }));
  const search = document.getElementById('users-search');
  search?.addEventListener('input', () => {
    state.usersSearch = search.value;
    const q = search.value.trim().toLocaleLowerCase('tr-TR');
    document.querySelectorAll('#users-list [data-user-select]').forEach((row) => {
      row.hidden = !!q && !(row.dataset.userName || '').includes(q);
    });
  });
  // A tree checkbox represents "whole subtree". Partial parents are rendered
  // indeterminate and never contribute themselves; descendant selections are
  // canonicalized so a parent and its children never coexist in the allowlist.
  document.querySelectorAll('[data-user-folder-remove]').forEach((btn) => btn.addEventListener('click', () => {
    const removePath = btn.dataset.userFolderRemove || '';
    state.userDraftFolders = canonicalizeFolders((state.userDraftFolders || []).filter((path) => path !== removePath));
    state.userDraftExcludedFolders = normalizeFolderExclusions(state.userDraftFolders, state.userDraftExcludedFolders);
    render();
  }));
  document.querySelectorAll('[data-user-folder-unexclude]').forEach((btn) => btn.addEventListener('click', () => {
    const path = btn.dataset.userFolderUnexclude || '';
    const includes = canonicalizeFolders(state.userDraftFolders || []);
    state.userDraftExcludedFolders = normalizeFolderExclusions(includes, (state.userDraftExcludedFolders || []).filter((p) => p !== path));
    render();
  }));
  document.querySelectorAll('[data-user-folder-clear]').forEach((btn) => btn.addEventListener('click', () => {
    state.userDraftFolders = [];
    state.userDraftExcludedFolders = [];
    render();
  }));
  document.querySelectorAll('.folder-tree input[data-folder-partial="1"]').forEach((cb) => { cb.indeterminate = true; });
  document.querySelectorAll('[data-folder-toggle]').forEach((btn) => btn.addEventListener('click', (e) => {
    e.preventDefault();
    e.stopPropagation();
    const path = btn.dataset.folderToggle;
    const open = btn.getAttribute('aria-expanded') === 'true';
    btn.setAttribute('aria-expanded', String(!open));
    btn.setAttribute('aria-label', open ? 'Alt klasörleri aç' : 'Alt klasörleri kapat');
    btn.innerHTML = icon(open ? 'chevronRight' : 'chevronDown', 14);
    btn.closest('.folder-node')?.classList.toggle('is-collapsed', open);
    let list = Array.isArray(state.userFolderCollapsed) ? [...state.userFolderCollapsed] : [];
    if (open) { if (!list.includes(path)) list.push(path); }
    else list = list.filter((x) => x !== path);
    state.userFolderCollapsed = list;
  }));
  document.querySelectorAll('[data-user-folder]').forEach((cb) => cb.addEventListener('change', () => {
    const tree = cb.closest('.folder-tree');
    if (!tree) return;
    const path = cb.value;
    let includes = canonicalizeFolders(state.userDraftFolders || []);
    let excludes = normalizeFolderExclusions(includes, state.userDraftExcludedFolders || []);
    const coveredByAncestor = includes.some((inc) => inc !== path && folderCovers(inc, path));
    if (cb.checked) {
      // İşaretlenen düğüm ve altındaki hariç tutmalar kalkar; kapsayan üst
      // kök varsa yeni kök eklemeye gerek yoktur.
      excludes = excludes.filter((ex) => !(folderCovers(path, ex) || folderCovers(ex, path)));
      if (!coveredByAncestor) includes = canonicalizeFolders([...includes, path]);
    } else if (coveredByAncestor) {
      // Üst klasör seçili kalır, yalnız bu alt ağaç kapsam dışına çıkarılır.
      excludes = normalizeFolderExclusions(includes, [...excludes, path]);
    } else {
      includes = includes.filter((inc) => inc !== path);
      excludes = excludes.filter((ex) => !(folderCovers(path, ex) || folderCovers(ex, path)));
    }
    state.userDraftFolders = canonicalizeFolders(includes);
    state.userDraftExcludedFolders = normalizeFolderExclusions(state.userDraftFolders, excludes);
    render();
    requestAnimationFrame(() => {
      const target = [...document.querySelectorAll('[data-user-folder]')].find((el) => el.value === path);
      if (target && !target.disabled) target.focus();
      else document.querySelector('.folder-tree [data-user-folder]:not(:disabled)')?.focus();
    });
  }));
  document.querySelectorAll('[data-user-app]').forEach((cb) => cb.addEventListener('change', () => {
    cb.closest('.user-check')?.classList.toggle('is-checked', cb.checked);
    collectDrafts();
  }));
  const savePerms = async () => {
    const u = selectedUser();
    if (!u || u.role === 'admin') return;
    const drafts = collectDrafts();
    const btn = document.querySelector('[data-user-save-perms]');
    const tab = state.userDetailTab;
    // PATCH yalnız bu sekmeyi gönderir; öteki izin seti sunucuda korunur.
    const body = tab === 'folders' ? { folders: drafts.folders } : { apps: drafts.apps };
    if (btn) btn.disabled = true;
    try {
      await api(`/api/users/${encodeURIComponent(u.username)}`, { method: 'PATCH', body });
      await loadUsers(true);
      pickUser(u.username);
      state.userDetailTab = tab;
      state.usersMobileDetail = true;
      toast('İzinler kaydedildi');
      render();
    } catch (err) { toast(err.message, 'err'); if (btn) btn.disabled = false; }
  };
  document.querySelectorAll('[data-user-save-perms]').forEach((b) => b.addEventListener('click', savePerms));
  document.getElementById('user-create-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const username = String(document.getElementById('new-user-name')?.value || '').trim();
    const password = String(document.getElementById('new-user-pass')?.value || '');
    if (!username || password.length < 6) { toast('Kullanıcı adı ve en az 6 karakterlik parola gerekli', 'err'); return; }
    const drafts = collectDrafts();
    const btn = e.target.querySelector('button[type="submit"]');
    if (btn) btn.disabled = true;
    try {
      const res = await api('/api/users', { method: 'POST', body: { username, password, ...drafts } });
      const created = res?.user?.username || username;
      await afterUserChange('Kullanıcı oluşturuldu', created);
    } catch (err) { toast(err.message, 'err'); if (btn) btn.disabled = false; }
  });
  document.querySelector('[data-user-reset-pass]')?.addEventListener('click', async () => {
    const u = selectedUser();
    const inp = document.getElementById('user-reset-pass');
    const pass = String(inp?.value || '');
    if (!u) return;
    if (pass.length < 6) { toast('Geçici parola en az 6 karakter olmalı', 'err'); inp?.focus(); return; }
    if (!(await confirmDialog(`${u.username} kullanıcısına geçici parola atansın mı? Açık oturumları kapatılır; ilk girişte yeni parola zorunlu.`, { confirmText: 'Geçici Parola Ata' }))) return;
    try {
      await api(`/api/users/${encodeURIComponent(u.username)}/password`, { method: 'POST', body: { new_password: pass } });
      toast('Geçici parola atandı');
      await afterUserChange(null, u.username);
    } catch (err) { toast(err.message, 'err'); }
  });
  document.querySelector('[data-user-toggle-disabled]')?.addEventListener('click', async () => {
    const u = selectedUser();
    if (!u) return;
    const next = !u.disabled;
    if (!(await confirmDialog(`${u.username} hesabı ${next ? 'askıya alınsın' : 'yeniden etkinleştirilsin'} mi?${next ? ' Açık oturumları kapatılır.' : ''}`, { confirmText: next ? 'Askıya Al' : 'Etkinleştir', danger: next }))) return;
    try {
      await api(`/api/users/${encodeURIComponent(u.username)}/suspend`, { method: 'POST', body: { disabled: next } });
      toast(next ? 'Hesap askıya alındı' : 'Hesap etkinleştirildi');
      await afterUserChange(null, u.username);
    } catch (err) { toast(err.message, 'err'); }
  });
  document.querySelector('[data-user-delete]')?.addEventListener('click', async () => {
    const u = selectedUser();
    if (!u) return;
    if (!(await confirmDialog(`${u.username} kullanıcısı silinsin mi? Oturumları kapatılır ve paylaşımları iptal edilir.`, { confirmText: 'Sil', danger: true }))) return;
    try {
      await api(`/api/users/${encodeURIComponent(u.username)}`, { method: 'DELETE' });
      state.usersSelection = '';
      state.usersMobileDetail = false;
      await loadUsers(true);
      toast('Kullanıcı silindi');
      render();
    } catch (err) { toast(err.message, 'err'); }
  });
  document.querySelector('[data-user-revoke]')?.addEventListener('click', async () => {
    const u = selectedUser();
    if (!u) return;
    if (!(await confirmDialog(`${u.username} kullanıcısının tüm oturumları sonlandırılsın mı?`, { confirmText: 'Oturumları Kapat', danger: true }))) return;
    try {
      await api(`/api/users/${encodeURIComponent(u.username)}/sessions/revoke`, { method: 'POST' });
      toast('Oturumlar sonlandırıldı');
      await afterUserChange(null, u.username);
    } catch (err) { toast(err.message, 'err'); }
  });
}
