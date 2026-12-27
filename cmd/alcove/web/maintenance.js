import { api, closeModal, confirmDialog, render, showModal, toast } from "./app.js?v=pkg217";
import { esc, state, uiLocale } from "./state.js?v=pkg217";
import { icon } from "/icons.js?v=pkg217";

// Preserve disclosure state across silent/auto refreshes.
const openMaintDetails = new Set();
const AUTO_REFRESH_MS = 60000;
let autoRefreshTimer = null;
function detailOpenAttr(key) {
  return openMaintDetails.has(key) ? ' open' : '';
}
function detailKey(key) {
  return `data-maint-key="${esc(key)}"`;
}

function fmtWhen(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return esc(iso);
  return d.toLocaleString(uiLocale(), { day: '2-digit', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' });
}

function shortHash(h, n = 10) {
  if (!h) return '—';
  return h.length > n ? h.slice(0, n) + '…' : h;
}

function sevBadge(sev) {
  const map = {
    ok: ['ok', 'Uygun'], info: ['', 'Bilgi'], warn: ['warn', 'Dikkat'], high: ['err', 'Yüksek'], error: ['err', 'Hata'],
    CRITICAL: ['err', 'Kritik'], HIGH: ['err', 'Yüksek'], MEDIUM: ['warn', 'Orta'], LOW: ['', 'Düşük'], UNKNOWN: ['', 'Bilinmiyor'],
  };
  const [cls, label] = map[sev] || ['', String(sev || '—')];
  return `<span class="badge ${cls}">${esc(label)}</span>`;
}

function maintTabCount(id, m) {
  if (!m) return null;
  const b = m.backup || {};
  if (id === 'backup') {
    const n = (b.apps || []).length;
    const warn = !!(b.error || (b.missing_count || 0) > 0 || (b.sources || []).some((src) => src.enabled && !src.ok));
    return n ? { n, warn } : null;
  }
  if (id === 'sources') {
    const list = state.maintenanceSources?.sources || b.sources || [];
    if (!list.length) return null;
    return { n: list.length, warn: list.some((src) => src.enabled && !src.ok) };
  }
  return null;
}

function maintHeader(m) {
  const updated = m?.checked_at || state.maintenance?.checked_at;
  const stamp = updated ? fmtWhen(updated) : '';
  return `
    <div class="settings-head maint-head">
      <div class="maint-title">
        <h2>Bakım Merkezi</h2>
        <span class="cell-sub">Yedek, Git karşılaştırması ve kaynaklar</span>
      </div>
      <div class="maint-head-actions">
        <span class="cell-sub maint-updated" id="maint-updated" title="Bu ekran açıkken 60 saniyede bir yenilenir">${icon('clock', 13)} ${state.maintenanceLoading ? 'Yenileniyor…' : (stamp ? `Son güncelleme: ${esc(stamp)} · otomatik` : 'Otomatik yenileme açık')}</span>
        <button type="button" class="btn btn-sm" id="btn-maint-refresh" ${state.maintenanceLoading ? 'disabled' : ''}>${icon('refresh', 14)} ${state.maintenanceLoading ? 'Yükleniyor...' : 'Yenile'}</button>
      </div>
    </div>
    <div class="pills maint-tabs" role="tablist" aria-label="Bakım bölümleri">
      ${[
        ['backup', 'Yedek & Geri Dönüş', 'layers', 'Yedek'],
        ['git', 'Git Compose', 'external', 'Git Compose'],
        ['sources', 'Kaynaklar', 'database', 'Kaynaklar'],
      ].map(([id, label, ic, short]) => {
        const cnt = maintTabCount(id, m);
        return `<button type="button" role="tab" aria-selected="${state.maintenanceTab === id}" aria-label="${esc(label)}" title="${esc(label)}" class="pill ${state.maintenanceTab === id ? 'active' : ''}" data-maint-tab="${id}">${icon(ic, 14)} <span class="maint-tab-label"><span class="maint-tab-long">${esc(label)}</span><span class="maint-tab-short">${esc(short)}</span></span>${cnt ? `<span class="maint-tab-count ${cnt.warn ? 'warn' : ''}" aria-hidden="true">${cnt.n}</span>` : ''}</button>`;
      }).join('')}
    </div>`;
}

function renderBackupSection(m) {
  const b = m.backup || {};
  const apps = b.apps || [];
  const repos = b.repos || [];
  const sources = b.sources || [];
  const enabledSources = sources.filter((s) => s.enabled);
  const healthy = enabledSources.filter((s) => s.ok).length;
  const missing = b.missing_count || 0;
  const sourceChips = sources.length
    ? sources.map((s) => {
      const cls = !s.enabled ? 'muted' : (s.ok ? 'ok' : 'err');
      const stateText = !s.enabled ? 'devre dışı' : (s.ok ? `${s.repo_count || 0} depo · ${s.snapshot_count || 0} snapshot` : 'erişilemedi');
      return `<span class="maint-source ${cls}" ${s.error ? `title="${esc(s.error)}"` : ''}>${icon(s.type === 'backrest' ? 'layers' : 'database', 13)} <strong>${esc(s.name)}</strong><span>${esc(s.type)} · ${esc(stateText)}</span></span>`;
    }).join('')
    : '<span class="cell-sub">Kaynak tanımlı değil.</span>';
  const sourceErrors = sources.filter((s) => s.enabled && !s.ok && s.error);
  return `
    <section class="panel panel-pad maint-summary">
      <div class="maint-summary-grid">
        <div class="maint-stat ${enabledSources.length ? (healthy === enabledSources.length ? 'is-ok' : 'is-warn') : 'is-muted'}">
          <div class="maint-stat-head"><span class="maint-stat-ic">${icon('database', 15)}</span><span class="cell-sub">Yedek kaynağı</span></div>
          <strong>${enabledSources.length ? `${healthy}/${enabledSources.length} sağlıklı` : 'Tanımlı değil'}</strong>
          <span class="cell-sub">${enabledSources.length ? 'Kaynak başına durum aşağıda' : 'Kaynaklar sekmesinden ekleyin'}</span>
        </div>
        <div class="maint-stat ${missing ? 'is-warn' : 'is-ok'}">
          <div class="maint-stat-head"><span class="maint-stat-ic">${icon('layers', 15)}</span><span class="cell-sub">Eksik kapsam</span></div>
          <strong class="${missing ? 'maint-warn-text' : ''}">${missing} uygulama</strong>
          <span class="cell-sub">${missing ? 'Verisi kanıtlanmamış uygulama var' : 'Tüm uygulama verileri kapsanıyor'}</span>
        </div>
        <div class="maint-stat ${b.last_restore ? 'is-ok' : 'is-muted'}">
          <div class="maint-stat-head"><span class="maint-stat-ic">${icon('download', 15)}</span><span class="cell-sub">Son başarılı geri yükleme</span></div>
          <strong>${b.last_restore ? fmtWhen(b.last_restore.at) : 'Henüz yok'}</strong>
          <span class="cell-sub">${b.last_restore?.target ? esc(b.last_restore.target) : 'Ayrı hedefe geri yükleme geçmişi'}</span>
        </div>
      </div>
      ${b.error ? `<div class="maint-note maint-note-warn">${icon('info', 14)} ${esc(b.error)}</div>` : ''}
      ${sourceErrors.map((s) => `<div class="maint-note maint-note-warn">${icon('info', 14)} ${esc(s.name)}: ${esc(s.error)}</div>`).join('')}
      <div class="maint-source-row">${sourceChips}</div>
      ${repos.length ? `<div class="maint-repos">${repos.map((r) => `<span class="maint-repo"><strong>${esc(r.source_name || r.id)}</strong>${r.source_name ? ` / ${esc(r.id)}` : ''} · ${r.snapshot_count || 0} snapshot</span>`).join('')}</div>` : ''}
      <details class="maint-disclosure" ${detailKey('backup-info')}${detailOpenAttr('backup-info')}>
        <summary>Kapsam nasıl hesaplanır?</summary>
        <p class="cell-sub maint-copy">${esc(b.completeness_note || '')}</p>
      </details>
    </section>
    <div class="maint-list maint-apps">
      ${apps.length === 0 ? `<div class="panel panel-pad empty-state">Yönetilen uygulama yok.</div>` : apps.map((a) => {
        const mounts = a.mounts || [];
        const dataMounts = mounts.filter((x) => !x.excluded);
        const coveredCount = dataMounts.filter((x) => x.covered).length;
        const key = `app:${a.name}`;
        const serviceText = a.services?.length ? a.services.slice(0, 3).join(', ') + (a.services.length > 3 ? '…' : '') : '';
        const sourcesUsed = [...new Set(dataMounts.map((x) => x.source_name).filter(Boolean))];
        return `
        <details class="panel maint-card maint-app" ${detailKey(key)}${detailOpenAttr(key)}>
          <summary class="maint-app-summary">
            <span class="maint-app-title"><strong>${esc(a.name)}</strong>${a.app_id && a.app_id !== a.name ? ` <span class="cell-sub mono">${esc(a.app_id)}</span>` : ''}</span>
            <span class="maint-app-sub cell-sub">${dataMounts.length ? `${coveredCount}/${dataMounts.length} veri bağlaması` : 'Veri bağlaması yok'}${a.database ? ` · ${esc(a.database)}` : ''}${serviceText ? ` · ${esc(serviceText)}` : ''}</span>
            <span class="maint-badges">${a.database ? `<span class="badge">${esc(a.database)}</span>` : ''}<span class="badge ${a.covered ? 'ok' : 'warn'}">${a.covered ? 'Kapsandı' : 'Eksik'}</span></span>
          </summary>
          <div class="maint-app-body">
            <div class="maint-meta">
              ${a.services?.length ? `<span>Servisler: ${esc(a.services.join(', '))}</span>` : ''}
              <span>Compose: ${a.compose_covered ? 'yedekte' : 'kapsam dışı'}</span>
              ${sourcesUsed.length ? `<span>Kaynak: ${esc(sourcesUsed.join(', '))}</span>` : ''}
              ${a.images?.length ? `<span class="mono">${esc(a.images.join(' · '))}</span>` : ''}
            </div>
            ${a.database_note ? `<div class="maint-note maint-note-warn">${icon('info', 14)} ${esc(a.database_note)}</div>` : ''}
            ${mounts.length ? `<ul class="maint-mounts">${mounts.map((mt) => `
              <li>
                <div class="maint-mount-main">
                  <code>${esc(mt.destination || mt.source || '—')}</code>
                  ${mt.source ? `<span class="cell-sub mono">${esc(mt.source)}</span>` : ''}
                </div>
                <div class="maint-mount-side">
                  ${mt.source_name && sources.length > 1 ? `<span class="badge">${esc(mt.source_name)}</span>` : ''}
                  <span class="badge ${mt.excluded ? '' : (mt.covered ? 'ok' : 'warn')}" ${mt.excluded && mt.note ? `title="${esc(mt.note)}"` : ''}>${mt.excluded ? 'Veri değil' : (mt.covered ? 'Kapsandı' : 'Kapsam dışı')}</span>
                  ${mt.covered && mt.repo_id && mt.snapshot_id ? `<button type="button" class="btn btn-sm" data-maint-restore='${esc(JSON.stringify({ app: a.name, source: mt.source_id || '', source_name: mt.source_name || '', repo: mt.repo_id, snapshot: mt.snapshot_id, include: mt.source, destination: mt.destination }))}'>${icon('download', 13)} Geri yükle</button>` : ''}
                </div>
                <div class="cell-sub maint-mount-note">${esc(mt.note || '')}${mt.last_backup_at ? ` · ${fmtWhen(mt.last_backup_at)}` : ''}</div>
              </li>`).join('')}</ul>` : `<div class="cell-sub">Çalışan bağlama okunamadı; kapsam doğrulanamadı.</div>`}
            <div class="maint-foot cell-sub">${icon('key', 13)} ${esc(a.recovery_note || '')}</div>
          </div>
        </details>`;
      }).join('')}
    </div>`;
}

function renderUpdatesSection(m) {
  const u = m.updates || {};
  const items = u.items || [];
  const img = u.images || {};
  return `
    <section class="panel panel-pad maint-summary">
      <div class="maint-summary-grid">
        <div><span class="cell-sub">Güncelleme bekleyen proje</span><strong>${items.length}</strong></div>
        <div><span class="cell-sub">İmaj taraması</span><strong>${img.checked_at ? fmtWhen(img.checked_at) : 'Henüz yok'}</strong></div>
        <div><span class="cell-sub">Varsayılan kural</span><strong>Yalnız bildir</strong></div>
      </div>
      <p class="cell-sub maint-copy">Güncellemeler kendiliğinden uygulanmaz. Önce yedek kapsamı ve veri uyumluluğu kontrol edilir; uygulama sonrası yerel sağlık probu çalışır.</p>
      ${img.error ? `<div class="maint-note maint-note-warn">${icon('info', 14)} İmaj taraması: ${esc(img.error)}</div>` : ''}
    </section>
    <div class="maint-list">
      ${items.length === 0 ? `<div class="panel panel-pad empty-state">Güncelleme bekleyen proje yok.</div>` : items.map((it) => `
        <article class="panel panel-pad maint-card">
          <div class="maint-card-head">
            <div><strong>${esc(it.stack)}</strong> <span class="cell-sub">${esc(it.installed || '?')} → ${esc(it.recommended || '?')}</span></div>
            <div class="maint-badges">
              <span class="badge">${esc(it.policy === 'notify' ? 'Yalnız bildir' : it.policy)}</span>
              <span class="badge ${it.backup_ok ? 'ok' : 'warn'}">${it.backup_ok ? 'Yedek kapsandı' : 'Yedek kontrolü'}</span>
            </div>
          </div>
          <div class="maint-meta">
            <span>Etkilenen servisler: ${esc((it.affected_services || []).join(', ') || '—')}</span>
            ${it.catalog_changed ? '<span class="badge">Katalog sürümü</span>' : ''}
            ${it.digest_changed ? '<span class="badge">İmaj digest değişti</span>' : ''}
          </div>
          ${(it.images || []).map((im) => `<div class="cell-sub mono maint-image-line">${esc(im.service)} · ${esc(im.image)} · ${esc(shortHash(im.local_digest, 12))} → ${esc(shortHash(im.remote_digest, 12))}${im.error ? ' · ' + esc(im.error) : ''}</div>`).join('')}
          <div class="maint-note">${icon('info', 14)} ${esc(it.release_notes || 'Sürüm notu yayınlanmadı.')}</div>
          <div class="maint-note ${it.backup_ok ? '' : 'maint-note-warn'}">${icon('layers', 14)} ${esc(it.backup_note || 'Yedek durumu okunamadı')}${it.last_backup_at ? ` · son snapshot ${fmtWhen(it.last_backup_at)}` : ''}</div>
          ${it.data_warning ? `<div class="maint-note maint-note-warn">${icon('database', 14)} ${esc(it.data_warning)}</div>` : ''}
          <div class="maint-card-actions">
            <button type="button" class="btn btn-primary btn-sm" data-maint-update="${esc(it.stack)}">${icon('upload', 13)} Güncelle</button>
          </div>
        </article>`).join('')}
    </div>`;
}

function findingRows(list) {
  if (!list?.length) return `<div class="cell-sub">Bulgu yok.</div>`;
  const rank = { err: 0, warn: 1, info: 2, ok: 3 };
  const sorted = [...list].sort((a, b) => (rank[b.severity] ?? -1) - (rank[a.severity] ?? -1));
  return sorted.map((f) => {
    const key = `finding:${f.id}:${f.target || ''}`;
    return `
    <article class="maint-finding">
      <div class="maint-finding-head">
        ${sevBadge(f.severity)}
        <strong>${esc(f.title)}</strong>
        ${f.target ? `<span class="badge">${esc(f.target)}</span>` : ''}
      </div>
      <div class="cell-sub maint-finding-detail">${esc(f.detail)}</div>
      <details class="maint-disclosure maint-finding-more" ${detailKey(key)}${detailOpenAttr(key)}>
        <summary>Düzeltme ve doğrulama</summary>
        <div class="maint-fix"><span>Düzeltme:</span> ${esc(f.fix)}</div>
        <div class="maint-fix"><span>Doğrulama:</span> ${esc(f.verify)}</div>
      </details>
    </article>`;
  }).join('');
}

function renderSecuritySection(m) {
  const s = m.security || {};
  const h = s.host || {};
  const findings = [...(s.config || []), ...(s.account || [])];
  const securityUpdates = h.security_updates || [];
  const warnCount = findings.filter((f) => ['warn', 'err', 'error', 'high', 'HIGH', 'CRITICAL'].includes(f.severity)).length;
  const infoCount = findings.filter((f) => ['info', 'low', 'LOW', 'MEDIUM', 'UNKNOWN'].includes(f.severity)).length;
  const okCount = findings.filter((f) => ['ok', 'OK'].includes(f.severity)).length;
  return `
    <section class="panel panel-pad maint-summary">
      <div class="maint-summary-grid">
        <div class="maint-stat"><span class="cell-sub">İşletim sistemi</span><strong>${esc(h.os_name || 'Bilinmiyor')}</strong><span class="cell-sub">${esc([h.os_version, h.os_codename].filter(Boolean).join(' · '))}</span></div>
        <div class="maint-stat"><span class="cell-sub">Güvenlik güncellemesi</span><strong>${h.security_count || 0}</strong><span class="cell-sub">${esc(h.package_manager || '—')}${h.security_repo_present ? ' · güvenlik deposu var' : ' · güvenlik deposu görülmedi'}</span></div>
        <div class="maint-stat"><span class="cell-sub">Yeniden başlatma</span><strong>${h.reboot_required ? 'Bekliyor' : 'Gerekmiyor'}</strong><span class="cell-sub">${esc((h.reboot_packages || []).slice(0, 4).join(', ') || '')}</span></div>
      </div>
      <div class="maint-health-row">
        <span class="badge ${warnCount ? 'warn' : 'ok'}">${warnCount ? `${warnCount} dikkat` : 'Açık uyarı yok'}</span>
        ${infoCount ? `<span class="badge">${infoCount} bilgi</span>` : ''}
        ${okCount ? `<span class="badge ok">${okCount} uygun</span>` : ''}
        <span class="cell-sub">${findings.length} yapılandırma/hesap bulgusu</span>
      </div>
      ${h.error ? `<div class="maint-note maint-note-warn">${icon('info', 14)} ${esc(h.error)}</div>` : ''}
      <details class="maint-disclosure" ${detailKey('security-host-info')}${detailOpenAttr('security-host-info')}>
        <summary>Destek ve paket ayrıntıları</summary>
        <p class="cell-sub maint-copy">Destek durumu: ${esc(h.support_detail || 'Bilinmiyor')}</p>
        ${securityUpdates.length ? `<div class="maint-subblock"><strong>Bekleyen güvenlik paketleri (${securityUpdates.length})</strong><div class="maint-package-list">${securityUpdates.slice(0, 30).map((p) => `<span class="badge">${esc(p.name)} ${esc(p.old_version || '')} → ${esc(p.new_version || '')}</span>`).join('')}</div></div>` : ''}
        ${(s.notes || []).length ? (s.notes || []).map((n) => `<div class="cell-sub maint-copy">${esc(n)}</div>`).join('') : ''}
      </details>
    </section>

    <section class="maint-section">
      <h3 class="maint-h3">${icon('box', 16)} Uygulama imajları <span class="cell-sub maint-h3-note">${(s.images || []).length} imaj</span></h3>
      <div class="panel panel-pad maint-rows">
        ${(s.images || []).length === 0 ? `<div class="cell-sub">Konteyner imajı okunamadı.</div>` : (s.images || []).map((im) => `
          <div class="maint-row">
            <div class="maint-row-main">
              <strong>${esc(im.name)}</strong>
              <span class="cell-sub mono">${esc(im.image)}</span>
            </div>
            <div class="maint-badges">
              ${im.report ? `<span class="badge ${im.stale ? 'warn' : 'ok'}">${im.stale ? 'Rapor eski' : 'Rapor bağlı'}</span>` : `<span class="badge warn">Taranmadı</span>`}
            </div>
            ${im.report ? `<div class="cell-sub maint-row-wide">Rapor: ${esc(im.report_file || '')} · ${fmtWhen(im.created_at)} · ${im.total || 0} bulgu${im.stale ? ' · eski rapor güncel sayılmaz' : ''}
              <div class="maint-sev-row">${Object.entries(im.counts || {}).filter(([, n]) => n > 0).map(([k, n]) => `${sevBadge(k)} <span class="cell-sub">${n}</span>`).join(' ')}</div>
            </div>` : `<span class="cell-sub maint-row-wide">Yerel Trivy raporu yok; güvenlik açığı durumu bilinmiyor.</span>`}
          </div>`).join('')}
      </div>
    </section>

    ${(s.reports || []).some((r) => r.findings?.length) ? `<section class="maint-section">
      <h3 class="maint-h3">${icon('shield', 16)} Bulgular</h3>
      <div class="maint-list">
        ${(s.reports || []).map((r) => {
          const key = `report:${r.file || r.artifact || ''}`;
          return `
          <details class="panel maint-card maint-app" ${detailKey(key)}${detailOpenAttr(key)}>
            <summary class="maint-app-summary">
              <span class="maint-app-title"><strong>${esc(r.artifact || 'Rapor')}</strong> <span class="cell-sub mono">${esc(shortHash(r.image_id, 16))}</span></span>
              <span class="maint-app-sub cell-sub">${fmtWhen(r.created_at)}</span>
              <span class="maint-badges">${r.stale ? '<span class="badge warn">Eski</span>' : '<span class="badge ok">Güncel</span>'}</span>
            </summary>
            <div class="maint-app-body">
              <div class="cell-sub">Veri kaynağı: ${esc(r.file || '')} · ${fmtWhen(r.created_at)}</div>
              <ul class="maint-findings-list">${(r.findings || []).map((f) => `<li>${sevBadge(f.severity)} <strong>${esc(f.id)}</strong> <span class="cell-sub">${esc(f.package)}${f.installed_version ? ' ' + esc(f.installed_version) : ''}${f.fixed_version ? ' → ' + esc(f.fixed_version) : ''}</span>${f.title ? ` <span class="cell-sub">· ${esc(f.title)}</span>` : ''}</li>`).join('')}</ul>
            </div>
          </details>`;
        }).join('')}
      </div>
    </section>` : ''}

    <section class="maint-section">
      <h3 class="maint-h3">${icon('shield', 16)} Yapılandırma ve hesap</h3>
      <div class="panel panel-pad maint-rows maint-findings">${findingRows(findings)}</div>
    </section>`;
}

function renderSourcesSection() {
  if (state.maintenanceSourcesLoading && !state.maintenanceSources) {
    return `<div class="panel panel-pad cell-sub">${icon('refresh', 14)} Kaynaklar yükleniyor…</div>`;
  }
  if (!state.maintenanceSources) {
    return `<div class="panel panel-pad cell-sub">${state.maintenanceSourcesError ? `${icon('info', 14)} ${esc(state.maintenanceSourcesError)}` : 'Kaynaklar yüklenemedi.'} <button type="button" class="btn btn-sm" id="btn-maint-sources-retry">Tekrar dene</button></div>`;
  }
  const sources = state.maintenanceSources.sources || [];
  return `
    <section class="panel panel-pad maint-summary">
      <div class="maint-sources-head">
        <div>
          <strong>Yedek kaynakları</strong>
          <p class="cell-sub maint-copy">Backrest API veya Restic CLI. Kaynakların durumu ve kapsamı özet ekranında birleşir; parolalar sunucuda 0600 dosyada tutulur ve tekrar gösterilmez.</p>
        </div>
        <button type="button" class="btn btn-sm btn-primary" id="btn-maint-source-add">${icon('plus', 14)} Kaynak ekle</button>
      </div>
    </section>
    <details class="panel panel-pad maint-guide">
      <summary>Backrest nasıl kurulur? (5 adım)</summary>
      <ol class="maint-guide-steps">
        <li>Backrest'i konteyner olarak çalıştırın; yapılandırma ve restic deposu için iki kalıcı birim bağlayın (örnek komut: <code>docs/BACKUP.md</code>).</li>
        <li>Backrest arayüzünde (varsayılan <code>:9898</code>) bir depo (yerel/SFTP/S3) ve zamanlanmış görev oluşturun.</li>
        <li>Yedek kapsamına Alcove veri dizinini (<code>ALCOVE_DATA_DIR</code>) ve uygulama stack klasörlerini ekleyin; veritabanları için tutarlı dışa aktarım veya kontrollü duraklatma kullanın.</li>
        <li>Bu sayfadan <strong>Kaynak ekle → Backrest</strong>; adres ör. <code>http://127.0.0.1:9898</code>, kullanıcı/parola Backrest'tekiyle aynı.</li>
        <li>Geri dönüş provası: <code>restic restore --verify</code> ile ayrı bir hedefe geri yükleyin. Ayrıntı: <code>docs/BACKUP.md</code>.</li>
      </ol>
    </details>
    <div class="panel panel-pad maint-rows">
      ${sources.length === 0 ? `<div class="cell-sub">Kaynak tanımlı değil. Backrest veya Restic kaynağı ekleyin.</div>` : sources.map((src) => `
        <div class="maint-source-row-item">
          <div class="maint-row-main">
            <strong>${esc(src.name)}</strong>
            <span class="badge">${esc(src.type === 'backrest' ? 'Backrest' : 'Restic')}</span>
            <span class="badge ${src.enabled ? 'ok' : ''}">${src.enabled ? 'Etkin' : 'Kapalı'}</span>
          </div>
          <div class="cell-sub mono maint-source-value">${esc(src.type === 'backrest' ? (src.url || '—') : (src.repository || '—'))}${src.type === 'restic' ? ` · parola ${src.has_password ? 'kayıtlı' : 'yok'}` : ''}</div>
          <div class="maint-source-actions">
            <button type="button" class="btn btn-sm" data-maint-source-test="${esc(src.id)}">Test et</button>
            <button type="button" class="btn btn-sm" data-maint-source-edit="${esc(src.id)}">${icon('edit', 13)} Düzenle</button>
            <button type="button" class="btn btn-sm" data-maint-source-delete="${esc(src.id)}">${icon('trash', 13)} Kaldır</button>
          </div>
        </div>`).join('')}
    </div>`;
}

async function loadBackupSourcesConfig() {
  state.maintenanceSourcesLoading = true;
  state.maintenanceSourcesError = '';
  render();
  try {
    state.maintenanceSources = await api('/api/maintenance/sources');
  } catch (err) {
    state.maintenanceSourcesError = err.message || 'Kaynaklar yüklenemedi';
  } finally {
    state.maintenanceSourcesLoading = false;
    render();
  }
}

function openBackupSourceModal(src) {
  const isEdit = !!src;
  const type = src?.type || 'backrest';
  showModal(`${icon('database', 18)} ${isEdit ? 'Yedek kaynağını düzenle' : 'Yeni yedek kaynağı'}`, `
    <form id="maint-source-form" class="maint-source-form" autocomplete="off">
      <div class="form-grid-2">
        <label class="field"><span>Kaynak adı</span><input class="input" id="ms-name" maxlength="80" value="${esc(src?.name || '')}" placeholder="ör. Gece yedeği"></label>
        <label class="field"><span>Tür</span><select class="input" id="ms-type">
          <option value="backrest" ${type === 'backrest' ? 'selected' : ''}>Backrest (API)</option>
          <option value="restic" ${type === 'restic' ? 'selected' : ''}>Restic (CLI)</option>
        </select></label>
        <label class="field maint-field-wide" data-ms-for="backrest"><span>Backrest adresi</span><input class="input mono" id="ms-url" type="url" maxlength="512" value="${esc(src?.url || '')}" placeholder="http://127.0.0.1:9898"></label>
        <label class="field maint-field-wide" data-ms-for="restic"><span>Restic deposu</span><input class="input mono" id="ms-repo" maxlength="512" value="${esc(src?.repository || '')}" placeholder="/srv/restic-repo veya rest:https://..."></label>
        <label class="field" data-ms-for="restic"><span>Depo parolası</span><input class="input" id="ms-pass" type="password" maxlength="1024" autocomplete="new-password" placeholder="${esc(src?.has_password ? 'Kayıtlı parola korunur; değiştirmek için yaz' : 'Depo parolası (varsa)')}"></label>
        <label class="maint-check" data-ms-for="restic"><input type="checkbox" id="ms-clear"> <span>Kayıtlı parolayı temizle</span></label>
      </div>
      <div class="maint-source-modal-foot">
        <label class="maint-check"><input type="checkbox" id="ms-enabled" ${(!src || src.enabled) ? 'checked' : ''}> <span>Etkin</span></label>
        <p class="cell-sub">Restic ikilisi sunucuda kurulu olmalı. Kaynaklar yalnız yönetici tarafından yönetilir; kaldırma depodaki yedekleri silmez.</p>
      </div>
    </form>`,
    `<button type="button" class="btn btn-ghost" id="ms-cancel">Vazgeç</button><button type="submit" form="maint-source-form" class="btn btn-primary" id="ms-save">${icon('check', 14)} Kaydet</button>`, true);
  const form = document.getElementById('maint-source-form');
  const typeEl = document.getElementById('ms-type');
  const syncType = () => {
    for (const el of document.querySelectorAll('#maint-source-form [data-ms-for]')) {
      el.style.display = el.dataset.msFor === typeEl.value ? '' : 'none';
    }
  };
  typeEl.addEventListener('change', syncType);
  syncType();
  document.getElementById('ms-cancel')?.addEventListener('click', closeModal);
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    const typ = typeEl.value;
    const body = {
      id: src?.id || '',
      type: typ,
      name: document.getElementById('ms-name').value.trim(),
      enabled: document.getElementById('ms-enabled').checked,
      url: typ === 'backrest' ? document.getElementById('ms-url').value.trim() : '',
      repository: typ === 'restic' ? document.getElementById('ms-repo').value.trim() : '',
      password: typ === 'restic' ? document.getElementById('ms-pass').value : '',
      clear_password: typ === 'restic' ? document.getElementById('ms-clear').checked : false,
    };
    const save = document.getElementById('ms-save');
    if (save) save.disabled = true;
    try {
      await api('/api/maintenance/sources', { method: 'POST', body });
      closeModal();
      toast(isEdit ? 'Yedek kaynağı güncellendi' : 'Yedek kaynağı eklendi');
      state.maintenanceSources = null;
      await loadBackupSourcesConfig();
      await loadMaintenance(true);
    } catch (err) {
      toast(err.message || 'Kaynak kaydedilemedi', 'err');
      if (save) save.disabled = false;
    }
  });
  document.getElementById('ms-name')?.focus();
}

