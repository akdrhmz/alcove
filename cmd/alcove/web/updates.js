import { api, closeModal, loadCoreData, render, showModal, startFastJobPoll, toast } from "./app.js?v=pkg232";
import { esc, isWinVisible, state, uiLocale } from "./state.js?v=pkg232";
import { icon } from "/icons.js?v=pkg232";

const SECTIONS = [
  ['alcove', 'Alcove', 'download'],
  ['system', 'Sistem', 'cpu'],
  ['images', 'Konteyner imajları', 'box'],
  ['store', 'Mağaza uygulamaları', 'store'],
];

function fmtWhen(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return esc(String(iso));
  return d.toLocaleString(uiLocale(), { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
}

function shortDigest(v) {
  const s = String(v || '').replace(/^sha256:/, '');
  return s ? `${s.slice(0, 12)}…` : '—';
}

function normImage(ref) {
  let s = String(ref || '').trim();
  if (!s) return '';
  if (s.includes('@')) s = s.split('@')[0];
  const slash = s.lastIndexOf('/');
  const colon = s.lastIndexOf(':');
  if (colon <= slash) s += ':latest';
  return s;
}

function imageStackNames(image) {
  const want = normImage(image);
  const names = [];
  for (const c of state.containers || []) {
    if (normImage(c.image) !== want) continue;
    const p = String(c.compose_project || '').trim();
    if (p && !names.includes(p)) names.push(p);
  }
  return names;
}

function sourceLabel(source) {
  return ({ curated: 'Alcove', casaos: 'CasaOS', umbrel: 'Umbrel', runtipi: 'Runtipi' })[source] || source || 'Mağaza';
}

function storeItems(stacks) {
  return (stacks || []).filter((s) => s && s.update_available).map((s) => ({
    stack: s.name,
    name: s.install?.app_id || s.name,
    source: s.install?.source || '',
    app_id: s.install?.app_id || '',
    installed: s.current_version || '',
    recommended: s.catalog_version || '',
  })).sort((a, b) => a.name.localeCompare(b.name, 'tr'));
}

function computedTotal(alcove, system, images, store) {
  const storeNames = new Set(store.map((s) => s.stack));
  const imageStacks = new Set();
  let orphanImages = 0;
  for (const it of images?.items || []) {
    if (!it.update_available) continue;
    const names = imageStackNames(it.image);
    if (!names.length) orphanImages++;
    for (const n of names) if (!storeNames.has(n)) imageStacks.add(n);
  }
  return (alcove?.update_available ? 1 : 0) + (Number(system?.count) || 0) + orphanImages + imageStacks.size + store.length;
}

let updateCenterSeq = 0;

export function updateCenterCount() {
  const hc = state.updateCheck;
  const sys = state.serverUpdates;
  const img = state.imageUpdates;
  if (state.updateCenter) {
    const c = state.updateCenter;
    const live = computedTotal(c.alcove, c.system, c.images, c.store?.items || []);
    return Math.max(live, 0);
  }
  return Math.max(computedTotal(hc, sys, img, storeItems(state.stacks)), 0);
}

export async function loadUpdateCenter(force = false) {
  if (state.updateCenterLoading && !force) return;
  const seq = ++updateCenterSeq;
  state.updateCenterLoading = true;
  state.updateCenterError = '';
  if (isWinVisible('updatecenter')) render();
  const q = force ? '?refresh=1' : '';
  try {
    const [hcRes, sysRes, imgRes, stRes, scanRes] = await Promise.allSettled([
      api(`/api/system/update-check${q}`),
      api(`/api/system/updates${q}`),
      api(`/api/updates/images${q}`),
      api(`/api/stacks${q}`),
      api('/api/updates/scan-settings'),
    ]);
    if (seq !== updateCenterSeq) return;
    const hc = hcRes.status === 'fulfilled' ? hcRes.value : { error: hcRes.reason?.message || 'sürüm bilgisi alınamadı' };
    const sys = sysRes.status === 'fulfilled' ? sysRes.value : { error: sysRes.reason?.message || 'paket güncellemeleri okunamadı', count: 0, packages: [] };
    const img = imgRes.status === 'fulfilled' ? imgRes.value : { error: imgRes.reason?.message || 'imaj güncellemeleri okunamadı', updates: 0, items: [] };
    const stOk = stRes.status === 'fulfilled';
    const stacks = stOk ? (stRes.value?.items || []) : [];
    const store = storeItems(stacks);
    const center = {
      fetched_at: new Date().toISOString(),
      alcove: hc || {},
      system: sys || {},
      images: img || {},
      store: { items: store, updates: store.length, error: stOk ? '' : (stRes.reason?.message || 'uygulama listesi okunamadı') },
      stacks,
      total: 0,
    };
    center.total = computedTotal(center.alcove, center.system, center.images, center.store.items);
    state.updateCenter = center;
    if (hcRes.status === 'fulfilled') state.updateCheck = hc;
    if (sysRes.status === 'fulfilled') state.serverUpdates = sys;
    if (imgRes.status === 'fulfilled') state.imageUpdates = img;
    if (stOk) state.stacks = stacks;
    if (scanRes.status === 'fulfilled' && scanRes.value) state.updateScan = scanRes.value;
    else if (scanRes.status === 'rejected') {
      state.updateCenterError = `Tarama ayarları okunamadı: ${scanRes.reason?.message || 'bilinmeyen hata'}`;
    }
  } catch (err) {
    if (seq !== updateCenterSeq) return;
    state.updateCenterError = err.message || 'Güncelleme bilgileri yüklenemedi';
  } finally {
    if (seq === updateCenterSeq) {
      state.updateCenterLoading = false;
      render();
    }
  }
}

function imagePartialErrors(center) {
  return (center.images?.items || []).filter((it) => it.error && !it.update_available).length;
}

function sectionError(center, id) {
  if (id === 'alcove') {
    const err = center.alcove?.error;
    return !!err && !String(err).includes('404');
  }
  if (id === 'system') return !!center.system?.error;
  if (id === 'images') return !!center.images?.error;
  if (id === 'store') return !!center.store?.error;
  return false;
}

function sectionWarn(center, id) {
  return sectionError(center, id) || (id === 'images' && imagePartialErrors(center) > 0);
}

// True when at least one update source could not be checked (or the last
// automatic scan failed). Used by the dock/topbar indicator and notifications.
export function updateCenterIssue() {
  const c = state.updateCenter;
  if (c) {
    if (SECTIONS.some(([id]) => sectionError(c, id))) return true;
    if (state.updateScan?.last_error) return true;
    return false;
  }
  if (state.updateCenterError) return true;
  const hc = state.updateCheck;
  if (hc?.error && !String(hc.error).includes('404')) return true;
  if (state.serverUpdates?.error) return true;
  const img = state.imageUpdates;
  if (img?.error) return true;
  return (img?.items || []).some((it) => it.error && !it.update_available);
}

function sectionCount(center, id) {
  if (id === 'alcove') return center.alcove?.update_available ? 1 : 0;
  if (id === 'system') return Number(center.system?.count) || 0;
  if (id === 'images') {
    const pending = (center.images?.items || []).filter((it) => it.update_available).length;
    return pending;
  }
  if (id === 'store') return (center.store?.items || []).length;
  return 0;
}

function sectionRail(center) {
  return `<nav class="upd-rail" aria-label="Güncelleme bölümleri">
    ${SECTIONS.map(([id, label, ic]) => {
      const n = sectionCount(center, id);
      const active = state.updateCenterSection === id;
      return `<button type="button" class="upd-rail-btn${active ? ' is-active' : ''}" data-upd-tab="${id}" aria-current="${active ? 'page' : 'false'}">
        <span class="upd-rail-ic">${icon(ic, 17)}</span>
        <span class="upd-rail-label">${esc(label)}</span>
        <span class="upd-rail-count ${n ? 'is-alert' : ''}">${n}</span>
      </button>`;
    }).join('')}
  </nav>`;
}

function renderAlcove(c) {
  const h = c.alcove || {};
  const current = h.current || state.version || '—';
  if (h.error) {
    const msg = String(h.error).includes('404')
      ? 'Sürüm akışı bu kurulumda yayınlanmamış (özel depo veya release yok).'
      : h.error;
    return `<div class="upd-line upd-line-info">${icon('info', 16)}<span><strong class="mono">v${esc(current)}</strong> · ${esc(msg)}</span></div>`;
  }
  if (h.update_available) {
    const fixable = !!h.panel_update_fixable;
    const blockHint = {
      binary: 'Bu kurulum standart kullanıcı kurulumu değil.',
      exposed: 'Kurulum dizini başka bir kullanıcı klasörüne açık.',
      service: 'Alcove kullanıcı servisi olarak çalışmıyor.',
      health: 'Yerel sağlık adresi doğrulanamadı.',
      release: 'Sürüm notu panelden güncellemeye izin vermiyor.',
      demo: 'Demo modunda panelden güncelleme kapalı.',
      source: 'Özel güncelleme kaynağı kullanılıyor.',
      version: 'Bu sürüm aynı seriden bir yama değil.',
    };
    const copy = h.panel_update
      ? 'Güncelleme yalnız Alcove servisini yeniden başlatır.'
      : fixable
        ? `Panelden güncelleme kapalı: ${h.panel_update_detail || 'kurulum dizini izinleri'} grup/diğer yazılabilir. Bu izin sorunu tek tıkla düzeltilebilir.`
        : `${blockHint[h.panel_update_block] || 'Bu sürüm için elle güncelleme adımlarını sürüm notlarında bulabilirsin.'}`;
    return `<article class="upd-card upd-card-accent">
      <div class="upd-card-main">
        <div class="upd-card-title"><span class="upd-card-ic">${icon('download', 18)}</span><div><strong>Alcove</strong><span class="cell-sub">Yeni sürüm hazır</span></div></div>
        <div class="upd-version-line"><span class="mono">v${esc(current)}</span><span class="upd-arrow">${icon('arrowUp', 14)}</span><strong class="mono">v${esc(h.latest)}</strong></div>
        <p class="upd-copy">${esc(copy)}</p>
      </div>
      <div class="upd-card-actions">
        ${h.panel_update ? `<button type="button" class="btn btn-primary btn-sm" data-upd-alcove ${state.updateCenterAction ? 'disabled' : ''}>${icon('download', 14)} Alcove’u Güncelle</button>` : ''}
        ${!h.panel_update && fixable ? `<button type="button" class="btn btn-primary btn-sm" data-upd-alcove-fix ${state.updateCenterAction ? 'disabled' : ''}>${icon('settings', 14)} Sorunu Düzelt</button>` : ''}
        ${h.release_url ? `<a class="btn ${h.panel_update ? '' : 'btn-primary'} btn-sm" href="${esc(h.release_url)}" target="_blank" rel="noopener noreferrer">${icon('external', 14)} Sürüm Notları</a>` : ''}
      </div>
    </article>`;
  }
  return `<div class="upd-line upd-line-ok">${icon('check', 16)}<span><strong>Güncel</strong> · <span class="mono">v${esc(current)}</span></span></div>`;
}

function renderSystem(c) {
  const s = c.system || {};
  const count = Number(s.count) || 0;
  const pkgs = Array.isArray(s.packages) ? s.packages : [];
  if (s.error) {
    return `<div class="upd-line upd-line-warn">${icon('info', 16)}<span><strong>Paket güncellemeleri okunamadı</strong> · ${esc(s.error)}</span></div>`;
  }
  const reboot = !!s.reboot_required;
  const banner = reboot ? `<div class="upd-reboot">
      <span class="upd-reboot-ic">${icon('refresh', 18)}</span>
      <div class="upd-reboot-text"><strong>Yeniden başlatma bekliyor</strong><span>Yeni çekirdek veya paket güncellemesi etkin olsun diye sunucuyu yeniden başlat.</span></div>
      <button type="button" class="btn btn-primary btn-sm" data-upd-system="reboot">${icon('refresh', 14)} Yeniden başlat</button>
    </div>` : '';
  if (!count) {
    if (reboot) return banner;
    return `<div class="upd-line upd-line-ok">${icon('check', 16)}<span><strong>Sistem güncel</strong> · bekleyen paket yok${s.manager ? ` · ${esc(s.manager)}` : ''}</span></div>
      <div class="upd-note">${icon('info', 13)} Paket güncellemesi ve yeniden başlatma yönetici parolası ister; otomatik uygulanmaz.</div>`;
  }
  return `${banner}
    <div class="upd-system-top">
      <div class="upd-stat-cards">
        <div class="upd-mini-stat is-warn"><span>Paket güncellemesi</span><strong>${count}</strong></div>
        <div class="upd-mini-stat"><span>Paket yöneticisi</span><strong>${esc(s.manager || '—')}</strong></div>
      </div>
      <div class="upd-card-actions">
        <button type="button" class="btn btn-primary btn-sm" data-upd-system="upgrade">${icon('download', 14)} Paketleri Güncelle</button>
      </div>
    </div>
    <div class="upd-package-list">
      ${pkgs.slice(0, 12).map((p) => `<span class="upd-package"><strong class="mono">${esc(p.name)}</strong><span class="mono">${esc(p.old_version || '')}${p.old_version ? ' → ' : ''}${esc(p.new_version || '')}</span></span>`).join('')}
      ${count > 12 ? `<span class="upd-muted">+${count - 12} paket daha</span>` : ''}
    </div>
    <div class="upd-note">${icon('info', 13)} Paket güncellemesi ve yeniden başlatma yönetici parolası ister; otomatik uygulanmaz.</div>`;
}

function renderImages(c) {
  const im = c.images || {};
  if (im.error) {
    return `<div class="upd-line upd-line-warn">${icon('info', 16)}<span><strong>İmaj taraması yapılamadı</strong> · ${esc(im.error)}</span></div>`;
  }
  const items = (im.items || []).filter((it) => it.update_available);
  const errors = (im.items || []).filter((it) => it.error && !it.update_available);
  if (!items.length) {
    if (errors.length) {
      return `<div class="upd-line upd-line-warn">${icon('info', 16)}<span><strong>${errors.length} imaj okunamadı</strong> · ${Number(im.checked) || 0} imaj denetlendi, güncelleme bulunamadı</span></div>
        <div class="upd-note">${icon('info', 13)} ${errors.slice(0, 4).map((e) => `${esc(e.image)}: ${esc(e.error)}`).join(' · ')}</div>`;
    }
    return `<div class="upd-line upd-line-ok">${icon('check', 16)}<span><strong>Tüm imajlar güncel</strong> · ${Number(im.checked) || 0} imaj denetlendi</span></div>`;
  }
  return `
    <div class="upd-list">
      ${items.map((it) => {
        const stacks = imageStackNames(it.image);
        return `<article class="upd-card">
          <div class="upd-card-main">
            <div class="upd-card-title"><span class="upd-card-ic">${icon('box', 18)}</span><div><strong class="mono upd-image-name">${esc(it.image)}</strong><span class="cell-sub">${stacks.length ? `Etkilenen: ${esc(stacks.join(', '))}` : 'Bağlı stack bulunamadı'}</span></div></div>
            <div class="upd-meta-row"><span>Yerel <span class="mono">${esc(shortDigest(it.local_digest))}</span></span><span>${icon('arrowUp', 12)} <span class="mono">${esc(shortDigest(it.remote_digest))}</span></span></div>
          </div>
          ${stacks.length
            ? `<div class="upd-card-actions">${stacks.map((st) => `<button type="button" class="btn btn-primary btn-sm" data-upd-stack="${esc(st)}" ${state.updateCenterAction === st ? 'disabled' : ''}>${state.updateCenterAction === st ? 'Güncelleniyor…' : `${icon('download', 14)} ${stacks.length > 1 ? esc(st) : 'Güncelle'}`}</button>`).join('')}</div>`
            : '<span class="badge">Stack yok</span>'}
        </article>`;
      }).join('')}
    </div>
    ${errors.length ? `<div class="upd-note">${icon('info', 13)} ${errors.length} imaj denetlenemedi: ${errors.slice(0, 4).map((e) => `${esc(e.image)} (${esc(e.error)})`).join(', ')}</div>` : ''}`;
}

function renderStore(c) {
  const st = c.store || {};
  const items = st.items || [];
  if (st.error) {
    return `<div class="upd-line upd-line-warn">${icon('info', 16)}<span><strong>Mağaza uygulamaları okunamadı</strong> · ${esc(st.error)}</span></div>`;
  }
  if (!items.length) {
    return `<div class="upd-line upd-line-ok">${icon('check', 16)}<span><strong>Mağaza uygulamaları güncel</strong> · katalog sürümü güncellemesi bekleyen uygulama yok</span></div>`;
  }
  return `<div class="upd-list">
    ${items.map((it) => `<article class="upd-card">
      <div class="upd-card-main">
        <div class="upd-card-title"><span class="upd-card-ic">${icon('store', 18)}</span><div><strong>${esc(it.name)}</strong><span class="cell-sub">${esc(sourceLabel(it.source))}${it.stack && it.stack !== it.name ? ` · ${esc(it.stack)}` : ''}</span></div></div>
        <div class="upd-version-line"><span class="mono">${esc(it.installed || '—')}</span><span class="upd-arrow">${icon('arrowUp', 14)}</span><strong class="mono">${esc(it.recommended || '—')}</strong></div>
      </div>
      <button type="button" class="btn btn-primary btn-sm" data-upd-stack="${esc(it.stack)}" ${state.updateCenterAction === it.stack ? 'disabled' : ''}>${state.updateCenterAction === it.stack ? 'Güncelleniyor…' : `${icon('download', 14)} Güncelle`}</button>
    </article>`).join('')}
  </div>`;
}

function renderSectionBody(center, id) {
  if (id === 'system') return renderSystem(center);
  if (id === 'images') return renderImages(center);
  if (id === 'store') return renderStore(center);
  return renderAlcove(center);
}

const SCAN_OPTIONS = [
  [0, 'Kapalı'],
  [30, '30 dakikada bir'],
  [60, 'Saatte bir'],
  [180, '3 saatte bir'],
  [360, '6 saatte bir'],
  [720, '12 saatte bir'],
  [1440, 'Günde bir'],
];

function scanIntervalNow() {
  const v = state.updateScan ? Number(state.updateScan.interval_min) : 360;
  return Number.isFinite(v) ? v : 360;
}

function scanOptionLabel(min) {
  const hit = SCAN_OPTIONS.find(([v]) => v === Number(min));
  return hit ? hit[1] : `${min} dk`;
}

async function saveScanInterval(value) {
  const prev = state.updateScan;
  state.updateScan = { ...(prev || {}), interval_min: value, enabled: value > 0 };
  state.updateScanSaving = true;
  render();
  try {
    const res = await api('/api/updates/scan-settings', { method: 'POST', body: { interval_min: value } });
    state.updateScan = res;
    toast(value > 0 ? `Otomatik tarama: ${scanOptionLabel(value)}` : 'Otomatik tarama kapatıldı');
  } catch (err) {
    state.updateScan = prev;
    toast(err.message || 'Tarama ayarı kaydedilemedi', 'err');
  } finally {
    state.updateScanSaving = false;
    render();
  }
}

function sectionPill(c, id) {
  const n = sectionCount(c, id);
  if (n) return `<span class="upd-status-pill is-warn">${n} güncelleme</span>`;
  if (id === 'alcove' && c.alcove?.error) return `<span class="upd-status-pill is-muted">Akış yok</span>`;
  if (sectionError(c, id)) return `<span class="upd-status-pill is-warn">Okunamadı</span>`;
  if (id === 'images' && imagePartialErrors(c) > 0) return `<span class="upd-status-pill is-warn">${imagePartialErrors(c)} imaj okunamadı</span>`;
  if (id === 'system' && c.system?.reboot_required) return `<span class="upd-status-pill is-warn">Yeniden başlatma</span>`;
  return `<span class="upd-status-pill is-ok">Güncel</span>`;
}

function fmtClock(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return esc(String(iso));
  return d.toLocaleTimeString(uiLocale(), { hour: '2-digit', minute: '2-digit' });
}

function renderUpdateHero(c, total) {
  const reboot = !!c.system?.reboot_required;
  const interval = scanIntervalNow();
  const scan = state.updateScan || {};
  const last = scan.last_scan_at || c.fetched_at || c.images?.checked_at;
  const failedLabels = SECTIONS.filter(([id]) => sectionError(c, id)).map(([, label]) => label);
  const headline = total
    ? `${total} güncelleme var`
    : failedLabels.length ? 'Bazı denetimler yapılamadı'
      : reboot ? 'Yeniden başlatma bekliyor' : 'Her şey güncel';
  const sameDay = (a, b) => new Date(a).toDateString() === new Date(b).toDateString();
  const sub = [`Son tarama: ${fmtWhen(last)}`];
  if (failedLabels.length) sub.push(`Okunamadı: ${failedLabels.join(', ')}`);
  if (interval > 0 && scan.next_scan_at) {
    sub.push(`Sonraki tarama: ${scan.last_scan_at && sameDay(scan.last_scan_at, scan.next_scan_at) ? fmtClock(scan.next_scan_at) : fmtWhen(scan.next_scan_at)}`);
  }
  const btn = `<button type="button" class="btn btn-sm${total ? ' btn-primary' : ''}" id="btn-upd-scan" ${state.updateCenterLoading ? 'disabled' : ''}>${state.updateCenterLoading ? `<span class="upd-spin"></span> Taranıyor…` : `${icon('refresh', 15)} Şimdi tara`}</button>`;
  const chips = SECTIONS.map(([id, label, ic]) => {
    const n = sectionCount(c, id);
    const warn = sectionWarn(c, id);
    const short = { alcove: 'Alcove', system: 'Sistem', images: 'İmajlar', store: 'Mağaza' }[id] || label;
    return `<button type="button" class="upd-chip ${n || warn ? 'is-warn' : 'is-ok'}" data-upd-tab="${id}">${icon(ic, 13)}<span class="upd-chip-full">${esc(label)}</span><span class="upd-chip-short">${esc(short)}</span><b>${n || (warn ? '!' : '✓')}</b></button>`;
  }).join('');
  const rebootChip = total && reboot ? `<button type="button" class="upd-chip is-warn" data-upd-tab="system">${icon('refresh', 13)}<span>Yeniden başlatma</span><b>Bekliyor</b></button>` : '';
  return `<section class="upd-hero">
    <div class="upd-hero-row">
      <div class="upd-hero-status">
        <div class="upd-hero-ic ${total || reboot || failedLabels.length ? 'is-warn' : 'is-ok'}">${icon(total || reboot ? 'download' : failedLabels.length ? 'info' : 'check', 24)}</div>
        <div class="upd-hero-text">
          <h2>${esc(headline)}</h2>
          <p>${esc(sub.join(' · '))}</p>
        </div>
      </div>
      <div class="upd-hero-actions">${btn}</div>
    </div>
    <div class="upd-chips" role="group" aria-label="Bölüm özetleri">${chips}${rebootChip}</div>
    <div class="upd-auto">
      <label class="upd-auto-label" for="upd-auto-interval" title="Tarama yalnız denetler; güncellemeleri sen başlatırsın.">${icon('clock', 14)} Otomatik tarama</label>
      <select id="upd-auto-interval" class="upd-auto-select" aria-label="Otomatik tarama aralığı">
        ${SCAN_OPTIONS.map(([v, l]) => `<option value="${v}"${interval === v ? ' selected' : ''}>${l}</option>`).join('')}
      </select>
      <span class="upd-auto-hint">Yalnız denetler; güncellemeleri sen başlatırsın.</span>
    </div>
    ${scan.last_error ? `<div class="upd-note upd-note-warn">${icon('info', 13)} Son otomatik tarama hataları: ${esc(scan.last_error)}</div>` : ''}
    ${state.updateCenterError ? `<div class="upd-note upd-note-warn">${icon('info', 13)} ${esc(state.updateCenterError)}</div>` : ''}
  </section>`;
}

export function renderUpdateCenterWindow() {
  if (!state.isAdmin) return '';
  if (!state.updateCenter && state.updateCenterLoading) {
    return `<div class="upd-wrap"><div class="upd-empty upd-loading"><div class="boot-spinner"></div><div><strong>Güncellemeler denetleniyor…</strong><span>Sistem paketleri, imajlar ve mağaza katalogu okunuyor.</span></div></div></div>`;
  }
  const c = state.updateCenter;
  if (!c) {
    return `<div class="upd-wrap">
      <div class="upd-empty upd-loading">${icon('refresh', 20)} <div><strong>Henüz taranmadı</strong><span>Şimdi tara ile tüm kaynakları denetle.</span></div><button type="button" class="btn btn-primary" id="btn-upd-scan">${icon('refresh', 15)} Şimdi tara</button></div>
      ${state.updateCenterError ? `<div class="upd-note upd-note-warn">${icon('info', 13)} ${esc(state.updateCenterError)}</div>` : ''}
    </div>`;
  }
  const total = c.total || 0;
  const section = SECTIONS.some(([id]) => id === state.updateCenterSection) ? state.updateCenterSection : 'alcove';
  return `<div class="upd-wrap">
    ${renderUpdateHero(c, total)}
    <div class="upd-layout" data-section="${esc(section)}">
      ${sectionRail(c)}
      <div class="upd-content">
        ${SECTIONS.map(([id, label, ic]) => `<section class="upd-section" data-upd-section="${id}">
          <div class="upd-section-head"><h3>${icon(ic, 17)} ${esc(label)}</h3>${sectionPill(c, id)}</div>
          ${renderSectionBody(c, id)}
        </section>`).join('')}
      </div>
    </div>
  </div>`;
}

async function fixAlcovePermissions() {
  const version = state.updateCenter?.alcove?.latest;
  if (!version || state.updateCenterAction) return;
  state.updateCenterAction = 'alcove-fix';
  render();
  let res = null;
  try {
    res = await api('/api/system/alcove-update/permissions', { method: 'POST', body: { version } });
    if (res?.panel_update) toast('İzinler düzeltildi; Alcove’u Güncelle düğmesi hazır');
    else toast(`İzinler düzeltildi ama başka bir engel kaldı: ${res?.panel_update_detail || res?.panel_update_block || 'bilinmiyor'}`, 'err');
  } catch (err) {
    toast(err.message || 'İzinler düzeltilemedi', 'err');
  } finally {
    state.updateCenterAction = '';
  }
  await loadUpdateCenter(true);
}

function openAlcoveUpdateModal(version) {
  if (!version || state.updateCenterAction) return;
  showModal('Alcove’u Güncelle',
    `<p>v${esc(version)} kurulacak. Alcove kısa süre kapanır; açık terminal ve uzak masaüstü oturumları kesilebilir.</p>
     <div class="field"><label for="upd-alcove-pw">Alcove yönetici parolası</label><input class="input" id="upd-alcove-pw" type="password" autocomplete="current-password"></div>`,
    '<button type="button" class="btn" id="upd-alcove-cancel">İptal</button><button type="button" class="btn btn-primary" id="upd-alcove-go">Güncelle</button>');
  document.getElementById('upd-alcove-cancel')?.addEventListener('click', closeModal);
  document.getElementById('upd-alcove-go')?.addEventListener('click', async (e) => {
    const input = document.getElementById('upd-alcove-pw');
    if (!input?.value) { input?.focus(); return; }
    const btn = e.currentTarget;
    btn.disabled = true;
    state.updateCenterAction = 'alcove';
    try {
      await api('/api/system/alcove-update', { method: 'POST', body: { version, password: input.value } });
    } catch (err) {
      state.updateCenterAction = '';
      btn.disabled = false;
      toast(err.message || 'Güncelleme başlatılamadı', 'err');
      return;
    } finally {
      input.value = '';
    }
    closeModal();
    toast('Güncelleme başladı. Alcove’un yeniden açılması bekleniyor…');
    render();
    const deadline = Date.now() + 150_000;
    let healthy = 0;
    while (Date.now() < deadline) {
      await new Promise(resolve => setTimeout(resolve, 1500));
      try {
        const res = await fetch('/healthz', { cache: 'no-store', signal: AbortSignal.timeout(2500) });
        const h = res.ok ? await res.json() : {};
        healthy = h.ok && h.version === version ? healthy + 1 : 0;
        if (healthy >= 2) { window.location.reload(); return; }
      } catch { healthy = 0; }
    }
    state.updateCenterAction = '';
    toast('Yeni sürüm doğrulanamadı. Alcove’u yeniden açıp sürümü kontrol et.', 'err');
    render();
  });
}

function openSystemPasswordModal(kind) {
  const reboot = kind === 'reboot';
  showModal(
    `${icon(reboot ? 'refresh' : 'download', 17)} ${reboot ? 'Sunucuyu Yeniden Başlat' : 'Sunucu Paketlerini Güncelle'}`,
    `<div class="field"><label for="upd-sudo-pw">Sunucu yönetici parolası (sudo)</label><input class="input" id="upd-sudo-pw" type="password" autocomplete="current-password" /><div class="cell-sub" style="font-size:11px;margin-top:4px">Parola yalnız bu işlem için kullanılır, kaydedilmez.</div></div>
     <div class="cell-sub">${reboot ? 'Sunucu hemen yeniden başlatılacak; tüm servisler kısa süre kesintiye uğrayabilir.' : 'Paket listeleri yenilenir ve bekleyen sistem güncellemeleri kurulur. İşlem birkaç dakika sürebilir.'}</div>`,
    `<button class="btn" id="upd-sudo-cancel">İptal</button><button class="btn btn-primary" id="upd-sudo-go">${reboot ? 'Yeniden Başlat' : 'Güncelle'}</button>`
  );
  document.getElementById('upd-sudo-cancel')?.addEventListener('click', closeModal);
  document.getElementById('upd-sudo-go')?.addEventListener('click', async (e) => {
    const pw = document.getElementById('upd-sudo-pw')?.value || '';
    if (!pw.trim()) { toast('Yönetici parolası gerekli', 'err'); return; }
    const btn = e.currentTarget;
    btn.disabled = true;
    const label = btn.textContent;
    btn.textContent = reboot ? 'Başlatılıyor…' : 'Güncelleniyor…';
    try {
      await api(reboot ? '/api/system/reboot' : '/api/system/upgrade', { method: 'POST', body: { password: pw } });
      closeModal();
      toast(reboot ? 'Sunucu yeniden başlatılıyor…' : 'Sunucu paket güncellemeleri tamamlandı');
      if (!reboot) await loadUpdateCenter(true);
    } catch (err) {
      toast(err.message, 'err');
      btn.disabled = false;
      btn.textContent = label;
    }
  });
}

async function updateStack(name) {
  if (!name || state.updateCenterAction) return;
  state.updateCenterAction = name;
  render();
  state.activeJobRequests++;
  startFastJobPoll();
  try {
    const res = await api(`/api/stacks/${encodeURIComponent(name)}/update`, { method: 'POST' });
    const verify = res?.verification?.status;
    const vtext = verify === 'ready' ? ' · doğrulandı' : (verify ? ` · ${verify}` : '');
    toast(`${name}: güncelleme tamamlandı${vtext}`);
    await loadCoreData();
    await loadUpdateCenter(false);
  } catch (err) {
    toast(`${name}: ${err.message || 'güncelleme başarısız'}`, 'err');
  } finally {
    state.updateCenterAction = '';
    state.activeJobRequests = Math.max(0, state.activeJobRequests - 1);
    render();
  }
}

export function bindUpdateCenterEvents() {
  if (!isWinVisible('updatecenter')) return;
  if (!state.updateCenter && !state.updateCenterLoading) {
    loadUpdateCenter();
    return;
  }
  const wrap = document.querySelector('.upd-wrap');
  if (!wrap) return;
  wrap.addEventListener('click', (e) => {
    const tab = e.target.closest('[data-upd-tab]');
    if (tab) {
      state.updateCenterSection = tab.dataset.updTab || 'alcove';
      render();
      if (window.matchMedia('(max-width: 899px)').matches) {
        requestAnimationFrame(() => {
          document.querySelector(`[data-upd-section="${state.updateCenterSection}"]`)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
        });
      }
      return;
    }
    if (e.target.closest('#btn-upd-scan')) {
      if (!state.updateCenterLoading) loadUpdateCenter(true);
      return;
    }
    if (e.target.closest('[data-upd-alcove]')) {
      openAlcoveUpdateModal(state.updateCenter?.alcove?.latest);
      return;
    }
    if (e.target.closest('[data-upd-alcove-fix]')) {
      fixAlcovePermissions();
      return;
    }
    const sysBtn = e.target.closest('[data-upd-system]');
    if (sysBtn) {
      openSystemPasswordModal(sysBtn.dataset.updSystem === 'reboot' ? 'reboot' : 'upgrade');
      return;
    }
    const stackBtn = e.target.closest('[data-upd-stack]');
    if (stackBtn) {
      e.preventDefault();
      updateStack(stackBtn.dataset.updStack);
    }
  });
  wrap.addEventListener('change', (e) => {
    const sel = e.target.closest('#upd-auto-interval');
    if (sel) saveScanInterval(Number(sel.value));
  });
}
