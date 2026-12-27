import { api, render, toast } from "./app.js?v=pkg227";
import { esc, isWinVisible, state, uiLocale } from "./state.js?v=pkg227";
import { icon } from "/icons.js?v=pkg227";

const SEV = {
  CRITICAL: { label: 'Kritik', cls: 'crit' },
  HIGH: { label: 'Yüksek', cls: 'high' },
  MEDIUM: { label: 'Orta', cls: 'med' },
  LOW: { label: 'Düşük', cls: 'low' },
  UNKNOWN: { label: 'Bilinmiyor', cls: 'unk' },
};
const BANDS = {
  critical: { label: 'Kritik', cls: 'crit' },
  high: { label: 'Yüksek', cls: 'high' },
  medium: { label: 'Orta', cls: 'med' },
  low: { label: 'Düşük', cls: 'low' },
  none: { label: 'Temiz', cls: 'none' },
};
const SEV_ORDER = ['CRITICAL', 'HIGH', 'MEDIUM', 'LOW', 'UNKNOWN'];
const EXPOSURE_LABEL = {
  all: 'Tüm arayüzler', public: 'Genel ağ', lan: 'Özel ağ', tailscale: 'Tailscale', loopback: 'Yalnız yerel',
};
let secPollTimer = null;
const openSecFindings = new Set();

function sevMeta(sev) {
  return SEV[String(sev || '').toUpperCase()] || SEV.UNKNOWN;
}

function bandMeta(band) {
  return BANDS[String(band || '').toLowerCase()] || BANDS.none;
}

