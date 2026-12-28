import { api, closeModal, copyText, loadCoreData, render, showModal, toast } from "./app.js?v=pkg236";
import { openCtxMenu, openWin } from "./desktop.js?v=pkg236";
import { appURL, esc, isWinVisible, runtime, state, t } from "./state.js?v=pkg236";
import { openInstallModal } from "./store.js?v=pkg236";
import { attachTouchpad, bindMobileKeyboardInput, isCoarsePointer, sendUnicodeText } from "./vnc-touch.js?v=pkg236";
import { icon } from "/icons.js?v=pkg236";

// Live interactive xterm.js PTY WebSocket session (persists across UI re-renders)

let termStatus = 'disconnected'; // disconnected | connecting | connected
let termConnectGen = 0;
let termPendingFrames = [];
let termKeepaliveTimer = null;
let termReconnectTimer = null;
let termReplaced = false;
let termAutoSuppressed = false;
let termWakeBound = false;

let xtermFit = null;

let xtermResizeObs = null;

let xtermResizeTimer = null;

const TERM_FONT_FAMILY = '"IBM Plex Mono", "DejaVu Sans Mono", ui-monospace, monospace';
let termFontReady = !(typeof document !== 'undefined' && document.fonts && document.fonts.load);
let termFontPending = null;

function ensureTermFont() {
  if (termFontReady) return Promise.resolve();
  if (!termFontPending) {
    const sample = 'demo@host:~$ 0123456789 ğüşıöçĞÜŞİÖÇ';
    termFontPending = Promise.allSettled([
      document.fonts.load('400 14px "IBM Plex Mono"', sample),
      document.fonts.load('700 14px "IBM Plex Mono"', sample),
    ]).then(() => document.fonts.ready).catch(() => {}).then(() => {
      termFontReady = true;
      termFontPending = null;
    });
  }
  return termFontPending;
}

// Live noVNC RFB session (persists across UI re-renders)

let novncStatus = 'disconnected'; // disconnected | connecting | connected | auth | error
let novncError = '';

let novncScale = true;

let novncLastClipboard = '';

let novncActiveKey = '';

let novncAuthRequired = false;

let novncAuthMsg = '';

let novncConnectGen = 0;

let novncModulePromise = null;
let novncShowKeys = false;
let novncTouchpad = null;
let novncKbdCtrl = null;
function loadVncMouseMode() {
  try {
    const saved = localStorage.getItem('alcove_vnc_mouse_mode');
    if (saved === '1') return true;
    if (saved === '0') return false;
  } catch {}
  return isCoarsePointer();
}
let novncMouseMode = loadVncMouseMode();
function setVncMouseMode(on) {
  novncMouseMode = !!on;
  try { localStorage.setItem('alcove_vnc_mouse_mode', novncMouseMode ? '1' : '0'); } catch {}
  novncTouchpad?.setEnabled(novncMouseMode);
  const tb = document.getElementById('btn-novnc-mouse');
  if (tb) {
    tb.classList.toggle('btn-primary', novncMouseMode);
    tb.textContent = novncMouseMode ? 'Fare Modu' : 'Dokunmatik';
  }
  const fb = document.getElementById('btn-novnc-fab-mode');
  if (fb) {
    fb.classList.toggle('is-active', novncMouseMode);
    fb.setAttribute('aria-pressed', String(novncMouseMode));
    fb.textContent = novncMouseMode ? 'Fare' : 'Dokun';
  }
}

// ---- Window: Built-in Web Terminal (Real xterm.js PTY — Host + Container Exec) ----
function renderTerminalWindow() {
  if (!state.termEnabled) {
    return `<div class="empty-state">${icon('lock', 28)}<h3>Terminal Devre Dışı</h3><p>Sunucu <code>ALCOVE_ENABLE_TERMINAL=false</code> ayarıyla başlatılmış.</p></div>`;
  }
  const running = state.containers.filter((c) => c.state === 'running');
  const sshHosts = state.sshHosts || [];
  const activeSSH = state.termTarget.startsWith('ssh:')
    ? sshHosts.find((h) => `ssh:${h.id}` === state.termTarget)
    : null;
  const st = termBadgeMeta();

  return `
    <div class="term-shell">
      <div class="term-bar">
        <div class="term-bar-group term-primary">
          <select class="select" id="term-target" aria-label="Terminal hedefi">
            <optgroup label="Yerel">
              <option value="host" ${state.termTarget === 'host' ? 'selected' : ''}>Sunucu</option>
            </optgroup>
            ${running.length ? `<optgroup label="Konteynerler">
              ${running.map((c) => `<option value="${esc(c.name)}" ${state.termTarget === c.name ? 'selected' : ''}>${esc(c.name)}</option>`).join('')}
            </optgroup>` : ''}
            ${sshHosts.length ? `<optgroup label="Kayıtlı SSH Sunucuları">
              ${sshHosts.map((h) => `<option value="ssh:${esc(h.id)}" ${state.termTarget === `ssh:${h.id}` ? 'selected' : ''}>${esc(h.name)} (${esc(h.username)}@${esc(h.host)}${h.port && h.port !== 22 ? `:${h.port}` : ''})</option>`).join('')}
            </optgroup>` : ''}
          </select>
          <span class="badge ${st.cls}" id="term-status-badge" role="status"><span class="dot ${st.dot}"></span> ${st.label}</span>
          <button class="btn btn-sm" id="btn-term-sigint" title="Çalışan komutu durdur (Ctrl+C)">Ctrl+C</button>
          <button class="btn btn-sm term-menu-toggle" id="btn-term-menu" type="button" aria-label="Terminal araçları" title="Terminal araçları" aria-controls="term-actions" aria-expanded="false">${icon('ellipsis', 22)}</button>
        </div>
        <div class="term-bar-group term-actions" id="term-actions" role="group" aria-label="Terminal araçları">
          ${activeSSH ? `<span class="badge mono term-context">${esc(activeSSH.username)}@${esc(activeSSH.host)}:${esc(activeSSH.port || 22)}</span>` : (state.termTarget === 'host' && state.termCwd ? `<span class="badge mono term-context">${esc(state.termCwd)}</span>` : '')}
          <div class="term-font-ctrl" role="group" aria-label="Yazı boyutu">
            <button class="btn btn-sm" id="btn-term-font-dec" aria-label="Yazı boyutunu küçült" title="Yazı boyutunu küçült">A−</button>
            <span class="term-font-val mono" id="term-font-size">${runtime.termFontSize}px</span>
            <button class="btn btn-sm" id="btn-term-font-inc" aria-label="Yazı boyutunu büyüt" title="Yazı boyutunu büyüt">A+</button>
          </div>
          <button class="btn btn-sm" id="btn-term-popout" title="Ayrı tarayıcı penceresinde aç">${icon('external', 14)} Ayrı Pencere</button>
          <button class="btn btn-sm" id="btn-term-reconn" title="Bağlantıyı yenile — aynı kabuk oturumuna kaldığı yerden dön">${icon('refresh', 13)} Yeniden Bağlan</button>
          <button class="btn btn-sm" id="btn-ssh-manage">SSH sunucuları</button>
          <button class="btn btn-sm" id="btn-term-clear">Temizle</button>
        </div>
      </div>

      <div class="term-host">
        <div id="xterm-container" aria-label="Etkileşimli terminal ekranı"></div>
      </div>
    </div>
  `;
}

