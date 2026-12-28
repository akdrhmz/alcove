import { api, closeModal, confirmDialog, copyText, loadCoreData, loadImageUpdates, pollJobsNow, render, showModal, startFastJobPoll, toast } from "./app.js?v=pkg236";
import { openCtxMenu, openWin, toggleDesktopEdit } from "./desktop.js?v=pkg236";
import { disconnectTerminalWS, disposeXterm } from "./remote.js?v=pkg236";
import { appURL, esc, fmtBytes, fmtDate, fmtUptime, isSecretKey, meterCls, safeHttpURL, state, svgSparkline, t, uiLocale } from "./state.js?v=pkg236";
import { studioStacks } from "./stack-view.js?v=pkg236";
import { icon } from "/icons.js?v=pkg236";

async function loadResources() {
  const [im, vo, ne] = await Promise.allSettled([api('/api/images'), api('/api/volumes'), api('/api/networks')]);
  if (im.status === 'fulfilled') state.images = im.value.items || [];
  if (vo.status === 'fulfilled') state.volumes = vo.value.items || [];
  if (ne.status === 'fulfilled') state.networks = ne.value.items || [];
}

// ---- Window 3: Docker Studio (Containers + Stacks + Resources) ----
function uniquePublicPorts(c) {
  const seen = new Set();
  return (c.ports || []).filter((p) => p.public_port > 0 && !seen.has(p.public_port) && seen.add(p.public_port));
}

function imageUpdateSet() {
  const set = new Set();
  const u = state.imageUpdates;
  if (u && Array.isArray(u.items)) {
    for (const it of u.items) if (it && it.update_available) set.add(it.image);
  }
  return set;
}

const DOCKER_DURATION_UNITS = {
  second: 'sn', seconds: 'sn', minute: 'dk', minutes: 'dk', hour: 'sa', hours: 'sa',
  day: 'gün', days: 'gün', week: 'hafta', weeks: 'hafta', month: 'ay', months: 'ay', year: 'yıl', years: 'yıl',
};
function localizeDockerStatus(c) {
  let s = String(c?.status || '').trim();
  if (!s) {
    if (c?.state === 'running') return 'Çalışıyor';
    if (c?.state === 'exited') return 'Durmuş';
    return c?.state || '—';
  }
  const hm = s.match(/\((healthy|unhealthy|health:\s*starting)\)/i);
  const health = String(c?.health || (hm ? hm[1] : '') || '').trim().toLowerCase();
  const wasUp = /^Up\b/i.test(s);
  s = s.replace(/^Up\b\s*/i, '');
  s = s.replace(/^Exited\b/i, 'Çıktı');
  s = s.replace(/^Restarting\b/i, 'Yeniden başlıyor');
  s = s.replace(/^Created\b/i, 'Oluşturuldu');
  s = s.replace(/^Paused\b/i, 'Duraklatıldı');
  s = s.replace(/^Dead\b/i, 'Ölü');
  s = s.replace(/\s*\((?:healthy|unhealthy|health:\s*starting)\)\s*/gi, ' ').trim();
  s = s.replace(/\bLess than a second\b/gi, '<1 sn');
  s = s.replace(/\bAbout a minute\b/gi, '~1 dk');
  s = s.replace(/\bAbout an hour\b/gi, '~1 sa');
  s = s.replace(/\b(\d+(?:[.,]\d+)?)\s*(seconds?|minutes?|hours?|days?|weeks?|months?|years?)\b/gi, (m, n, u) => `${n} ${DOCKER_DURATION_UNITS[u.toLowerCase()] || u}`);
  s = s.replace(/\s+ago\b/gi, ' önce');
  if (health === 'healthy') s += ' · sağlıklı';
  else if (health === 'unhealthy') s += ' · sağlıksız';
  else if (health === 'starting') s += ' · kontrol ediliyor';
  if (wasUp) {
    const parts = s.split(' · ');
    if (parts[0]) parts[0] = `${parts[0]} açık`;
    s = parts.join(' · ');
  }
  return s.trim() || (c?.state === 'running' ? 'Çalışıyor' : '—');
}

function containerAppURL(c) {
  if (!c || c.state !== 'running') return '';
  const ov = (state.prefs.app_overrides || {})[`docker:${c.name}`] || {};
  return safeHttpURL(ov.url) || safeHttpURL(c.proxy_url) || (c.web_port > 0 ? appURL(c.web_port, c) : '');
}

function dockerQuickMatches(q) {
  const low = q.trim().toLowerCase();
  if (!low) return [];
  return state.containers
    .map((c) => ({ c, url: containerAppURL(c), label: ((state.prefs.app_overrides || {})[`docker:${c.name}`] || {}).name || c.name }))
    .filter((x) => x.url && `${x.c.name} ${x.label} ${x.c.image || ''} ${x.c.compose_project || ''}`.toLowerCase().includes(low))
    .slice(0, 6);
}

function dockerQuickOpenHTML(q) {
  const hits = dockerQuickMatches(q);
  if (!hits.length) return '';
  return `<div class="docker-quick-results" role="listbox" aria-label="Uygulama ara ve aç">
    ${hits.map((x, i) => `<button type="button" class="docker-quick-item${i === 0 ? ' active' : ''}" role="option" data-quick-open="${esc(x.url)}" data-quick-name="${esc(x.label)}">
      <span class="docker-quick-main">${icon('external', 14)}<span>${esc(x.label)}</span></span>
      <span class="badge">Aç</span>
    </button>`).join('')}
  </div>`;
}

function dockerImageUpdateChip(compact = false) {
  const u = state.imageUpdates;
  const cls = `docker-img-chip${compact ? ' compact' : ''}`;
  if (state.imageUpdatesChecking) {
    const label = 'İmaj güncellemeleri taranıyor';
    return `<button type="button" class="${cls} scanning" data-img-check title="${label}" aria-label="${label}" disabled>${icon('refresh', 13)} <span class="chip-text">Taranıyor…</span></button>`;
  }
  if (!u) return '';
  const meta = `${Number(u.checked) || 0} imaj tarandı${Number(u.errors) > 0 ? ` · ${Number(u.errors)} okunamadı` : ''}`;
  if (u.error) {
    const label = `${u.error} — yeniden dene`;
    return `<button type="button" class="${cls} warn" data-img-check title="${esc(label)}" aria-label="${esc(label)}">${icon('info', 13)} <span class="chip-text">Tarama hatası</span></button>`;
  }
  const catCount = (state.stacks || []).filter((s) => s.update_available).length;
  const totalUpdates = (Number(u.updates) || 0) + catCount;
  if (totalUpdates > 0) {
    const extra = catCount ? ` · ${catCount} uygulama sürümü` : '';
    const label = `${meta}${extra} · ${totalUpdates} güncelleme — yeniden tara`;
    return `<button type="button" class="${cls} warn" data-img-check title="${esc(label)}" aria-label="${esc(label)}">${icon('arrowUp', 13)} <span class="chip-count"><strong>${totalUpdates}</strong></span><span class="chip-text"> güncelleme</span></button>`;
  }
  const label = `${meta} — yeniden tara`;
  return `<button type="button" class="${cls} ok" data-img-check title="${esc(label)}" aria-label="${esc(label)}">${icon('check', 13)} <span class="chip-count"><strong>${Number(u.checked) || 0}</strong></span><span class="chip-text"> imaj güncel</span>${icon('refresh', 12)}</button>`;
}