async function testBackupSource(id, btn) {
  const src = (state.maintenanceSources?.sources || []).find((s) => s.id === id);
  if (!src) return;
  const oldHTML = btn.innerHTML;
  btn.disabled = true;
  btn.textContent = 'Test ediliyor…';
  try {
    const res = await api('/api/maintenance/sources/test', {
      method: 'POST',
      body: {
        id: src.id,
        type: src.type,
        name: src.name,
        enabled: src.enabled,
        url: src.url || '',
        repository: src.repository || '',
        password: '',
        clear_password: false,
      },
    });
    if (res.ok) {
      toast(`Bağlantı tamam: ${res.summary?.repo_count || 0} depo · ${res.summary?.snapshot_count || 0} snapshot`);
    } else {
      toast(`Bağlantı başarısız: ${res.error || 'erişilemedi'}`, 'err');
    }
  } catch (err) {
    toast(err.message || 'Bağlantı testi başarısız', 'err');
  } finally {
    if (btn.isConnected) {
      btn.disabled = false;
      btn.innerHTML = oldHTML;
    }
  }
}

async function deleteBackupSource(src) {
  if (!src) return;
  const ok = await confirmDialog(`"${src.name}" yedek kaynağı kaldırılsın mı? Depodaki yedekler silinmez; yalnız Alcove bağlantısı kaldırılır.`, { title: 'Yedek kaynağını kaldır', confirmText: 'Kaldır', icon: 'trash' });
  if (!ok) return;
  try {
    await api(`/api/maintenance/sources/${encodeURIComponent(src.id)}`, { method: 'DELETE' });
    toast('Yedek kaynağı kaldırıldı');
    state.maintenanceSources = null;
    await loadBackupSourcesConfig();
    await loadMaintenance(true);
  } catch (err) {
    toast(err.message || 'Kaynak kaldırılamadı', 'err');
  }
}