// ---- Window: Remote Desktop / VNC / Webtop Center ----
function isRawVNCEntry(d) {
  return !!d && (d.protocol === 'vnc' || /^vnc:\/\//i.test(String(d.url || '')));
}

function novncBadgeMeta() {
  const map = {
    connected:    { cls: 'badge ok',  dot: 'ok',   label: 'Bağlı' },
    auth:         { cls: 'badge',     dot: 'warn', label: 'Parola Gerekli' },
    connecting:   { cls: 'badge',     dot: 'warn', label: 'Bağlanıyor…' },
    error:        { cls: 'badge err', dot: 'err',  label: novncError ? `Hata: ${novncError}` : 'Bağlantı Koptu' },
    disconnected: { cls: 'badge',     dot: 'off',  label: 'Bağlantı Koptu' },
  };
  return map[novncStatus] || map.disconnected;
}

function renderVncWindow() {
  const local = (state.localVnc || []).map((d) => ({ ...d, protocol: d.protocol || 'vnc', auto: true }));
  const detected = state.containers
    .filter((c) => c.state === 'running' && (c.web_port > 0 || c.proxy_url) && /(webtop|novnc|kasm|guacamole|selkies|vnc|desktop)/i.test(`${c.name} ${c.image}`))
    .map((c) => ({ id: `auto-${c.id}`, name: `${c.name} (Otomatik)`, url: c.proxy_url || appURL(c.web_port, c), protocol: 'webtop', auto: true }));
  const allDesktops = [...local, ...detected, ...state.desktops];

  if (state.vncActive) {
    const editable = state.desktops.find((d) => d.id === state.vncActive.id);
    if (isRawVNCEntry(state.vncActive)) {
      const bm = novncBadgeMeta();
      return `
        <div class="novnc-stage" id="vnc-stage-el">
          <div class="novnc-menu-shield" aria-hidden="true"></div>
          <div class="novnc-toolbar" id="novnc-controls" role="group" aria-label="Uzak masaüstü araçları">
            <div class="novnc-toolbar-group novnc-tb-title">
              <button class="btn btn-sm" id="btn-vnc-back">← Bağlantılar</button>
              <div class="novnc-title-wrap">
                <strong>${esc(state.vncActive.name)}</strong>
                <span class="mono novnc-url">${esc(state.vncActive.url)}</span>
              </div>
              <span class="${bm.cls}" id="novnc-status-badge" role="status"><span class="dot ${bm.dot}"></span> ${esc(bm.label)}</span>
            </div>
            <button type="button" class="btn btn-sm novnc-compact-full" id="btn-novnc-compact-full" aria-label="Tam ekran" title="Tam ekran">${icon('maximize', 18)}</button>
            <div class="novnc-toolbar-group novnc-tb-primary" id="novnc-primary">
              <button class="btn btn-sm" id="btn-novnc-full"><span class="novnc-enter-full">${icon('maximize', 16)} Tam Ekran</span><span class="novnc-exit-full">${icon('minimize', 16)} Tam ekrandan çık</span></button>
              <button class="btn btn-sm ${novncScale ? 'btn-primary' : ''}" id="btn-novnc-scale" aria-pressed="${novncScale}" title="Ekranı pencereye sığdır">${icon('maximize', 16)} Sığdır</button>
              <button class="btn btn-sm ${novncMouseMode ? 'btn-primary' : ''}" id="btn-novnc-mouse" title="Fare (Touchpad) modu: 1 parmak imleç, dokun sol tık, 2 parmak sağ tık/kaydır">${novncMouseMode ? 'Fare Modu' : 'Dokunmatik'}</button>
              <button type="button" class="btn btn-sm novnc-more-btn" id="btn-novnc-more" aria-label="Diğer araçlar" title="Diğer araçlar" aria-controls="novnc-actions" aria-expanded="false">${icon('ellipsis', 18)}</button>
            </div>
            <div class="novnc-toolbar-group novnc-tb-actions" id="novnc-actions">
              <button class="btn btn-sm" id="btn-novnc-clip" title="Uzak pano">${icon('copy', 13)} Pano</button>
              <button class="btn btn-sm" id="btn-novnc-cad" title="Ctrl+Alt+Del gönder">${icon('keyboard', 13)} Ctrl+Alt+Del</button>
              ${state.vncActive.id && (editable || String(state.vncActive.id).startsWith('local-')) ? `<button class="btn btn-sm" id="btn-novnc-popout" title="Ayrı tarayıcı penceresinde aç">${icon('external', 13)} Ayrı Pencere</button>` : ''}
              <button class="btn btn-sm" id="btn-novnc-reconn">${icon('refresh', 13)} Yeniden bağlan</button>
              ${editable ? `<button class="btn btn-sm" id="btn-vnc-edit-active">${icon('edit', 13)} Düzenle</button>` : ''}
            </div>
          </div>
          <div class="novnc-keys" id="novnc-keys" ${novncShowKeys ? '' : 'hidden'}>
            <div class="novnc-keys-row">
              <button type="button" class="btn btn-sm" data-novnc-key="Escape" data-novnc-ks="65307">Esc</button>
              <button type="button" class="btn btn-sm" data-novnc-key="Tab" data-novnc-ks="65289">Tab</button>
              <button type="button" class="btn btn-sm" data-novnc-key="Backspace" data-novnc-ks="65288">⌫</button>
              <button type="button" class="btn btn-sm" data-novnc-key="Enter" data-novnc-ks="65293">Enter</button>
              <button type="button" class="btn btn-sm" data-novnc-key="Delete" data-novnc-ks="65535">Del</button>
              <button type="button" class="btn btn-sm" data-novnc-mod="ctrl">Ctrl</button>
              <button type="button" class="btn btn-sm" data-novnc-mod="alt">Alt</button>
              <button type="button" class="btn btn-sm" data-novnc-mod="super">Win</button>
              <button type="button" class="btn btn-sm" data-novnc-key="ArrowLeft" data-novnc-ks="65361">←</button>
              <button type="button" class="btn btn-sm" data-novnc-key="ArrowUp" data-novnc-ks="65362">↑</button>
              <button type="button" class="btn btn-sm" data-novnc-key="ArrowDown" data-novnc-ks="65364">↓</button>
              <button type="button" class="btn btn-sm" data-novnc-key="ArrowRight" data-novnc-ks="65363">→</button>
            </div>
            <input class="input novnc-type-input" id="novnc-type-input" type="text" inputmode="text" enterkeyhint="send" placeholder="Android/mobil klavyeyle yaz (Türkçe destekli)…" autocomplete="off" autocorrect="off" autocapitalize="off" spellcheck="false" />
          </div>
          <div class="novnc-wrap" id="novnc-wrap-el">
            <div id="novnc-screen" tabindex="0" aria-label="Canlı VNC uzak masaüstü ekranı"></div>
            <div class="novnc-fab-bar ${novncMouseMode ? 'is-mouse' : ''}" id="novnc-fab-bar" role="group" aria-label="Hızlı kontroller">
              <div class="novnc-fab-shortcuts">
                <button type="button" class="novnc-fab-btn" id="btn-novnc-fab-kbd" title="Klavyeyi aç">${icon('keyboard', 16)} Klavye</button>
                <button type="button" class="novnc-fab-btn" id="btn-novnc-fab-rclick" title="İmleç konumuna sağ tık">Sağ tık</button>
                <button type="button" class="novnc-fab-btn ${novncMouseMode ? 'is-active' : ''}" id="btn-novnc-fab-mode" aria-pressed="${novncMouseMode}" title="Fare / Dokunmatik modu değiştir">${novncMouseMode ? 'Fare' : 'Dokun'}</button>
              </div>
              <button type="button" class="novnc-fab-btn novnc-fab-menu-btn" id="btn-novnc-fab-menu" aria-label="Uzak masaüstü araçları" aria-controls="novnc-controls" aria-expanded="false"><span class="novnc-menu-more">${icon('ellipsis', 22)}</span><span class="novnc-menu-close">${icon('close', 20)}</span></button>
            </div>
            <div class="novnc-auth-overlay" id="novnc-auth-overlay" ${novncAuthRequired ? '' : 'hidden'}>
              <form class="novnc-auth-card" id="novnc-auth-form">
                <h4 class="novnc-auth-title">${icon('lock', 16)} VNC Parolası Gerekli</h4>
                <div class="cell-sub">${esc(state.vncActive.name)} (${esc(state.vncActive.url)})</div>
                <div class="novnc-auth-err" id="novnc-auth-err" ${novncAuthMsg ? '' : 'hidden'}>${esc(novncAuthMsg)}</div>
                <input class="input" type="password" id="novnc-pass-inp" placeholder="VNC parolasını girin" autocomplete="off" />
                <div style="display:flex;gap:8px;justify-content:flex-end">
                  <button class="btn btn-sm" type="button" id="novnc-auth-cancel">Geri Dön</button>
                  <button class="btn btn-sm btn-primary" type="submit">Bağlan</button>
                </div>
              </form>
            </div>
          </div>
          <button type="button" class="novnc-edge-handle" id="btn-novnc-handle" aria-label="Uzak masaüstü araçları" title="Araçlar" aria-controls="novnc-controls" aria-expanded="false"><span></span><span></span><span></span><span></span></button>
        </div>
      `;
    }
    return `
      <div class="vnc-stage" id="vnc-stage-el">
        <div class="toolbar vnc-toolbar" style="margin-bottom:0">
          <div class="vnc-tb-title">
            <button class="btn btn-sm" id="btn-vnc-back">← Bağlantılar</button>
            <div class="novnc-title-wrap"><strong>${esc(state.vncActive.name)}</strong><span class="cell-sub mono vnc-url">${esc(state.vncActive.url)}</span></div>
          </div>
          <div class="vnc-tb-actions">
            <button class="btn btn-sm" id="btn-vnc-reload">${icon('refresh', 14)} Yenile</button>
            <button class="btn btn-sm" id="btn-vnc-full">${icon('maximize', 14)} Tam Ekran</button>
            <button class="btn btn-sm vnc-desktop-only" id="btn-vnc-popout" title="Ayrı tarayıcı penceresinde aç">${icon('external', 14)} Ayrı Pencere</button>
            ${editable ? `<button class="btn btn-sm" id="btn-vnc-edit-active">${icon('edit', 14)} Düzenle</button>` : ''}
            <a class="btn btn-sm btn-primary" href="${esc(state.vncActive.url)}" target="_blank" rel="noopener noreferrer">${icon('external', 14)} Yeni Sekmede Aç</a>
          </div>
        </div>
        <div class="vnc-hint">
          <span>Sertifika (SSL) veya bağlantı hatası görüyorsan: <strong>http://IP:PORT</strong> (ör. <code>:3015</code>, <code>:6080</code>) biçimini <strong>Düzenle</strong> ile kontrol et veya self-signed HTTPS için <strong>Yeni Sekmede Aç</strong> ile onayla.</span>
        </div>
        <div class="vnc-frame-wrap">
          <iframe class="vnc-frame" id="vnc-iframe" src="${esc(state.vncActive.url)}" allow="clipboard-read; clipboard-write; fullscreen" title="${esc(state.vncActive.name)}"></iframe>
        </div>
      </div>
    `;
  }

  return `
    <div class="store-hero">
      <div>
        <h3>${icon('monitor', 17)} Tarayıcı İçi Linux Masaüstü & VNC Merkezi</h3>
        <p>Doğrudan ham VNC (<code>:5900</code>), yerel masaüstü veya Webtop / noVNC / KasmVNC / Proxmox / Guacamole bağlantılarını bu pencerede aç.</p>
      </div>
      <div style="display:flex;gap:8px;flex-wrap:wrap">
        <button class="btn btn-sm" id="btn-add-vnc">${icon('plus', 14)} VNC / URL Ekle</button>
        <button class="btn btn-primary btn-sm" id="btn-install-webtop">${icon('download', 14)} Linux Masaüstü Kur (Webtop)</button>
      </div>
    </div>

    ${local.length === 0 ? `
      <details class="vnc-setup-guide">
        <summary>Bu bilgisayarın kendi masaüstüne uzaktan bağlanmak için VNC kurulum rehberi</summary>
        <p>Bu bilgisayarın kendi masaüstüne uzaktan bağlanmak için VNC sunucusu başlat (X11: <code>x11vnc -display :0 -forever -rfbauth ~/.vnc/passwd</code> · Wayland: <code>wayvnc</code>).</p>
      </details>
    ` : ''}

    ${allDesktops.length === 0 ? `
      <div class="empty-state">
        ${icon('monitor', 32)}
        <h3>Henüz uzak masaüstü bağlantısı yok</h3>
        <p>Yukarıdaki <strong>VNC / URL Ekle</strong> ile ham bir VNC (<code>vnc://IP:5900</code>) veya Webtop/noVNC bağlantısı ekleyebilir, ya da <strong>Linux Masaüstü Kur (Webtop)</strong> ile tek tıkla XFCE masaüstü başlatabilirsin.</p>
      </div>
    ` : `
      <div class="store-grid">
        ${allDesktops.map((d) => `
          <article class="store-card" data-ctx-vnc="${esc(d.id)}">
            <div class="store-head">
              <div class="store-icon ${isRawVNCEntry(d) ? 'emerald' : 'violet'}">${icon('monitor', 24)}</div>
              <div style="min-width:0;flex:1">
                <strong style="display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(d.name)}</strong>
                <div class="cell-sub mono" style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(d.url)}</div>
              </div>
            </div>
            ${d.notes ? `<p class="store-desc">${esc(d.notes)}</p>` : ''}
            <div class="store-foot">
              <span class="badge">${esc(isRawVNCEntry(d) ? 'noVNC' : (d.protocol || 'vnc'))}</span>
              <div style="display:flex;gap:6px">
                ${!d.auto ? `<button class="btn btn-ghost btn-icon" title="Düzenle" data-edit-vnc="${esc(d.id)}">${icon('edit', 14)}</button>` : ''}
                ${!d.auto ? `<button class="btn btn-ghost btn-icon" style="color:var(--err)" title="Sil" data-del-vnc="${esc(d.id)}">${icon('trash', 14)}</button>` : ''}
                <button class="btn btn-primary btn-sm" data-open-vnc-id="${esc(d.id)}" data-open-vnc-url="${esc(d.url)}" data-open-vnc-name="${esc(d.name)}" data-open-vnc-proto="${esc(d.protocol || (isRawVNCEntry(d) ? 'vnc' : 'webtop'))}">${icon('play', 13)} Bağlan</button>
              </div>
            </div>
          </article>
        `).join('')}
      </div>
    `}
  `;
}

function openTerminalCtxMenu(x, y) {
  const sel = runtime.xterm?.getSelection() || '';
  openCtxMenu(x, y, [
    sel ? { label: 'Seçimi Kopyala', icon: 'copy', onClick: () => {
      navigator.clipboard?.writeText(sel).then(() => toast(t('copied'))).catch(() => toast('Kopyalanamadı', 'err'));
      runtime.xterm?.focus();
    } } : null,
    { label: 'Yapıştır', icon: 'file', onClick: async () => {
      try {
        const txt = await navigator.clipboard.readText();
        if (txt && !sendTerminalInput(txt)) toast('Aktif PTY bağlantısı yok', 'err');
      } catch {
        toast('Pano erişimine izin verilmedi (Ctrl+Shift+V kullanabilirsin)', 'err');
      }
      runtime.xterm?.focus();
    } },
    { sep: true },
    { label: 'Ctrl+C (Durdur)', icon: 'stop', onClick: () => {
      if (!sendTerminalInput('\x03')) toast('Aktif PTY bağlantısı yok', 'err');
      runtime.xterm?.focus();
    } },
    { label: 'Temizle', icon: 'trash', onClick: () => {
      runtime.xterm?.clear();
      if (termStatus === 'connected') sendTerminalInput('\x0c');
      runtime.xterm?.focus();
    } },
    { label: 'Yeniden Bağlan', icon: 'refresh', onClick: () => {
      runtime.xterm?.reset();
      connectTerminalWS();
      runtime.xterm?.focus();
    } },
  ]);
}

function normalizeRawVNCInput(raw) {
  let u = String(raw || '').trim();
  if (!u) return u;
  if (/^(vnc|http|https):\/\//i.test(u)) return u;
  if (/^\[[^\]]+\](:\d+)?$/.test(u)) {
    return u.includes(']:') ? `vnc://${u}` : `vnc://${u}:5900`;
  }
  if (/^[a-zA-Z0-9.-]+:\d+$/.test(u)) return `vnc://${u}`;
  return `vnc://${u}:5900`;
}

function openAddDesktopModal(existing = null) {
  const isEdit = !!(existing && existing.id && !existing.auto);
  const proto = existing?.protocol || (isRawVNCEntry(existing) ? 'vnc' : 'vnc');
  const protoMeta = {
    vnc:       { label: 'VNC Sunucu Adresi (Host:Port veya vnc://)', ph: 'sunucu-ip:5900', hint: 'Sadece IP veya IP:PORT yazman yeterli (port belirtmezsen <code>:5900</code> eklenir, otomatik <code>vnc://</code> olur).' },
    webtop:    { label: 'Web / KasmVNC URL', ph: 'http://sunucu-ip:3015', hint: 'Webtop / KasmVNC web portunu ekle (ör. <code>http://IP:3015</code>).' },
    novnc:     { label: 'noVNC Web URL', ph: 'http://sunucu-ip:6080', hint: 'Mevcut tarayıcı tabanlı noVNC adresini gir (ör. <code>http://IP:6080</code>).' },
    guacamole: { label: 'Apache Guacamole URL', ph: 'http://sunucu-ip:8085/guacamole', hint: 'Guacamole web arayüz adresini gir.' },
    custom:    { label: 'Özel Web Masaüstü URL', ph: 'https://sunucu-ip:8006', hint: 'Proxmox veya özel web masaüstü adresini gir (<code>http://</code> / <code>https://</code>).' },
  };
  const pm = protoMeta[proto] || protoMeta.vnc;
  showModal(
    `${icon('monitor', 17)} ${isEdit ? 'Uzak Masaüstü Bağlantısını Düzenle' : 'Uzak Masaüstü / VNC Bağlantısı Ekle'}`,
    `
      <div class="field"><label>Bağlantı Adı</label><input class="input" id="vnc-name" placeholder="Ev Masaüstü, Ubuntu Webtop, Proxmox VNC..." value="${esc(existing?.name || '')}" /></div>
      <div class="form-grid-2">
        <div class="field"><label>Tür</label><select class="select" id="vnc-proto">
          ${[
            ['vnc', 'Ham VNC (TCP :5900 — x11vnc / TigerVNC)'],
            ['webtop', 'Webtop / KasmVNC'],
            ['novnc', 'noVNC (Web URL)'],
            ['guacamole', 'Apache Guacamole'],
            ['custom', 'Özel Web Masaüstü'],
          ].map(([v, l]) => `<option value="${v}" ${proto === v ? 'selected' : ''}>${l}</option>`).join('')}
        </select></div>
        <div class="field"><label>Kısa Not (İsteğe bağlı)</label><input class="input" id="vnc-notes" placeholder="XFCE / x11vnc / Tailscale" value="${esc(existing?.notes || '')}" /></div>
      </div>
      <div class="field">
        <label id="vnc-url-label">${esc(pm.label)}</label>
        <input class="input mono" id="vnc-url" placeholder="${esc(pm.ph)}" value="${esc(existing?.url || '')}" />
        <div class="cell-sub" id="vnc-url-hint" style="margin-top:4px">${pm.hint}</div>
      </div>
    `,
    `<button class="btn" id="vnc-cancel">İptal</button><button class="btn btn-primary" id="vnc-save">${isEdit ? 'Güncelle' : 'Kaydet'}</button>`,
    false, vncStageIsFull()
  );
  const protoSel = document.getElementById('vnc-proto');
  protoSel?.addEventListener('change', () => {
    const m = protoMeta[protoSel.value] || protoMeta.vnc;
    const lbl = document.getElementById('vnc-url-label');
    const inp = document.getElementById('vnc-url');
    const hnt = document.getElementById('vnc-url-hint');
    if (lbl) lbl.textContent = m.label;
    if (inp) inp.placeholder = m.ph;
    if (hnt) hnt.innerHTML = m.hint;
  });
  document.getElementById('vnc-cancel').addEventListener('click', closeModal);
  document.getElementById('vnc-save').addEventListener('click', async () => {
    try {
      const selectedProto = document.getElementById('vnc-proto').value;
      let urlVal = document.getElementById('vnc-url').value.trim();
      if (selectedProto === 'vnc') urlVal = normalizeRawVNCInput(urlVal);
      const body = {
        name: document.getElementById('vnc-name').value.trim(),
        url: urlVal,
        protocol: selectedProto,
        notes: document.getElementById('vnc-notes').value.trim(),
      };
      if (isEdit) body.id = existing.id;
      const saved = await api('/api/desktops', { method: 'POST', body });
      if (isEdit && state.vncActive?.id === existing.id) {
        const changedUrl = state.vncActive.url !== saved.url;
        state.vncActive = { id: saved.id || existing.id, name: saved.name || body.name, url: saved.url || body.url, protocol: saved.protocol || body.protocol };
        if (changedUrl) disconnectRFB();
      }
      closeModal(); toast(isEdit ? 'Masaüstü bağlantısı güncellendi' : 'Masaüstü bağlantısı eklendi'); await loadCoreData(); render();
    } catch (err) { toast(err.message, 'err'); }
  });
}

// ---- Live Embedded noVNC (RFB) Helpers ----
function updateNoVNCBadge() {
  const b = document.getElementById('novnc-status-badge');
  if (!b) return;
  const bm = novncBadgeMeta();
  b.className = bm.cls;
  b.innerHTML = `<span class="dot ${bm.dot}"></span> ${esc(bm.label)}`;
}

function syncNoVNCAuthOverlay() {
  const ov = document.getElementById('novnc-auth-overlay');
  if (!ov) return;
  ov.hidden = !novncAuthRequired;
  const errEl = document.getElementById('novnc-auth-err');
  if (errEl) {
    errEl.textContent = novncAuthMsg || '';
    errEl.hidden = !novncAuthMsg;
  }
  if (novncAuthRequired) {
    const inp = document.getElementById('novnc-pass-inp');
    if (inp) { inp.value = ''; setTimeout(() => inp.focus(), 20); }
  }
}

function disconnectRFB({ keepKeyboard = false } = {}) {
  novncConnectGen++;
  document.documentElement.classList.remove('vnc-pseudo-active');
  syncVncFullscreenOrientation();
  if (novncTouchpad) { novncTouchpad.destroy(); novncTouchpad = null; }
  if (!keepKeyboard && novncKbdCtrl) { novncKbdCtrl.destroy(); novncKbdCtrl = null; }
  if (runtime.novncRFB) {
    const old = runtime.novncRFB;
    runtime.novncRFB = null;
    try { old.disconnect(); } catch {}
  }
  if (runtime.novncHostEl?.parentElement) runtime.novncHostEl.parentElement.removeChild(runtime.novncHostEl);
  runtime.novncHostEl = null;
  novncActiveKey = '';
  novncStatus = 'disconnected';
  novncError = '';
  novncAuthRequired = false;
  novncAuthMsg = '';
}

function syncNoVNCTouchpad() {
  const wrap = document.getElementById('novnc-wrap-el');
  if (!wrap) return;
  if (novncTouchpad) { novncTouchpad.destroy(); novncTouchpad = null; }
  novncTouchpad = attachTouchpad({
    container: wrap,
    getCanvas: () => runtime.novncHostEl?.querySelector('canvas') || document.querySelector('#novnc-screen canvas'),
    enabled: novncMouseMode,
  });
}

async function mountAndConnectRFB(forceReconnect = false) {
  const screen = document.getElementById('novnc-screen');
  if (!screen || !state.vncActive || !isRawVNCEntry(state.vncActive)) return;

  if (!forceReconnect && (runtime.novncRFB || novncStatus === 'connecting') && runtime.novncHostEl && novncActiveKey === state.vncActive.id) {
    if (runtime.novncHostEl.parentElement !== screen) {
      screen.innerHTML = '';
      screen.appendChild(runtime.novncHostEl);
    }
    if (runtime.novncRFB) runtime.novncRFB.scaleViewport = novncScale;
    syncNoVNCTouchpad();
    updateNoVNCBadge();
    syncNoVNCAuthOverlay();
    return;
  }

  // The input belongs to the rendered window and survives a transport reconnect.
  disconnectRFB({ keepKeyboard: true });
  const target = state.vncActive;
  novncActiveKey = target.id;
  novncStatus = 'connecting';
  novncError = '';
  novncAuthRequired = false;
  novncAuthMsg = '';
  runtime.novncHostEl = document.createElement('div');
  runtime.novncHostEl.className = 'novnc-canvas-host';
  screen.innerHTML = '';
  screen.appendChild(runtime.novncHostEl);
  updateNoVNCBadge();
  syncNoVNCAuthOverlay();

  const myGen = novncConnectGen;
  try {
    if (!novncModulePromise) novncModulePromise = import('/vendor/novnc/rfb.js');
    const { default: RFB } = await novncModulePromise;
    if (myGen !== novncConnectGen || !(isWinVisible('vnc') || state.minimized.vnc) || state.vncActive?.id !== target.id) return;
    const wsProto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsURL = `${wsProto}//${location.host}/api/vnc/ws?id=${encodeURIComponent(target.id)}`;
    const rfb = new RFB(runtime.novncHostEl, wsURL);
    rfb.scaleViewport = novncScale;
    rfb.resizeSession = false;
    runtime.novncRFB = rfb;

    rfb.addEventListener('connect', () => {
      if (runtime.novncRFB !== rfb) return;
      novncStatus = 'connected';
      novncError = '';
      novncAuthRequired = false;
      novncAuthMsg = '';
      syncNoVNCTouchpad();
      updateNoVNCBadge();
      syncNoVNCAuthOverlay();
    });
    rfb.addEventListener('credentialsrequired', () => {
      if (runtime.novncRFB !== rfb) return;
      novncStatus = 'auth';
      novncAuthRequired = true;
      updateNoVNCBadge();
      syncNoVNCAuthOverlay();
    });
    rfb.addEventListener('securityfailure', (e) => {
      if (runtime.novncRFB !== rfb) return;
      const reason = e.detail?.reason || 'Parola veya güvenlik doğrulaması başarısız';
      novncStatus = 'error';
      novncError = reason;
      novncAuthMsg = reason;
      novncAuthRequired = true;
      updateNoVNCBadge();
      syncNoVNCAuthOverlay();
    });
    rfb.addEventListener('disconnect', (e) => {
      if (runtime.novncRFB !== rfb) return;
      runtime.novncRFB = null;
      if (e.detail?.clean) {
        novncStatus = 'disconnected';
        novncError = '';
      } else {
        novncStatus = 'error';
        novncError = novncError || 'Bağlantı koptu';
      }
      novncAuthRequired = false;
      updateNoVNCBadge();
      syncNoVNCAuthOverlay();
    });
    rfb.addEventListener('clipboard', (e) => {
      if (e.detail?.text) novncLastClipboard = String(e.detail.text);
    });
  } catch (err) {
    if (myGen !== novncConnectGen) return;
    novncStatus = 'error';
    novncError = err?.message || 'noVNC başlatılamadı';
    updateNoVNCBadge();
    toast(novncError, 'err');
  }
}

function openNoVNCClipboardModal() {
  showModal(
    `${icon('copy', 17)} Uzak Pano`,
    `
      <div class="field">
        <label for="novnc-clip-send">Uzak Masaüstüne Metin Gönder</label>
        <textarea class="textarea mono" id="novnc-clip-send" rows="4" placeholder="Uzak bilgisayara yapıştırmak istediğin metin..."></textarea>
      </div>
      <div class="field">
        <label for="novnc-clip-recv">Uzak Masaüstünden Gelen Son Pano</label>
        <textarea class="textarea mono" id="novnc-clip-recv" rows="3" readonly placeholder="Henüz uzak panodan veri gelmedi">${esc(novncLastClipboard)}</textarea>
      </div>
    `,
    `<button class="btn" id="novnc-clip-read">${icon('clipboard', 14)} Panodan Al</button><button class="btn" id="novnc-clip-copy">Geleni Kopyala</button><button class="btn" id="novnc-clip-close">Kapat</button><button class="btn btn-primary" id="novnc-clip-go">Gönder</button>`,
    false, vncStageIsFull()
  );
  document.getElementById('novnc-clip-close')?.addEventListener('click', closeModal);
  document.getElementById('novnc-clip-read')?.addEventListener('click', async () => {
    try {
      const txt = await navigator.clipboard.readText();
      const inp = document.getElementById('novnc-clip-send');
      if (inp) { inp.value = txt || ''; inp.focus(); }
      toast(txt ? 'Tarayıcı panosu alındı' : 'Pano boş');
    } catch { toast('Pano okunamadı; metni kutuya yapıştır', 'err'); }
  });
  document.getElementById('novnc-clip-copy')?.addEventListener('click', async () => {
    if (!novncLastClipboard) return toast('Kopyalanacak pano verisi yok');
    try { await navigator.clipboard.writeText(novncLastClipboard); toast('Pano kopyalandı'); }
    catch { toast('Panoya kopyalanamadı', 'err'); }
  });
  document.getElementById('novnc-clip-go')?.addEventListener('click', () => {
    const val = document.getElementById('novnc-clip-send')?.value || '';
    if (!runtime.novncRFB) return toast('Aktif VNC bağlantısı yok', 'err');
    try {
      runtime.novncRFB.clipboardPasteFrom(val);
      toast('Metin uzak panoya gönderildi');
      closeModal();
    } catch (err) { toast(err.message || 'Pano gönderilemedi', 'err'); }
  });
}

function openSSHHostsModal(editing = null) {
  const isEdit = !!(editing && editing.id);
  const hosts = state.sshHosts || [];
  showModal(
    `${icon('terminal', 17)} SSH Sunucuları`,
    `
      ${hosts.length === 0 ? `<div class="cell-sub" style="margin-bottom:14px">Henüz kayıtlı SSH sunucusu yok. Aşağıdan yeni profil ekleyebilirsin.</div>` : `
        <div class="ssh-list">
          ${hosts.map((h) => `
            <div class="ssh-row">
              <div class="ssh-row-meta">
                <strong style="display:block">${esc(h.name)}</strong>
                <div class="cell-sub mono">${esc(h.username)}@${esc(h.host)}:${esc(h.port || 22)}${h.notes ? ` · ${esc(h.notes)}` : ''}</div>
              </div>
              <div class="ssh-row-actions">
                <button class="btn btn-primary btn-sm" data-ssh-connect="${esc(h.id)}">${icon('play', 12)} Bağlan</button>
                <button class="btn btn-ghost btn-icon" title="Düzenle" data-ssh-edit="${esc(h.id)}">${icon('edit', 14)}</button>
                <button class="btn btn-ghost btn-icon" style="color:var(--err)" title="Sil" data-ssh-del="${esc(h.id)}">${icon('trash', 14)}</button>
              </div>
            </div>
          `).join('')}
        </div>
      `}
      <div class="ssh-divider">
        <div style="font-weight:700;font-size:var(--t-sm);margin-bottom:10px">${isEdit ? 'SSH Profilini Düzenle' : 'Yeni SSH Profili Ekle'}</div>
        <div class="form-grid-2">
          <div class="field"><label>Ad</label><input class="input" id="ssh-name" placeholder="Ev Sunucusu, Raspberry Pi..." value="${esc(editing?.name || '')}" /></div>
          <div class="field"><label>Host / IP</label><input class="input mono" id="ssh-host" placeholder="sunucu-ip" value="${esc(editing?.host || '')}" /></div>
        </div>
        <div class="form-grid-2">
          <div class="field"><label>Kullanıcı Adı</label><input class="input mono" id="ssh-user" placeholder="kullanici" value="${esc(editing?.username || '')}" /></div>
          <div class="field"><label>Port</label><input class="input mono" id="ssh-port" type="number" min="1" max="65535" value="${esc(editing?.port || 22)}" /></div>
        </div>
        <div class="field"><label>Not (İsteğe bağlı)</label><input class="input" id="ssh-notes" placeholder="Tailscale / Anahtar tabanlı" value="${esc(editing?.notes || '')}" /></div>
      </div>
    `,
    `${isEdit ? '<button class="btn" id="ssh-reset-form">Yeni Ekle</button>' : ''}<button class="btn" id="ssh-close">Kapat</button><button class="btn btn-primary" id="ssh-save">${isEdit ? 'Güncelle' : 'Kaydet'}</button>`
  );
  document.getElementById('ssh-close')?.addEventListener('click', closeModal);
  document.getElementById('ssh-reset-form')?.addEventListener('click', () => openSSHHostsModal(null));
  document.getElementById('ssh-save')?.addEventListener('click', async () => {
    try {
      const body = {
        name: document.getElementById('ssh-name').value.trim(),
        host: document.getElementById('ssh-host').value.trim(),
        username: document.getElementById('ssh-user').value.trim(),
        port: Number(document.getElementById('ssh-port').value) || 22,
        notes: document.getElementById('ssh-notes').value.trim(),
      };
      if (isEdit) body.id = editing.id;
      await api('/api/ssh', { method: 'POST', body });
      await loadCoreData();
      toast(isEdit ? 'SSH profili güncellendi' : 'SSH profili eklendi');
      render();
      openSSHHostsModal(null);
    } catch (err) { toast(err.message, 'err'); }
  });
  document.querySelectorAll('[data-ssh-connect]').forEach((b) => b.addEventListener('click', () => {
    const id = b.dataset.sshConnect;
    state.termTarget = `ssh:${id}`;
    closeModal();
    disconnectTerminalWS();
    runtime.xterm?.reset();
    if (!isWinVisible('terminal')) {
      openWin('terminal');
    } else {
      render();
      connectTerminalWS();
    }
  }));
  document.querySelectorAll('[data-ssh-edit]').forEach((b) => b.addEventListener('click', () => {
    const h = state.sshHosts.find((x) => x.id === b.dataset.sshEdit);
    if (h) openSSHHostsModal(h);
  }));
  document.querySelectorAll('[data-ssh-del]').forEach((b) => b.addEventListener('click', async () => {
    try {
      const id = b.dataset.sshDel;
      await api(`/api/ssh/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (state.termTarget === `ssh:${id}`) {
        state.termTarget = 'host';
        disconnectTerminalWS();
        runtime.xterm?.reset();
      }
      await loadCoreData();
      toast('SSH profili silindi');
      render();
      openSSHHostsModal(null);
    } catch (err) { toast(err.message, 'err'); }
  }));
}

// ---- Live xterm.js PTY Terminal Helpers (WebSocket + FitAddon) ----
function fitXterm() {
  if (!runtime.xterm || !xtermFit || !runtime.xterm.element || !runtime.xterm.element.parentElement) return;
  const rect = runtime.xterm.element.parentElement.getBoundingClientRect();
  if (rect.width < 20 || rect.height < 20) return;
  try {
    xtermFit.fit();
  } catch {}
}

function disposeXterm() {
  if (xtermResizeTimer) { clearTimeout(xtermResizeTimer); xtermResizeTimer = null; }
  if (xtermResizeObs) { xtermResizeObs.disconnect(); xtermResizeObs = null; }
  termPendingFrames = [];
  if (runtime.xterm) {
    try { runtime.xterm.dispose(); } catch {}
    runtime.xterm = null;
  }
  xtermFit = null;
}

function applyTermFontSize(restoreTerminalFocus) {
  const lbl = document.getElementById('term-font-size');
  if (lbl) lbl.textContent = `${runtime.termFontSize}px`;
  if (runtime.xterm) {
    runtime.xterm.options.fontSize = runtime.termFontSize;
    fitXterm();
    if (runtime.xterm.cols && runtime.xterm.rows) sendTerminalResize(runtime.xterm.cols, runtime.xterm.rows);
    if (restoreTerminalFocus) runtime.xterm.focus();
  }
}

function mountXterm() {
  const el = document.getElementById('xterm-container');
  if (!el) return;
  if (!window.Terminal) {
    el.innerHTML = `<div class="term-empty-fallback"><div><strong>xterm.js yüklenemedi</strong><div class="cell-sub">Lütfen sayfayı yenileyin.</div></div></div>`;
    return;
  }
  if (!runtime.xterm && !termFontReady) {
    ensureTermFont().then(() => {
      if (isWinVisible('terminal') && document.getElementById('xterm-container') && !runtime.xterm) mountXterm();
    });
    return;
  }
  if (runtime.xterm && runtime.xterm.element) {
    if (runtime.xterm.element.parentElement !== el) {
      el.innerHTML = '';
      el.appendChild(runtime.xterm.element);
    }
    if (runtime.xterm.options.fontSize !== runtime.termFontSize) runtime.xterm.options.fontSize = runtime.termFontSize;
  } else {
    const FitCtor = window.FitAddon?.FitAddon || window.FitAddon;
    runtime.xterm = new window.Terminal({
      cursorBlink: true,
      fontSize: runtime.termFontSize,
      fontFamily: TERM_FONT_FAMILY,
      scrollback: 5000,
      convertEol: false,
      theme: {
        background: '#0c1018',
        foreground: '#e2e8f0',
        cursor: '#38bdf8',
        cursorAccent: '#0c1018',
        selectionBackground: 'rgba(56,189,248,0.28)',
        black: '#1e293b',
        red: '#f87171',
        green: '#34d399',
        yellow: '#fbbf24',
        blue: '#60a5fa',
        magenta: '#c084fc',
        cyan: '#22d3ee',
        white: '#e2e8f0',
        brightBlack: '#64748b',
        brightRed: '#fca5a5',
        brightGreen: '#6ee7b7',
        brightYellow: '#fde68a',
        brightBlue: '#93c5fd',
        brightMagenta: '#d8b4fe',
        brightCyan: '#67e8f9',
        brightWhite: '#ffffff',
      },
    });
    if (typeof FitCtor === 'function') {
      xtermFit = new FitCtor();
      runtime.xterm.loadAddon(xtermFit);
    } else {
      xtermFit = null;
    }
    runtime.xterm.attachCustomKeyEventHandler((ev) => {
      if (ev.type !== 'keydown') return true;
      // Shift+Escape: bubble out so Alcove closes the terminal window.
      if (ev.key === 'Escape' && ev.shiftKey) return false;
      // Ctrl+Shift+C: copy active selection without sending SIGINT to PTY.
      if (ev.ctrlKey && ev.shiftKey && ev.key.toLowerCase() === 'c') {
        const sel = runtime.xterm?.getSelection();
        if (sel) navigator.clipboard?.writeText(sel).catch(() => {});
        return false;
      }
      // Ctrl+Shift+V: let browser emit native paste event into xterm.
      if (ev.ctrlKey && ev.shiftKey && ev.key.toLowerCase() === 'v') {
        return false;
      }
      return true;
    });
    runtime.xterm.onData((data) => sendTerminalInput(data));
    runtime.xterm.onResize(({ cols, rows }) => sendTerminalResize(cols, rows));
    el.innerHTML = '';
    runtime.xterm.open(el);
    if (termPendingFrames.length) {
      for (const frame of termPendingFrames) runtime.xterm.write(frame);
      termPendingFrames = [];
    }
  }
  if (xtermResizeObs) { xtermResizeObs.disconnect(); xtermResizeObs = null; }
  if (typeof ResizeObserver === 'function') {
    xtermResizeObs = new ResizeObserver(() => {
      if (xtermResizeTimer) clearTimeout(xtermResizeTimer);
      xtermResizeTimer = setTimeout(() => fitXterm(), 30);
    });
    xtermResizeObs.observe(el);
  }
  fitXterm();
}

function termBadgeMeta() {
  const map = {
    connected:    { cls: 'ok', dot: 'ok',   label: 'Canlı PTY' },
    connecting:   { cls: '',   dot: 'warn', label: 'Bağlanıyor…' },
    disconnected: { cls: '',   dot: 'off',  label: 'Bağlı Değil' },
  };
  return map[termStatus] || map.disconnected;
}

function updateTermBadge() {
  const b = document.getElementById('term-status-badge');
  if (!b) return;
  const st = termBadgeMeta();
  b.className = `badge ${st.cls}`;
  b.innerHTML = `<span class="dot ${st.dot}"></span> ${st.label}`;
}

function stopTermKeepalive() {
  if (termKeepaliveTimer) { clearInterval(termKeepaliveTimer); termKeepaliveTimer = null; }
}

function startTermKeepalive(ws) {
  stopTermKeepalive();
  termKeepaliveTimer = setInterval(() => {
    if (runtime.termWS !== ws || ws.readyState !== WebSocket.OPEN) {
      stopTermKeepalive();
      return;
    }
    try { ws.send('{"type":"ping"}'); } catch {}
  }, 25000);
}

// Kabuk oturumu bağlantıdan bağımsızdır: sunucu PTY'yi açık tutar, oturum
// kimliği hedef başına saklanır; yeniden bağlanınca aynı kabuk + geçmiş döner.
function termSessionKey(target = state.termTarget || 'host') {
  return `alcove_term_session:${target}`;
}

function loadTermSession(target) {
  try { return localStorage.getItem(termSessionKey(target)) || ''; } catch { return ''; }
}

function saveTermSession(id, target) {
  try {
    if (id) localStorage.setItem(termSessionKey(target), id);
    else localStorage.removeItem(termSessionKey(target));
  } catch {}
}

function clearTermReconnect() {
  if (termReconnectTimer) { clearTimeout(termReconnectTimer); termReconnectTimer = null; }
}

function scheduleTermReconnect(delay = 2500) {
  if (termReconnectTimer || termAutoSuppressed) return;
  termReconnectTimer = setTimeout(() => {
    termReconnectTimer = null;
    if (document.visibilityState !== 'visible' || termAutoSuppressed) return;
    if (!state.authenticated || !state.termEnabled || state.locked) return;
    if (!isWinVisible('terminal')) return;
    if (runtime.termWS || termStatus === 'connected' || termStatus === 'connecting') return;
    connectTerminalWS();
  }, delay);
}

function bindTermWake() {
  if (termWakeBound) return;
  termWakeBound = true;
  const wake = () => {
    if (termAutoSuppressed || document.hidden) return;
    if (!state.authenticated || !state.termEnabled || state.locked) return;
    if (!isWinVisible('terminal')) return;
    if (runtime.termWS || termStatus === 'connected' || termStatus === 'connecting') return;
    connectTerminalWS();
  };
  document.addEventListener('visibilitychange', wake);
  window.addEventListener('online', wake);
}

function disconnectTerminalWS() {
  termConnectGen++;
  termPendingFrames = [];
  stopTermKeepalive();
  clearTermReconnect();
  if (runtime.termWS) {
    const old = runtime.termWS;
    runtime.termWS = null;
    try { old.onclose = null; old.onerror = null; old.onmessage = null; old.close(); } catch {}
  }
  termStatus = 'disconnected';
}

function sendTerminalResize(cols, rows) {
  if (!runtime.termWS || runtime.termWS.readyState !== WebSocket.OPEN) return;
  const c = Number(cols) || runtime.xterm?.cols || 100;
  const r = Number(rows) || runtime.xterm?.rows || 30;
  try { runtime.termWS.send(JSON.stringify({ type: 'resize', cols: c, rows: r })); } catch {}
}

function sendTerminalInput(str) {
  if (runtime.termWS && runtime.termWS.readyState === WebSocket.OPEN) {
    runtime.termWS.send(JSON.stringify({ type: 'input', data: str }));
    return true;
  }
  return false;
}

async function connectTerminalWS() {
  disconnectTerminalWS();
  if (!state.termEnabled || !state.authenticated) return;
  bindTermWake();
  const target = state.termTarget || 'host';
  const resumeId = loadTermSession(target);
  if (resumeId && runtime.xterm) runtime.xterm.reset();
  const gen = ++termConnectGen;
  termStatus = 'connecting';
  termReplaced = false;
  termAutoSuppressed = false;
  updateTermBadge();
  if (!termFontReady) {
    await ensureTermFont();
    if (gen !== termConnectGen || !state.authenticated || !state.termEnabled) return;
    if (!isWinVisible('terminal') && !state.minimized.terminal) return;
  }
  if (!runtime.xterm) mountXterm();
  fitXterm();
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  const cols = runtime.xterm?.cols || 100;
  const rows = runtime.xterm?.rows || 30;
  const q = new URLSearchParams({
    target,
    cwd: state.termCwd || '~',
    cols: String(cols),
    rows: String(rows),
  });
  if (resumeId) q.set('session', resumeId);
  let opened = false;
  try {
    const ws = new WebSocket(`${proto}//${location.host}/api/terminal/ws?${q}`);
    ws.binaryType = 'arraybuffer';
    runtime.termWS = ws;
    ws.onopen = () => {
      if (runtime.termWS !== ws) return;
      opened = true;
      termStatus = 'connected';
      updateTermBadge();
      fitXterm();
      sendTerminalResize(runtime.xterm?.cols || cols, runtime.xterm?.rows || rows);
      startTermKeepalive(ws);
      runtime.xterm?.focus();
    };
    ws.onmessage = (ev) => {
      if (runtime.termWS !== ws) return;
      if (typeof ev.data === 'string') {
        // Sunucu kontrol çerçeveleri metin gelir; PTY çıktısı her zaman ikilidir.
        let msg = null;
        try { msg = JSON.parse(ev.data); } catch { msg = null; }
        if (msg && msg.type === 'session') {
          if (msg.id) saveTermSession(msg.id, target);
          return;
        }
        if (msg && msg.type === 'detached') {
          if (msg.reason === 'replaced') termReplaced = true;
          return;
        }
        if (runtime.xterm) runtime.xterm.write(ev.data);
        else termPendingFrames.push(ev.data);
        return;
      }
      const chunk = new Uint8Array(ev.data);
      if (runtime.xterm) runtime.xterm.write(chunk);
      else termPendingFrames.push(chunk);
    };
    ws.onerror = () => {
      if (runtime.termWS !== ws) return;
      stopTermKeepalive();
      termStatus = 'disconnected';
      updateTermBadge();
      if (!opened) {
        runtime.xterm?.write('\r\n\x1b[31m[WebSocket PTY bağlantısı kurulamadı]\x1b[0m\r\n');
      }
    };
    ws.onclose = () => {
      if (runtime.termWS !== ws) return;
      stopTermKeepalive();
      runtime.termWS = null;
      termStatus = 'disconnected';
      updateTermBadge();
      const replaced = termReplaced;
      termReplaced = false;
      if (replaced) termAutoSuppressed = true;
      if (opened) {
        runtime.xterm?.write(replaced
          ? '\r\n\x1b[90m[Oturum başka pencerede devralındı]\x1b[0m\r\n'
          : '\r\n\x1b[90m[Bağlantı koptu — kaldığın yerden devam etmek için Yeniden Bağlan]\x1b[0m\r\n');
      }
      if (opened && !replaced) scheduleTermReconnect();
    };
  } catch (err) {
    termStatus = 'disconnected';
    updateTermBadge();
    runtime.xterm?.write(`\r\n\x1b[31m[Bağlantı hatası: ${err?.message || err}]\x1b[0m\r\n`);
  }
}

let vncGlobalKeysBound = false;

function setVncPseudoFull(el, on) {
  const exiting = !on && el?.classList.contains('vnc-pseudo-full');
  el?.classList.toggle('vnc-pseudo-full', !!on);
  document.documentElement.classList.toggle('vnc-pseudo-active', !!on);
  syncVncFullscreenOrientation();
  if (exiting) document.dispatchEvent(new Event('alcove:vnc-pseudo-fullscreen-exit'));
}

// Telefon dikey tutulurken 16:9 uzak masaüstü tam ekranda ince bir şerit kalıyor.
// Tam ekrana geçince (dokunmatik cihazda) ekran yönünü yataya kilitle; çıkışta serbest bırak.
function vncStageIsFull() {
  const el = document.getElementById('vnc-stage-el');
  return !!el && (document.fullscreenElement === el || el.classList.contains('vnc-pseudo-full'));
}

function setVncMenuOpen(stage, open, restoreFocus = false) {
  if (!stage) return;
  const triggers = stage.querySelectorAll('#btn-novnc-fab-menu, #btn-novnc-more, #btn-novnc-handle');
  const trigger = stage.querySelector('#btn-novnc-fab-menu') || stage.querySelector('#btn-novnc-more') || stage.querySelector('#btn-novnc-handle');
  const panel = stage.querySelector('#novnc-controls');
  if (!trigger || !panel) return;
  stage.classList.toggle('vnc-menu-open', open);
  triggers.forEach((t) => t.setAttribute('aria-expanded', String(open)));
  if (open) {
    stage.querySelector(vncStageIsFull() ? '#btn-vnc-back' : '#btn-novnc-scale')?.focus({ preventScroll: true });
  } else if (restoreFocus) trigger.focus({ preventScroll: true });
}

function syncVncFullscreenOrientation() {
  const o = typeof screen !== 'undefined' ? screen.orientation : null;
  const full = vncStageIsFull();
  if (!full) setVncMenuOpen(document.getElementById('vnc-stage-el'), false);
  if (!o || typeof o.lock !== 'function') return;
  if (!full) {
    try { o.unlock?.(); } catch {}
    return;
  }
  if (!isCoarsePointer()) return;
  Promise.resolve()
    .then(() => o.lock('landscape'))
    .catch(() => {});
}

let vncFsOrientationBound = false;
function bindVncFullscreenEvents() {
  if (vncFsOrientationBound) return;
  vncFsOrientationBound = true;
  document.addEventListener('fullscreenchange', syncVncFullscreenOrientation);
}

function toggleVncStageFullscreen() {
  const el = document.getElementById('vnc-stage-el');
  if (!el) return;
  bindVncFullscreenEvents();
  if (el.classList.contains('vnc-pseudo-full')) {
    setVncPseudoFull(el, false);
    return;
  }
  if (document.fullscreenElement) {
    const p = document.exitFullscreen?.();
    if (p && p.catch) p.catch(() => {});
    return;
  }
  if (el.requestFullscreen) {
    el.requestFullscreen().catch(() => {
      if (el.isConnected) setVncPseudoFull(el, true);
    });
  } else {
    setVncPseudoFull(el, !el.classList.contains('vnc-pseudo-full'));
  }
}

function novncSendKey(keysym, code) {
  if (!runtime.novncRFB) { toast('Aktif VNC bağlantısı yok', 'err'); return; }
  const mods = [...document.querySelectorAll('#novnc-keys [data-novnc-mod].btn-primary')].map((b) => {
    if (b.dataset.novncMod === 'ctrl') return [0xFFE3, 'ControlLeft'];
    if (b.dataset.novncMod === 'alt') return [0xFFE9, 'AltLeft'];
    return [0xFFEB, 'MetaLeft'];
  });
  try {
    for (const [ks, cd] of mods) runtime.novncRFB.sendKey(ks, cd, true);
    runtime.novncRFB.sendKey(keysym, code || '');
    for (const [ks, cd] of mods.slice().reverse()) runtime.novncRFB.sendKey(ks, cd, false);
  } catch (err) { toast(err.message || 'Tuş gönderilemedi', 'err'); }
}

function novncTypeText(text) {
  if (!runtime.novncRFB || !text) return;
  sendUnicodeText((ks, code) => novncSendKey(ks, code), text);
}

function openStandaloneTerminal() {
  const target = state.termTarget || 'host';
  const cwd = state.termCwd || '~';
  const sel = document.getElementById('term-target');
  const label = sel?.selectedOptions?.[0]?.textContent?.trim() || (target === 'host' ? 'Ana Makine Terminali' : target);
  const url = `/terminal-standalone.html?target=${encodeURIComponent(target)}&cwd=${encodeURIComponent(cwd)}&font=${encodeURIComponent(runtime.termFontSize || 14)}&title=${encodeURIComponent(label)}`;
  const win = window.open(url, 'hc-term-popout', 'popup=yes,width=1100,height=720');
  if (!win) {
    toast('Açılır pencere engellendi; terminali bu sekmede açıyorum. Tarayıcı izin verirsen sonraki sefer ayrı pencerede açılır.', 'err');
    window.location.href = url;
    return;
  }
  try { win.opener = null; } catch {}
}

function openStandaloneVnc() {
  const act = state.vncActive;
  if (!act) return;
  const url = `/vnc-standalone.html?id=${encodeURIComponent(act.id || '')}&name=${encodeURIComponent(act.name || '')}&scale=${novncScale ? '1' : '0'}`;
  const win = window.open(url, 'hc-vnc-popout', 'popup=yes,width=1280,height=820');
  if (!win) {
    toast('Açılır pencere engellendi; bağlantıyı aynı sekmede açıyorum. Tarayıcı izin verirsen sonraki sefer ayrı pencerede açılır.', 'err');
    window.location.href = url;
    return;
  }
  try { win.opener = null; } catch {}
}

function bindVncEvents() {
  // 7. VNC / Remote Desktop cards
  document.querySelectorAll('[data-ctx-vnc]').forEach((card) => {
    card.addEventListener('contextmenu', (e) => {
      e.preventDefault(); e.stopPropagation();
      const id = card.dataset.ctxVnc;
      const saved = state.desktops.find((x) => x.id === id);
      const btn = card.querySelector('[data-open-vnc-url]');
      const url = saved?.url || btn?.dataset.openVncUrl || '';
      const name = saved?.name || btn?.dataset.openVncName || 'Uzak Masaüstü';
      const protocol = saved?.protocol || btn?.dataset.openVncProto || (isRawVNCEntry({ url }) ? 'vnc' : 'webtop');
      const isRaw = isRawVNCEntry({ url, protocol });
      openCtxMenu(e.clientX, e.clientY, [
        { label: 'Bağlan', icon: 'play', onClick: () => { state.vncActive = { id, url, name, protocol }; render(); } },
        !isRaw ? { label: 'Yeni Sekmede Aç', icon: 'external', href: url } : null,
        { label: 'URL Kopyala', icon: 'copy', onClick: () => copyText(url, 'URL kopyalandı') },
        saved ? { sep: true } : null,
        saved ? { label: 'Düzenle', icon: 'edit', onClick: () => openAddDesktopModal(saved) } : null,
        saved ? { label: 'Sil', icon: 'trash', danger: true, onClick: async () => {
          try { await api(`/api/desktops/${encodeURIComponent(saved.id)}`, { method: 'DELETE' }); toast('Bağlantı silindi'); await loadCoreData(); render(); }
          catch (err) { toast(err.message, 'err'); }
        } } : null,
      ]);
    });
  });
  // Remote Desktop / VNC events
  document.getElementById('btn-add-vnc')?.addEventListener('click', () => openAddDesktopModal());
  document.getElementById('btn-install-webtop')?.addEventListener('click', () => {
    const wt = state.catalog.find((a) => a.id === 'webtop');
    if (wt) openInstallModal(wt);
  });
  document.getElementById('btn-vnc-back')?.addEventListener('click', () => { disconnectRFB(); state.vncActive = null; render(); });
  document.getElementById('btn-vnc-reload')?.addEventListener('click', () => {
    const fr = document.getElementById('vnc-iframe');
    if (fr) { const u = fr.src; fr.src = 'about:blank'; setTimeout(() => { fr.src = u; }, 40); }
  });
  document.getElementById('btn-novnc-scale')?.addEventListener('click', (e) => {
    novncScale = !novncScale;
    e.currentTarget.classList.toggle('btn-primary', novncScale);
    e.currentTarget.setAttribute('aria-pressed', String(novncScale));
    if (runtime.novncRFB) {
      try { runtime.novncRFB.scaleViewport = novncScale; } catch {}
    }
  });
  document.getElementById('btn-novnc-cad')?.addEventListener('click', () => {
    if (!runtime.novncRFB) return toast('Aktif VNC bağlantısı yok', 'err');
    try { runtime.novncRFB.sendCtrlAltDel(); toast('Ctrl+Alt+Del gönderildi'); }
    catch (err) { toast(err.message || 'Gönderilemedi', 'err'); }
  });
  document.getElementById('btn-novnc-clip')?.addEventListener('click', () => openNoVNCClipboardModal());
  document.getElementById('btn-novnc-reconn')?.addEventListener('click', () => mountAndConnectRFB(true));
  document.getElementById('btn-novnc-full')?.addEventListener('click', toggleVncStageFullscreen);
  document.getElementById('btn-novnc-compact-full')?.addEventListener('click', toggleVncStageFullscreen);
  document.getElementById('btn-vnc-full')?.addEventListener('click', toggleVncStageFullscreen);
  document.getElementById('btn-vnc-popout')?.addEventListener('click', () => {
    if (!state.vncActive?.url) return;
    const win = window.open(state.vncActive.url, 'hc-vnc-popout', 'popup=yes,width=1280,height=820');
    if (!win) { toast('Açılır pencere engellendi; "Yeni Sekmede Aç" düğmesini kullan.', 'err'); return; }
    try { win.opener = null; } catch {}
  });
  document.getElementById('btn-novnc-popout')?.addEventListener('click', openStandaloneVnc);
  const openVncKeyboardNow = () => {
    const tray = document.getElementById('novnc-keys');
    if (novncShowKeys) {
      novncShowKeys = false;
      if (tray) tray.hidden = true;
      novncKbdCtrl?.blur();
      novncTouchpad?.syncCursor();
      return;
    }
    novncShowKeys = true;
    if (tray) tray.hidden = false;
    // Synchronous focus inside user tap opens Android soft keyboard on first touch.
    novncKbdCtrl?.focus();
    novncTouchpad?.syncCursor();
  };
  document.getElementById('btn-novnc-mouse')?.addEventListener('click', () => {
    setVncMouseMode(!novncMouseMode);
    document.getElementById('novnc-fab-bar')?.classList.toggle('is-mouse', novncMouseMode);
    toast(novncMouseMode ? 'Fare (Touchpad) modu açık — 1 parmak imleç, 2 parmak sağ tık/kaydır' : 'Doğrudan dokunmatik mod açık');
  });
  document.getElementById('btn-novnc-fab-mode')?.addEventListener('click', () => {
    setVncMouseMode(!novncMouseMode);
    document.getElementById('novnc-fab-bar')?.classList.toggle('is-mouse', novncMouseMode);
  });
  document.getElementById('btn-novnc-fab-rclick')?.addEventListener('click', () => {
    if (!runtime.novncRFB) return toast('Aktif VNC bağlantısı yok', 'err');
    if (!novncMouseMode) setVncMouseMode(true);
    novncTouchpad?.rightClick();
  });
  document.getElementById('btn-novnc-fab-kbd')?.addEventListener('click', openVncKeyboardNow);
  const vncTrigger = document.getElementById('btn-novnc-fab-menu');
  const vncTriggers = [vncTrigger, document.getElementById('btn-novnc-more'), document.getElementById('btn-novnc-handle')].filter(Boolean);
  const vncMenuStage = vncTrigger?.closest('.novnc-stage');
  const vncControls = document.getElementById('novnc-controls');
  vncTriggers.forEach((t) => t.addEventListener('click', () => {
    const open = vncMenuStage?.classList.contains('vnc-menu-open');
    setVncMenuOpen(vncMenuStage, !open, open);
  }));
  vncMenuStage?.querySelector('.novnc-menu-shield')?.addEventListener('click', () => setVncMenuOpen(vncMenuStage, false, true));
  vncMenuStage?.querySelector('#novnc-wrap-el')?.addEventListener('pointerdown', () => {
    if (vncMenuStage.classList.contains('vnc-menu-open')) setVncMenuOpen(vncMenuStage, false);
  });
  vncMenuStage?.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !vncMenuStage.classList.contains('vnc-menu-open')) return;
    e.preventDefault();
    e.stopPropagation();
    setVncMenuOpen(vncMenuStage, false, true);
  });
  vncMenuStage?.addEventListener('focusin', (e) => {
    if (!vncMenuStage.classList.contains('vnc-menu-open')) return;
    if (!vncControls.contains(e.target) && !vncTriggers.some((t) => t.contains(e.target))) setVncMenuOpen(vncMenuStage, false);
  });
  // Close before dispatching an action, so a dialog can take focus or the keyboard can open on the same tap.
  vncControls?.addEventListener('click', (e) => {
    if (e.target.closest('#btn-novnc-more')) return;
    if (e.target.closest('button') && vncMenuStage?.classList.contains('vnc-menu-open')) setVncMenuOpen(vncMenuStage, false, true);
  }, { capture: true });
  document.querySelectorAll('#novnc-keys [data-novnc-key]').forEach((b) => b.addEventListener('click', () => {
    novncSendKey(Number(b.dataset.novncKs) || 0, b.dataset.novncKey || '');
    if (novncShowKeys) novncKbdCtrl?.focus();
    else runtime.novncRFB?.focus?.();
  }));
  document.querySelectorAll('#novnc-keys [data-novnc-mod]').forEach((b) => b.addEventListener('click', () => {
    b.classList.toggle('btn-primary');
  }));
  const typeInp = document.getElementById('novnc-type-input');
  if (novncKbdCtrl) { novncKbdCtrl.destroy(); novncKbdCtrl = null; }
  if (typeInp) {
    novncKbdCtrl = bindMobileKeyboardInput(typeInp, {
      onText: (txt) => novncTypeText(txt),
      onBackspace: () => novncSendKey(0xFF08, 'Backspace'),
      onEnter: () => novncSendKey(0xFF0D, 'Enter'),
    });
  }
  if (!vncGlobalKeysBound) {
    vncGlobalKeysBound = true;
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && !e.defaultPrevented && !document.querySelector('#modal-root > *')) {
        setVncPseudoFull(document.getElementById('vnc-stage-el'), false);
      }
    });
  }
  document.getElementById('novnc-auth-form')?.addEventListener('submit', (e) => {
    e.preventDefault();
    const pass = document.getElementById('novnc-pass-inp')?.value || '';
    if (!runtime.novncRFB) return;
    novncAuthMsg = '';
    novncAuthRequired = false;
    novncStatus = 'connecting';
    updateNoVNCBadge();
    syncNoVNCAuthOverlay();
    try { runtime.novncRFB.sendCredentials({ password: pass }); }
    catch (err) { toast(err.message || 'Parola gönderilemedi', 'err'); }
  });
  document.getElementById('novnc-auth-cancel')?.addEventListener('click', () => {
    disconnectRFB();
    state.vncActive = null;
    render();
  });
  document.getElementById('btn-vnc-edit-active')?.addEventListener('click', () => {
    const saved = state.desktops.find((d) => d.id === state.vncActive?.id);
    if (saved) openAddDesktopModal(saved);
  });
  document.querySelectorAll('[data-edit-vnc]').forEach((b) => b.addEventListener('click', () => {
    const saved = state.desktops.find((d) => d.id === b.dataset.editVnc);
    if (saved) openAddDesktopModal(saved);
  }));
  document.querySelectorAll('[data-open-vnc-url]').forEach((b) => b.addEventListener('click', () => {
    state.vncActive = {
      id: b.dataset.openVncId || '',
      url: b.dataset.openVncUrl,
      name: b.dataset.openVncName,
      protocol: b.dataset.openVncProto || (isRawVNCEntry({ url: b.dataset.openVncUrl }) ? 'vnc' : 'webtop'),
    };
    render();
  }));
  document.querySelectorAll('[data-del-vnc]').forEach((b) => b.addEventListener('click', async () => {
    try { await api(`/api/desktops/${encodeURIComponent(b.dataset.delVnc)}`, { method: 'DELETE' }); toast('Bağlantı silindi'); await loadCoreData(); render(); }
    catch (err) { toast(err.message, 'err'); }
  }));
}