function renderDockerWindow() {
  const stacks = studioStacks(state.stacks);
  const tabs = [
    ['containers', 'Konteynerler', 'Konteyner', state.containers.length],
    ['stacks', 'Yığınlar', 'Yığın', stacks.length],
    ['images', 'İmajlar', 'İmaj', state.images.length],
    ['volumes', 'Birimler', 'Birim', state.volumes.length],
    ['networks', 'Ağlar', 'Ağ', state.networks.length],
  ];
  const updSet = imageUpdateSet();
  let content = '';
  if (state.dockerTab === 'containers') {
    const q = state.containerSearch.trim().toLowerCase();
    const list = state.containers.filter((c) => {
      if (state.containerFilter === 'running' && c.state !== 'running') return false;
      if (state.containerFilter === 'stopped' && c.state === 'running') return false;
      if (q && !`${c.name} ${c.image} ${c.compose_project}`.toLowerCase().includes(q)) return false;
      return true;
    });
    content = `
      <div class="docker-toolbar docker-containers-toolbar">
        <div class="search-box docker-quick-box">${icon('search', 15)}<input class="input" id="c-search" autocomplete="off" placeholder="Ara ve aç: konteyner, imaj, yığın" value="${esc(state.containerSearch)}" />${dockerQuickOpenHTML(state.containerSearch)}</div>
        ${dockerImageUpdateChip(true)}
        <div class="docker-tools-row">
          <div class="pills">
            ${[['all', 'Tümü'], ['running', 'Çalışıyor'], ['stopped', 'Durmuş']].map(([id, lbl]) => `<button class="pill ${state.containerFilter === id ? 'active' : ''}" data-cfilter="${id}">${lbl}</button>`).join('')}
          </div>
          <div class="docker-actions-row">
            <button class="btn btn-sm" id="btn-c-stats" title="CPU / RAM Ölç" aria-label="CPU / RAM Ölç" ${state.statsLoading ? 'disabled' : ''}>${icon('activity', 14)}<span class="btn-label">${state.statsLoading ? 'Ölçülüyor...' : 'CPU / RAM Ölç'}</span></button>
            <button class="btn btn-primary btn-sm" id="btn-quick-run" title="Hızlı Konteyner" aria-label="Hızlı Konteyner">${icon('plus', 14)}<span class="btn-label">Hızlı Konteyner</span></button>
            <button class="btn btn-sm btn-icon" id="btn-refresh" title="Yenile" aria-label="Yenile">${icon('refresh', 14)}</button>
          </div>
        </div>
      </div>
      <div class="docker-cards">
        ${list.length === 0 ? `<div class="panel panel-pad empty-state">${esc(state.containersErr || 'Konteyner yok')}</div>` : list.map((c) => {
          const running = c.state === 'running';
          const ports = uniquePublicPorts(c).slice(0, 4);
          const cs = state.containerStats[c.id];
          const statusText = localizeDockerStatus(c);
          const dotCls = running ? (c.health === 'unhealthy' ? 'err' : (c.health === 'starting' ? 'warn' : 'ok')) : 'off';
          const badgeCls = running ? (c.health === 'unhealthy' ? 'err' : (c.health === 'starting' ? 'warn' : 'ok')) : '';
          return `
            <article class="docker-card ${running ? 'is-running' : 'is-stopped'}" data-ctx-drow="${esc(c.id)}">
              <div class="docker-card-top">
                <span class="docker-avatar">${icon('box', 18)}<span class="dot ${dotCls}"></span></span>
                <div class="docker-name-wrap">
                  <div class="docker-name" title="${esc(c.name)}">${esc(c.name)}</div>
                  <div class="docker-image mono" title="${esc(c.image)}">${esc(c.image)}</div>
                </div>
                <span class="badge docker-status ${badgeCls}" title="${esc(c.status || statusText)}"><span class="dot ${dotCls}"></span>${esc(statusText)}</span>
              </div>
              <div class="docker-card-info">
                ${ports.map((p) => `<a class="docker-chip docker-portlink mono" href="${esc(c.proxy_url || appURL(p.public_port, c))}" target="_blank" rel="noopener noreferrer">:${p.public_port}</a>`).join('')}
                ${c.proxy_url ? `<a class="docker-chip docker-portlink console-link" href="${esc(c.proxy_url)}" target="_blank" rel="noopener noreferrer" title="${esc(c.proxy_url)}">${esc(c.proxy_url.replace(/^https?:\/\//, ''))}</a>` : ''}
                ${c.compose_project ? `<span class="docker-chip" title="${esc(c.compose_project)}"><span class="docker-k">Yığın</span>${esc(c.compose_project)}</span>` : ''}
                ${cs ? `<span class="docker-chip"><span class="docker-k">Kaynak</span>${cs.cpu_pct.toFixed(1)}% · ${esc(fmtBytes(cs.mem_used))}</span>` : ''}
                ${updSet.has(c.image) ? `<span class="docker-chip docker-chip-update">${icon('arrowUp', 11)} Güncelleme var</span>` : ''}
                ${!ports.length && !c.proxy_url && !c.compose_project && !cs && !updSet.has(c.image) ? '<span class="docker-chip muted">Yayınlanan port yok</span>' : ''}
              </div>
              <div class="docker-card-actions row-actions">
                ${running
                  ? `<button class="btn btn-ghost btn-icon" title="Konteyner Terminali" data-cterm="${esc(c.name)}">${icon('terminal', 15)}</button><button class="btn btn-ghost btn-icon" title="Durdur" data-cact="stop" data-cid="${esc(c.id)}">${icon('stop', 15)}</button><button class="btn btn-ghost btn-icon" title="Yeniden Başlat" data-cact="restart" data-cid="${esc(c.id)}">${icon('refresh', 15)}</button>`
                  : `<button class="btn btn-ghost btn-icon" title="Başlat" data-cact="start" data-cid="${esc(c.id)}">${icon('play', 15)}</button>`
                }
                <button class="btn btn-ghost btn-icon" title="Loglar" data-clogs="${esc(c.id)}" data-cname="${esc(c.name)}">${icon('file', 15)}</button>
                <button class="btn btn-ghost btn-icon" title="İncele" data-cinspect="${esc(c.id)}" data-cname="${esc(c.name)}">${icon('info', 15)}</button>
                <button class="btn btn-ghost btn-icon" style="color:var(--err)" title="Sil" data-cact="remove" data-cid="${esc(c.id)}">${icon('trash', 15)}</button>
              </div>
            </article>
          `;
        }).join('')}
      </div>
    `;
  } else if (state.dockerTab === 'stacks') {
    content = `
      <div class="docker-toolbar">
        <span class="cell-sub mono docker-dir">${esc(state.stacksDir)}</span>
        <button class="btn btn-primary btn-sm" id="btn-new-stack">${icon('plus', 15)} Yeni Yığın</button>
      </div>
      <div class="docker-cards docker-stacks-grid">
        ${stacks.length === 0 ? '<div class="panel panel-pad empty-state">Henüz Compose yığını yok</div>' : [...stacks].sort((a, b) => {
          const ua = a.update_available || state.containers.some((c) => c.compose_project === a.name && updSet.has(c.image));
          const ub = b.update_available || state.containers.some((c) => c.compose_project === b.name && updSet.has(c.image));
          return Number(ub) - Number(ua) || String(a.name).localeCompare(String(b.name), 'tr');
        }).map((st) => {
          const stackUpd = st.update_available || state.containers.some((c) => c.compose_project === st.name && updSet.has(c.image));
          const stackPath = st.compose_path || st.external_compose_path || '';
          return `
          <article class="docker-card docker-stack-card${stackUpd ? ' has-update' : ''}">
            <div class="docker-card-top">
              <span class="docker-avatar">${icon('box', 18)}<span class="dot ${st.running > 0 ? 'ok' : 'off'}"></span></span>
              <div class="docker-name-wrap">
                <div class="docker-name" title="${esc(st.name)}">${esc(st.name)}</div>
                <div class="docker-image mono" title="${esc(stackPath)}">${esc(stackPath)}</div>
              </div>
              <span class="badge docker-status ${st.running > 0 ? 'ok' : ''}">${st.running}/${st.total} aktif</span>
            </div>
            <div class="docker-card-info">
              <span class="docker-chip"><span class="docker-k">Kaynak</span>${esc(st.has_draft ? (st.compose_path ? 'YAML + taslak' : 'Taslak') : st.managed ? 'Alcove YAML' : 'Harici')}</span>
              ${st.update_available ? `<span class="docker-chip docker-chip-update">${icon('arrowUp', 11)} ${esc(st.current_version || '?')} → ${esc(st.catalog_version || '?')}</span>` : (stackUpd ? `<span class="docker-chip docker-chip-update">${icon('arrowUp', 11)} Güncelleme var</span>` : '')}
            </div>
            <div class="docker-card-actions row-actions">
              ${st.managed ? `
                <button class="btn btn-sm" data-sedit="${esc(st.name)}">${icon('edit', 14)} Düzenle</button>
                ${st.compose_path ? `
                  <button class="btn btn-sm" data-sact="up" data-sname="${esc(st.name)}">${icon('play', 14)} Başlat</button>
                  <button class="btn btn-sm${stackUpd ? ' btn-update-soft' : ''}" data-sact="update" data-sname="${esc(st.name)}">${icon('refresh', 14)} Güncelle</button>
                  <button class="btn btn-sm" data-sact="down" data-sname="${esc(st.name)}">${icon('stop', 14)} Durdur</button>
                ` : ''}
                <button class="btn btn-ghost btn-icon" style="color:var(--err)" title="Yığını Kaldır" aria-label="Yığını Kaldır" data-sdel="${esc(st.name)}">${icon('trash', 15)}</button>
              ` : (st.external_compose_path ? `
                <button class="btn btn-sm" data-sedit="${esc(st.name)}">${icon('edit', 14)} Düzenle</button>
                <button class="btn btn-sm" data-sact="up" data-sname="${esc(st.name)}">${icon('play', 14)} Başlat</button>
                <button class="btn btn-sm${stackUpd ? ' btn-update-soft' : ''}" data-sact="update" data-sname="${esc(st.name)}">${icon('refresh', 14)} Güncelle</button>
                <button class="btn btn-sm" data-sact="down" data-sname="${esc(st.name)}">${icon('stop', 14)} Durdur</button>
              ` : '')}
            </div>
          </article>
        `; }).join('')}
      </div>
    `;
  } else if (state.dockerTab === 'images') {
    const q = (state.resourceSearch || '').trim().toLocaleLowerCase('tr-TR');
    const all = [...state.images].sort((a, b) => String((a.tags || [])[0] || '~').localeCompare(String((b.tags || [])[0] || '~'), 'tr'));
    const list = all.filter((im) => !q || `${(im.tags || []).join(' ')} ${im.short_id || ''} ${im.id || ''}`.toLocaleLowerCase('tr-TR').includes(q));
    const totalSize = list.reduce((sum, im) => sum + (Number(im.size) || 0), 0);
    const isDanglingImage = (im) => {
      const tags = Array.isArray(im.tags) ? im.tags.filter(Boolean) : [];
      return tags.length === 0 || tags.every((t) => /^<none>(:<none>)?$/i.test(String(t).trim()));
    };
    const danglingCount = list.filter(isDanglingImage).length;
    content = `
      <div class="docker-toolbar resource-toolbar">
        <div class="search-box">${icon('search', 15)}<input class="input" id="res-search" data-res-search autocomplete="off" placeholder="İmaj ara: etiket, kimlik" value="${esc(state.resourceSearch || '')}" /></div>
        <span class="resource-summary">${list.length}${list.length !== state.images.length ? ` / ${state.images.length}` : ''} imaj · ${esc(fmtBytes(totalSize))}${danglingCount ? ` · ${danglingCount} etiketsiz` : ''}</span>
        <div class="resource-toolbar-actions"><button class="btn btn-sm" id="btn-prune">${icon('trash', 14)}<span class="btn-label">Kullanılmayanları Temizle</span></button></div>
      </div>
      <div class="resource-cards">
        ${list.length ? list.map((im) => {
          const tags = Array.isArray(im.tags) ? im.tags : [];
          const dangling = isDanglingImage(im);
          const tag = dangling ? 'Etiketsiz imaj' : tags[0];
          const created = im.created ? fmtDate(im.created) : '';
          return `<article class="resource-card">
            <span class="resource-avatar">${icon('layers', 18)}</span>
            <div class="resource-main">
              <div class="resource-title mono" title="${esc(dangling ? 'Docker etiketi yok (<none>:<none>) — eski sürümden kalmış olabilir' : tags.join(', '))}">${esc(tag)}</div>
              <div class="resource-sub mono">${esc(im.short_id || im.id || '')}</div>
              <div class="resource-meta"><span class="badge">${esc(fmtBytes(im.size))}</span>${dangling ? '<span class="badge warn" title="Etiketi kaldırılmış eski imaj; çalışan konteyner kullanmıyorsa Kullanılmayanları Temizle ile silinir">artık imaj</span>' : ''}${created ? `<span class="resource-date">${esc(created)}</span>` : ''}</div>
            </div>
            <button class="btn btn-ghost btn-icon resource-del" title="İmajı Sil" aria-label="İmajı Sil" data-del-img="${esc(im.id)}">${icon('trash', 15)}</button>
          </article>`;
        }).join('') : `<div class="panel panel-pad empty-state">${q ? 'Aramanla eşleşen imaj yok' : 'İmaj yok'}</div>`}
      </div>
    `;
  } else if (state.dockerTab === 'volumes') {
    const q = (state.resourceSearch || '').trim().toLocaleLowerCase('tr-TR');
    const isAnonVolume = (name) => /^[0-9a-f]{32,64}$/i.test(String(name || ''));
    const all = [...state.volumes].sort((a, b) => {
      const an = isAnonVolume(a.name), bn = isAnonVolume(b.name);
      if (an !== bn) return an ? 1 : -1;
      return String(a.name || '').localeCompare(String(b.name || ''), 'tr');
    });
    const list = all.filter((v) => !q || `${v.name || ''} ${v.driver || ''} ${v.mountpoint || ''}`.toLocaleLowerCase('tr-TR').includes(q));
    const anonCount = list.filter((v) => isAnonVolume(v.name)).length;
    content = `
      <div class="docker-toolbar resource-toolbar">
        <div class="search-box">${icon('search', 15)}<input class="input" id="res-search" data-res-search autocomplete="off" placeholder="Birim ara: ad, sürücü, yol" value="${esc(state.resourceSearch || '')}" /></div>
        <span class="resource-summary">${list.length}${list.length !== state.volumes.length ? ` / ${state.volumes.length}` : ''} birim${anonCount ? ` · ${anonCount} anonim` : ''}</span>
        <div class="resource-toolbar-actions"><button class="btn btn-sm" id="btn-prune-vol">${icon('trash', 14)}<span class="btn-label">Kullanılmayanları Temizle</span></button></div>
      </div>
      ${anonCount ? '<div class="resource-hint">Anonim birimler Docker’ın otomatik oluşturduğu, adı rastgele hash olan birimlerdir; bir imajın VOLUME satırı veya isimsiz volume tanımından oluşur. Kullanılmıyorsa “Kullanılmayanları Temizle” ile kaldırılabilir.</div>' : ''}
      <div class="resource-cards">
        ${list.length ? list.map((v) => {
          let created = '';
          if (v.created_at) { const d = new Date(v.created_at); if (!Number.isNaN(d.getTime())) created = d.toLocaleDateString(uiLocale()); }
          const driver = v.driver || '—';
          const anon = isAnonVolume(v.name);
          const shortHash = String(v.name || '').slice(0, 12);
          const displayName = anon ? 'Anonim birim' : v.name;
          const anonTitle = anon ? `${v.name} — Docker’ın otomatik oluşturduğu isimsiz birim (rastgele hash adı)` : v.name;
          const mountDisplay = (anon && v.mountpoint) ? String(v.mountpoint).replace(v.name, `${shortHash}…`) : (v.mountpoint || '—');
          return `<article class="resource-card">
            <span class="resource-avatar">${icon('database', 18)}</span>
            <div class="resource-main">
              <div class="resource-title mono" title="${esc(anonTitle)}">${esc(displayName)}</div>
              <div class="resource-meta"><span class="badge">${esc(driver)}</span>${anon ? `<span class="resource-sub mono">${esc(shortHash)}…</span>` : ''}${created ? `<span class="resource-date">${esc(created)}</span>` : ''}</div>
              <div class="resource-path mono" title="${esc(v.mountpoint || '')}">${esc(mountDisplay)}</div>
            </div>
            <button class="btn btn-ghost btn-icon resource-del" title="Veri birimini sil" aria-label="Veri birimini sil" data-del-vol="${esc(v.name)}">${icon('trash', 15)}</button>
          </article>`;
        }).join('') : `<div class="panel panel-pad empty-state">${q ? 'Aramanla eşleşen birim yok' : 'Birim yok'}</div>`}
      </div>
    `;
  } else {
    const q = (state.resourceSearch || '').trim().toLocaleLowerCase('tr-TR');
    const all = [...state.networks].sort((a, b) => String(a.name || '').localeCompare(String(b.name || ''), 'tr'));
    const list = all.filter((n) => !q || `${n.name || ''} ${n.driver || ''} ${n.scope || ''} ${n.short_id || ''}`.toLocaleLowerCase('tr-TR').includes(q));
    content = `
      <div class="docker-toolbar resource-toolbar">
        <div class="search-box">${icon('search', 15)}<input class="input" id="res-search" data-res-search autocomplete="off" placeholder="Ağ ara: ad, sürücü, kapsam" value="${esc(state.resourceSearch || '')}" /></div>
        <span class="resource-summary">${list.length}${list.length !== state.networks.length ? ` / ${state.networks.length}` : ''} ağ</span>
      </div>
      <div class="resource-cards">
        ${list.length ? list.map((n) => {
          return `<article class="resource-card">
            <span class="resource-avatar">${icon('globe', 18)}</span>
            <div class="resource-main">
              <div class="resource-title mono" title="${esc(n.name)}">${esc(n.name)}</div>
              <div class="resource-meta"><span class="badge">${esc(n.driver || '—')}</span><span class="badge">${esc(n.scope || '—')}</span>${n.internal ? '<span class="badge warn">iç ağ</span>' : ''}</div>
              <div class="resource-sub mono">${esc(n.short_id || n.id || '')}</div>
            </div>
          </article>`;
        }).join('') : `<div class="panel panel-pad empty-state">${q ? 'Aramanla eşleşen ağ yok' : 'Ağ yok'}</div>`}
      </div>
    `;
  }

  return `
    <div class="docker-studio">
      <div class="docker-head">
        <div class="docker-tabbar" role="tablist" aria-label="Docker Studio sekmeleri">
          ${tabs.map(([id, lbl, short, count]) => `<button class="docker-tab ${state.dockerTab === id ? 'active' : ''}" data-dtab="${id}" role="tab" aria-selected="${state.dockerTab === id}" aria-label="${esc(lbl)} (${count})"><span class="docker-tab-label"><span class="tab-long">${esc(lbl)}</span><span class="tab-short">${esc(short)}</span></span><span class="docker-tab-count">${count}</span></button>`).join('')}
        </div>
        ${dockerImageUpdateChip()}
      </div>
      ${content}
    </div>
  `;
}