function fmtWhen(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return esc(String(iso));
  return d.toLocaleString(uiLocale(), { day: '2-digit', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' });
}

function fmtShort(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleDateString(uiLocale(), { day: '2-digit', month: 'short' });
}

function fmtDuration(ms) {
  const n = Number(ms) || 0;
  if (n <= 0) return '—';
  if (n < 1000) return `${n} ms`;
  const sec = n / 1000;
  if (sec < 60) return `${sec.toFixed(1)} sn`;
  const m = Math.floor(sec / 60);
  const s = Math.round(sec % 60);
  return `${m} dk ${s} sn`;
}

function fmtCount(n) {
  const v = Number(n) || 0;
  return v.toLocaleString(uiLocale());
}

function safeURL(raw) {
  try {
    const u = new URL(String(raw || ''));
    if (u.protocol === 'http:' || u.protocol === 'https:') return u.href;
  } catch {}
  return '';
}

function progressHTML(resp) {
  const pct = Math.max(0, Math.min(100, Number(resp?.progress) || 0));
  return `
    <div class="sec-progress" role="status" aria-live="polite">
      <div class="sec-progress-top">
        <span class="sec-progress-stage">${esc(resp?.stage || 'Taranıyor…')}</span>
        <span class="sec-progress-pct">${pct}%</span>
      </div>
      <div class="sec-progress-track"><div class="sec-progress-fill" style="width:${pct}%"></div></div>
      ${resp?.detail ? `<div class="sec-progress-detail">${esc(resp.detail)}</div>` : ''}
    </div>`;
}

function applyProgressDOM(resp) {
  document.querySelectorAll('.sec-progress').forEach((el) => {
    const pct = Math.max(0, Math.min(100, Number(resp?.progress) || 0));
    const stage = el.querySelector('.sec-progress-stage');
    const pctEl = el.querySelector('.sec-progress-pct');
    const fill = el.querySelector('.sec-progress-fill');
    let detail = el.querySelector('.sec-progress-detail');
    if (stage) stage.textContent = resp?.stage || 'Taranıyor…';
    if (pctEl) pctEl.textContent = `${pct}%`;
    if (fill) fill.style.width = `${pct}%`;
    if (resp?.detail) {
      if (!detail) {
        detail = document.createElement('div');
        detail.className = 'sec-progress-detail';
        el.appendChild(detail);
      }
      detail.textContent = resp.detail;
    } else if (detail) {
      detail.remove();
    }
  });
}

function severityCards(summary, interactive) {
  const items = [
    ['CRITICAL', summary.critical || 0],
    ['HIGH', summary.high || 0],
    ['MEDIUM', summary.medium || 0],
    ['LOW', summary.low || 0],
    ['UNKNOWN', summary.unknown || 0],
  ].filter(([key, count]) => key !== 'UNKNOWN' || count > 0);
  return items.map(([key, count]) => {
    const meta = sevMeta(key);
    const inner = `<span class="sec-sev-card-label">${meta.label}</span><strong>${fmtCount(count)}</strong>`;
    if (interactive) {
      return `<button type="button" class="sec-sev-card sec-tone-${meta.cls}" data-sec-jump="${key}" title="${meta.label} bulgularını göster">${inner}</button>`;
    }
    return `<div class="sec-sev-card sec-tone-${meta.cls}">${inner}</div>`;
  }).join('');
}

function severityBar(summary) {
  const segs = [
    ['CRITICAL', summary.critical || 0],
    ['HIGH', summary.high || 0],
    ['MEDIUM', summary.medium || 0],
    ['LOW', summary.low || 0],
    ['UNKNOWN', summary.unknown || 0],
  ].filter(([, n]) => n > 0);
  const total = segs.reduce((a, [, n]) => a + n, 0);
  if (!total) return '';
  return `<div class="sec-bar" role="img" aria-label="Önem dağılımı">${segs.map(([key, n]) => {
    const meta = sevMeta(key);
    return `<span class="sec-bar-seg sec-bar-${meta.cls}" style="width:${(n / total * 100).toFixed(2)}%" title="${meta.label}: ${fmtCount(n)}"></span>`;
  }).join('')}</div>`;
}

function gaugeHTML(report) {
  const score = Math.max(0, Math.min(100, Number(report.risk_score) || 0));
  const band = bandMeta(report.risk_band);
  return `
    <div class="sec-gauge-card">
      <div class="sec-gauge-wrap">
        <svg class="sec-gauge" viewBox="0 0 220 136" role="img" aria-label="Risk puanı ${score} / 100">
          <path class="sec-gauge-track" d="M 20 112 A 90 90 0 0 1 200 112" pathLength="100"/>
          <path class="sec-gauge-fill sec-gauge-${band.cls}" d="M 20 112 A 90 90 0 0 1 200 112" pathLength="100" stroke-dasharray="${score} 100"/>
        </svg>
        <div class="sec-gauge-read">
          <div class="sec-gauge-score"><strong>${score}</strong><span>/100</span></div>
          <div class="sec-gauge-label sec-gauge-label-${band.cls}">${band.label}</div>
        </div>
      </div>
      <div class="sec-gauge-caption">Risk puanı</div>
    </div>`;
}

function trendHTML(history) {
  const pts = Array.isArray(history) ? history.slice(-18) : [];
  if (pts.length < 2) {
    return `<div class="sec-empty-mini">${icon('activity', 14)} Trend için en az iki tarama gerekir. Sonraki taramada burada risk değişimi görünür.</div>`;
  }
  const bars = pts.map((h) => {
    const score = Math.max(0, Math.min(100, Number(h.score) || 0));
    return `<span class="sec-trend-bar" style="height:${Math.max(6, score)}%" title="${esc(fmtWhen(h.at))} · ${score}/100"></span>`;
  }).join('');
  return `<div class="sec-trend-bars">${bars}</div>
    <div class="sec-trend-axis"><span>${esc(fmtShort(pts[0].at))}</span><span>${esc(fmtShort(pts[pts.length - 1].at))}</span></div>`;
}

function renderOverview(report) {
  const s = report.summary || {};
  const host = report.host || {};
  const trivy = report.trivy || {};
  const portPct = s.ports_total ? Math.round((s.ports_exposed || 0) / s.ports_total * 100) : 0;
  const actions = [];
  if ((s.critical || 0) > 0) {
    actions.push(`<button type="button" class="sec-action" data-sec-jump="CRITICAL">${icon('shield', 16)}<span><strong>${fmtCount(s.critical)} kritik CVE</strong><small>Öncelikli açıkları incele</small></span>${icon('chevronRight', 14)}</button>`);
  }
  if ((s.fixable || 0) > 0) {
    actions.push(`<button type="button" class="sec-action" data-sec-action="fixable">${icon('refresh', 16)}<span><strong>${fmtCount(s.fixable)} düzeltilebilir CVE</strong><small>Paket güncellemeleriyle kapatılabilir</small></span>${icon('chevronRight', 14)}</button>`);
  }
  if ((s.ports_exposed || 0) > 0) {
    actions.push(`<button type="button" class="sec-action" data-sec-tab="ports">${icon('globe', 16)}<span><strong>${fmtCount(s.ports_exposed)} port tüm arayüzlerde</strong><small>Dinleme adreslerini gözden geçir</small></span>${icon('chevronRight', 14)}</button>`);
  }
  if ((s.config_issues || 0) > 0) {
    actions.push(`<button type="button" class="sec-action" data-sec-tab="system">${icon('lock', 16)}<span><strong>${fmtCount(s.config_issues)} yapılandırma uyarısı</strong><small>Yerel güvenlik başlıklarını incele</small></span>${icon('chevronRight', 14)}</button>`);
  }
  if ((host.security_count || 0) > 0) {
    actions.push(`<button type="button" class="sec-action" data-sec-tab="system">${icon('download', 16)}<span><strong>${fmtCount(host.security_count)} güvenlik güncellemesi</strong><small>${esc(host.package_manager || 'paket yöneticisi')} güncellemesi bekliyor</small></span>${icon('chevronRight', 14)}</button>`);
  }
  if (host.reboot_required) {
    actions.push(`<button type="button" class="sec-action" data-sec-tab="system">${icon('power', 16)}<span><strong>Yeniden başlatma bekliyor</strong><small>Çekirdek veya sistem paketleri güncellendi</small></span>${icon('chevronRight', 14)}</button>`);
  }

  return `
    <div class="sec-overview-grid">
      <section class="sec-panel sec-risk-panel">
        ${gaugeHTML(report)}
        <div class="sec-risk-side">
          <div class="sec-panel-title">${icon('shield', 16)} Önem dağılımı <span class="sec-muted">· benzersiz CVE</span></div>
          <div class="sec-sev-grid">${severityCards(s, true)}</div>
          ${severityBar(s)}
          <div class="sec-chip-row">
            <span class="sec-chip">${icon('layers', 13)} ${fmtCount(s.total || 0)} benzersiz CVE</span>
            <span class="sec-chip sec-chip-ok">${icon('check', 13)} ${fmtCount(s.fixable || 0)} düzeltilebilir</span>
            <span class="sec-chip">${icon('box', 13)} ${fmtCount(s.images_count || 0)} imaj</span>
            <span class="sec-chip">${icon('globe', 13)} ${fmtCount(s.ports_total || 0)} açık port</span>
          </div>
        </div>
      </section>

      <div class="sec-two-col">
        <section class="sec-panel">
          <div class="sec-panel-title">${icon('activity', 16)} Risk trendi <span class="sec-muted">· son ${Math.min(18, (report.history || []).length)} tarama</span></div>
          ${trendHTML(report.history)}
        </section>
        <section class="sec-panel">
          <div class="sec-panel-title">${icon('cpu', 16)} Yerel kapsam</div>
          <div class="sec-stat-rows">
            <div><span>İşletim sistemi</span><strong>${esc(host.os_name || 'Bilinmiyor')}</strong></div>
            <div><span>Paket yöneticisi</span><strong>${esc(host.package_manager || '—')}</strong></div>
            <div><span>Güvenlik deposu</span><strong>${host.security_repo_present ? 'Var' : 'Görülmedi'}</strong></div>
            <div><span>Ana makine CVE</span><strong>${fmtCount(report.host_total || 0)}</strong></div>
            <div><span>Yeniden başlatma</span><strong>${host.reboot_required ? 'Gerekli' : 'Gerekmiyor'}</strong></div>
            <div><span>Trivy</span><strong>${trivy.available ? esc(trivy.version || 'Hazır') : 'Yok'}</strong></div>
          </div>
        </section>
      </div>

      <div class="sec-two-col">
        <section class="sec-panel">
          <div class="sec-panel-title">${icon('list', 16)} Öncelikli aksiyonlar</div>
          <div class="sec-actions">${actions.length ? actions.join('') : `<div class="sec-empty-mini">${icon('check', 14)} Acil aksiyon görünmüyor.</div>`}</div>
        </section>
        <section class="sec-panel">
          <div class="sec-panel-title">${icon('box', 16)} Tarama kapsamı</div>
          <div class="sec-stat-rows">
            <div><span>Ana makine bulguları</span><strong>${fmtCount(report.host_total || 0)}</strong></div>
            <div><span>İmaj başına gösterilen</span><strong>En riskli 25 bulgu</strong></div>
            <div><span>Taranan imaj</span><strong>${fmtCount((report.images || []).length)}</strong></div>
            <div><span>Açık port</span><strong>${fmtCount(s.ports_total || 0)} <span class="sec-muted">· %${portPct} dış arayüz</span></strong></div>
            <div><span>Yapılandırma uyarısı</span><strong>${fmtCount(s.config_issues || 0)}</strong></div>
            <div><span>Tarama süresi</span><strong>${fmtDuration(report.duration_ms)}</strong></div>
          </div>
          <div class="sec-muted sec-small">${icon('info', 12)} İmaj başına en riskli 25 bulgu listelenir; toplam sayılar tüm benzersiz CVE'leri kapsar.</div>
        </section>
      </div>
    </div>`;
}

function findingPackageLine(f) {
  const pkgs = Array.isArray(f.packages) && f.packages.length > 1 ? f.packages.join(', ') : (f.package || '');
  const inst = f.installed ? ` ${esc(f.installed)}` : '';
  const fixed = f.fixed ? ` → ${esc(f.fixed)}` : '';
  return pkgs ? `${esc(pkgs)}${inst}${fixed}` : '';
}

function findingPackages(f) {
  if (Array.isArray(f.packages) && f.packages.length) return f.packages;
  return f.package ? [String(f.package).replace(/\s+\+\d+$/, '')] : [];
}

function findingKey(f) {
  return [f.source || '', f.target || '', f.id || '', f.package || (f.packages || []).join(','), f.installed || ''].join('|');
}

function findingActionHTML(f, report) {
  const pkgs = findingPackages(f);
  const pkgTxt = pkgs.length ? `<span class="mono">${esc(pkgs.join(', '))}</span>` : 'paket';
  const fixedTxt = f.fixed ? ` → <span class="mono">${esc(f.fixed)}</span>` : '';
  if (f.fixable) {
    let body;
    if (f.source === 'host') {
      body = `Paket güncellemesi: ${pkgTxt}${fixedTxt}. Ana makinede güncellemeyi uygulayıp yeniden tara.`;
    } else {
      const im = (report?.images || []).find((x) => x.image === f.target);
      const cont = (im?.containers || []).filter(Boolean);
      const ctxt = cont.length ? ` (${cont.map((c) => esc(c)).join(', ')})` : '';
      body = `İmaj güncellemesi${ctxt}: <span class="mono">${esc(f.target || '')}</span> içindeki ${pkgTxt}${fixedTxt}. Yeni imajı çekip konteyneri yeniden oluştur, sonra yeniden tara.`;
    }
    return `<div class="sec-fix-action sec-fix-ok">
      <div class="sec-fix-action-head">${icon('download', 14)} Güncelleme var</div>
      <p>${body}</p>
    </div>`;
  }
  const body = f.source === 'host'
    ? 'Bu sürüm için yayımlanmış düzeltme yok. Paket güncellemesi geldiğinde yeniden tara.'
    : 'Bu imaj sürümü için yayımlanmış düzeltme yok. Yeni imaj sürümü geldiğinde güncelleyip yeniden tara.';
  return `<div class="sec-fix-action sec-fix-none">
    <div class="sec-fix-action-head">${icon('info', 14)} Düzeltme yok</div>
    <p>${body}</p>
  </div>`;
}

function renderFinding(f, report) {
  const sev = sevMeta(f.severity);
  const url = safeURL(f.url);
  const title = f.title || f.id;
  const pkgLine = findingPackageLine(f);
  const multi = Array.isArray(f.packages) && f.packages.length > 1;
  const open = openSecFindings.has(findingKey(f)) ? ' open' : '';
  return `
    <details class="sec-finding sec-finding-${sev.cls}" data-sec-key="${esc(findingKey(f))}"${open}>
      <summary class="sec-finding-sum">
        <span class="sec-sev sec-sev-${sev.cls}">${sev.label}</span>
        <span class="sec-finding-id mono">${esc(f.id)}</span>
        ${f.cvss ? `<span class="sec-cvss mono" title="CVSS">${Number(f.cvss).toFixed(1)}</span>` : ''}
        <span class="sec-finding-main">
          <span class="sec-finding-title">${esc(title)}</span>
          <span class="sec-finding-sub"><span class="sec-src">${f.source === 'host' ? 'Ana makine' : 'İmaj'}</span> <span class="mono">${esc(f.target || '')}</span>${pkgLine ? ` · <span class="mono">${pkgLine}</span>` : ''}</span>
        </span>
        <span class="sec-finding-flag ${f.fixable ? 'ok' : 'warn'}">${f.fixable ? 'Güncelleme var' : 'Düzeltme yok'}</span>
        <span class="sec-finding-chev">${icon('chevronDown', 15)}</span>
      </summary>
      <div class="sec-finding-detail">
        ${findingActionHTML(f, report)}
        ${f.description ? `<p>${esc(f.description)}</p>` : '<p class="sec-muted">Açıklama yok.</p>'}
        ${multi ? `<div class="sec-detail-row"><span>Etkilenen paketler</span><span class="mono">${f.packages.map((p) => esc(p)).join(', ')}</span></div>` : ''}
        ${f.installed ? `<div class="sec-detail-row"><span>Kurulu sürüm</span><span class="mono">${esc(f.installed)}</span></div>` : ''}
        ${f.fixed ? `<div class="sec-detail-row"><span>Düzeltilmiş sürüm</span><span class="mono">${esc(f.fixed)}</span></div>` : ''}
        <div class="sec-detail-row"><span>Kaynak</span><span>${f.source === 'host' ? 'Ana makine paket taraması' : 'Konteyner imajı'} · ${esc(f.target || '')}</span></div>
        <div class="sec-finding-links">
          ${url ? `<a class="btn btn-sm btn-ghost" href="${esc(url)}" target="_blank" rel="noopener noreferrer">${icon('external', 13)} Danışma kaydı</a>` : ''}
        </div>
      </div>
    </details>`;
}

function filteredFindings(report) {
  let list = Array.isArray(report.findings) ? report.findings : [];
  if (state.securitySeverity !== 'ALL') {
    list = list.filter((f) => String(f.severity || '').toUpperCase() === state.securitySeverity);
  }
  if (state.securitySource !== 'all') {
    list = list.filter((f) => f.source === state.securitySource);
  }
  if (state.securityImageFilter) {
    list = list.filter((f) => f.target === state.securityImageFilter);
  }
  if (state.securityFixableOnly) {
    list = list.filter((f) => f.fixable === true);
  }
  const q = String(state.securityQuery || '').trim().toLocaleLowerCase('tr');
  if (q) {
    list = list.filter((f) => {
      const hay = [f.id, f.title, f.package, ...(f.packages || []), f.target, f.fixed, f.installed]
        .filter(Boolean).join(' ').toLocaleLowerCase('tr');
      return hay.includes(q);
    });
  }
  return list;
}

function findingsResultsHTML(report, list) {
  const limit = Math.max(20, Number(state.securityLimit) || 40);
  const shown = list.slice(0, limit);
  if (!list.length) {
    return `<div class="sec-panel sec-empty-mini">${icon('search', 16)} Bu filtreye uygun bulgu yok. Filtreyi değiştirmeyi dene.</div>`;
  }
  return `
    <div class="sec-result-meta">
      <span>${icon('list', 14)} <strong>${fmtCount(list.length)}</strong> bulgu${list.length > limit ? ` · ilk ${fmtCount(limit)} gösteriliyor` : ''}</span>
      ${state.securityFixableOnly ? `<button type="button" class="sec-clear-chip" data-sec-clear-fixable>${icon('close', 12)} Yalnız düzeltilebilir</button>` : ''}
    </div>
    <div class="sec-findings">${shown.map((f) => renderFinding(f, report)).join('')}</div>
    ${list.length > shown.length ? `<button type="button" class="btn btn-sm sec-more" data-sec-more>${icon('chevronDown', 14)} ${fmtCount(Math.min(50, list.length - shown.length))} bulgu daha göster</button>` : ''}`;
}

function renderFindingsTab(report) {
  const s = report.summary || {};
  const sevOpts = [['ALL', 'Tümü']];
  for (const key of SEV_ORDER) {
    if (key === 'UNKNOWN' && !(s.unknown || 0)) continue;
    sevOpts.push([key, sevMeta(key).label]);
  }
  const images = report.images || [];
  const list = filteredFindings(report);
  return `
    <div class="sec-panel sec-filters">
      <div class="sec-filter-row">
        <div class="sec-filter-group">
          <span class="sec-filter-label">Önem</span>
          <div class="sec-pills sec-pills-sev">${sevOpts.map(([key, label]) => `<button type="button" class="sec-pill${state.securitySeverity === key ? ' active' : ''}" data-sec-sev="${key}">${esc(label)}</button>`).join('')}</div>
        </div>
        <div class="sec-filter-group">
          <span class="sec-filter-label">Kaynak</span>
          <div class="sec-pills">
            <button type="button" class="sec-pill${state.securitySource === 'all' ? ' active' : ''}" data-sec-source="all">Tümü</button>
            <button type="button" class="sec-pill${state.securitySource === 'host' ? ' active' : ''}" data-sec-source="host">Ana makine</button>
            <button type="button" class="sec-pill${state.securitySource === 'image' ? ' active' : ''}" data-sec-source="image">İmajlar</button>
          </div>
        </div>
      </div>
      <div class="sec-filter-row sec-filter-row-bottom">
        <label class="sec-search-box">${icon('search', 15)}<input id="sec-search" type="search" autocomplete="off" placeholder="CVE, paket veya başlık ara…" value="${esc(state.securityQuery || '')}" /></label>
        ${state.securitySource !== 'host' ? `<select id="sec-image-select" class="select sec-image-select" aria-label="İmaj filtresi">
          <option value="">Tüm imajlar</option>
          ${images.map((im) => `<option value="${esc(im.image)}"${state.securityImageFilter === im.image ? ' selected' : ''}>${esc(im.image)}</option>`).join('')}
        </select>` : ''}
        ${state.securityFixableOnly ? `<span class="sec-active-filter">Yalnız düzeltilebilir</span>` : ''}
      </div>
      ${state.securitySource === 'image' ? `<div class="sec-muted sec-small">${icon('info', 12)} Her imaj için en riskli 25 bulgu listelenir; toplam sayılar imaj kartlarında.</div>` : (images.length ? `<div class="sec-muted sec-small">${icon('info', 12)} Ana makine bulgularının tamamı ve her imajın en riskli 25 bulgusu listelenir · özet ${fmtCount(s.total || 0)} benzersiz CVE.</div>` : '')}
    </div>
    <div id="sec-findings-results" class="sec-findings-results">${findingsResultsHTML(report, list)}</div>`;
}

function renderImagesTab(report) {
  const images = [...(report.images || [])].sort((a, b) => {
    const ca = (a.counts?.critical || 0), cb = (b.counts?.critical || 0);
    if (ca !== cb) return cb - ca;
    const ha = (a.counts?.high || 0), hb = (b.counts?.high || 0);
    if (ha !== hb) return hb - ha;
    return (b.total || 0) - (a.total || 0) || String(a.image).localeCompare(String(b.image));
  });
  if (!images.length) return `<div class="sec-panel sec-empty-mini">${icon('box', 16)} Taranacak konteyner imajı bulunamadı.</div>`;
  return `<div class="sec-image-grid">${images.map((im) => {
    const counts = im.counts || {};
    const total = Number(im.total) || 0;
    const segs = SEV_ORDER.filter((k) => (counts[k.toLowerCase()] || 0) > 0).map((k) => {
      const meta = sevMeta(k);
      return `<span class="sec-bar-seg sec-bar-${meta.cls}" style="width:${(counts[k.toLowerCase()] / total * 100).toFixed(2)}%" title="${meta.label}: ${counts[k.toLowerCase()]}"></span>`;
    }).join('');
    return `
      <article class="sec-image-card">
        <div class="sec-image-head">
          <div class="sec-image-name mono">${icon('box', 15)} ${esc(im.image)}</div>
          <span class="sec-image-total">${fmtCount(total)} CVE</span>
        </div>
        ${(im.containers || []).length ? `<div class="sec-image-containers sec-muted">${icon('layers', 12)} ${im.containers.map((c) => esc(c)).join(', ')}</div>` : ''}
        ${im.error ? `<div class="sec-image-error">${icon('info', 13)} Taranamadı: ${esc(im.error)}</div>` : ''}
        ${total ? `<div class="sec-image-bar">${segs}</div>
        <div class="sec-image-counts">
          ${SEV_ORDER.filter((k) => (counts[k.toLowerCase()] || 0) > 0).map((k) => `<span class="sec-sev sec-sev-${sevMeta(k).cls}">${sevMeta(k).label} ${fmtCount(counts[k.toLowerCase()])}</span>`).join('')}
        </div>` : (im.error ? '' : '<div class="sec-image-clean">Temiz görünüyor</div>')}
        <div class="sec-image-foot">
          <span>${icon('check', 12)} ${fmtCount(im.fixable || 0)} düzeltilebilir</span>
          ${total ? `<button type="button" class="btn btn-sm" data-sec-image-open="${esc(im.image)}">Açıkları gör ${icon('chevronRight', 13)}</button>` : ''}
        </div>
      </article>`;
  }).join('')}</div>`;
}

function renderPortsTab(report) {
  const ports = report.ports || [];
  const counts = {};
  for (const p of ports) counts[p.exposure] = (counts[p.exposure] || 0) + 1;
  const filters = [['any', 'Tümü'], ['all', 'Tüm arayüzler'], ['public', 'Genel ağ'], ['lan', 'Özel ağ'], ['tailscale', 'Tailscale'], ['loopback', 'Yerel']]
    .filter(([key]) => key === 'any' || (counts[key] || 0) > 0);
  const list = state.securityPortFilter === 'any' ? ports : ports.filter((p) => p.exposure === state.securityPortFilter);
  return `
    <div class="sec-panel sec-filters">
      <div class="sec-filter-row">
        <div class="sec-filter-group">
          <span class="sec-filter-label">Kapsam</span>
          <div class="sec-pills">${filters.map(([key, label]) => `<button type="button" class="sec-pill${state.securityPortFilter === key ? ' active' : ''}" data-sec-port="${key}">${esc(label)}${key === 'any' ? ` · ${ports.length}` : ` · ${counts[key] || 0}`}</button>`).join('')}</div>
        </div>
      </div>
      <div class="sec-muted sec-small">${icon('info', 12)} Dinleme adresine göre sınıflandırılır (${fmtCount(ports.length)} kayıt). Aynı port hem 127.0.0.1 hem 0.0.0.0 üzerinde dinleniyorsa ayrı satırlarda görünür.</div>
    </div>
    ${list.length ? `<div class="sec-panel sec-port-panel">
      <div class="sec-port-row sec-port-head"><span>Port</span><span>Adres</span><span>Kapsam</span><span>Servis</span></div>
      ${list.map((p) => `<div class="sec-port-row">
        <span class="sec-port-num"><strong>${esc(p.port)}</strong><small>/${esc(p.protocol || 'tcp')}</small></span>
        <span class="sec-port-addr mono">${esc(p.address)}:${esc(p.port)}</span>
        <span><span class="sec-exposure sec-exposure-${esc(p.exposure)}">${esc(p.exposure_label || EXPOSURE_LABEL[p.exposure] || p.exposure)}</span></span>
        <span class="sec-port-svc">${p.container ? `<span class="sec-port-container">${icon('box', 13)} ${esc(p.container)}</span>` : ''}${p.process ? `<span class="sec-port-proc mono">${esc(p.process)}</span>` : ''}${!p.container && !p.process ? '<span class="sec-muted">—</span>' : ''}</span>
      </div>`).join('')}
    </div>` : `<div class="sec-panel sec-empty-mini">${icon('globe', 16)} Bu kapsamda açık port yok.</div>`}`;
}

function auditSeverity(sev) {
  const raw = String(sev || '').toLowerCase();
  if (raw === 'high' || raw === 'critical') return { label: 'Yüksek', cls: 'crit' };
  if (raw === 'warn' || raw === 'warning' || raw === 'medium') return { label: 'Uyarı', cls: 'high' };
  if (raw === 'ok') return { label: 'Tamam', cls: 'ok' };
  return { label: 'Bilgi', cls: 'info' };
}

function renderAuditCard(f) {
  const meta = auditSeverity(f.severity);
  return `
    <article class="sec-audit-card sec-audit-${meta.cls}">
      <div class="sec-audit-head">
        <span class="sec-sev sec-sev-${meta.cls === 'ok' ? 'ok' : meta.cls === 'info' ? 'unk' : meta.cls}">${meta.label}</span>
        <strong>${esc(f.title || f.id || 'Bulgu')}</strong>
      </div>
      ${f.detail ? `<p>${esc(f.detail)}</p>` : ''}
      ${f.fix ? `<div class="sec-audit-row"><span>Düzeltme</span><div>${esc(f.fix)}</div></div>` : ''}
      ${f.verify ? `<div class="sec-audit-row"><span>Doğrulama</span><div>${esc(f.verify)}</div></div>` : ''}
      <div class="sec-audit-foot">${esc(f.source || '')}${f.target ? ` · ${esc(f.target)}` : ''}</div>
    </article>`;
}

function renderSystemTab(report) {
  const host = report.host || {};
  const trivy = report.trivy || {};
  const hostCounts = report.host_counts || {};
  const updates = Array.isArray(host.security_updates) ? host.security_updates : [];
  return `
    <div class="sec-two-col sec-system-grid">
      <section class="sec-panel">
        <div class="sec-panel-title">${icon('activity', 16)} Ana makine</div>
        <div class="sec-stat-rows">
          <div><span>İşletim sistemi</span><strong>${esc(host.os_name || 'Bilinmiyor')}${host.os_codename ? ` · ${esc(host.os_codename)}` : ''}</strong></div>
          <div><span>Paket yöneticisi</span><strong>${esc(host.package_manager || '—')}</strong></div>
          <div><span>Güvenlik deposu</span><strong>${host.security_repo_present ? 'Var' : 'Görülmedi'}</strong></div>
          <div><span>Bekleyen güvenlik güncellemesi</span><strong>${fmtCount(host.security_count || 0)}</strong></div>
          <div><span>Yeniden başlatma</span><strong>${host.reboot_required ? 'Gerekli' : 'Gerekmiyor'}</strong></div>
          <div><span>Destek durumu</span><strong>${esc(host.support_status || '—')}</strong></div>
        </div>
        ${host.support_detail ? `<div class="sec-muted sec-small">${esc(host.support_detail)}</div>` : ''}
        ${host.error ? `<div class="sec-inline-error">${icon('info', 13)} ${esc(host.error)}</div>` : ''}
        ${host.reboot_required && (host.reboot_packages || []).length ? `<div class="sec-chip-row">${host.reboot_packages.slice(0, 12).map((p) => `<span class="sec-chip sec-chip-warn mono">${esc(p)}</span>`).join('')}</div>` : ''}
        <div class="sec-subhead">${icon('shield', 14)} Ana makine CVE dağılımı</div>
        <div class="sec-sev-grid sec-sev-grid-sm">${['critical', 'high', 'medium', 'low', 'unknown'].filter((k) => (hostCounts[k] || 0) > 0 || ['critical', 'high'].includes(k)).map((k) => {
          const meta = sevMeta(k.toUpperCase());
          return `<div class="sec-sev-card sec-tone-${meta.cls}"><span class="sec-sev-card-label">${meta.label}</span><strong>${fmtCount(hostCounts[k] || 0)}</strong></div>`;
        }).join('')}</div>
        ${updates.length ? `<div class="sec-subhead">${icon('download', 14)} Bekleyen güvenlik paketleri</div>
          <div class="sec-chip-row">${updates.slice(0, 14).map((p) => `<span class="sec-chip mono" title="${esc(p.name || '')} ${esc(p.old_version || '')} → ${esc(p.new_version || '')}">${esc(p.name || '')}${p.new_version ? ` → ${esc(p.new_version)}` : ''}</span>`).join('')}${updates.length > 14 ? `<span class="sec-chip">+${updates.length - 14}</span>` : ''}</div>` : ''}
      </section>

      <section class="sec-panel">
        <div class="sec-panel-title">${icon('lock', 16)} Tarayıcı ve kapsam</div>
        <div class="sec-stat-rows">
          <div><span>Trivy</span><strong>${trivy.available ? `Hazır · ${esc(trivy.version || '')}` : 'Kullanılamıyor'}</strong></div>
          <div><span>Tarama süresi</span><strong>${fmtDuration(report.duration_ms)}</strong></div>
          <div><span>İmaj taraması</span><strong>${fmtCount((report.images || []).length)} imaj · işletim sistemi paketleri</strong></div>
          <div><span>Ana makine taraması</span><strong>${fmtCount(report.host_total || 0)} benzersiz CVE</strong></div>
        </div>
        ${trivy.path ? `<div class="sec-path mono">${esc(trivy.path)}</div>` : ''}
        ${trivy.error ? `<div class="sec-inline-error">${icon('info', 13)} ${esc(trivy.error)}</div>` : ''}
        ${host.checked_at ? `<div class="sec-muted sec-small">Sistem denetimi: ${esc(fmtWhen(host.checked_at))}</div>` : ''}
        <div class="sec-subhead">${icon('info', 14)} Notlar</div>
        <ul class="sec-notes">${(report.notes || []).map((n) => `<li>${esc(n)}</li>`).join('')}</ul>
      </section>
    </div>

    <section class="sec-panel sec-audit-panel">
      <div class="sec-panel-title">${icon('sliders', 16)} Yapılandırma denetimi <span class="sec-muted">· ${(report.config || []).length} kayıt</span></div>
      <div class="sec-audit-grid">${(report.config || []).length ? report.config.map(renderAuditCard).join('') : `<div class="sec-empty-mini">${icon('check', 14)} Yapılandırma bulgusu yok.</div>`}</div>
    </section>
    <section class="sec-panel sec-audit-panel">
      <div class="sec-panel-title">${icon('key', 16)} Hesap ve oturum denetimi <span class="sec-muted">· ${(report.account || []).length} kayıt</span></div>
      <div class="sec-audit-grid">${(report.account || []).length ? report.account.map(renderAuditCard).join('') : `<div class="sec-empty-mini">${icon('check', 14)} Hesap bulgusu yok.</div>`}</div>
    </section>`;
}

function renderTabs(report) {
  const s = report.summary || {};
  const tabs = [
    ['overview', 'Genel', 'shield', ''],
    ['findings', 'Açıklar', 'list', fmtCount((report.findings || []).length)],
    ['images', 'İmajlar', 'box', fmtCount((report.images || []).length)],
    ['ports', 'Portlar', 'globe', fmtCount(s.ports_total || 0)],
    ['system', 'Sistem', 'lock', (s.config_issues || 0) > 0 ? fmtCount(s.config_issues) : ''],
  ];
  return `<nav class="sec-tabs" aria-label="Güvenlik bölümleri">${tabs.map(([id, label, ic, count]) => `
    <button type="button" class="sec-tab${state.securityTab === id ? ' active' : ''}" data-sec-tab="${id}" ${state.securityTab === id ? 'aria-current="page"' : ''}>
      ${icon(ic, 15)}<span>${esc(label)}</span>${count ? `<em>${esc(count)}</em>` : ''}
    </button>`).join('')}</nav>`;
}

function renderReport(report, resp) {
  const scanning = !!resp?.scanning;
  const trivy = report.trivy || {};
  const skipped = trivy.available === false;
  let body = '';
  if (state.securityTab === 'findings') body = renderFindingsTab(report);
  else if (state.securityTab === 'images') body = renderImagesTab(report);
  else if (state.securityTab === 'ports') body = renderPortsTab(report);
  else if (state.securityTab === 'system') body = renderSystemTab(report);
  else body = renderOverview(report);
  return `
    <div class="sec-tabs-wrap">${renderTabs(report)}</div>
    ${scanning ? `<div class="sec-scan-banner">${icon('refresh', 15)} <div><strong>Yeni tarama sürüyor</strong><span>Mevcut rapor görüntüleniyor; tarama bitince otomatik güncellenecek.</span></div></div>` : ''}
    ${skipped ? `<div class="sec-inline-error" role="status">${icon('info', 15)} <div><strong>CVE taraması yapılmadı.</strong> Trivy çalışmadığı için açık sayısı ve risk puanı hesaplanamadı. Port ve sistem denetimleri ayrı gösterilir.</div></div>` : ''}
    <div class="sec-tab-body">${skipped && ['overview', 'findings'].includes(state.securityTab) ? '' : body}</div>`;
}

export function renderSecurityWindow() {
  if (state.securityError && !state.security?.report) {
    return `<div class="sec-wrap"><div class="sec-panel sec-empty">
      <div class="sec-empty-ic sec-empty-ic-err">${icon('shield', 30)}</div>
      <h3>Güvenlik raporu yüklenemedi</h3>
      <p>${esc(state.securityError)}</p>
      <button type="button" class="btn btn-primary" id="btn-sec-retry">${icon('refresh', 15)} Tekrar dene</button>
    </div></div>`;
  }
  if (!state.securityLoaded && !state.security) {
    return `<div class="sec-wrap"><div class="sec-panel sec-empty"><div class="boot-spinner" style="margin:0 auto"></div><p>Güvenlik raporu yükleniyor…</p></div></div>`;
  }
  const resp = state.security || {};
  const report = resp.report || null;
  const scanning = !!resp.scanning;
  if (!report) {
    if (scanning) {
      return `<div class="sec-wrap">
        <div class="sec-panel sec-empty sec-scanning-empty">
          <div class="sec-empty-ic">${icon('shield', 30)}</div>
          <h3>Güvenlik taraması sürüyor</h3>
          <p>Ana makine paketleri, konteyner imajları ve açık portlar taranıyor. İlk tarama Trivy veritabanını indirdiği için birkaç dakika sürebilir.</p>
          ${progressHTML(resp)}
        </div>
      </div>`;
    }
    return `<div class="sec-wrap">
      <div class="sec-panel sec-empty">
        <div class="sec-empty-ic">${icon('shield', 30)}</div>
        <h3>Henüz güvenlik taraması yok</h3>
        <p>Ana makine paketlerini, konteyner imajlarını ve açık portları tarayıp risk raporu oluştur.</p>
        ${resp.scan_error ? `<div class="sec-inline-error">${icon('info', 14)} Son tarama başarısız: ${esc(resp.scan_error)}</div>` : ''}
        <button type="button" class="btn btn-primary" data-sec-scan>${icon('play', 15)} Taramayı başlat</button>
        <div class="sec-muted sec-small">${icon('info', 12)} Tarama yalnız okuma yapar; güncelleme veya yeniden başlatma başlatmaz.</div>
      </div>
    </div>`;
  }
  const band = bandMeta(report.risk_band);
  const scanned = report.scanned_at ? new Date(report.scanned_at).getTime() : 0;
  const stale = scanned > 0 && Date.now() - scanned > 24 * 3600 * 1000;
  return `
    <div class="sec-wrap">
      <section class="sec-hero">
        <div class="sec-hero-row">
          <div class="sec-hero-title">
            <div class="sec-hero-ic sec-hero-ic-${band.cls}">${icon('shield', 24)}</div>
            <div>
              <h2>Güvenlik Merkezi</h2>
              <p>Ana makine paketleri, konteyner imajları ve açık portlar tek raporda.</p>
            </div>
          </div>
          <div class="sec-hero-actions">
            <button type="button" class="btn btn-ghost btn-icon" id="btn-sec-refresh" title="Raporu yenile" aria-label="Raporu yenile" ${scanning ? 'disabled' : ''}>${icon('refresh', 16)}</button>
            <button type="button" class="btn btn-primary sec-scan-btn" id="btn-sec-scan" ${scanning ? 'disabled' : ''}>${scanning ? `<span class="sec-spin"></span> Taranıyor…` : `${icon(report ? 'refresh' : 'play', 15)} ${report ? 'Yeniden tara' : 'Taramayı başlat'}`}</button>
          </div>
        </div>
        <div class="sec-meta-row">
          <span>${icon('clock', 13)} Son tarama: <strong>${esc(fmtWhen(report.scanned_at))}</strong></span>
          <span>${icon('activity', 13)} ${esc(fmtDuration(report.duration_ms))}</span>
          <span>${icon('shield', 13)} Trivy ${report.trivy?.available ? esc(report.trivy.version || 'Hazır') : 'yok'}</span>
          ${stale ? `<span class="sec-stale">${icon('info', 12)} 24 saatten eski</span>` : ''}
          ${(report.history || []).length >= 2 ? `<span>${icon('activity', 13)} ${report.history.length} tarama geçmişi</span>` : ''}
        </div>
        ${scanning ? progressHTML(resp) : ''}
        ${resp.scan_error ? `<div class="sec-inline-error sec-inline-error-top">${icon('info', 14)} ${esc(resp.scan_error)}</div>` : ''}
      </section>
      ${renderReport(report, resp)}
    </div>`;
}

function refreshFindingsResults() {
  const host = document.getElementById('sec-findings-results');
  const report = state.security?.report;
  if (!host || !report) return;
  host.innerHTML = findingsResultsHTML(report, filteredFindings(report));
  const count = host.querySelector('.sec-result-meta strong');
  if (count) count.textContent = fmtCount(filteredFindings(report).length);
}

function scheduleSecPoll(delay = 1000) {
  if (secPollTimer) return;
  secPollTimer = setTimeout(() => {
    secPollTimer = null;
    pollSecurityScan();
  }, delay);
}

// kickSecPoll: bağlantı geri gelince (ekran açılması, ağ dönüşü) beklemedeki
// zamanlayıcıyı atlayıp hemen sorgular.
function kickSecPoll(delay = 0) {
  if (secPollTimer) {
    clearTimeout(secPollTimer);
    secPollTimer = null;
  }
  scheduleSecPoll(delay);
}

let secWakeBound = false;

function bindSecurityWake() {
  if (secWakeBound) return;
  secWakeBound = true;
  const wake = () => {
    if (document.hidden || !isWinVisible('security') || !state.security?.scanning) return;
    kickSecPoll(0);
  };
  document.addEventListener('visibilitychange', wake);
  window.addEventListener('online', wake);
  window.addEventListener('pageshow', wake);
}

async function pollSecurityScan() {
  if (!isWinVisible('security')) return;
  try {
    const data = await api('/api/security/report');
    const wasScanning = !!state.security?.scanning;
    state.security = data;
    state.securityError = '';
    state.securityLoaded = true;
    if (data.scanning) {
      applyProgressDOM(data);
      scheduleSecPoll(1200);
      return;
    }
    render();
    if (wasScanning && !data.scan_error) toast('Güvenlik taraması tamamlandı');
  } catch (err) {
    // Ekran kapanınca telefon ağı/isteği kesebilir; sunucudaki tarama sürer.
    // Tarama sürerken tek bir başarısız sorguyu "tarama bitti" diye yorumlama:
    // son durumu koru ve biraz sonra yeniden dene.
    if (state.security?.scanning && state.authenticated) {
      scheduleSecPoll(2500);
      return;
    }
    state.security = { ...(state.security || {}), scanning: false };
    state.securityError = err.message || 'Güvenlik raporu yüklenemedi';
    state.securityLoaded = true;
    render();
  }
}

async function loadSecurityData(silent = false) {
  if (state.securityLoading) return;
  state.securityLoading = true;
  if (!silent) state.securityError = '';
  try {
    const data = await api('/api/security/report');
    state.security = data;
    state.securityLoaded = true;
    state.securityError = '';
    state.securityLoading = false;
    if (data.scanning) scheduleSecPoll(600);
    if (isWinVisible('security')) render();
  } catch (err) {
    state.securityLoading = false;
    state.securityLoaded = true;
    state.securityError = err.message || 'Güvenlik raporu yüklenemedi';
    if (isWinVisible('security')) render();
  }
}

async function startSecurityScan() {
  try {
    const res = await api('/api/security/scan', { method: 'POST' });
    state.security = {
      ...(state.security || {}),
      scanning: true,
      stage: res?.started ? 'Hazırlanıyor' : 'Taranıyor',
      progress: 2,
      detail: res?.started ? 'Tarama başlatılıyor…' : 'Devam eden tarama bekleniyor…',
      scan_error: '',
    };
    render();
    scheduleSecPoll(600);
  } catch (err) {
    toast(`Tarama başlatılamadı: ${err.message || 'bilinmeyen hata'}`, 'err');
  }
}

export function bindSecurityEvents() {
  bindSecurityWake();
  if (!isWinVisible('security')) {
    if (secPollTimer) {
      clearTimeout(secPollTimer);
      secPollTimer = null;
    }
    return;
  }
  if (!state.securityLoaded && !state.securityLoading) {
    loadSecurityData();
    return;
  }
  if (state.security?.scanning) scheduleSecPoll(800);

  const wrap = document.querySelector('.sec-wrap');
  if (!wrap) return;

  wrap.addEventListener('toggle', (e) => {
    const d = e.target;
    if (!d?.classList?.contains('sec-finding')) return;
    const key = d.dataset.secKey;
    if (!key) return;
    if (d.open) openSecFindings.add(key);
    else openSecFindings.delete(key);
  }, true);

  wrap.addEventListener('click', (e) => {
    const jump = e.target.closest('[data-sec-jump]');
    if (jump) {
      state.securityTab = 'findings';
      state.securitySeverity = jump.dataset.secJump || 'ALL';
      state.securitySource = 'all';
      state.securityImageFilter = '';
      state.securityQuery = '';
      state.securityFixableOnly = false;
      state.securityLimit = 40;
      render();
      return;
    }
    const action = e.target.closest('[data-sec-action]');
    if (action) {
      const act = action.dataset.secAction;
      if (act === 'fixable') {
        state.securityTab = 'findings';
        state.securitySeverity = 'ALL';
        state.securitySource = 'all';
        state.securityImageFilter = '';
        state.securityQuery = '';
        state.securityFixableOnly = true;
        state.securityLimit = 40;
        render();
      }
      return;
    }
    const tab = e.target.closest('[data-sec-tab]');
    if (tab) {
      state.securityTab = tab.dataset.secTab || 'overview';
      render();
      return;
    }
    const sev = e.target.closest('[data-sec-sev]');
    if (sev) {
      state.securitySeverity = sev.dataset.secSev || 'ALL';
      state.securityLimit = 40;
      render();
      return;
    }
    const source = e.target.closest('[data-sec-source]');
    if (source) {
      state.securitySource = source.dataset.secSource || 'all';
      if (state.securitySource !== 'image') state.securityImageFilter = '';
      state.securityLimit = 40;
      render();
      return;
    }
    const imageOpen = e.target.closest('[data-sec-image-open]');
    if (imageOpen) {
      state.securityTab = 'findings';
      state.securitySource = 'image';
      state.securityImageFilter = imageOpen.dataset.secImageOpen || '';
      state.securitySeverity = 'ALL';
      state.securityQuery = '';
      state.securityFixableOnly = false;
      state.securityLimit = 40;
      render();
      return;
    }
    const port = e.target.closest('[data-sec-port]');
    if (port) {
      state.securityPortFilter = port.dataset.secPort || 'any';
      render();
      return;
    }
    if (e.target.closest('[data-sec-more]')) {
      state.securityLimit = Math.max(20, Number(state.securityLimit) || 40) + 50;
      refreshFindingsResults();
      return;
    }
    if (e.target.closest('[data-sec-clear-fixable]')) {
      state.securityFixableOnly = false;
      state.securityLimit = 40;
      render();
      return;
    }
    if (e.target.closest('#btn-sec-scan, [data-sec-scan]')) {
      if (!state.security?.scanning) startSecurityScan();
      return;
    }
    if (e.target.closest('#btn-sec-refresh')) {
      loadSecurityData(true);
      return;
    }
    if (e.target.closest('#btn-sec-retry')) {
      state.securityError = '';
      state.securityLoaded = false;
      render();
      return;
    }
  });

  const search = document.getElementById('sec-search');
  if (search) {
    search.addEventListener('input', () => {
      state.securityQuery = search.value;
      state.securityLimit = 40;
      refreshFindingsResults();
    });
  }
  const imgSel = document.getElementById('sec-image-select');
  if (imgSel) {
    imgSel.addEventListener('change', () => {
      state.securityImageFilter = imgSel.value;
      state.securityLimit = 40;
      render();
    });
  }
}
