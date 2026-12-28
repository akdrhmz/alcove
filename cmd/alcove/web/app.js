import { $toastRoot, bindDesktopEvents, bindShellEvents, closeSpecificWin, dockItem, loadVisibleWidgetData, openBookmarkModal, openCommandPalette, openDesktopCtxMenu, openTextCtxMenu, removeCtxMenu, renderClockPopover, renderControlCenter, renderDesktop, renderNotifCenter, renderOSWindow, renderTopbarAppMenu, startPolling, stopPolling } from "./desktop.js?v=pkg233";
import { bindDockerEvents, bindStackEvents, openInspectModal, openLogsModal, openStackModal } from "./docker.js?v=pkg233";
import { bindFilesEvents, filesBackOnce, filesHistorySteps, loadFilesMeta, pasteClipboardHere, resetFilesState, restoreFilesHistory, setFileClipboard, syncFilesDrawerPortal } from "./files.js?v=pkg233";
import { bindTerminalEvents, bindVncEvents, connectTerminalWS, disconnectRFB, disconnectTerminalWS, disposeXterm, fitXterm, isRawVNCEntry, mountAndConnectRFB, mountXterm, openTerminalCtxMenu, vncStageIsFull } from "./remote.js?v=pkg233";
import { applyPrefs, bindAppearanceEvents, bindSettingsEvents, persistPrefs } from "./settings.js?v=pkg233";
import { $app, $modalRoot, avatarHTML, clockStrings, dockMeta, esc, failedIconURLs, isSplitDesktop, isSplitMode, isWinVisible, loadedIconURLs, resetSessionData, resolveDockLayout, runtime, state, t } from "./state.js?v=pkg233";
import { bindStoreEvents, descObserver, storeBackOnce, versionObserver } from "./store.js?v=pkg233";
import { bindSecurityEvents } from "./security.js?v=pkg233";
import { bindUpdateCenterEvents, updateCenterCount, updateCenterIssue } from "./updates.js?v=pkg233";
import { icon } from "/icons.js?v=pkg233";
import { initExtraI18n } from "./localize.js?v=pkg233";

// NPM sends unauthenticated browser requests here with ?rd=<original URL>.
// Only return to the current host or the configured parent cookie domain
// (ALCOVE_COOKIE_DOMAIN) to prevent open redirects.
function ssoReturnTarget() {
  const q = location.search || '';
  const m = /(?:^|[?&])rd=/.exec(q);
  if (!m) return '';
  let raw = q.slice(m.index + m[0].length);
  if (/^https?%3A/i.test(raw)) {
    try { raw = decodeURIComponent(raw); } catch { return ''; }
  }
  try {
    const u = new URL(raw);
    if (u.protocol !== 'https:' || u.username || u.password) return '';
    const h = u.hostname.toLowerCase();
    if (h === location.hostname.toLowerCase()) return u.href;
    const cd = String(state.cookieDomain || '').toLowerCase().replace(/^\./, '');
    if (cd && (h === cd || h.endsWith('.' + cd))) return u.href;
    return '';
  } catch { return ''; }
}

function followSsoReturn() {
  const target = ssoReturnTarget();
  if (!target) return false;
  location.replace(target);
  return true;
}

if ('serviceWorker' in navigator && window.isSecureContext) {
  window.addEventListener('load', () => navigator.serviceWorker.register('/sw.js?v=220', { updateViaCache: 'none' }).then((r) => r.update()).catch(() => {}), { once: true });
}

let deferredInstallPrompt = null;
let updateCheckLoaded = false;
const PWA_DISMISS_KEY = 'hc_pwa_install_dismissed';
function pwaInstallDismissed() {
  try { return localStorage.getItem(PWA_DISMISS_KEY) === '1'; } catch { return false; }
}
function dismissPwaInstall() {
  try { localStorage.setItem(PWA_DISMISS_KEY, '1'); } catch {}
  document.getElementById('pwa-install')?.remove();
}
function showInstallBanner() {
  if (pwaInstallDismissed()) return;
  if (window.matchMedia('(display-mode: standalone)').matches || navigator.standalone) return;
  if (document.getElementById('pwa-install')) return;
  const el = document.createElement('div');
  el.id = 'pwa-install';
  el.className = 'pwa-install';
  el.innerHTML = `<div class="pwa-install-txt">Alcove'u uygulama gibi kur</div><button class="btn btn-primary btn-sm" id="pwa-install-btn">Yükle</button><button class="btn btn-ghost btn-icon" id="pwa-install-x" aria-label="Kapat">${icon('close', 16)}</button>`;
  document.body.appendChild(el);
  el.querySelector('#pwa-install-btn').addEventListener('click', async () => {
    if (!deferredInstallPrompt) return;
    const prompt = deferredInstallPrompt;
    deferredInstallPrompt = null;
    prompt.prompt();
    try { await prompt.userChoice; } catch {}
    dismissPwaInstall();
  });
  el.querySelector('#pwa-install-x').addEventListener('click', dismissPwaInstall);
}
window.addEventListener('beforeinstallprompt', (e) => {
  e.preventDefault();
  if (pwaInstallDismissed()) return;
  deferredInstallPrompt = e;
  showInstallBanner();
});
window.addEventListener('appinstalled', () => {
  deferredInstallPrompt = null;
  dismissPwaInstall();
});

window.matchMedia('(prefers-color-scheme: light)').addEventListener('change', () => {
  if (state.prefs.theme === 'system') applyPrefs(state.prefs);
});

function toast(msg, kind = 'ok') {
  state.activity.unshift({ msg, kind, at: clockStrings().time });
  if (state.activity.length > 25) state.activity.pop();
  const el = document.createElement('div');
  el.className = `toast ${kind}`;
  el.textContent = msg;
  $toastRoot.appendChild(el);
  setTimeout(() => el.remove(), 3600);
}

async function copyText(text, okMsg = t('copied'), errMsg = 'Kopyalanamadı') {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
    } else {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      const ok = document.execCommand('copy');
      ta.remove();
      if (!ok) throw new Error('copy failed');
    }
    if (okMsg) toast(okMsg);
    return true;
  } catch {
    if (errMsg) toast(errMsg, 'err');
    return false;
  }
}

const DEVICE_PROFILE = (() => {
  const ua = navigator.userAgent || '';
  if (/Android|iPhone|iPad|iPod|Mobile/i.test(ua) || navigator.userAgentData?.mobile) return 'mobile';
  if (navigator.maxTouchPoints > 1 && window.matchMedia('(pointer: coarse)').matches && window.innerWidth <= 1024) return 'mobile';
  return 'desktop';
})();
state.deviceProfile = DEVICE_PROFILE;
document.documentElement.dataset.deviceProfile = DEVICE_PROFILE;

function applyAuthIdentity(res = {}) {
  // A different user in the same tab must never inherit the previous user's
  // Files listing/preview cache.
  if (res.username && state.username && res.username !== state.username) resetFilesState();
  state.role = res.role || (res.is_admin ? 'admin' : 'member');
  state.isAdmin = res.is_admin === true;
  if (res.must_change_password !== undefined) state.mustChangePassword = res.must_change_password === true;
  else if (res.role === 'admin') state.mustChangePassword = false;
  state.folders = Array.isArray(res.folders) ? res.folders : [];
  state.apps = Array.isArray(res.apps) ? res.apps : [];
  state.username = res.username || state.username;
  if (res.display_name !== undefined) state.displayName = res.display_name || '';
  if (res.avatar !== undefined) state.avatar = res.avatar || '';
}

async function api(url, opts = {}) {
  const method = (opts.method || 'GET').toUpperCase();
  const headers = { ...(opts.headers || {}) };
  if (!headers['X-HC-Profile']) headers['X-HC-Profile'] = DEVICE_PROFILE;
  let body;
  if (opts.formData) {
    body = opts.formData;
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(opts.body);
  }
  if (method !== 'GET' && method !== 'HEAD' && state.csrf) {
    headers['X-CSRF-Token'] = state.csrf;
  }
  const res = await fetch(url, { method, headers, body, credentials: 'same-origin', keepalive: opts.keepalive === true });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    if (res.status === 423 && state.authenticated) lockScreen(false);
    if (res.status === 428 && state.authenticated) {
      state.mustChangePassword = true;
      stopPolling();
      disconnectTerminalWS();
      disconnectRFB();
      render();
    }
    if (res.status === 401 && state.authenticated && !opts.ignoreAuthLogout) {
      dropLocalSession();
    }
    const apiErr = new Error(data.error || `HTTP ${res.status}`);
    apiErr.status = res.status;
    apiErr.data = data;
    throw apiErr;
  }
  return data;
}

// dropLocalSession tears down sockets and wipes every per-session cache before
// showing the sign-in screen, so nothing from the ended session can be drawn
// for whoever signs in next in the same tab.
function dropLocalSession() {
  disposeXterm();
  disconnectTerminalWS();
  disconnectRFB();
  resetFilesState();
  resetSessionData();
  try { sessionStorage.removeItem('hc_pending_lock'); } catch {}
  stopPolling();
  render();
}

// logoutOnServer revokes the session server-side. If the request fails, it
// confirms via /api/auth/status that the session is really gone; otherwise it
// throws so the caller keeps local state and offers a retry instead of showing
// the login screen while the old session could still be valid.
async function logoutOnServer() {
  let err = null;
  try {
    await api('/api/auth/logout', { method: 'POST', ignoreAuthLogout: true });
  } catch (e) {
    err = e;
  }
  if (!err) return;
  let confirmedOut = false;
  try {
    const st = await api('/api/auth/status', { ignoreAuthLogout: true });
    confirmedOut = !!st && st.authenticated === false;
  } catch {}
  if (!confirmedOut) throw err;
}