// ---- Window 4: System & Disks ----
function sysDisksHTML(h) {
  const disks = Array.isArray(h.disks) ? h.disks : [];
  if (!disks.length) return '<div class="cell-sub">Disk bilgisi alınamadı</div>';
  return disks.map((d) => {
    const pct = Math.max(0, Math.min(100, Number(d.used_pct) || 0));
    const free = Math.max(0, (Number(d.total) || 0) - (Number(d.used) || 0));
    return `<article class="sys-disk-card">
      <div class="sys-disk-head">
        <div class="sys-disk-id">
          <span class="sys-disk-mount">${esc(d.mount)}</span>
          <span class="sys-disk-dev mono">${esc(d.device)} · ${esc(d.fs_type)}</span>
        </div>
        <span class="sys-disk-pct ${meterCls(pct)}">${pct.toFixed(0)}%</span>
      </div>
      <div class="meter sys-disk-meter"><div class="meter-fill ${meterCls(pct)}" style="width:${pct}%"></div></div>
      <div class="sys-disk-meta"><span>${esc(fmtBytes(d.used))} / ${esc(fmtBytes(d.total))}</span><span>${esc(fmtBytes(free))} boş</span></div>
    </article>`;
  }).join('');
}

function sysPortsHTML() {
  return state.containers.flatMap((c) => uniquePublicPorts(c).map((p) => ({ port: p.public_port, name: c.name, running: c.state === 'running', href: c.proxy_url || appURL(p.public_port, c) })))
    .sort((a, b) => a.port - b.port)
    .map((x) => `<a class="badge ${x.running ? 'ok' : ''}" style="text-decoration:none" href="${esc(x.href)}" target="_blank" rel="noopener noreferrer"><span class="mono">:${x.port}</span> ${esc(x.name)}</a>`)
    .join('') || '<span class="cell-sub">Yayınlanan port yok</span>';
}