function renderGitSection() {
  const stacks = state.stacks || [];
  const selected = state.maintenanceGitStack || '';
  if (!stacks.length) return `<div class="panel panel-pad empty-state">Yönetilen proje yok.</div>`;
  const g = state.maintenanceGit;
  const cur = g && g.link ? g.link : {};
  return `
    <section class="panel panel-pad maint-summary">
      <div class="maint-summary-grid">
        <div><span class="cell-sub">Seçili proje</span>
          <select class="input input-sm" id="maint-git-stack" aria-label="Git karşılaştırması yapılacak proje">
            <option value="">Proje seç…</option>
            ${stacks.map((st) => `<option value="${esc(st.name)}" ${st.name === selected ? 'selected' : ''}>${esc(st.name)}</option>`).join('')}
          </select>
        </div>
        <div><span class="cell-sub">Okuma modeli</span><strong>Salt okunur</strong><span class="cell-sub">Yalnız seçilen Compose dosyası okunur</span></div>
        <div><span class="cell-sub">Durum</span><strong>${g ? esc(g.status_label || '—') : 'Proje seç'}</strong></div>
      </div>
      <p class="cell-sub maint-copy">Git bağlantısı çalışan uygulamanın yerine geçmez; erişilemezse uygulama çalışmaya devam eder. Aynı kayıt ikinci kez dağıtım başlatmaz. Gizli değerler farkta maskelenir.</p>
    </section>
    ${!selected ? '' : state.maintenanceGitLoading ? `<div class="panel panel-pad empty-state"><div class="boot-spinner" style="margin:0 auto"></div></div>` : `
      <section class="panel panel-pad maint-card">
        <div class="maint-card-head"><strong>${esc(selected)} · Git bağlantısı</strong>${g?.link ? `<span class="badge">${esc(g.link.provider)}</span>` : `<span class="badge">Bağlı değil</span>`}</div>
        <form id="maint-git-form" class="maint-form">
          <label class="field"><span>Sağlayıcı</span><select class="input" id="maint-git-provider">
            ${['github', 'gitlab', 'gitea'].map((p) => `<option value="${p}" ${((cur.provider || 'github') === p) ? 'selected' : ''}>${p === 'github' ? 'GitHub' : p === 'gitlab' ? 'GitLab' : 'Gitea'}</option>`).join('')}
          </select></label>
          <label class="field maint-field-wide"><span>Depo adresi</span><input class="input mono" id="maint-git-url" type="url" required placeholder="https://github.com/kullanici/depo" value="${esc(cur.url || '')}" /></label>
          <label class="field"><span>Dal</span><input class="input mono" id="maint-git-branch" required value="${esc(cur.branch || 'main')}" /></label>
          <label class="field"><span>Alt dizin</span><input class="input mono" id="maint-git-subdir" placeholder="apps/proje (isteğe bağlı)" value="${esc(cur.subdir || '')}" /></label>
          <label class="field"><span>Compose dosyası</span><input class="input mono" id="maint-git-file" required value="${esc(cur.file || 'compose.yaml')}" /></label>
          <div class="maint-card-actions">
            <button type="submit" class="btn btn-primary btn-sm">${icon('link', 13)} Bağla ve karşılaştır</button>
            ${g?.link ? `<button type="button" class="btn btn-sm" id="btn-git-compare">${icon('refresh', 13)} Yeniden karşılaştır</button><button type="button" class="btn btn-sm" id="btn-git-delete">${icon('trash', 13)} Bağlantıyı kaldır</button>` : ''}
          </div>
        </form>
        ${g?.local_error ? `<div class="maint-note maint-note-warn">${icon('info', 14)} ${esc(g.local_error)}</div>` : ''}
        ${g?.remote_error ? `<div class="maint-note maint-note-warn">${icon('info', 14)} ${esc(g.remote_error)}</div>` : ''}
        ${g?.remote_error ? '' : g ? `
          <div class="maint-git-cmp">
            <div class="maint-meta"><span>Durum: <strong>${esc(g.status_label || '')}</strong></span><span>Depo commit: <span class="mono">${esc(shortHash(g.remote_commit, 14))}</span></span></div>
            <div class="maint-meta"><span>Yerel: <span class="mono">${esc(shortHash(g.local_hash, 14))}</span></span><span>Depo: <span class="mono">${esc(shortHash(g.remote_hash, 14))}</span></span><span>Uygulanan: <span class="mono">${esc(shortHash(g.applied_hash, 14))}</span></span></div>
            <div class="maint-badges">${g.local_changed ? '<span class="badge warn">Yerel değişiklik</span>' : ''}${g.remote_changed ? '<span class="badge">Depo değişikliği</span>' : ''}</div>
            ${g.can_apply ? `<div class="maint-card-actions"><button type="button" class="btn btn-primary btn-sm" id="btn-git-apply">${icon('download', 13)} Depodaki sürümü uygula</button>${(g.link?.history || []).some((x) => x.action === 'apply' && x.prev_hash) ? `<button type="button" class="btn btn-sm" id="btn-git-rollback">${icon('refresh', 13)} Önceki sürüme dön</button>` : ''}</div>` : ''}
            ${g.status === 'both_changed' || g.status === 'local_changed' ? `<div class="maint-note maint-note-warn">${icon('info', 14)} Yerel değişiklik varken depodaki sürüm uygulanmaz; önce yerel farkı incele.</div>` : ''}
            ${(g.diff || []).length ? `<details class="maint-diff-wrap" ${(g.diff || []).length <= 30 ? 'open' : ''}><summary>Fark (${esc(g.diff.length)} satır, gizli değerler maskeli)</summary><pre class="maint-diff">${g.diff.map((line) => `<span class="${line.startsWith('+') ? 'maint-diff-add' : line.startsWith('-') ? 'maint-diff-del' : 'maint-diff-ctx'}">${esc(line)}</span>`).join('\n')}</pre></details>` : '<div class="cell-sub">Fark yok.</div>'}
            <div class="cell-sub maint-copy">${esc(g.secret_note || '')}</div>
            ${(g.link?.history || []).length ? `<details class="maint-history"><summary>İşlem geçmişi (${esc(g.link.history.length)})</summary><ul>${g.link.history.slice().reverse().map((h) => `<li>${fmtWhen(h.at)} · ${esc(h.action)}${h.commit ? ` · <span class="mono">${esc(shortHash(h.commit, 12))}</span>` : ''}${h.note ? ` · ${esc(h.note)}` : ''}</li>`).join('')}</ul></details>` : ''}
          </div>` : ''}
      </section>`}`;
}