// ---- Data loaders ----
async function boot() {
  try {
    const st = await api('/api/auth/status');
    state.needsSetup = !!st.needs_setup;
    state.cookieDomain = st.cookie_domain || '';
    state.authenticated = !!st.authenticated;
    state.sessionsCount = Number(st.sessions_count) || 1;
    state.recoveryCodesRemaining = Number(st.recovery_codes_remaining) || 0;
    state.username = st.username || '';
    state.displayName = st.display_name || '';
    state.avatar = st.avatar || '';
    state.role = st.role || (st.is_admin ? 'admin' : (st.authenticated ? 'member' : ''));
    state.isAdmin = st.is_admin === true;
    state.mustChangePassword = st.must_change_password === true;
    state.folders = Array.isArray(st.folders) ? st.folders : [];
    state.apps = Array.isArray(st.apps) ? st.apps : [];
    state.csrf = st.csrf || '';
    state.sysUnlockedUntil = st.sys_unlocked_until ? (Date.parse(st.sys_unlocked_until) || 0) : 0;
    state.version = st.version || '2.1.0';
    state.demo = !!st.demo;
    let savedLocale = null;
    try { savedLocale = localStorage.getItem('hc-locale'); } catch {}
    applyPrefs(st.prefs);
    if (!state.authenticated && (savedLocale === 'en' || savedLocale === 'tr')) {
      state.prefs.locale = savedLocale;
      applyPrefs(state.prefs);
    }
    state.ready = true;
    if (state.authenticated) {
      runtime.lastActivityAt = Date.now();
      let pendingLock = false;
      try { pendingLock = sessionStorage.getItem('hc_pending_lock') === state.csrf; } catch {}
      state.locked = !!st.locked || pendingLock;
      if (state.locked) {
        state.sysUnlockedUntil = 0;
        if (pendingLock && !st.locked) persistSessionLock();
      } else if (!state.mustChangePassword) {
        if (followSsoReturn()) return;
        await loadCoreData();
      }
      if (!state.mustChangePassword) startPolling();
      else stopPolling();
    }
    render();
  } catch (err) {
    $app.innerHTML = `<div class="auth-shell"><div class="auth-card glass"><h1 class="auth-title">Bağlantı Hatası</h1><p class="auth-sub">${esc(err.message)}</p></div></div>`;
  }
}

async function loadCoreData(refreshCatalog = false) {
  const admin = state.isAdmin;
  const calls = [
    api('/api/system'),
    api('/api/containers'),
    api('/api/stacks'),
    admin ? api('/api/catalog' + (refreshCatalog ? '?refresh=1' : '')) : Promise.resolve({ items: [] }),
    admin ? api('/api/bookmarks') : Promise.resolve({ items: [] }),
    admin ? api('/api/desktops') : Promise.resolve({ items: [] }),
    admin ? api('/api/ssh') : Promise.resolve({ items: [] }),
    api('/api/widgets'),
    api('/api/shares'),
    admin ? api('/api/terminal/status') : Promise.resolve({ enabled: false }),
    admin ? api('/api/jobs') : Promise.resolve({ items: [] }),
    admin ? api('/api/integrations/npm') : Promise.resolve(null),
    admin ? api('/api/system/updates') : Promise.resolve(null),
  ];
  const [sysRes, cRes, stRes, catRes, bmRes, dskRes, sshRes, wRes, shRes, termRes, jobsRes, npmRes, updRes] = await Promise.allSettled(calls);
  if (sysRes.status === 'fulfilled') { state.system = sysRes.value.host; state.engine = sysRes.value.engine; }
  if (cRes.status === 'fulfilled') { state.containers = cRes.value.items || []; state.containersErr = cRes.value.error || ''; }
  state.stacksError = stRes.status !== 'fulfilled' || !!stRes.value.error;
  state.stacks = state.stacksError ? [] : (stRes.value.items || []);
  if (!state.stacksError) state.stacksDir = stRes.value.stacks_dir || '';
  if (catRes.status === 'fulfilled') state.catalog = catRes.value.items || [];
  if (bmRes.status === 'fulfilled') state.bookmarks = bmRes.value.items || [];
  if (dskRes.status === 'fulfilled') {
    state.desktops = dskRes.value.items || [];
    state.localVnc = dskRes.value.local_vnc || [];
  }
  if (sshRes.status === 'fulfilled') state.sshHosts = sshRes.value.items || [];
  if (wRes.status === 'fulfilled') {
    state.widgets = wRes.value.items || [];
    const alive = new Set(state.widgets.map((w) => w.id));
    for (const k of Object.keys(state.widgetData)) {
      if (!alive.has(k)) delete state.widgetData[k];
    }
    loadVisibleWidgetData(false);
  }
  if (shRes.status === 'fulfilled') state.shares = shRes.value.items || [];
  if (termRes.status === 'fulfilled') {
    state.termEnabled = !!termRes.value.enabled;
    if (state.termCwd === '~' && termRes.value.default_cwd) state.termCwd = termRes.value.default_cwd;
  }
  if (jobsRes.status === 'fulfilled') state.jobs = jobsRes.value.items || [];
  if (npmRes.status === 'fulfilled' && npmRes.value) state.npmStatus = npmRes.value;
  if (updRes.status === 'fulfilled' && updRes.value) state.serverUpdates = updRes.value;
  else if (admin) state.serverUpdates = { count: 0, packages: [], error: updRes.status === 'rejected' ? (updRes.reason?.message || 'sunucu güncellemeleri okunamadı') : 'sunucu güncellemeleri okunamadı' };
  if (admin && !updateCheckLoaded) {
    updateCheckLoaded = true;
    api('/api/system/update-check').then((v) => {
      state.updateCheck = v || null;
      render();
    }).catch((err) => {
      state.updateCheck = { error: err?.message || 'güncelleme bilgisi alınamadı' };
      render();
    });
  }
  if (admin) {
    loadFilesMeta().catch(() => {});
    if (!state.imageUpdates && !state.imageUpdatesChecking) loadImageUpdates().catch(() => {});
  } else {
    loadFilesMeta().catch(() => {});
  }
}

async function loadImageUpdates(force = false, notify = false) {
  if (state.imageUpdatesChecking) {
    if (force) state.imageUpdatesPending = true;
    return;
  }
  state.imageUpdatesChecking = true;
  if (state.win === 'docker') render();
  try {
    state.imageUpdates = await api(`/api/updates/images${force ? '?refresh=1' : ''}`);
    if (notify) {
      if (state.imageUpdates?.error) toast(state.imageUpdates.error, 'err');
      else if ((state.imageUpdates?.updates || 0) > 0) toast(`${state.imageUpdates.updates} imaj güncellemesi bulundu`);
      else toast('İmajlar güncel');
    }
  } catch (err) {
    state.imageUpdates = { checked_at: '', checked: 0, updates: 0, errors: 0, items: [], error: err.message };
    if (notify) toast(err.message, 'err');
  } finally {
    state.imageUpdatesChecking = false;
    render();
    if (state.imageUpdatesPending) {
      state.imageUpdatesPending = false;
      loadImageUpdates(true);
    }
  }
}

// ---- Live Task & Job Center ----

function allJobs() {
  return [...state.localJobs, ...state.jobs].sort((a, b) => {
    const ta = Date.parse(a.started_at || '') || 0;
    const tb = Date.parse(b.started_at || '') || 0;
    return tb - ta;
  });
}