function patchSystemWindow() {
  const h = state.system || {};
  const eng = state.engine || {};
  const setText = (id, text) => { const el = document.getElementById(id); if (el) el.textContent = text; };
  setText('sys-cpu-val', `${(h.cpu_pct || 0).toFixed(1)}%`);
  const cpuFill = document.getElementById('sys-cpu-fill');
  if (cpuFill) { cpuFill.className = `meter-fill ${meterCls(h.cpu_pct)}`; cpuFill.style.width = `${Math.min(100, h.cpu_pct || 0)}%`; }
  const cpuSpark = document.getElementById('sys-cpu-spark');
  if (cpuSpark) cpuSpark.innerHTML = svgSparkline((h.history || []).map((p) => p.cpu_pct), 100, true);
  setText('sys-load-val', `${(h.load1 || 0).toFixed(2)} / ${(h.load5 || 0).toFixed(2)} / ${(h.load15 || 0).toFixed(2)}`);
  setText('sys-temp-val', h.temp_c ? `${h.temp_c.toFixed(1)} °C` : 'Sensör yok');
  setText('sys-temp-hero', h.temp_c ? `${h.temp_c.toFixed(1)} °C` : 'Sensör yok');
  setText('sys-mem-pct', (h.mem_pct || 0).toFixed(1));
  setText('sys-mem-used', `${fmtBytes(h.mem_used)} / ${fmtBytes(h.mem_total)}`);
  const memFill = document.getElementById('sys-mem-fill');
  if (memFill) { memFill.className = `meter-fill ${meterCls(h.mem_pct)}`; memFill.style.width = `${Math.min(100, h.mem_pct || 0)}%`; }
  const memSpark = document.getElementById('sys-mem-spark');
  if (memSpark) memSpark.innerHTML = svgSparkline((h.history || []).map((p) => p.mem_pct), 100, true);
  setText('sys-swap-val', `${fmtBytes(h.swap_used)} / ${fmtBytes(h.swap_total)}`);
  setText('sys-uptime-val', fmtUptime(h.uptime_sec));
  setText('sys-engine-val', eng.available ? `${eng.runtime} ${eng.version}` : 'Çevrimdışı');
  setText('sys-net-val', `↓ ${fmtBytes(h.network?.rx_bytes)} · ↑ ${fmtBytes(h.network?.tx_bytes)}`);
  const disks = document.getElementById('sys-disks');
  if (disks) disks.innerHTML = sysDisksHTML(h);
  const ports = document.getElementById('sys-ports');
  if (ports) ports.innerHTML = sysPortsHTML();
}