export function renderMaintenancePanel() {
  const err = state.maintenanceError;
  if (!state.maintenance) {
    if (err) return `${maintHeader({})}<div class="panel panel-pad empty-state">${icon('info', 16)} ${esc(err)}<div class="maint-card-actions"><button class="btn btn-sm" id="btn-maint-refresh">Yeniden dene</button></div></div>`;
    return `${maintHeader({})}<div class="panel panel-pad empty-state"><div class="boot-spinner" style="margin:0 auto"></div><p>Bakım verileri yükleniyor…</p></div>`;
  }
  const m = state.maintenance;
  let body = '';
  const tab = ['backup', 'git', 'sources'].includes(state.maintenanceTab) ? state.maintenanceTab : 'backup';
  if (tab === 'sources') body = renderSourcesSection();
  else if (tab === 'git') body = renderGitSection();
  else body = renderBackupSection(m);
  return `${maintHeader(m)}${err ? `<div class="maint-note maint-note-warn">${icon('info', 14)} ${esc(err)}</div>` : ''}${body}`;
}

export async function loadMaintenance(force = false, opts = {}) {
  if (state.maintenanceLoading) return;
  const silent = opts.silent === true;
  state.maintenanceLoading = true;
  state.maintenanceError = '';
  if (force) state.maintenance = null;
  if (silent) {
    const stamp = document.getElementById('maint-updated');
    if (stamp) stamp.textContent = 'Yenileniyor…';
    const btn = document.getElementById('btn-maint-refresh');
    if (btn) btn.disabled = true;
  } else {
    render();
  }
  try {
    state.maintenance = await api(`/api/maintenance/overview${force ? '?refresh=1' : ''}`);
  } catch (err) {
    state.maintenanceError = err.message || 'Bakım verileri yüklenemedi';
  } finally {
    state.maintenanceLoading = false;
    render();
  }
}