function bindTerminalEvents() {
  // Terminal events (Real xterm.js PTY toolbar)
  const menu = document.getElementById('btn-term-menu');
  const actions = document.getElementById('term-actions');
  const shell = menu?.closest('.term-shell');
  const menuOpen = () => menu?.getAttribute('aria-expanded') === 'true';
  const closeMenu = (restoreFocus = false) => {
    if (!menuOpen()) return;
    menu.setAttribute('aria-expanded', 'false');
    if (restoreFocus) menu.focus({ preventScroll: true });
  };
  menu?.addEventListener('click', () => {
    if (menuOpen()) return closeMenu(true);
    menu.setAttribute('aria-expanded', 'true');
    actions.querySelector('button')?.focus({ preventScroll: true });
  });
  shell?.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !menuOpen()) return;
    e.preventDefault();
    e.stopPropagation();
    closeMenu(true);
  });
  shell?.addEventListener('pointerdown', (e) => {
    if (!actions.contains(e.target) && !menu.contains(e.target)) closeMenu();
  });
  shell?.addEventListener('focusout', (e) => {
    if (!actions.contains(e.relatedTarget) && !menu.contains(e.relatedTarget)) closeMenu();
  });
  actions?.addEventListener('click', (e) => {
    if (e.target.closest('button:not(.term-font-ctrl button)')) closeMenu(true);
  }, { capture: true });
  document.getElementById('btn-ssh-manage')?.addEventListener('click', () => openSSHHostsModal());
  document.getElementById('term-target')?.addEventListener('change', (e) => {
    state.termTarget = e.target.value;
    disconnectTerminalWS();
    runtime.xterm?.reset();
    render();
    connectTerminalWS();
  });
  const persistTermFontSilent = () => {
    state.prefs.term_font_size = runtime.termFontSize;
    api('/api/prefs', { method: 'PUT', body: { ...state.prefs } }).catch(() => {});
  };
  document.getElementById('btn-term-font-dec')?.addEventListener('click', () => {
    runtime.termFontSize = Math.max(10, runtime.termFontSize - 1);
    applyTermFontSize(!menuOpen());
    persistTermFontSilent();
  });
  document.getElementById('btn-term-font-inc')?.addEventListener('click', () => {
    runtime.termFontSize = Math.min(24, runtime.termFontSize + 1);
    applyTermFontSize(!menuOpen());
    persistTermFontSilent();
  });
  document.getElementById('btn-term-sigint')?.addEventListener('click', () => {
    if (!sendTerminalInput('\x03')) toast('Aktif PTY bağlantısı yok', 'err');
    runtime.xterm?.focus();
  });
  document.getElementById('btn-term-reconn')?.addEventListener('click', () => {
    runtime.xterm?.reset();
    connectTerminalWS();
    runtime.xterm?.focus();
  });
  document.getElementById('btn-term-popout')?.addEventListener('click', openStandaloneTerminal);
  document.getElementById('btn-term-clear')?.addEventListener('click', () => {
    runtime.xterm?.clear();
    if (termStatus === 'connected') sendTerminalInput('\x0c');
    runtime.xterm?.focus();
  });
}

export { bindTerminalEvents, bindVncEvents, connectTerminalWS, disconnectRFB, disconnectTerminalWS, disposeXterm, fitXterm, isRawVNCEntry, mountAndConnectRFB, mountXterm, openSSHHostsModal, openTerminalCtxMenu, renderTerminalWindow, renderVncWindow, vncStageIsFull };