function renderSystemWindow() {
  const h = state.system || {};
  const eng = state.engine || {};
  const tempText = h.temp_c ? `${Number(h.temp_c).toFixed(1)} °C` : 'Sensör yok';
  const ips = Array.isArray(h.ips) ? h.ips : [];
  const disks = Array.isArray(h.disks) ? h.disks : [];
  const portCount = state.containers.reduce((n, c) => n + uniquePublicPorts(c).length, 0);
  return `
    <div class="sys-dashboard">
      <section class="sys-hero">
        <div class="sys-hero-main">
          <span class="sys-kicker">${icon('activity', 14)} Sunucu durumu</span>
          <h2 class="sys-host">${esc(h.hostname || 'Sunucu')}</h2>
          <div class="sys-os">${esc(h.os || '—')} <span class="sys-sep">·</span> ${esc(h.kernel || '—')} <span class="sys-sep">·</span> ${esc(h.arch || '—')}</div>
          <div class="sys-tags">
            <span class="sys-tag ok"><span class="dot ok"></span>Çevrimiçi</span>
            <span class="sys-tag">${icon('clock', 13)} <span id="sys-uptime-val">${esc(fmtUptime(h.uptime_sec))}</span></span>
            <span class="sys-tag">${icon('box', 13)} <span id="sys-engine-val">${esc(eng.available ? `${eng.runtime} ${eng.version}` : 'Çevrimdışı')}</span></span>
          </div>
        </div>
        <div class="sys-hero-side">
          <div class="sys-temp-tile">
            <span class="sys-temp-lbl">${icon('cpu', 14)} Sıcaklık</span>
            <strong class="sys-temp-val mono" id="sys-temp-hero">${esc(tempText)}</strong>
          </div>
        </div>
      </section>

      <div class="sys-metric-grid">
        <section class="panel sys-metric-card">
          <div class="sys-metric-head">
            <span class="sys-icon sky">${icon('cpu', 18)}</span>
            <div class="sys-metric-title"><span>İşlemci</span><small>${h.cpu_cores || 0} çekirdek · yük ortalaması</small></div>
            <strong class="sys-metric-value mono" id="sys-cpu-val">${(h.cpu_pct || 0).toFixed(1)}%</strong>
          </div>
          <div class="meter"><div class="meter-fill ${meterCls(h.cpu_pct)}" id="sys-cpu-fill" style="width:${Math.min(100, h.cpu_pct || 0)}%"></div></div>
          <div id="sys-cpu-spark" class="sys-spark">${svgSparkline((h.history || []).map((p) => p.cpu_pct), 100, true)}</div>
          <div class="sys-facts">
            <div><span>Yük (1 / 5 / 15 dk)</span><b class="mono" id="sys-load-val">${(h.load1 || 0).toFixed(2)} / ${(h.load5 || 0).toFixed(2)} / ${(h.load15 || 0).toFixed(2)}</b></div>
            <div><span>Sıcaklık</span><b class="mono" id="sys-temp-val">${esc(h.temp_c ? `${h.temp_c.toFixed(1)} °C` : 'Sensör yok')}</b></div>
          </div>
        </section>

        <section class="panel sys-metric-card">
          <div class="sys-metric-head">
            <span class="sys-icon violet">${icon('database', 18)}</span>
            <div class="sys-metric-title"><span>Bellek</span><small>Kullanılan / toplam</small></div>
            <strong class="sys-metric-value mono"><span id="sys-mem-pct">${(h.mem_pct || 0).toFixed(1)}</span>%</strong>
          </div>
          <div class="meter"><div class="meter-fill ${meterCls(h.mem_pct)}" id="sys-mem-fill" style="width:${Math.min(100, h.mem_pct || 0)}%"></div></div>
          <div id="sys-mem-spark" class="sys-spark">${svgSparkline((h.history || []).map((p) => p.mem_pct), 100, true)}</div>
          <div class="sys-facts">
            <div><span>Kullanılan</span><b class="mono" id="sys-mem-used">${esc(fmtBytes(h.mem_used))} / ${esc(fmtBytes(h.mem_total))}</b></div>
            <div><span>Swap</span><b class="mono" id="sys-swap-val">${esc(fmtBytes(h.swap_used))} / ${esc(fmtBytes(h.swap_total))}</b></div>
          </div>
        </section>
      </div>

      <div class="sys-info-grid">
        <section class="panel panel-pad sys-info-card">
          <div class="sys-section-head"><h3>${icon('info', 16)} Sunucu Bilgisi</h3></div>
          <div class="sys-info-list">
            <div class="sys-info-item"><span>Ana Bilgisayar</span><b class="mono">${esc(h.hostname || '—')}</b></div>
            <div class="sys-info-item"><span>İşletim Sistemi</span><b>${esc(h.os || '—')}</b></div>
            <div class="sys-info-item"><span>Çekirdek / Mimari</span><b class="mono">${esc(h.kernel || '—')} · ${esc(h.arch || '—')}</b></div>
            <div class="sys-info-item"><span>Konteyner Motoru</span><b class="mono">${esc(eng.available ? `${eng.runtime} ${eng.version}` : 'Çevrimdışı')}</b></div>
          </div>
        </section>

        <section class="panel panel-pad sys-info-card">
          <div class="sys-section-head"><h3>${icon('globe', 16)} Ağ & Adresler</h3></div>
          <div class="sys-ip-list">
            ${ips.length ? ips.map((ip) => `<button type="button" class="sys-ip" data-copy-text="${esc(ip.split(' ')[0])}" title="Kopyala">${icon('globe', 14)}<span class="mono">${esc(ip)}</span>${icon('copy', 13)}</button>`).join('') : '<span class="cell-sub">IP adresi bulunamadı</span>'}
          </div>
          <div class="sys-net-note">${icon('activity', 14)}<span>Toplam ağ</span><b class="mono" id="sys-net-val">↓ ${esc(fmtBytes(h.network?.rx_bytes))} · ↑ ${esc(fmtBytes(h.network?.tx_bytes))}</b></div>
        </section>
      </div>

      <section class="panel panel-pad sys-disks-panel">
        <div class="sys-section-head">
          <h3>${icon('harddrive', 16)} Disk & Depolama</h3>
          <span class="sys-section-meta">${disks.length} bağlama noktası</span>
        </div>
        <div class="sys-disk-grid" id="sys-disks">${sysDisksHTML(h)}</div>
      </section>

      <section class="panel panel-pad sys-ports-panel">
        <div class="sys-section-head">
          <h3>${icon('globe', 16)} Yayınlanan Portlar</h3>
          <span class="sys-section-meta">${portCount} port</span>
        </div>
        <div class="pills sys-ports" id="sys-ports">${sysPortsHTML()}</div>
      </section>
    </div>
  `;
}