async function loadGitCompare() {
  const name = state.maintenanceGitStack;
  if (!name || state.maintenanceGitLoading) return;
  state.maintenanceGitLoading = true;
  render();
  try {
    state.maintenanceGit = await api(`/api/stacks/${encodeURIComponent(name)}/git`);
  } catch (err) {
    toast(err.message || 'Git karşılaştırması okunamadı', 'err');
    state.maintenanceGit = null;
  } finally {
    state.maintenanceGitLoading = false;
    render();
  }
}

function openRestoreModal(payload) {
  let info;
  try { info = JSON.parse(payload); } catch { return; }
  if (!info.repo || !info.snapshot || !info.include) return toast('Bu bağlantı için snapshot bilgisi yok', 'err');
  showModal(
    `${icon('download', 18)} ${esc(info.app || '')} — ayrı hedefe geri yükle`,
    `
      <p>Seçilen snapshot <span class="mono">${esc(info.snapshot)}</span> şu yoldan <strong>ayrı ve boş</strong> bir hedefe çıkarılır: <code>${esc(info.include)}</code>.</p>
      <div class="maint-note maint-note-warn">${icon('info', 14)} Etkin veri ezilmez. Hedef mevcut dolu bir klasörse istek reddedilir; üzerine yazmak ayrı bir karardır.</div>
      <div class="form-grid-2">
        <div class="field maint-field-wide"><label for="maint-restore-target">Hedef klasör (mutlak, boş)</label><input class="input mono" id="maint-restore-target" placeholder="/srv/geri-yukleme-testi" autocomplete="off" /></div>
        <div class="field"><label for="maint-restore-pass">Yönetici parolası</label><input class="input" id="maint-restore-pass" type="password" autocomplete="current-password" /></div>
      </div>
      <p class="cell-sub">Geri yükleme yerel restic ile yapılır ve başarılı/başarısız sonuç kayda geçer. Parola sunucuda yalnız doğrulama için kullanılır, kaydedilmez.</p>`,
    `<button type="button" class="btn btn-ghost" id="maint-restore-cancel">Vazgeç</button>
     <button type="button" class="btn btn-primary" id="maint-restore-go">${icon('download', 14)} Ayrı hedefe geri yükle</button>`,
    true,
  );
  document.getElementById('maint-restore-cancel')?.addEventListener('click', closeModal);
  const go = document.getElementById('maint-restore-go');
  go?.addEventListener('click', async () => {
    const target = document.getElementById('maint-restore-target')?.value.trim();
    const password = document.getElementById('maint-restore-pass')?.value || '';
    if (!target || !password) return toast('Hedef klasör ve yönetici parolası gerekli', 'err');
    go.disabled = true;
    go.textContent = 'Geri yükleniyor...';
    try {
      const res = await api('/api/maintenance/restore', { method: 'POST', body: { password, source_id: info.source || '', repo_id: info.repo, snapshot_id: info.snapshot, include: info.include, target } });
      closeModal();
      toast(`Geri yükleme tamamlandı: ${res.restore?.target || target}`);
      await loadMaintenance(true);
    } catch (err) {
      toast(err.message || 'Geri yükleme başarısız', 'err');
      go.disabled = false;
      go.textContent = 'Ayrı hedefe geri yükle';
    }
  });
  document.getElementById('maint-restore-target')?.focus();
}