function fmtJobDuration(j) {
  const start = Date.parse(j.started_at || '');
  if (!start) return '';
  const end = j.status === 'running' ? Date.now() : (Date.parse(j.finished_at || '') || Date.now());
  const sec = Math.max(0, Math.round((end - start) / 1000));
  if (sec < 1) return '< 1 sn';
  if (sec < 60) return `${sec} sn`;
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${m} dk ${s} sn`;
}

function jobsPillClass(list) {
  const active = list.filter((j) => j.status === 'running');
  const cls = ['jobs-pill'];
  if (state.jobsOpen) cls.push('active');
  if (active.length > 0) cls.push('is-running');
  else if (list.length > 0) cls.push('has-history');
  else if (!state.jobsOpen) cls.push('is-empty');
  return cls.join(' ');
}

function renderJobsPillInner(list) {
  const active = list.filter((j) => j.status === 'running');
  if (active.length > 0) {
    const det = active.find((j) => typeof j.progress === 'number' && j.progress >= 0);
    const label = det && active.length === 1
      ? `%${det.progress}`
      : (det ? `${active.length} aktif · %${det.progress}` : `${active.length} aktif`);
    return `<span class="jobs-spinner" aria-hidden="true"></span><span class="mono">${esc(label)}</span>`;
  }
  if (list.length > 0) {
    return `${icon('layers', 14)}<span class="mono">${list.length}</span>`;
  }
  return `${icon('layers', 14)}`;
}

function renderJobsPopover() {
  const list = allJobs();
  const hasFinished = list.some((j) => j.status !== 'running');
  return `
    <div class="jobs-pop" id="jobs-pop" role="dialog" aria-label="İşlem ve İlerleme Merkezi">
      <div class="jobs-pop-head">
        <strong style="font-size:13px">İşlem & İlerleme Merkezi</strong>
        ${hasFinished ? '<button class="btn btn-ghost btn-sm" id="btn-clear-jobs">Tamamlananları Temizle</button>' : ''}
      </div>
      <div class="jobs-list">
        ${list.length === 0 ? '<div class="cell-sub" style="padding:14px 0;text-align:center">Henüz çalışan veya tamamlanan işlem yok.</div>' : list.map((j) => {
          const badgeCls = j.status === 'running' ? '' : (j.status === 'error' ? 'err' : 'ok');
          const badgeLbl = j.status === 'running' ? 'Çalışıyor' : (j.status === 'error' ? 'Hata' : 'Tamamlandı');
          const isIndet = j.status === 'running' && (typeof j.progress !== 'number' || j.progress < 0);
          const fillCls = j.status === 'done' ? 'ok' : (j.status === 'error' ? 'err' : (isIndet ? 'indeterminate' : ''));
          const widthStyle = isIndet ? '' : `style="width:${j.status === 'running' ? Math.max(0, Math.min(100, j.progress)) : 100}%"`;
          const metaLeft = [j.target, j.detail].filter(Boolean).join(' · ');
          return `
            <div class="job-card">
              <div class="job-card-head">
                <span class="job-title" title="${esc(j.title)}">${esc(j.title)}</span>
                <span class="badge ${badgeCls}">${badgeLbl}</span>
              </div>
              <div class="job-meta">
                <span>${esc(metaLeft || '—')}</span>
                <span class="mono">${esc(fmtJobDuration(j))}${!isIndet && j.status === 'running' ? ` · %${j.progress}` : ''}</span>
              </div>
              <div class="meter"><div class="meter-fill ${fillCls}" ${widthStyle}></div></div>
              ${j.error ? `<div class="job-err">${esc(j.error)}</div>` : ''}
              ${j.output ? `<details class="job-output" data-job-out="${esc(j.id)}"><summary>Çıktıyı Gör</summary><pre class="log-view job-pre">${esc(j.output)}</pre></details>` : ''}
            </div>
          `;
        }).join('')}
      </div>
    </div>
  `;
}

function bindJobsPopEvents() {
  document.getElementById('btn-clear-jobs')?.addEventListener('click', (e) => {
    e.stopPropagation();
    clearFinishedJobs();
  });
}

function updateJobsUI() {
  const list = allJobs();
  const btn = document.getElementById('btn-jobs');
  if (btn) {
    btn.className = jobsPillClass(list);
    btn.setAttribute('aria-expanded', String(state.jobsOpen));
    btn.innerHTML = renderJobsPillInner(list);
  }
  const host = document.getElementById('jobs-pop-host');
  if (host) {
    if (!state.jobsOpen) {
      if (host.innerHTML !== '') host.innerHTML = '';
      return;
    }
    const openDetails = new Set();
    host.querySelectorAll('details[data-job-out][open]').forEach((d) => openDetails.add(d.dataset.jobOut));
    const prevScroll = host.querySelector('.jobs-list')?.scrollTop || 0;
    host.innerHTML = renderJobsPopover();
    host.querySelectorAll('details[data-job-out]').forEach((d) => {
      if (openDetails.has(d.dataset.jobOut)) d.open = true;
    });
    const nextList = host.querySelector('.jobs-list');
    if (nextList) nextList.scrollTop = prevScroll;
    bindJobsPopEvents();
  }
}

async function pollJobsNow() {
  if (!state.authenticated || state.locked) return;
  try {
    const res = await api('/api/jobs');
    state.jobs = res.items || [];
    updateJobsUI();
    const hasRunning = state.jobs.some((j) => j.status === 'running');
    if (!hasRunning && state.activeJobRequests === 0 && runtime.fastJobTimer) {
      clearInterval(runtime.fastJobTimer);
      runtime.fastJobTimer = null;
    }
  } catch {
    // Keep last known job list on transient network error
  }
}

function startFastJobPoll() {
  setTimeout(pollJobsNow, 150);
  if (runtime.fastJobTimer) return;
  runtime.fastJobTimer = setInterval(pollJobsNow, 1500);
}

async function clearFinishedJobs() {
  const hasServerFinished = state.jobs.some((j) => j.status !== 'running');
  state.localJobs = state.localJobs.filter((j) => j.status === 'running');
  if (hasServerFinished) {
    try {
      await api('/api/jobs', { method: 'DELETE' });
      state.jobs = state.jobs.filter((j) => j.status === 'running');
    } catch (err) {
      toast(err.message, 'err');
    }
  }
  updateJobsUI();
}

function trimLocalJobs() {
  while (state.localJobs.length > 20) {
    let idx = -1;
    for (let i = state.localJobs.length - 1; i >= 0; i--) {
      if (state.localJobs[i].status !== 'running') { idx = i; break; }
    }
    state.localJobs.splice(idx === -1 ? state.localJobs.length - 1 : idx, 1);
  }
}

// Mobile drill-downs need real same-document entries before native Back starts.
// Windows without a drill-down retain their single Back entry.
let backOwner = performance.timeOrigin;
let backPath = [];
let ignoreNextPop = false;

function isBackGuardMobile() { return window.matchMedia('(max-width: 760px)').matches; }
function hasBackOverlay() {
  return $modalRoot.children.length > 0 || !!document.getElementById('hc-dialog-root') ||
    !!document.getElementById('hc-ctx-menu') ||
    state.ccOpen || state.appMenuOpen || state.notifOpen || state.jobsOpen || state.clockOpen;
}

function wantedBackPath() {
  if (!state.authenticated || state.locked || state.mustChangePassword) return [];
  if (!isBackGuardMobile() || !['settings', 'files'].includes(state.win)) {
    return hasBackOverlay() || (isBackGuardMobile() && (state.win || state.desktopEdit)) ? ['guard'] : [];
  }
  const path = [state.win];
  if (state.win === 'files') {
    path.push(...filesHistorySteps());
  } else if (state.settingsMobileOpen) {
    path.push(`tab:${state.settingsTab}`);
    if (state.settingsTab === 'users' && state.isAdmin && state.usersMobileDetail) {
      path.push(`user:${state.usersSelection || ''}`);
    }
  }
  if (hasBackOverlay()) path.push('overlay');
  return path;
}

function rewindBackPath(steps) {
  if (ignoreNextPop || steps <= 0) return;
  ignoreNextPop = true;
  try { history.go(-steps); } catch { ignoreNextPop = false; }
}

function syncBackGuard() {
  if (ignoreNextPop) return;
  const wanted = wantedBackPath();
  let shared = 0;
  while (shared < wanted.length && wanted[shared] === backPath[shared]) shared++;
  try {
    if (wanted.length === backPath.length && shared === wanted.length - 1) {
      history.replaceState({ hcBackOwner: backOwner, path: wanted }, '');
      backPath = wanted;
    } else if (shared < backPath.length) {
      rewindBackPath(backPath.length - shared);
    } else {
      for (let i = shared + 1; i <= wanted.length; i++) {
        const path = wanted.slice(0, i);
        history.pushState({ hcBackOwner: backOwner, path }, '');
        backPath = path;
      }
    }
  } catch {}
}

function releaseBackGuard() { rewindBackPath(backPath.length); }

function closeBackOverlay() {
  if (document.getElementById('hc-ctx-menu')) { removeCtxMenu(true); return true; }
  if (hcDialogState) { finishHcDialog(hcDialogState.cancelValue ?? null, true); return true; }
  if ($modalRoot.children.length > 0) { closeModal(true); return true; }
  if (state.ccOpen || state.appMenuOpen || state.notifOpen || state.jobsOpen || state.clockOpen) {
    state.ccOpen = false; state.appMenuOpen = false; state.notifOpen = false; state.jobsOpen = false; state.clockOpen = false;
    return true;
  }
  return false;
}

function closeTopBackLayer() {
  if (closeBackOverlay()) { render(); return true; }
  if (isBackGuardMobile() && state.win === 'files' && filesBackOnce()) return true;
  if (isBackGuardMobile() && state.win === 'store' && storeBackOnce()) return true;
  if (isBackGuardMobile() && state.desktopEdit) {
    state.desktopEdit = false;
    render();
    return true;
  }
  if (isBackGuardMobile() && state.win) {
    closeSpecificWin(state.splitWin || state.win);
    return true;
  }
  return false;
}

function canRestoreBackPath() {
  return isBackGuardMobile() && state.authenticated && !state.locked && !state.mustChangePassword;
}

function handlePopState(event) {
  const previous = backPath;
  backPath = event.state?.hcBackOwner === backOwner && Array.isArray(event.state.path) ? event.state.path : [];
  if (ignoreNextPop) { ignoreNextPop = false; syncBackGuard(); return; }
  const target = backPath[0];
  if (canRestoreBackPath() && ['settings', 'files'].includes(target) && (!state.win || state.win === target)) {
    if (previous.at(-1) === 'overlay' && backPath.at(-1) !== 'overlay') closeBackOverlay();
    state.win = target;
    if (target === 'files') { restoreFilesHistory(backPath.slice(1)); return; }
    const tab = backPath.find(step => step.startsWith('tab:'))?.slice(4);
    const user = backPath.find(step => step.startsWith('user:'))?.slice(5);
    state.settingsMobileOpen = Boolean(tab);
    if (tab) state.settingsTab = tab;
    state.usersMobileDetail = tab === 'users' && user !== undefined;
    if (state.usersMobileDetail) state.usersSelection = user;
    render();
    return;
  }
  if (!backPath.length && previous.length) {
    if (previous[0] === state.win && ['settings', 'files'].includes(state.win)) {
      while (closeBackOverlay()) { /* discard transient layers on multi-step Back */ }
      state.settingsMobileOpen = false;
      state.usersMobileDetail = false;
      state.filesDrawerOpen = false;
      closeSpecificWin(state.win);
    } else {
      closeTopBackLayer();
    }
  }
  syncBackGuard();
}

// ---- Main Render ----
function render() {
  if (!state.ready) return;
  // Mobil Dosyalar çekmecesi body'ye taşınmış olabilir; kilit/çıkış dahil her yeniden çizimde temizle.
  document.querySelectorAll('body > #files-sidebar, body > #files-drawer-backdrop').forEach((el) => el.remove());
  versionObserver.disconnect();
  descObserver.disconnect();
  if (!isWinVisible('vnc')) document.documentElement.classList.remove('vnc-pseudo-active');
  document.documentElement.classList.toggle('window-open', !!(state.win && state.authenticated && !state.locked));
  $app.className = '';
  if (!state.authenticated) {
    releaseBackGuard();
    backOwner++;
    state.locked = false;
    state.minimized = {};
    state.win = null;
    state.splitWin = null;
    if (runtime.xterm) disposeXterm();
    if (runtime.termWS) disconnectTerminalWS();
    if (runtime.novncRFB || runtime.novncHostEl) disconnectRFB();
    $app.innerHTML = renderAuth();
    bindAuthEvents();
    return;
  }
  if (state.mustChangePassword) {
    releaseBackGuard();
    backOwner++;
    stopPolling();
    state.minimized = {};
    state.win = null;
    state.splitWin = null;
    if (runtime.xterm) disposeXterm();
    if (runtime.termWS) disconnectTerminalWS();
    if (runtime.novncRFB || runtime.novncHostEl) disconnectRFB();
    $app.innerHTML = renderFirstPasswordForm();
    bindFirstPasswordEvents();
    return;
  }
  if (state.locked) {
    releaseBackGuard();
    backOwner++;
    state.minimized = {};
    if (runtime.xterm) disposeXterm();
    if (runtime.termWS) disconnectTerminalWS();
    if (runtime.novncRFB || runtime.novncHostEl) disconnectRFB();
    $app.innerHTML = renderLockOverlay();
    bindLockEvents();
    return;
  }
  const h = state.system || {};
  const eng = state.engine || {};
  const clk = clockStrings();
  const runningCnt = state.containers.filter((c) => c.state === 'running').length;
  const unhealthyContainers = state.containers.filter((c) => c.health === 'unhealthy');
  const problemCount = unhealthyContainers.length;
  const catalogUpdates = (state.stacks || []).filter((st) => st.update_available).length;
  const updateCount = state.isAdmin ? updateCenterCount() : 0;
  const updateIssue = state.isAdmin && updateCenterIssue();
  const hasAlert = !!state.apiOffline || !eng.available || (h.cpu_pct || 0) >= 85 || (h.mem_pct || 0) >= 85 || ((h.disks?.[0]?.used_pct) || 0) >= 88 || ((state.serverUpdates?.count || 0) > 0) || !!state.serverUpdates?.reboot_required || ((state.imageUpdates?.updates || 0) > 0) || catalogUpdates > 0 || updateCount > 0 || updateIssue || problemCount > 0;
  const mobile = window.matchMedia('(max-width: 760px)').matches;
  const desktopScroll = document.getElementById('desktop-canvas')?.scrollTop || 0;
  const previousFiles = document.querySelector('.files-layout');
  const filesScroll = previousFiles?.closest('.win-body')?.scrollTop || 0;
  const prevWinScroll = [...document.querySelectorAll('.win-body')].filter(el => !mobile || el.dataset.winBody !== 'files').map((el) => ({ key: el.dataset.winBody || '', page: el.querySelector('[data-settings-page]')?.dataset.settingsPage, top: el.scrollTop, left: el.scrollLeft }));
  const dockPos = mobile ? 'bottom' : (['bottom', 'left', 'right'].includes(state.prefs.dock_position) ? state.prefs.dock_position : 'bottom');
  const splitActive = isSplitDesktop();
  const winFullLayout = !!(state.win && (state.winMax || splitActive));
  const dockAutoHidden = !!(winFullLayout && state.prefs.dock_autohide);
  const dockedRail = !!(winFullLayout && !state.prefs.dock_autohide);
  const compactRail = !!(dockedRail && state.prefs.dock_compact);

  const dockFocus = document.activeElement?.closest('.dock-btn');
  const toolsOpen = document.getElementById('dock-more')?.ariaExpanded === 'true';
  const termWasFocused = !!(runtime.xterm?.element && document.activeElement && runtime.xterm.element.contains(document.activeElement));
  const vncWasFocused = !!(runtime.novncHostEl && document.activeElement && runtime.novncHostEl.contains(document.activeElement));
  // Preserve live xterm.js DOM element across shell re-renders & while minimized.
  if ((isWinVisible('terminal') || state.minimized.terminal) && state.termEnabled) {
    if (runtime.xterm?.element?.parentElement) runtime.xterm.element.parentElement.removeChild(runtime.xterm.element);
  } else if (runtime.xterm) {
    disposeXterm();
  }
  // A terminal that is neither on screen nor minimized must not keep its PTY
  // socket open.
  if (!isWinVisible('terminal') && !state.minimized.terminal && runtime.termWS) {
    disconnectTerminalWS();
  }
  // Preserve live noVNC canvas DOM element across shell re-renders & while minimized.
  if ((isWinVisible('vnc') || state.minimized.vnc) && state.vncActive && isRawVNCEntry(state.vncActive)) {
    if (runtime.novncHostEl?.parentElement) runtime.novncHostEl.parentElement.removeChild(runtime.novncHostEl);
  } else if (runtime.novncRFB || runtime.novncHostEl) {
    disconnectRFB();
  }
  $app.innerHTML = `
    <header class="topbar">
      <div class="topbar-left">
        <button class="topbar-brand" id="btn-app-menu" title="Uygulama Menüsü">
          ${icon('logo', 18)} <span>Alcove</span> ${icon('chevronDown', 13)}
        </button>
        ${state.apiOffline ? `<button class="status-chip" data-open-win="updatecenter" title="Sunucuya ulaşılamıyor; veriler son başarılı taramadan"><span class="dot err"></span><span>Bağlantı koptu</span></button>` : ''}
        ${state.isAdmin ? `<button class="status-chip" data-open-win="docker" aria-label="${esc(eng.available ? `${eng.runtime || 'Docker'} · ${runningCnt}/${state.containers.length}` : 'Çevrimdışı')}" title="${esc(eng.socket || eng.error || '')}">
          <span class="dot ${eng.available ? 'ok' : 'err'}"></span>
          <span>${esc(eng.available ? `${eng.runtime || 'Docker'} · ${runningCnt}/${state.containers.length}` : 'Çevrimdışı')}</span>
        </button>
        ${problemCount > 0 ? `<button class="status-chip topbar-problem-chip" data-open-win="docker" title="${esc(unhealthyContainers.map((c) => c.name).join(', '))} sağlık sorunu" aria-label="${problemCount} sorunlu servis"><span class="dot err"></span><span class="problem-count">${problemCount}</span><span class="problem-word"> sorunlu</span></button>` : ''}
        ${state.demo ? '<span class="badge warn">DEMO</span>' : ''}` : ''}
      </div>

      <div class="topbar-center">
        <button class="clock-pill ${state.clockOpen ? 'active' : ''}" id="btn-clock" aria-expanded="${state.clockOpen}" title="Saat & Takvim">
          ${icon('calendar', 14)}
          <span class="clock-date" id="live-clock-date">${esc(clk.date)}</span>
          <span class="clock-sep" aria-hidden="true"></span>
          <span class="clock-time" id="live-clock-time">${esc(clk.time)}</span>
        </button>
        <button class="status-chip" id="btn-top-cmd" title="Hızlı Arama (⌘K)">${icon('search', 13)} <span class="mono">⌘K</span></button>
      </div>

      <div class="topbar-right">
        ${state.isAdmin ? `<button class="status-chip mono" id="live-stat-pill" data-open-win="system">
          CPU ${(h.cpu_pct || 0).toFixed(0)}% · RAM ${(h.mem_pct || 0).toFixed(0)}%${h.temp_c ? ` · ${h.temp_c.toFixed(0)}°C` : ''}
        </button>
        ${updateCount > 0 ? `<button class="status-chip topbar-update-chip" data-open-win="updatecenter" title="Güncelleme Merkezi" aria-label="${updateCount} güncelleme">${icon('download', 13)} <span class="upd-chip-n">${updateCount}</span><span class="upd-chip-word">güncelleme</span></button>` : (updateIssue ? `<button class="status-chip topbar-update-chip" data-open-win="updatecenter" title="Güncelleme denetimlerinin bir kısmı yapılamadı" aria-label="Güncelleme denetimi yapılamadı">${icon('info', 13)} <span class="upd-chip-word">denetlenemedi</span></button>` : '')}
        <button class="${jobsPillClass(allJobs())}" id="btn-jobs" aria-expanded="${state.jobsOpen}" title="İşlem & İlerleme Merkezi">
          ${renderJobsPillInner(allJobs())}
        </button>
        <button class="btn btn-ghost btn-icon" id="btn-notif" style="position:relative" title="Bildirimler & Etkinlik">
          ${icon('bell', 16)}${hasAlert ? '<span class="notif-badge-dot"></span>' : ''}
        </button>` : ''}
        <button class="btn btn-ghost btn-icon" id="btn-refresh-app" title="Verileri Yenile" aria-label="Verileri Yenile">${icon('refresh', 16)}</button>
        <button class="account-chip${state.ccOpen ? ' is-open' : ''}" id="btn-account" aria-haspopup="dialog" aria-expanded="${state.ccOpen}" aria-controls="cc-pop" title="Hızlı Erişim">
          ${avatarHTML(state.displayName || state.username, state.avatar, 26)}
          <span class="account-chip-name">${esc((state.displayName || state.username || 'Hesabım').split(/\s+/)[0])}</span>
          ${icon('chevronDown', 12)}
        </button>
      </div>
    </header>

    ${state.isAdmin && state.appMenuOpen ? renderTopbarAppMenu() : ''}
    ${state.clockOpen ? renderClockPopover() : ''}
    <div id="jobs-pop-host">${state.isAdmin && state.jobsOpen ? renderJobsPopover() : ''}</div>
    ${state.isAdmin && state.notifOpen ? renderNotifCenter(hasAlert) : ''}
    ${state.ccOpen ? renderControlCenter() : ''}

    <main class="desktop" id="desktop-canvas" ${state.win ? 'inert' : ''} style="${state.win ? 'opacity:0.25;pointer-events:none;transition:opacity 0.2s' : 'transition:opacity 0.2s'}">
      ${renderDesktop()}
    </main>

    ${state.win ? renderOSWindow() : ''}

    <div class="dock-hotzone dock-pos-${dockPos} ${dockAutoHidden ? 'active' : ''}" id="dock-hotzone" aria-hidden="true"></div>
    <div class="dock-wrap dock-pos-${dockPos} ${dockAutoHidden ? 'hidden-dock' : ''} ${dockedRail ? 'docked-rail' : ''} ${compactRail ? 'compact-rail' : ''}" id="dock-wrap">
      <nav class="dock ${state.prefs.dock_compact ? 'compact' : ''}" aria-label="Alcove Dock">
        ${(() => {
          const layout = resolveDockLayout(state.prefs, state.isAdmin, mobile);
          const renderDockId = (id, opts = {}) => {
            const meta = dockMeta(id);
            if (!meta) return '';
            return dockItem(id === 'desktop' ? null : id, meta.icon, t(meta.labelKey), opts);
          };
          return `${layout.bar.map((id, i) => `${renderDockId(id)}${i === 0 && layout.bar.length > 1 ? '<div class="dock-sep"></div>' : ''}`).join('')}
            ${mobile && state.isAdmin && layout.hub.length ? `<button class="dock-btn" id="dock-more" aria-controls="dock-tools" aria-expanded="false" aria-label="${esc(t('dockMore'))}">
              ${icon('grid', 22)}<span class="dock-tip">${esc(t('dockMore'))}</span>
            </button>
            <div id="dock-tools" role="group" aria-label="${esc(t('dockMore'))}">
              ${layout.hub.map((id) => renderDockId(id, { hub: true })).join('')}
            </div>` : ''}`;
        })()}
      </nav>
    </div>
  `;

  bindShellEvents();
  bindPageEvents();
  syncFilesDrawerPortal();
  if (mobile) document.getElementById('desktop-canvas').scrollTop = desktopScroll;
  for (const s of prevWinScroll) {
    const el = document.querySelector(`.win-body[data-win-body="${s.key}"]`);
    if (el && s.page === el.querySelector('[data-settings-page]')?.dataset.settingsPage) {
      el.scrollTop = s.top;
      el.scrollLeft = s.left;
    }
  }
  const currentFiles = document.querySelector('.files-layout');
  if (mobile && currentFiles && currentFiles.dataset.location === previousFiles?.dataset.location) {
    currentFiles.closest('.win-body').scrollTop = filesScroll;
  }
  if (isWinVisible('terminal') && state.termEnabled) {
    mountXterm();
    if (termWasFocused) runtime.xterm?.focus();
  }
  if (isWinVisible('vnc') && state.vncActive && isRawVNCEntry(state.vncActive)) {
    mountAndConnectRFB(false);
    if (vncWasFocused) runtime.novncHostEl?.querySelector('canvas')?.focus();
  }
  // The periodic refresh replaces the entire shell, including keyboard focus.
  const more = document.getElementById('dock-more');
  if (toolsOpen && more) more.ariaExpanded = 'true';
  if (dockFocus) {
    const key = dockFocus.dataset.dock;
    const target = key ? document.querySelector(`.dock [data-dock="${key}"]`) : more;
    target?.focus({ preventScroll: true });
  }
  syncBackGuard();
}

// ---- Auth Screen ----
let authRecoverMode = false;

function renderFirstPasswordForm() {
  return `
    <div class="auth-shell">
      <form class="auth-card glass" id="first-pass-form">
        <div class="auth-brand">
          <span class="brand-mark">${icon('logo', 22)}</span>
          <div>
            <div style="font-weight:700;font-size:17px;line-height:1.2">Alcove</div>
            <div style="font-size:12px;color:var(--fg-2)">${esc(t('subtitle'))}</div>
          </div>
        </div>
        <h1 class="auth-title">Yeni parolanı belirle</h1>
        <p class="auth-sub"><strong>${esc(state.username)}</strong> hesabı için yöneticinin verdiği geçici parolayı değiştir. Ardından 8 kurtarma kodun bir kez gösterilecek.</p>
        <div class="first-pass-note">${icon('shield', 14)} Bu adım zorunludur; yeni parolanı belirlemeden diğer ekranlara geçemezsin.</div>
        <div class="field">
          <label for="first-current">Geçici parola</label>
          <input class="input" id="first-current" name="current_password" type="password" autocomplete="current-password" required autofocus />
        </div>
        <div class="field">
          <label for="first-new">Yeni parola</label>
          <input class="input" id="first-new" name="new_password" type="password" autocomplete="new-password" required minlength="6" placeholder="En az 6 karakter" />
        </div>
        <div class="field">
          <label for="first-new2">Yeni parola (tekrar)</label>
          <input class="input" id="first-new2" name="new_password2" type="password" autocomplete="new-password" required minlength="6" />
        </div>
        <div id="first-pass-err" style="color:var(--err);font-size:12px;margin-bottom:12px;min-height:18px"></div>
        <button class="btn btn-primary" type="submit" style="width:100%;min-height:42px">Parolayı Değiştir ve Devam Et</button>
        <button class="btn btn-ghost" type="button" id="first-pass-logout" style="width:100%;margin-top:8px">Çıkış Yap</button>
      </form>
    </div>
  `;
}

function bindFirstPasswordEvents() {
  const form = document.getElementById('first-pass-form');
  form?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = document.getElementById('first-pass-err');
    if (errEl) errEl.textContent = '';
    const fd = new FormData(e.target);
    const current = String(fd.get('current_password') || '');
    const next = String(fd.get('new_password') || '');
    if (next !== String(fd.get('new_password2') || '')) {
      if (errEl) errEl.textContent = t('passMismatch');
      return;
    }
    if (next.length < 6) {
      if (errEl) errEl.textContent = 'Yeni parola en az 6 karakter olmalı';
      return;
    }
    const btn = e.target.querySelector('button[type="submit"]');
    if (btn) btn.disabled = true;
    try {
      const res = await api('/api/auth/first-password', { method: 'POST', body: { current_password: current, new_password: next } });
      state.mustChangePassword = false;
      state.recoveryCodesRemaining = Array.isArray(res.recovery_codes) ? res.recovery_codes.length : 8;
      runtime.lastActivityAt = Date.now();
      await loadCoreData();
      startPolling();
      render();
      if (Array.isArray(res.recovery_codes) && res.recovery_codes.length) showRecoveryCodesModal(res.recovery_codes);
    } catch (err) {
      if (errEl) errEl.textContent = err.message;
      if (btn) btn.disabled = false;
    }
  });
  document.getElementById('first-pass-logout')?.addEventListener('click', async () => {
    try {
      await logoutOnServer();
    } catch (err) {
      toast('Çıkış yapılamadı: ' + (err?.message || 'sunucu yanıt vermedi') + ' — tekrar deneyin', 'err');
      return;
    }
    dropLocalSession();
  });
}

function renderRecoverForm() {
  return `
    <div class="auth-shell">
      <form class="auth-card glass" id="auth-recover-form">
        <div class="auth-brand">
          <span class="brand-mark">${icon('logo', 22)}</span>
          <div>
            <div style="font-weight:700;font-size:17px;line-height:1.2">Alcove</div>
            <div style="font-size:12px;color:var(--fg-2)">${esc(t('subtitle'))}</div>
          </div>
        </div>
        <h1 class="auth-title">${esc(t('recoverTitle'))}</h1>
        <p class="auth-sub">${esc(t('recoverSub'))}</p>
        <div class="field">
          <label for="auth-user">${esc(t('username'))}</label>
          <input class="input" id="auth-user" name="username" autocomplete="username" required minlength="2" />
        </div>
        <div class="field">
          <label for="auth-code">${esc(t('recoveryCode'))}</label>
          <input class="input mono" id="auth-code" name="code" autocomplete="one-time-code" required placeholder="XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX" spellcheck="false" />
        </div>
        <div class="field">
          <label for="auth-newpass">${esc(t('newPassword'))}</label>
          <input class="input" id="auth-newpass" name="new_password" type="password" autocomplete="new-password" required minlength="6" />
        </div>
        <div class="field">
          <label for="auth-newpass2">${esc(t('passwordConfirm'))}</label>
          <input class="input" id="auth-newpass2" name="new_password2" type="password" autocomplete="new-password" required minlength="6" />
        </div>
        <div id="auth-recover-err" style="color:var(--err);font-size:12px;margin-bottom:12px;min-height:18px"></div>
        <button class="btn btn-primary" type="submit" style="width:100%;min-height:42px">${esc(t('recoverSubmit'))}</button>
        <button class="btn btn-ghost" type="button" id="auth-back-login" style="width:100%;margin-top:8px">${esc(t('backToLogin'))}</button>
      </form>
    </div>
  `;
}

function renderAuth() {
  const setup = state.needsSetup;
  if (!setup && authRecoverMode) return renderRecoverForm();
  return `
    <div class="auth-shell">
      <form class="auth-card glass" id="auth-form">
        <div class="auth-brand">
          <span class="brand-mark">${icon('logo', 22)}</span>
          <div>
            <div style="font-weight:700;font-size:17px;line-height:1.2">Alcove</div>
            <div style="font-size:12px;color:var(--fg-2)">${esc(t('subtitle'))}</div>
          </div>
        </div>
        <h1 class="auth-title">${esc(setup ? t('setupTitle') : t('loginTitle'))}</h1>
        <p class="auth-sub">${esc(setup ? t('setupSub') : t('loginSub'))}</p>
        <div class="field">
          <label for="auth-user">${esc(t('username'))}</label>
          <input class="input" id="auth-user" name="username" autocomplete="username" required minlength="2" value="${setup ? 'admin' : ''}" />
        </div>
        ${setup ? `<div class="field"><label for="auth-setup-token">${esc(t('setupToken'))}</label><input class="input mono" id="auth-setup-token" name="setup_token" autocomplete="off" spellcheck="false" required placeholder="${esc(t('setupTokenPlaceholder'))}" /></div>` : ''}
        <div class="field">
          <label for="auth-pass">${esc(t('password'))}</label>
          <input class="input" id="auth-pass" name="password" type="password" autocomplete="${setup ? 'new-password' : 'current-password'}" required minlength="6" />
        </div>
        ${setup ? `<div class="field"><label for="auth-pass2">${esc(t('passwordConfirm'))}</label><input class="input" id="auth-pass2" name="password2" type="password" autocomplete="new-password" required minlength="6" /></div>` : ''}
        <div id="auth-err" style="color:var(--err);font-size:12px;margin-bottom:12px;min-height:18px"></div>
        <button class="btn btn-primary" type="submit" style="width:100%;min-height:42px">${esc(setup ? t('createAdmin') : t('signIn'))}</button>
        ${!setup ? `<button class="btn btn-ghost" type="button" id="auth-forgot" style="width:100%;margin-top:8px">${esc(t('forgotPassword'))}</button>` : ''}
      </form>
    </div>
  `;
}

function bindAuthEvents() {
  document.getElementById('auth-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = document.getElementById('auth-err');
    errEl.textContent = '';
    const fd = new FormData(e.target);
    const username = String(fd.get('username') || '').trim();
    const password = String(fd.get('password') || '');
    if (state.needsSetup && password !== String(fd.get('password2') || '')) {
      errEl.textContent = t('passMismatch');
      return;
    }
    const setupToken = String(fd.get('setup_token') || '').trim();
    try {
      const body = state.needsSetup ? { username, password, setup_token: setupToken } : { username, password };
      resetFilesState();
      const res = await api(state.needsSetup ? '/api/auth/setup' : '/api/auth/login', { method: 'POST', body });
      try { sessionStorage.removeItem('hc_pending_lock'); } catch {}
      state.needsSetup = false;
      state.authenticated = true;
      state.locked = false;
      state.sessionsCount = Number(res.sessions_count) || 1;
      state.recoveryCodesRemaining = Array.isArray(res.recovery_codes) ? res.recovery_codes.length : (Number(res.recovery_codes_remaining) || 0);
      applyAuthIdentity(res);
      state.csrf = res.csrf || '';
      state.sysUnlockedUntil = 0;
      if (res.prefs) applyPrefs(res.prefs);
      if (!state.mustChangePassword && !(Array.isArray(res.recovery_codes) && res.recovery_codes.length) && followSsoReturn()) return;
      runtime.lastActivityAt = Date.now();
      if (state.mustChangePassword) {
        stopPolling();
        render();
        return;
      }
      await loadCoreData();
      startPolling();
      render();
      if (Array.isArray(res.recovery_codes) && res.recovery_codes.length) showRecoveryCodesModal(res.recovery_codes);
    } catch (err) {
      errEl.textContent = err.message;
    }
  });
  document.getElementById('auth-forgot')?.addEventListener('click', () => {
    authRecoverMode = true;
    render();
  });
  document.getElementById('auth-back-login')?.addEventListener('click', () => {
    authRecoverMode = false;
    render();
  });
  document.getElementById('auth-recover-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = document.getElementById('auth-recover-err');
    errEl.textContent = '';
    const fd = new FormData(e.target);
    const username = String(fd.get('username') || '').trim();
    const code = String(fd.get('code') || '').trim();
    const newPassword = String(fd.get('new_password') || '');
    if (newPassword !== String(fd.get('new_password2') || '')) {
      errEl.textContent = t('passMismatch');
      return;
    }
    try {
      const res = await api('/api/auth/recover', { method: 'POST', body: { username, code, new_password: newPassword } });
      authRecoverMode = false;
      try { sessionStorage.removeItem('hc_pending_lock'); } catch {}
      state.needsSetup = false;
      state.authenticated = true;
      state.locked = false;
      state.sessionsCount = Number(res.sessions_count) || 1;
      state.recoveryCodesRemaining = Array.isArray(res.recovery_codes) ? res.recovery_codes.length : 0;
      applyAuthIdentity(res);
      state.csrf = res.csrf || '';
      state.sysUnlockedUntil = 0;
      if (res.prefs) applyPrefs(res.prefs);
      runtime.lastActivityAt = Date.now();
      if (state.mustChangePassword) {
        stopPolling();
        render();
        return;
      }
      await loadCoreData();
      startPolling();
      render();
      if (Array.isArray(res.recovery_codes) && res.recovery_codes.length) showRecoveryCodesModal(res.recovery_codes);
    } catch (err) {
      errEl.textContent = err.message;
    }
  });
}

// ---- Modals ----
function showRecoveryCodesModal(codes) {
  const text = (codes || []).join('\n');
  showModal(
    `${icon('lock', 18)} ${esc(t('recoveryCodesTitle'))}`,
    `<p class="store-info" style="margin-top:0">${esc(t('recoveryCodesNote'))}</p>
     <pre id="recovery-code-list" class="recovery-code-list" tabindex="0">${esc(text)}</pre>`,
    `<button class="btn" id="recovery-copy">${icon('copy', 14)} ${esc(t('recoveryCopy'))}</button>
     <button class="btn btn-primary" id="recovery-ok">${esc(t('recoverySaved'))}</button>`
  );
  document.getElementById('recovery-copy')?.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(text);
      toast(t('recoveryCopied'));
    } catch {
      const pre = document.getElementById('recovery-code-list');
      if (pre) {
        const range = document.createRange();
        range.selectNodeContents(pre);
        const sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
      }
      toast(t('recoveryCopy'));
    }
  });
  document.getElementById('recovery-ok')?.addEventListener('click', closeModal);
}

function closeModal(keepGuard = false) {
  const keep = keepGuard === true;
  if (state.logTimer) { clearInterval(state.logTimer); state.logTimer = null; }
  if (state.cloudOAuthSessionId) {
    const sid = state.cloudOAuthSessionId;
    state.cloudOAuthSessionId = null;
    api(`/api/cloud/oauth/${encodeURIComponent(sid)}`, { method: 'DELETE' }).catch(() => {});
  }
  $modalRoot.querySelector('dialog[open]')?.close();
  $modalRoot.innerHTML = '';
  if (!keep) syncBackGuard();
}

function showModal(title, bodyHTML, footHTML = '', large = false, topLayer = false) {
  closeModal(true);
  const tag = topLayer ? 'dialog' : 'div';
  $modalRoot.innerHTML = `
    <${tag} class="modal-backdrop" id="modal-bg" ${topLayer ? 'aria-labelledby="modal-title"' : ''}>
      <div class="modal ${large ? 'modal-lg' : ''}" ${topLayer ? '' : 'role="dialog" aria-modal="true" aria-labelledby="modal-title"'}>
        <div class="modal-head">
          <h3 class="modal-title" id="modal-title">${title}</h3>
          <button class="btn btn-ghost btn-icon" id="modal-x" aria-label="Kapat">${icon('close', 18)}</button>
        </div>
        <div class="modal-body">${bodyHTML}</div>
        ${footHTML ? `<div class="modal-foot">${footHTML}</div>` : ''}
      </div>
    </${tag}>
  `;
  const bg = document.getElementById('modal-bg');
  document.getElementById('modal-x').addEventListener('click', () => closeModal());
  bg.addEventListener('click', (e) => { if (e.target === bg) closeModal(); });
  if (topLayer) {
    bg.addEventListener('cancel', (e) => { e.preventDefault(); closeModal(); });
    bg.showModal();
  }
  syncBackGuard();
}

// ---- Uygulama içi onay / giriş kutuları (tarayıcı confirm/prompt yerine) ----
let hcDialogState = null;

function finishHcDialog(value, keepGuard = false) {
  const st = hcDialogState;
  hcDialogState = null;
  document.getElementById('hc-dialog-root')?.remove();
  if (!keepGuard) syncBackGuard();
  if (st?.resolve) st.resolve(value);
}

function buildHcDialog({ title, iconName = 'info', bodyHTML = '', danger = false, okText = 'Tamam', cancelText = 'İptal' }) {
  const root = document.createElement('div');
  root.id = 'hc-dialog-root';
  root.className = 'hc-dialog-backdrop';
  root.innerHTML = `<div class="hc-dialog ${danger ? 'is-danger' : ''}" role="alertdialog" aria-modal="true" aria-labelledby="hc-dialog-title">
    <div class="hc-dialog-head">
      <span class="hc-dialog-ico" aria-hidden="true">${icon(iconName, 18)}</span>
      <h3 class="hc-dialog-title" id="hc-dialog-title">${esc(title)}</h3>
    </div>
    <div class="hc-dialog-body">${bodyHTML}</div>
    <div class="hc-dialog-foot">
      <button type="button" class="btn" id="hc-dialog-cancel">${esc(cancelText)}</button>
      <button type="button" class="btn ${danger ? 'btn-danger-solid' : 'btn-primary'}" id="hc-dialog-ok">${esc(okText)}</button>
    </div>
  </div>`;
  return root;
}

function confirmDialog(message, opts = {}) {
  return new Promise((resolve) => {
    if (hcDialogState) finishHcDialog(hcDialogState.cancelValue ?? null, true);
    const danger = opts.danger !== false;
    const root = buildHcDialog({
      title: opts.title || 'Onay gerekli',
      iconName: opts.icon || (danger ? 'trash' : 'info'),
      bodyHTML: `<div class="hc-dialog-msg">${esc(message)}</div>`,
      danger,
      okText: opts.confirmText || 'Tamam',
      cancelText: opts.cancelText || 'İptal',
    });
    document.body.appendChild(root);
    hcDialogState = { resolve, cancelValue: false };
    syncBackGuard();
    root.addEventListener('mousedown', (e) => { if (e.target === root) finishHcDialog(false); });
    root.querySelector('#hc-dialog-cancel')?.addEventListener('click', () => finishHcDialog(false));
    root.querySelector('#hc-dialog-ok')?.addEventListener('click', () => finishHcDialog(true));
    setTimeout(() => root.querySelector('#hc-dialog-cancel')?.focus(), 0);
  });
}

function choiceDialog(message, choices, opts = {}) {
  return new Promise((resolve) => {
    if (hcDialogState) finishHcDialog(hcDialogState.cancelValue ?? null, true);
    const root = buildHcDialog({
      title: opts.title || 'Bir seçim yap',
      iconName: opts.icon || 'info',
      bodyHTML: `<div class="hc-dialog-msg">${esc(message)}</div>`,
      danger: false,
      okText: 'Tamam',
      cancelText: 'İptal',
    });
    const foot = root.querySelector('.hc-dialog-foot');
    foot.innerHTML = (choices || []).map((c, i) => `<button type="button" class="btn ${c.primary ? 'btn-primary' : ''} ${c.danger ? 'btn-danger' : ''}" data-hc-choice="${i}">${esc(c.label)}</button>`).join('') + '<button type="button" class="btn" data-hc-choice="cancel">İptal</button>';
    document.body.appendChild(root);
    hcDialogState = { resolve, cancelValue: opts.cancelValue ?? null };
    syncBackGuard();
    root.addEventListener('mousedown', (e) => { if (e.target === root) finishHcDialog(opts.cancelValue ?? null); });
    foot.querySelectorAll('[data-hc-choice]').forEach((b) => b.addEventListener('click', () => {
      const i = b.dataset.hcChoice;
      finishHcDialog(i === 'cancel' ? (opts.cancelValue ?? null) : choices[Number(i)]?.value);
    }));
    setTimeout(() => foot.querySelector('[data-hc-choice]')?.focus(), 0);
  });
}

function promptDialog(title, defaultValue = '', opts = {}) {
  return new Promise((resolve) => {
    if (hcDialogState) finishHcDialog(hcDialogState.cancelValue ?? null, true);
    const root = buildHcDialog({
      title: opts.title || 'Değer girin',
      iconName: opts.icon || 'edit',
      bodyHTML: `<label class="hc-dialog-lbl" for="hc-dialog-input">${esc(title)}</label><input class="input hc-dialog-input" id="hc-dialog-input" value="${esc(defaultValue || '')}" autocomplete="off" spellcheck="false" />`,
      danger: false,
      okText: opts.confirmText || 'Tamam',
      cancelText: opts.cancelText || 'İptal',
    });
    document.body.appendChild(root);
    hcDialogState = { resolve, cancelValue: null };
    syncBackGuard();
    const inp = root.querySelector('#hc-dialog-input');
    const submit = () => {
      const val = (inp?.value || '').trim();
      if (!val) { inp?.focus(); return; }
      finishHcDialog(val);
    };
    root.addEventListener('mousedown', (e) => { if (e.target === root) finishHcDialog(null); });
    root.querySelector('#hc-dialog-cancel')?.addEventListener('click', () => finishHcDialog(null));
    root.querySelector('#hc-dialog-ok')?.addEventListener('click', submit);
    setTimeout(() => { if (inp) { inp.focus(); inp.select(); } }, 0);
  });
}

document.addEventListener('keydown', (e) => {
  if (!hcDialogState) return;
  if (e.key === 'Escape') {
    e.preventDefault();
    e.stopPropagation();
    finishHcDialog(hcDialogState.cancelValue ?? null);
  } else if (e.key === 'Enter' && e.target?.id === 'hc-dialog-input') {
    e.preventDefault();
    e.stopPropagation();
    document.getElementById('hc-dialog-ok')?.click();
  }
}, true);

// The tab marker covers a reload while the server lock request is in flight.
function persistSessionLock() {
  const token = state.csrf;
  try { sessionStorage.setItem('hc_pending_lock', token); } catch {}
  api('/api/auth/lock', { method: 'POST', keepalive: true }).then(() => {
    try {
      if (sessionStorage.getItem('hc_pending_lock') === token) sessionStorage.removeItem('hc_pending_lock');
    } catch {}
  }).catch((err) => {
    if (state.locked && state.csrf === token) toast('Kilit sunucuyla eşitlenemedi: ' + err.message, 'err');
  });
}

function lockScreen(persist = true) {
  if (!state.authenticated || state.locked) return;
  state.locked = true;
  state.sysUnlockedUntil = 0;
  if (persist) persistSessionLock();
  disposeXterm();
  disconnectTerminalWS();
  disconnectRFB();
  closeModal();
  removeCtxMenu();
  state.ccOpen = false;
  state.appMenuOpen = false;
  state.notifOpen = false;
  state.jobsOpen = false;
  state.clockOpen = false;
  render();
}

function renderLockOverlay() {
  const clk = clockStrings();
  return `
    <div class="lock-overlay" role="dialog" aria-modal="true" aria-label="Ekran Kilitli">
      <div class="lock-clock">
        <div class="lock-time" id="lock-clock-time">${esc(clk.time)}</div>
        <div class="lock-date" id="lock-clock-date">${esc(clk.fullDate)}</div>
      </div>
      <div class="lock-card">
        <div class="lock-icon">${icon('lock', 24)}</div>
        <div class="lock-user">${esc(state.displayName || state.username || 'Yönetici')}</div>
        <form id="lock-unlock-form" autocomplete="off">
          <input class="input" id="lock-pass-inp" name="password" type="password" placeholder="Kilidi açmak için parola..." required autofocus />
          <p class="lock-err" id="lock-err" role="alert"></p>
          <div class="lock-actions">
            <button class="btn btn-primary" type="submit">Kilidi Aç</button>
            <button class="btn btn-ghost btn-sm" type="button" id="btn-lock-logout">${icon('logout', 14)} Tam Çıkış Yap</button>
          </div>
        </form>
      </div>
    </div>
  `;
}

function bindLockEvents() {
  const inp = document.getElementById('lock-pass-inp');
  setTimeout(() => inp?.focus(), 20);
  document.getElementById('lock-unlock-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = document.getElementById('lock-err');
    if (errEl) errEl.textContent = '';
    const password = String(new FormData(e.target).get('password') || '');
    try {
      const res = await api('/api/auth/login', { method: 'POST', body: { username: state.username, password }, ignoreAuthLogout: true });
      try { sessionStorage.removeItem('hc_pending_lock'); } catch {}
      resetFilesState();
      state.csrf = res.csrf || state.csrf;
      state.sessionsCount = Number(res.sessions_count) || state.sessionsCount || 1;
      state.recoveryCodesRemaining = Number(res.recovery_codes_remaining) || state.recoveryCodesRemaining || 0;
      state.locked = false;
      if (res.prefs) applyPrefs(res.prefs);
      if (followSsoReturn()) return;
      runtime.lastActivityAt = Date.now();
      await loadCoreData();
      render();
      if (isWinVisible('terminal') && state.termEnabled) connectTerminalWS();
    } catch (err) {
      if (errEl) errEl.textContent = err.message || 'Parola hatalı';
      if (inp) { inp.value = ''; inp.focus(); }
    }
  });
  document.getElementById('btn-lock-logout')?.addEventListener('click', async () => {
    try {
      await logoutOnServer();
    } catch (err) {
      const errEl = document.getElementById('lock-err');
      if (errEl) errEl.textContent = 'Çıkış yapılamadı: ' + (err?.message || 'sunucu yanıt vermedi') + ' — tekrar deneyin';
      return;
    }
    dropLocalSession();
  });
}

function bindPageEvents() {
  // CSP-safe image fallbacks (cached URLs render immediately without flicker/re-fade)
  document.querySelectorAll('img[data-fallback-img]').forEach((img) => {
    const rawSrc = img.getAttribute('src') || '';
    const fallback = img.parentElement?.querySelector('.tile-fallback-ic');
    const markLoaded = (instant) => {
      if (img.naturalWidth > 0) {
        if (rawSrc) loadedIconURLs.add(rawSrc);
        if (instant) {
          img.classList.add('no-fade');
          fallback?.classList.add('no-fade');
        }
        img.classList.add('is-loaded');
        img.classList.remove('is-loading');
        fallback?.classList.add('is-hidden');
      } else {
        if (rawSrc) failedIconURLs.add(rawSrc);
        img.remove();
        fallback?.classList.remove('is-hidden');
      }
    };
    const onError = () => {
      if (rawSrc) failedIconURLs.add(rawSrc);
      img.remove();
      fallback?.classList.remove('is-hidden');
    };
    if (img.complete) {
      if (img.naturalWidth > 0) markLoaded(true);
      else onError();
      return;
    }
    img.addEventListener('load', () => markLoaded(false), { once: true });
    img.addEventListener('error', onError, { once: true });
  });
  document.querySelectorAll('[data-stop-prop]').forEach((el) => el.addEventListener('click', (e) => e.stopPropagation()));

  document.getElementById('btn-add-bm')?.addEventListener('click', () => openBookmarkModal());
  document.getElementById('btn-refresh')?.addEventListener('click', async () => { await loadCoreData(); render(); toast('Yenilendi'); });
  document.getElementById('btn-new-stack')?.addEventListener('click', () => openStackModal(''));
  document.querySelectorAll('[data-img-check]').forEach((b) => b.addEventListener('click', () => { loadImageUpdates(true, true); }));

  // Container & bookmark actions
  document.querySelectorAll('[data-cact]').forEach((b) => b.addEventListener('click', async (e) => {
    e.stopPropagation();
    const act = b.dataset.cact, id = b.dataset.cid;
    if (act === 'remove' && !(await confirmDialog('Bu konteyner durdurulup kalıcı olarak silinsin mi? Stack YAML’ı ayrı kalır.'))) return;
    b.disabled = true;
    try { await api(`/api/containers/${encodeURIComponent(id)}/${act}`, { method: 'POST' }); toast(`Tamamlandı: ${act}`); await loadCoreData(); render(); }
    catch (err) { toast(err.message, 'err'); b.disabled = false; }
  }));
  document.querySelectorAll('[data-clogs]').forEach((b) => b.addEventListener('click', (e) => { e.stopPropagation(); openLogsModal(b.dataset.clogs, b.dataset.cname); }));
  document.querySelectorAll('[data-cinspect]').forEach((b) => b.addEventListener('click', (e) => { e.stopPropagation(); openInspectModal(b.dataset.cinspect, b.dataset.cname); }));
  document.querySelectorAll('[data-edit-bm]').forEach((b) => b.addEventListener('click', (e) => {
    e.stopPropagation();
    const bm = state.bookmarks.find((x) => x.id === b.dataset.editBm);
    if (bm) openBookmarkModal(bm);
  }));
  document.querySelectorAll('[data-del-bm]').forEach((b) => b.addEventListener('click', async (e) => {
    e.stopPropagation();
    try { await api(`/api/bookmarks/${encodeURIComponent(b.dataset.delBm)}`, { method: 'DELETE' }); toast('Kısayol silindi'); await loadCoreData(); render(); }
    catch (err) { toast(err.message, 'err'); }
  }));
  document.querySelectorAll('[data-copy-text]').forEach((b) => b.addEventListener('click', () => { copyText(b.dataset.copyText, `Kopyalandı: ${b.dataset.copyText}`); }));
  if (!state.win) bindDesktopEvents();
  if (isWinVisible("store") || isWinVisible("docker")) bindStackEvents();
  if (state.ccOpen || isWinVisible("settings")) bindAppearanceEvents();
  if (isWinVisible("store")) bindStoreEvents();
  if (isWinVisible("files")) bindFilesEvents();
  if (isWinVisible("docker")) bindDockerEvents();
  if (isWinVisible("terminal")) bindTerminalEvents();
  if (isWinVisible("vnc")) bindVncEvents();
  if (isWinVisible("security")) bindSecurityEvents();
  if (isWinVisible("updatecenter")) bindUpdateCenterEvents();
  if (isWinVisible("settings")) bindSettingsEvents();
}

function dismissDockTools(e) {
  const more = document.querySelector('#dock-more[aria-expanded="true"]');
  if (more && !e.target.closest('#dock-more, #dock-tools')) more.ariaExpanded = 'false';
}

document.addEventListener('pointerdown', dismissDockTools);

document.addEventListener('focusin', dismissDockTools);

let vncResponsiveRenderPending = false;
function finishVncResponsiveRender() {
  if (!vncResponsiveRenderPending || vncStageIsFull()) return;
  vncResponsiveRenderPending = false;
  if (state.authenticated && !state.locked && isWinVisible('vnc')) render();
}
document.addEventListener('fullscreenchange', finishVncResponsiveRender);
document.addEventListener('alcove:vnc-pseudo-fullscreen-exit', finishVncResponsiveRender);

window.matchMedia('(max-width: 760px)').addEventListener('change', ({ matches }) => {
  const more = document.getElementById('dock-more');
  if (more) {
    if (matches && document.activeElement?.closest?.('#dock-tools')) more.focus();
    if (!matches && document.activeElement === more) document.querySelector('#dock-tools button')?.focus();
    more.ariaExpanded = 'false';
  }
  const dockPos = matches ? 'bottom' : state.prefs.dock_position;
  for (const el of [document.getElementById('dock-wrap'), document.getElementById('dock-hotzone')]) {
    if (!el) continue;
    el.classList.remove('dock-pos-bottom', 'dock-pos-left', 'dock-pos-right', 'revealed');
    el.classList.add(`dock-pos-${dockPos}`);
  }
  if (state.authenticated && !state.locked) {
    // Replacing the fullscreen element during rotation makes the browser exit fullscreen.
    vncResponsiveRenderPending = vncStageIsFull();
    if (!vncResponsiveRenderPending) render();
  }
  if (isWinVisible('terminal')) setTimeout(fitXterm, 180);
});

document.addEventListener('click', (e) => {
  removeCtxMenu();
  if (state.ccOpen && !e.target.closest('#cc-pop')) { state.ccOpen = false; render(); }
  if (state.appMenuOpen && !e.target.closest('#app-menu-pop') && !e.target.closest('#btn-app-menu')) { state.appMenuOpen = false; render(); }
  if (state.notifOpen && !e.target.closest('#notif-pop') && !e.target.closest('#btn-notif')) { state.notifOpen = false; render(); }
  if (state.jobsOpen && !e.target.closest('#jobs-pop') && !e.target.closest('#btn-jobs')) { state.jobsOpen = false; render(); }
  if (state.clockOpen && !e.target.closest('#clock-pop') && !e.target.closest('#btn-clock')) { state.clockOpen = false; render(); }
});

// Universal right-click handler: block native browser menu everywhere on Alcove.
document.addEventListener('contextmenu', (e) => {
  const target = e.target;
  // Logs, error output and toasts keep the native menu so text can be selected/copied
  // (mobile long-press otherwise loses the selection handle to the desktop menu).
  if (target?.closest?.('.job-err, .job-pre, .inst-log, .log-view, pre, code, .toast')) return;
  e.preventDefault();
  if (target?.closest?.('.ctx-menu')) return;

  // Check .xterm before text inputs so xterm's hidden helper textarea gets the terminal menu.
  if (target?.closest?.('.xterm')) {
    openTerminalCtxMenu(e.clientX, e.clientY);
    return;
  }

  const editable = target?.closest?.('input, textarea, [contenteditable]');
  const isTextInput = editable && (
    editable.tagName === 'TEXTAREA' ||
    (editable.isContentEditable && editable.tagName !== 'INPUT') ||
    (editable.tagName === 'INPUT' && !['checkbox', 'radio', 'range', 'file', 'button', 'submit', 'reset', 'color', 'image'].includes((editable.type || 'text').toLowerCase()))
  );
  if (isTextInput) {
    openTextCtxMenu(e.clientX, e.clientY, editable);
    return;
  }

  // Wallpaper side margins outside #desktop-canvas when desktop is active (no open window/modal)
  if (
    state.authenticated &&
    !state.win &&
    $modalRoot.children.length === 0 &&
    !target?.closest?.('dialog, .topbar, .topbar-pop-left, .clock-pop, .cc-pop, .jobs-pop, .dock-wrap, .app-tile, .widget, .stopped-strip, .hero-greeting, .hc-cmd-search, .launchpad-head, .edit-mode-bar, .widget-restore-bar, button, a, input, textarea, select')
  ) {
    openDesktopCtxMenu(e.clientX, e.clientY);
    return;
  }

  // Everywhere else: close any open custom menu and stay silent.
  removeCtxMenu();
});

['pointerdown', 'keydown', 'mousemove', 'wheel'].forEach((evName) => {
  document.addEventListener(evName, () => {
    if (state.authenticated && !state.locked) runtime.lastActivityAt = Date.now();
  }, { passive: true });
});

document.addEventListener('keydown', (e) => {
  if (document.querySelector('dialog[open]')) return;
  if (state.locked) {
    if ((e.metaKey || e.ctrlKey) && ['k', 'h'].includes(e.key.toLowerCase())) e.preventDefault();
    if (e.key === 'Escape') e.preventDefault();
    return;
  }
  if (DEVICE_PROFILE !== 'mobile' && state.authenticated && e.altKey && !e.ctrlKey && !e.metaKey && e.key.toLowerCase() === 'l') {
    e.preventDefault();
    lockScreen();
    return;
  }
  const inXterm = !!e.target?.closest?.('.xterm');
  const inNoVNC = !!e.target?.closest?.('#novnc-screen');
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    if (!state.authenticated || inXterm || inNoVNC) return;
    e.preventDefault();
    openCommandPalette();
  } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'h' && isWinVisible('files')) {
    e.preventDefault();
    state.filesShowHidden = !state.filesShowHidden;
    render();
  } else if (
    (e.metaKey || e.ctrlKey) &&
    ['c', 'x', 'v'].includes(e.key.toLowerCase()) &&
    isWinVisible('files') &&
    !inXterm &&
    !inNoVNC &&
    $modalRoot.children.length === 0 &&
    !(e.target && ['INPUT', 'TEXTAREA', 'SELECT'].includes(e.target.tagName))
  ) {
    const key = e.key.toLowerCase();
    const hasTextSel = (window.getSelection?.()?.toString() || '').length > 0;
    if ((key === 'c' || key === 'x') && state.filesSelected.length > 0 && !hasTextSel) {
      e.preventDefault();
      const byPath = new Map((state.filesListing?.entries || []).map((en) => [en.path, en]));
      const items = state.filesSelected.map((p) => {
        const en = byPath.get(p);
        return { path: p, name: en?.name || p.split('/').pop() || p, is_dir: !!en?.is_dir };
      });
      setFileClipboard(key === 'x' ? 'cut' : 'copy', items);
    } else if (key === 'v' && state.fileClipboard?.items?.length) {
      e.preventDefault();
      pasteClipboardHere();
    }
  } else if (e.key === 'Backspace' && !e.ctrlKey && !e.metaKey && !e.altKey) {
    // Tarayıcının "geri" kısayolu olarak sayfadan çıkmasını engelle; Dosyalar'da üst klasöre dön.
    const t = e.target;
    const editing = !!t?.closest?.('input, textarea, select, [contenteditable=""], [contenteditable="true"]') || !!t?.isContentEditable;
    if (editing || inXterm || inNoVNC) return;
    e.preventDefault();
    if (document.getElementById('hc-dialog-root')) return;
    if ($modalRoot.children.length === 0 && isWinVisible('files')) filesBackOnce();
  } else if (e.key === 'Escape') {
    // 1. Mobile dock "More" menu
    const more = document.querySelector('#dock-more[aria-expanded="true"]');
    if (more) { e.preventDefault(); more.ariaExpanded = 'false'; more.focus(); return; }
    // 2. Custom right-click context menu
    if (document.getElementById('hc-ctx-menu')) { e.preventDefault(); removeCtxMenu(); return; }
    // 3. Topbar popovers
    if (state.ccOpen || state.appMenuOpen || state.notifOpen || state.jobsOpen || state.clockOpen) {
      e.preventDefault();
      state.ccOpen = false; state.appMenuOpen = false; state.notifOpen = false; state.jobsOpen = false; state.clockOpen = false;
      render();
      return;
    }
    // 4. Open modal
    if ($modalRoot.children.length > 0) { e.preventDefault(); closeModal(); return; }
    // 5. Open OS window (in live terminal xterm or noVNC screen: plain Esc goes to remote session, Shift+Esc closes)
    if (state.win) {
      if ((isWinVisible('terminal') && inXterm && !e.shiftKey) || (isWinVisible('vnc') && inNoVNC && !e.shiftKey)) return;
      e.preventDefault();
      closeSpecificWin(state.splitWin || state.win);
      return;
    }
    // 6. Desktop edit mode
    if (state.desktopEdit) {
      e.preventDefault();
      state.desktopEdit = false;
      render();
    }
  }
});

window.addEventListener('popstate', handlePopState);

// ---- Ortak özel açılır liste (select) ------------------------------------
let hcSelectDialog = null;
let hcSelectSource = null;

function ensureHcSelectDialog() {
  if (hcSelectDialog) return hcSelectDialog;
  const d = document.createElement('dialog');
  d.className = 'hc-select-dialog';
  d.setAttribute('aria-label', 'Seçenekler');
  d.innerHTML = `<div class="hc-select-grab" aria-hidden="true"></div>
    <div class="hc-select-head"><span class="hc-select-title"></span><button type="button" class="hc-select-close" data-hc-select-close aria-label="Seçenekleri kapat">${icon('close', 16)}</button></div>
    <div class="hc-select-list" role="listbox"></div>`;
  document.body.appendChild(d);
  d.addEventListener('click', (e) => {
    e.stopPropagation();
    if (e.target === d || e.target.closest?.('[data-hc-select-close]')) { d.close(); return; }
    const item = e.target.closest?.('.hc-select-item');
    if (item && !item.disabled) chooseHcSelect(Number(item.dataset.idx));
  });
  d.addEventListener('keydown', (e) => {
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return;
    const items = [...d.querySelectorAll('.hc-select-item:not(:disabled)')];
    if (!items.length) return;
    e.preventDefault();
    const cur = items.indexOf(document.activeElement);
    let idx = cur < 0 ? 0 : cur;
    if (e.key === 'ArrowDown') idx = (cur + 1) % items.length;
    else if (e.key === 'ArrowUp') idx = (cur - 1 + items.length) % items.length;
    else if (e.key === 'End') idx = items.length - 1;
    else if (e.key === 'Home') idx = 0;
    items[idx]?.focus();
  });
  d.addEventListener('close', () => { hcSelectSource = null; });
  hcSelectDialog = d;
  return d;
}

function hcSelectLabel(sel) {
  if (sel.id) {
    const lab = [...document.querySelectorAll('label[for]')].find((l) => l.htmlFor === sel.id);
    if (lab) return lab.textContent.replace(/\s+/g, ' ').trim();
  }
  return sel.getAttribute('aria-label') || sel.getAttribute('title') || '';
}

function openHcSelect(sel) {
  if (!sel || sel.disabled || sel.multiple || sel.size > 1) return;
  const d = ensureHcSelectDialog();
  if (d.open) d.close();
  hcSelectSource = sel;
  try { sel.focus({ preventScroll: true }); } catch {}
  const label = hcSelectLabel(sel);
  const head = d.querySelector('.hc-select-head');
  const title = d.querySelector('.hc-select-title');
  if (title) title.textContent = label;
  if (head) head.style.display = label ? '' : 'none';
  const list = d.querySelector('.hc-select-list');
  list.innerHTML = [...sel.options].map((opt, i) => `
    <button type="button" class="hc-select-item${opt.selected ? ' is-selected' : ''}" role="option" aria-selected="${opt.selected}" data-idx="${i}"${opt.disabled ? ' disabled' : ''}>
      <span class="hc-select-item-label">${esc(opt.text)}</span>
      <span class="hc-select-check" aria-hidden="true">${opt.selected ? icon('check', 16) : ''}</span>
    </button>`).join('');
  // Anchored on every screen: tapping a select opens next to the control
  // instead of a full-width bottom sheet. Flip above when below is tight.
  const r = sel.getBoundingClientRect();
  const width = Math.round(Math.min(Math.max(r.width, 220), 340, window.innerWidth - 16));
  d.style.width = `${width}px`;
  d.showModal();
  const dh = d.offsetHeight;
  let top = r.bottom + 6;
  if (top + dh > window.innerHeight - 8) top = Math.max(8, r.top - dh - 6);
  const left = Math.min(Math.max(8, r.left), window.innerWidth - width - 8);
  d.style.left = `${Math.round(left)}px`;
  d.style.top = `${Math.round(top)}px`;
  const focusItem = d.querySelector('.hc-select-item.is-selected:not(:disabled)') || d.querySelector('.hc-select-item:not(:disabled)');
  focusItem?.focus({ preventScroll: true });
}

function chooseHcSelect(idx) {
  const sel = hcSelectSource;
  const opt = sel?.options?.[idx];
  const d = hcSelectDialog;
  if (!opt) { if (d?.open) d.close(); return; }
  const val = opt.value;
  if (d?.open) d.close();
  if (sel && sel.value !== val) {
    sel.value = val;
    sel.dispatchEvent(new Event('input', { bubbles: true }));
    sel.dispatchEvent(new Event('change', { bubbles: true }));
  }
}

function isHcSelectTarget(target) {
  const sel = target?.closest?.('select.input, select.select');
  return sel && !sel.disabled && !sel.multiple && sel.size <= 1 ? sel : null;
}

document.addEventListener('mousedown', (e) => {
  if (isHcSelectTarget(e.target)) e.preventDefault();
}, true);
document.addEventListener('click', (e) => {
  const sel = isHcSelectTarget(e.target);
  if (!sel) return;
  e.preventDefault();
  e.stopPropagation();
  openHcSelect(sel);
}, true);
document.addEventListener('keydown', (e) => {
  if (hcSelectDialog?.open) return;
  const sel = isHcSelectTarget(e.target);
  if (!sel) return;
  if (['Enter', ' ', 'ArrowDown', 'ArrowUp'].includes(e.key)) {
    e.preventDefault();
    e.stopPropagation();
    openHcSelect(sel);
  }
}, true);

initExtraI18n();
boot();

export { allJobs, api, bindJobsPopEvents, choiceDialog, closeModal, confirmDialog, copyText, dropLocalSession, loadCoreData, loadImageUpdates, lockScreen, logoutOnServer, pollJobsNow, promptDialog, releaseBackGuard, render, showModal, showRecoveryCodesModal, startFastJobPoll, syncBackGuard, toast, trimLocalJobs, updateJobsUI };