async function openLogsModal(id, name) {
  let rawLogs = '', tail = 250, filter = '', follow = true, timestamps = false;
  showModal(
    `${icon('terminal', 17)} ${esc(name)} — Loglar`,
    `
      <div class="toolbar log-toolbar" style="margin-bottom:12px">
        <div class="search-box" style="max-width:240px">${icon('search', 15)}<input class="input" id="log-filter" placeholder="Loglarda filtrele..." /></div>
        <div class="log-controls">
          <select class="select" id="log-tail" style="width:auto"><option value="100">Son 100</option><option value="250" selected>Son 250</option><option value="1000">Son 1000</option></select>
          <label style="font-size:12px;color:var(--fg-2);display:flex;align-items:center;gap:4px"><input type="checkbox" id="log-ts" /> Zaman</label>
          <label style="font-size:12px;color:var(--fg-2);display:flex;align-items:center;gap:4px"><input type="checkbox" id="log-follow" checked /> Canlı</label>
          <button class="btn btn-sm" id="log-copy">${icon('copy', 14)} Kopyala</button>
          <button class="btn btn-sm" id="log-dl">${icon('download', 14)} .log</button>
        </div>
      </div>
      <pre class="log-view log-view-modal" id="log-pre">Yükleniyor...</pre>
    `,
    `<button class="btn" id="log-close">Kapat</button>`,
    true
  );
  const pre = document.getElementById('log-pre');
  const paint = () => {
    const q = filter.trim().toLowerCase();
    pre.textContent = (q ? rawLogs.split('\n').filter((l) => l.toLowerCase().includes(q)).join('\n') : rawLogs) || '(log boş)';
    pre.scrollTop = pre.scrollHeight;
  };
  const fetchLogs = async () => {
    try { const res = await api(`/api/containers/${encodeURIComponent(id)}/logs?tail=${tail}&timestamps=${timestamps ? '1' : '0'}`); rawLogs = res.logs || ''; paint(); }
    catch (err) { pre.textContent = err.message; }
  };
  await fetchLogs();
  state.logTimer = setInterval(() => { if (follow) fetchLogs(); }, 3000);
  document.getElementById('log-filter').addEventListener('input', (e) => { filter = e.target.value; paint(); });
  document.getElementById('log-tail').addEventListener('change', (e) => { tail = Number(e.target.value); fetchLogs(); });
  document.getElementById('log-ts').addEventListener('change', (e) => { timestamps = e.target.checked; fetchLogs(); });
  document.getElementById('log-follow').addEventListener('change', (e) => { follow = e.target.checked; });
  document.getElementById('log-copy').addEventListener('click', () => { copyText(pre.textContent, t('copied')); });
  document.getElementById('log-dl').addEventListener('click', () => {
    const blob = new Blob([pre.textContent], { type: 'text/plain;charset=utf-8' });
    const a = document.createElement('a'); a.href = URL.createObjectURL(blob); a.download = `${name}.log`; a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  });
  document.getElementById('log-close').addEventListener('click', closeModal);
}

async function openInspectModal(id, name) {
  showModal(`${icon('info', 17)} ${esc(name)}`, '<div class="cell-sub">Yükleniyor...</div>', `<button class="btn" id="ins-close">Kapat</button>`, true);
  document.getElementById('ins-close').addEventListener('click', closeModal);
  try {
    const [d, st] = await Promise.all([
      api(`/api/containers/${encodeURIComponent(id)}/inspect`),
      api(`/api/containers/${encodeURIComponent(id)}/stats`).catch(() => null),
    ]);
    let showSecrets = false;
    const env = d.env || [];
    const hasSecret = env.some((l) => isSecretKey(l) && l.includes('='));
    const paint = () => {
      const mb = document.querySelector('.modal-body');
      if (!mb) return;
      mb.innerHTML = `
        <div class="ins-summary">
          <div class="ins-cell ins-cell-image">
            <span class="ins-label">İmaj</span>
            <span class="ins-val mono">${esc(d.image)}</span>
          </div>
          <div class="ins-cell">
            <span class="ins-label">Durum</span>
            <span class="ins-val mono"><span class="ins-state-dot ${d.state === 'running' ? 'ok' : 'off'}"></span>${esc(d.state)} · ${esc(d.restart_policy || 'no')}</span>
          </div>
          ${st ? `<div class="ins-cell">
            <span class="ins-label">Canlı Kaynak</span>
            <span class="ins-val mono"><span class="ins-stat">CPU ${st.cpu_pct.toFixed(1)}%</span><span class="ins-stat">RAM ${esc(fmtBytes(st.mem_used))}</span><span class="ins-stat">PIDs ${st.pids}</span></span>
          </div>` : ''}
        </div>
        <div class="ins-env-head">
          <strong class="ins-env-title">Ortam Değişkenleri</strong>
          ${hasSecret ? `<button class="btn btn-sm" id="btn-secrets">${icon('eye', 14)} ${showSecrets ? 'Gizli Değerleri Gizle' : 'Gizli Değerleri Göster'}</button>` : ''}
        </div>
        <div class="ins-env-list">
          ${env.length ? env.map((l) => {
            const eq = l.indexOf('=');
            const k = eq > 0 ? l.slice(0, eq) : l;
            const v = eq > 0 ? l.slice(eq + 1) : '';
            const masked = eq > 0 && !showSecrets && isSecretKey(l);
            return `<div class="ins-env-row">
              <span class="ins-env-k mono">${esc(k)}</span>
              <span class="ins-env-v mono${masked ? ' is-masked' : ''}">${masked ? '••••••••' : esc(v)}</span>
              ${eq > 0 && !masked ? `<button class="ins-copy btn btn-ghost btn-icon" data-copy="${esc(v)}" title="Kopyala" aria-label="${esc(k)} değerini kopyala">${icon('copy', 13)}</button>` : '<span></span>'}
            </div>`;
          }).join('') : '<div class="ins-env-empty cell-sub">(yok)</div>'}
        </div>
      `;
      document.getElementById('btn-secrets')?.addEventListener('click', () => { showSecrets = !showSecrets; paint(); });
      mb.querySelectorAll('[data-copy]').forEach((btn) => btn.addEventListener('click', async () => {
        try { await navigator.clipboard.writeText(btn.dataset.copy); toast(t('copied')); }
        catch { toast('Kopyalanamadı', 'err'); }
      }));
    };
    paint();
  } catch (err) {
    const mb = document.querySelector('.modal-body');
    if (mb) mb.innerHTML = `<div style="color:var(--err)">${esc(err.message)}</div>`;
  }
}