export function bindMaintenanceEvents() {
  if (autoRefreshTimer) {
    clearInterval(autoRefreshTimer);
    autoRefreshTimer = null;
  }
  if (state.settingsTab !== 'maintenance' || !state.isAdmin) return;
  document.querySelectorAll('details[data-maint-key]').forEach((d) => {
    d.addEventListener('toggle', () => {
      if (d.open) openMaintDetails.add(d.dataset.maintKey);
      else openMaintDetails.delete(d.dataset.maintKey);
    });
  });
  if (!state.maintenance && !state.maintenanceLoading && !state.maintenanceError) loadMaintenance();
  document.querySelectorAll('[data-maint-tab]').forEach((b) => b.addEventListener('click', () => {
    state.maintenanceTab = b.dataset.maintTab;
    if (state.maintenanceTab === 'git') {
      if (!state.maintenanceGitStack && state.stacks?.length) state.maintenanceGitStack = state.stacks[0].name;
      if (state.maintenanceGitStack && state.maintenanceGit?.stack !== state.maintenanceGitStack) loadGitCompare();
      else render();
    } else if (state.maintenanceTab === 'sources') {
      if (!state.maintenanceSources && !state.maintenanceSourcesLoading) loadBackupSourcesConfig();
      else render();
    } else render();
  }));
  document.getElementById('btn-maint-refresh')?.addEventListener('click', async () => {
    if (state.maintenanceTab === 'git') await loadGitCompare();
    else if (state.maintenanceTab === 'sources') { await loadBackupSourcesConfig(); await loadMaintenance(true); }
    else await loadMaintenance(true);
  });
  document.getElementById('btn-maint-sources-retry')?.addEventListener('click', () => loadBackupSourcesConfig());
  document.getElementById('btn-maint-source-add')?.addEventListener('click', () => openBackupSourceModal(null));
  document.querySelectorAll('[data-maint-source-edit]').forEach((b) => b.addEventListener('click', () => {
    const src = (state.maintenanceSources?.sources || []).find((s) => s.id === b.dataset.maintSourceEdit);
    if (src) openBackupSourceModal(src);
  }));
  document.querySelectorAll('[data-maint-source-test]').forEach((b) => b.addEventListener('click', () => testBackupSource(b.dataset.maintSourceTest, b)));
  document.querySelectorAll('[data-maint-source-delete]').forEach((b) => b.addEventListener('click', () => {
    const src = (state.maintenanceSources?.sources || []).find((s) => s.id === b.dataset.maintSourceDelete);
    if (src) deleteBackupSource(src);
  }));
  if (state.maintenanceTab !== 'git') {
    autoRefreshTimer = setInterval(async () => {
      if (document.visibilityState !== 'visible' || state.maintenanceLoading) return;
      if (state.settingsTab !== 'maintenance' || state.maintenanceTab === 'git') return;
      if (document.getElementById('modal-root')?.children.length) return;
      const ae = document.activeElement;
      if (ae && ['INPUT', 'TEXTAREA', 'SELECT'].includes(ae.tagName)) return;
      await loadMaintenance(false, { silent: true });
    }, AUTO_REFRESH_MS);
  }
  document.querySelectorAll('[data-maint-restore]').forEach((b) => b.addEventListener('click', () => openRestoreModal(b.dataset.maintRestore)));
  document.querySelectorAll('[data-maint-update]').forEach((b) => b.addEventListener('click', async () => {
    const name = b.dataset.maintUpdate;
    if (!name) return;
    const ok = await confirmDialog(`${name} güncellenecek. Önce yedek kapsamı ve veri uyumluluğu kontrol edilmeli; güncelleme sonrası yerel sağlık probu çalışır.`, { title: 'Uygulamayı güncelle', confirmText: 'Güncelle', cancelText: 'Vazgeç', icon: 'upload' });
    if (!ok) return;
    b.disabled = true;
    b.textContent = 'Güncelleniyor...';
    try {
      const res = await api(`/api/stacks/${encodeURIComponent(name)}/update`, { method: 'POST' });
      const v = res.verification;
      toast(v?.label ? `Güncelleme sonrası: ${v.label}` : 'Güncelleme tamamlandı');
      await loadMaintenance(true);
    } catch (err) {
      toast(err.message || 'Güncelleme başarısız', 'err');
      b.disabled = false;
      b.textContent = 'Güncelle';
    }
  }));
  document.getElementById('maint-git-stack')?.addEventListener('change', (e) => {
    state.maintenanceGitStack = e.target.value || '';
    state.maintenanceGit = null;
    if (state.maintenanceGitStack) loadGitCompare(); else render();
  });
  document.getElementById('maint-git-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const name = state.maintenanceGitStack;
    if (!name) return;
    const body = {
      provider: document.getElementById('maint-git-provider')?.value || 'github',
      url: document.getElementById('maint-git-url')?.value.trim() || '',
      branch: document.getElementById('maint-git-branch')?.value.trim() || 'main',
      subdir: document.getElementById('maint-git-subdir')?.value.trim() || '',
      file: document.getElementById('maint-git-file')?.value.trim() || 'compose.yaml',
    };
    try {
      state.maintenanceGit = await api(`/api/stacks/${encodeURIComponent(name)}/git`, { method: 'PUT', body });
      toast('Git bağlantısı kaydedildi ve karşılaştırıldı');
      render();
    } catch (err) { toast(err.message || 'Git bağlantısı kaydedilemedi', 'err'); }
  });
  document.getElementById('btn-git-compare')?.addEventListener('click', () => loadGitCompare());
  document.getElementById('btn-git-delete')?.addEventListener('click', async () => {
    const name = state.maintenanceGitStack;
    if (!name) return;
    const ok = await confirmDialog('Git bağlantısı kaldırılsın mı? Yerel Compose dosyasına dokunulmaz.', { title: 'Bağlantıyı kaldır', confirmText: 'Kaldır', icon: 'trash' });
    if (!ok) return;
    try {
      await api(`/api/stacks/${encodeURIComponent(name)}/git`, { method: 'DELETE' });
      state.maintenanceGit = await api(`/api/stacks/${encodeURIComponent(name)}/git`);
      toast('Git bağlantısı kaldırıldı');
      render();
    } catch (err) { toast(err.message || 'Bağlantı kaldırılamadı', 'err'); }
  });
  document.getElementById('btn-git-apply')?.addEventListener('click', async () => {
    const name = state.maintenanceGitStack;
    if (!name) return;
    const ok = await confirmDialog('Depodaki Compose sürümü yerel dosyaya uygulanıp proje yeniden başlatılacak. Yerel değişiklik varsa uygulama durdurulur. Devam edilsin mi?', { title: 'Depodaki sürümü uygula', confirmText: 'Uygula', icon: 'download' });
    if (!ok) return;
    const btn = document.getElementById('btn-git-apply');
    if (btn) btn.disabled = true;
    try {
      const res = await api(`/api/stacks/${encodeURIComponent(name)}/git/apply`, { method: 'POST' });
      state.maintenanceGit = res.compare;
      toast(res.already_applied ? 'Bu sürüm zaten uygulanmış' : `Uygulandı${res.verification?.label ? ` · ${res.verification.label}` : ''}`);
      render();
    } catch (err) { toast(err.message || 'Depodaki sürüm uygulanamadı', 'err'); render(); }
  });
  document.getElementById('btn-git-rollback')?.addEventListener('click', async () => {
    const name = state.maintenanceGitStack;
    if (!name) return;
    const ok = await confirmDialog('Önceki yerel Compose yedeği uygulanıp proje yeniden başlatılacak. Veri uyumluluğunu ayrıca doğrula. Devam edilsin mi?', { title: 'Önceki sürüme dön', confirmText: 'Geri dön', icon: 'refresh' });
    if (!ok) return;
    try {
      const res = await api(`/api/stacks/${encodeURIComponent(name)}/git/rollback`, { method: 'POST' });
      state.maintenanceGit = res.compare;
      toast('Önceki Compose sürümüne dönüldü');
      render();
    } catch (err) { toast(err.message || 'Geri dönüş başarısız', 'err'); }
  });
}