async function openStackModal(existingName = '', prefillYAML = '') {
  let yaml = prefillYAML || `services:\n  app:\n    image: nginx:alpine\n    restart: unless-stopped\n    ports:\n      - "8089:80"\n`;
  let active = '', draft = '', external = false;
  if (existingName && !prefillYAML) {
    try {
      const res = await api(`/api/stacks/${encodeURIComponent(existingName)}`);
      active = res.compose;
      draft = res.draft;
      external = !!res.external;
      yaml = draft || active;
    }
    catch (err) { toast(err.message, 'err'); return; }
  }
  showModal(
    `${icon('layers', 17)} ${existingName ? esc(existingName) : 'Yeni Compose Yığını'}`,
    `
      <div class="field"><label>Yığın Adı</label><input class="input mono" id="st-name" value="${esc(existingName)}" ${existingName && !prefillYAML ? 'readonly' : ''} placeholder="ornek-servis" /></div>
      ${draft && active ? `<details><summary>Etkin YAML’ı göster</summary><pre>${esc(active)}</pre></details>` : ''}
      <div class="field" style="margin-bottom:0"><label for="st-yaml">${draft ? 'Uygulanmamış taslak' : 'docker-compose.yml'}</label><textarea class="textarea" id="st-yaml">${esc(yaml)}</textarea></div>
    `,
    `<button class="btn" id="st-cancel">İptal</button>${external ? '' : '<button class="btn" id="st-save">Taslağı Kaydet</button>'}<button class="btn btn-primary" id="st-deploy">${icon('play', 14)} Kaydet & Başlat</button>`,
    true
  );
  const save = async (deploy) => {
    const name = document.getElementById('st-name').value.trim();
    const compose = document.getElementById('st-yaml').value;
    if (!name) return toast('Yığın adı zorunlu', 'err');
    if (deploy) { state.activeJobRequests++; startFastJobPoll(); }
    try {
      await api(`/api/stacks/${encodeURIComponent(name)}`, { method: 'PUT', body: { compose, deploy, create_only: !existingName || !!prefillYAML } });
      closeModal();
      toast(deploy ? `${name} başlatıldı` : `${name} kaydedildi`);
      await loadCoreData();
      render();
      if (deploy) await loadImageUpdates(true);
    } catch (err) { toast(err.message, 'err'); }
    finally { if (deploy) { state.activeJobRequests = Math.max(0, state.activeJobRequests - 1); pollJobsNow(); } }
  };
  document.getElementById('st-cancel').addEventListener('click', closeModal);
  document.getElementById('st-save')?.addEventListener('click', () => save(false));
  document.getElementById('st-deploy').addEventListener('click', () => save(true));
}

async function removeStackByName(name) {
  if (!(await confirmDialog(`"${name}" yığını durdurulup YAML'ı silinsin mi? Veri birimleri korunur.`))) return;
  try {
    await api(`/api/stacks/${encodeURIComponent(name)}`, { method: 'DELETE' });
    toast('Yığın kaldırıldı');
    await loadCoreData();
    render();
  } catch (err) { toast(err.message, 'err'); }
}

function containerCtxItems(c, opts = {}) {
  if (!c) return [];
  const running = c.state === 'running';
  const port = c.web_port || (c.ports || []).find((p) => p.public_port > 0)?.public_port || 0;
  const runAct = async (act) => {
    if (act === 'remove' && !(await confirmDialog(running ? `"${c.name}" çalışıyor; durdurulup kalıcı olarak silinsin mi? Yığın YAML'ı ayrı kalır.` : `"${c.name}" konteyneri kalıcı olarak silinsin mi?`))) return;
    try { await api(`/api/containers/${encodeURIComponent(c.id)}/${act}`, { method: 'POST' }); toast(`${c.name}: ${{ start: 'Başlatıldı', stop: 'Durduruldu', restart: 'Yeniden başlatıldı', remove: 'Silindi' }[act] || act}`); await loadCoreData(); render(); }
    catch (err) { toast(err.message, 'err'); }
  };
  const managedStack = c.compose_project && (state.stacks || []).find((st) => st.name === c.compose_project && st.managed);
  return [
    opts.desktop && opts.onEdit ? { label: 'Uygulamayı Düzenle', icon: 'edit', onClick: opts.onEdit } : null,
    running && (c.proxy_url || port > 0) ? { label: `Web Arayüzünü Aç${port > 0 ? ` :${port}` : ''}`, icon: 'external', href: c.proxy_url || appURL(port, c) } : null,
    running ? { label: 'Konteyner Terminali', icon: 'terminal', onClick: () => { state.termTarget = c.name; disposeXterm(); disconnectTerminalWS(); openWin('terminal'); } } : null,
    { label: 'Canlı Loglar', icon: 'file', onClick: () => openLogsModal(c.id, c.name) },
    { label: 'İncele & Kaynaklar', icon: 'info', onClick: () => openInspectModal(c.id, c.name) },
    opts.desktop ? { label: state.desktopEdit ? 'Düzenleme Modunu Bitir' : 'Konumları Düzenle', icon: 'sliders', onClick: () => toggleDesktopEdit() } : null,
    { sep: true },
    running
      ? { label: 'Yeniden Başlat', icon: 'refresh', onClick: () => runAct('restart') }
      : { label: 'Başlat', icon: 'play', onClick: () => runAct('start') },
    running ? { label: 'Durdur', icon: 'stop', danger: true, onClick: () => runAct('stop') } : null,
    { label: 'Konteyneri Sil', icon: 'trash', danger: true, onClick: () => runAct('remove') },
    managedStack ? { label: `Yığını Tamamen Kaldır (${managedStack.name})`, icon: 'trash', danger: true, onClick: () => removeStackByName(managedStack.name) } : null,
  ].filter(Boolean);
}

function openQuickContainerModal() {
  showModal(
    `${icon('plus', 17)} Hızlı Konteyner Başlat (Compose Sihirbazı)`,
    `
      <div class="form-grid-2">
        <div class="field"><label>Uygulama / Yığın Adı</label><input class="input mono" id="qr-name" placeholder="nginx-test" /></div>
        <div class="field"><label>Docker İmajı</label><input class="input mono" id="qr-img" placeholder="nginx:alpine" /></div>
      </div>
      <div class="form-grid-2">
        <div class="field"><label>Host Portu</label><input class="input mono" id="qr-hport" type="number" placeholder="8089" /></div>
        <div class="field"><label>Konteyner Portu</label><input class="input mono" id="qr-cport" type="number" placeholder="80" /></div>
      </div>
      <div class="field" style="margin-bottom:0">
        <label>Ortam Değişkenleri (her satıra KEY=VALUE, isteğe bağlı)</label>
        <textarea class="textarea" id="qr-env" style="min-height:90px" placeholder="TZ=Europe/Istanbul"></textarea>
      </div>
    `,
    `<button class="btn" id="qr-cancel">İptal</button><button class="btn btn-primary" id="qr-go">${icon('play', 14)} Oluştur & Başlat</button>`
  );
  document.getElementById('qr-cancel').addEventListener('click', closeModal);
  document.getElementById('qr-go').addEventListener('click', async (e) => {
    const name = document.getElementById('qr-name').value.trim().toLowerCase();
    const img = document.getElementById('qr-img').value.trim();
    const hp = document.getElementById('qr-hport').value.trim();
    const cp = document.getElementById('qr-cport').value.trim();
    const envs = document.getElementById('qr-env').value.split('\n').map((s) => s.trim()).filter(Boolean);
    if (!name || !img) return toast('Ad ve Docker imajı zorunlu', 'err');
    let yaml = `services:\n  ${name}:\n    image: ${img}\n    container_name: ${name}\n    restart: unless-stopped\n`;
    if (hp && cp) yaml += `    ports:\n      - "${hp}:${cp}"\n`;
    if (envs.length > 0) yaml += `    environment:\n${envs.map((l) => `      - ${l}`).join('\n')}\n`;
    const btn = e.currentTarget; btn.disabled = true; btn.textContent = 'Başlatılıyor...';
    try {
      await api(`/api/stacks/${encodeURIComponent(name)}`, { method: 'PUT', body: { compose: yaml, deploy: true, create_only: true } });
      closeModal(); toast(`${name} oluşturuldu ve başlatıldı!`);
      await loadCoreData(); render();
    } catch (err) { toast(err.message, 'err'); btn.disabled = false; btn.textContent = 'Oluştur & Başlat'; }
  });
}

async function fetchLiveContainerStats() {
  const running = state.containers.filter((c) => c.state === 'running').slice(0, 12);
  if (running.length === 0) return toast('Çalışan konteyner yok');
  state.statsLoading = true;
  render();
  const results = await Promise.allSettled(running.map((c) => api(`/api/containers/${encodeURIComponent(c.id)}/stats`)));
  results.forEach((r, idx) => {
    if (r.status === 'fulfilled') state.containerStats[running[idx].id] = r.value;
  });
  state.statsLoading = false;
  render();
}

function bindStackEvents() {
  document.querySelectorAll('[data-sedit]').forEach((b) => b.addEventListener('click', () => openStackModal(b.dataset.sedit)));
  document.querySelectorAll('[data-sact]').forEach((b) => b.addEventListener('click', async () => {
    const name = b.dataset.sname, act = b.dataset.sact;
    b.disabled = true;
    state.activeJobRequests++;
    startFastJobPoll();
    try {
      const res = await api(`/api/stacks/${encodeURIComponent(name)}/${act}`, { method: 'POST' });
      const actLabel = { up: 'Başlat', down: 'Durdur', update: 'Güncelle' }[act] || act;
      toast(`${name}: ${actLabel} tamamlandı`);
      if (res.output) showModal(`${icon('terminal', 16)} ${esc(name)} — ${esc(actLabel)}`, `<pre class="log-view">${esc(res.output)}</pre>`, `<button class="btn" id="so-close">Kapat</button>`);
      document.getElementById('so-close')?.addEventListener('click', closeModal);
      await loadCoreData(); render();
      await loadImageUpdates(true);
    } catch (err) { toast(err.message, 'err'); b.disabled = false; }
    finally { state.activeJobRequests = Math.max(0, state.activeJobRequests - 1); pollJobsNow(); }
  }));
}

function bindDockerEvents() {
  // 8. Docker Studio container rows
  document.querySelectorAll('[data-ctx-drow]').forEach((row) => {
    row.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const c = state.containers.find((x) => x.id === row.dataset.ctxDrow);
      openCtxMenu(e.clientX, e.clientY, containerCtxItems(c));
    });
  });
  // Docker Studio tabs & stacks
  document.querySelectorAll('[data-dtab]').forEach((b) => b.addEventListener('click', async () => {
    const nextTab = b.dataset.dtab;
    if (state.dockerTab !== nextTab) state.resourceSearch = '';
    state.dockerTab = nextTab;
    if (['images', 'volumes', 'networks'].includes(state.dockerTab)) await loadResources();
    render();
  }));
  const searchInp = document.getElementById('c-search');
  searchInp?.addEventListener('input', (e) => {
    state.containerSearch = e.target.value; const pos = e.target.selectionStart; render();
    const inp = document.getElementById('c-search'); if (inp) { inp.focus(); inp.setSelectionRange(pos, pos); }
  });
  const resSearchInp = document.getElementById('res-search');
  resSearchInp?.addEventListener('input', (e) => {
    state.resourceSearch = e.target.value; const pos = e.target.selectionStart; render();
    const inp = document.getElementById('res-search'); if (inp) { inp.focus(); inp.setSelectionRange(pos, pos); }
  });
  document.querySelectorAll('[data-quick-open]').forEach((b) => b.addEventListener('click', () => {
    const url = safeHttpURL(b.dataset.quickOpen); if (url) window.open(url, '_blank', 'noopener,noreferrer');
  }));
  searchInp?.addEventListener('keydown', (e) => {
    const items = [...document.querySelectorAll('.docker-quick-item')];
    if (!items.length) return;
    let active = items.findIndex((x) => x.classList.contains('active'));
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      active = (active + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length;
      items.forEach((x, i) => x.classList.toggle('active', i === active));
      items[active].scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Enter') {
      e.preventDefault();
      const pick = items[active >= 0 ? active : 0];
      const url = safeHttpURL(pick?.dataset.quickOpen);
      if (url) window.open(url, '_blank', 'noopener,noreferrer');
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      state.containerSearch = ''; render(); document.getElementById('c-search')?.focus();
    }
  });
  document.querySelectorAll('[data-cfilter]').forEach((b) => b.addEventListener('click', () => { state.containerFilter = b.dataset.cfilter; render(); }));
  document.querySelectorAll('[data-sdel]').forEach((b) => b.addEventListener('click', () => removeStackByName(b.dataset.sdel)));
  document.getElementById('btn-prune')?.addEventListener('click', async () => {
    state.activeJobRequests++;
    startFastJobPoll();
    try { const r = await api('/api/images/prune', { method: 'POST' }); toast(`Temizlendi: ${fmtBytes(r.reclaimed_bytes)}`); await loadResources(); render(); }
    catch (err) { toast(err.message, 'err'); }
    finally { state.activeJobRequests = Math.max(0, state.activeJobRequests - 1); pollJobsNow(); }
  });
  document.getElementById('btn-prune-vol')?.addEventListener('click', async () => {
    if (!(await confirmDialog('Kullanılmayan tüm Docker veri birimleri kalıcı olarak silinsin mi? İçindeki veriler kaybolur.'))) return;
    try { const r = await api('/api/volumes/prune', { method: 'POST' }); toast(`Temizlendi: ${fmtBytes(r.reclaimed_bytes || 0)}`); await loadResources(); render(); }
    catch (err) { toast(err.message, 'err'); }
  });
  document.querySelectorAll('[data-del-vol]').forEach((b) => b.addEventListener('click', async () => {
    const name = b.dataset.delVol;
    if (!(await confirmDialog(`"${name}" veri birimi ve içindeki tüm veriler kalıcı olarak silinsin mi? Bu işlem geri alınamaz.`))) return;
    try { await api(`/api/volumes/${encodeURIComponent(name)}`, { method: 'DELETE' }); toast('Veri birimi silindi'); await loadResources(); render(); }
    catch (err) { toast(err.message, 'err'); }
  }));
  document.querySelectorAll('[data-del-img]').forEach((b) => b.addEventListener('click', async () => {
    try { await api(`/api/images/${encodeURIComponent(b.dataset.delImg)}`, { method: 'DELETE' }); toast('İmaj silindi'); await loadResources(); render(); }
    catch (err) { toast(err.message, 'err'); }
  }));
  document.querySelectorAll('[data-cterm]').forEach((b) => b.addEventListener('click', () => { state.termTarget = b.dataset.cterm; disposeXterm(); disconnectTerminalWS(); openWin('terminal'); }));
  document.getElementById('btn-c-stats')?.addEventListener('click', fetchLiveContainerStats);
  document.getElementById('btn-quick-run')?.addEventListener('click', openQuickContainerModal);
}

export { bindDockerEvents, bindStackEvents, containerCtxItems, loadResources, openInspectModal, openLogsModal, openStackModal, patchSystemWindow, renderDockerWindow, renderSystemWindow };
