import RFB from '/vendor/novnc/rfb.js';
import { attachTouchpad, bindMobileKeyboardInput, isCoarsePointer, sendUnicodeText } from './vnc-touch.js?v=pkg228';

const params = new URLSearchParams(location.search);
const id = params.get('id') || '';
const name = params.get('name') || 'Uzak Masaüstü';
let scale = params.get('scale') !== '0';
let incomingClipboard = '';
let showKeys = false;
let mouseMode = (() => {
  try {
    const saved = localStorage.getItem('alcove_vnc_mouse_mode');
    if (saved === '1') return true;
    if (saved === '0') return false;
  } catch {}
  return isCoarsePointer();
})();

const $title = document.getElementById('title');
const $status = document.getElementById('status');
const $dot = document.getElementById('dot');
const $host = document.getElementById('host');
const $screen = document.getElementById('screen');
const $auth = document.getElementById('auth');
const $authErr = document.getElementById('auth-err');
const $authPass = document.getElementById('auth-pass');

$title.textContent = name;
document.title = `${name} — Alcove`;
document.getElementById('btn-fit')?.classList.toggle('primary', scale);

function promptVncClipboard() {
  return new Promise((resolve) => {
    const dlg = document.getElementById('vnc-dialog');
    const input = document.getElementById('vnc-dialog-input');
    const ok = document.getElementById('vnc-dialog-ok');
    const cancel = document.getElementById('vnc-dialog-cancel');
    input.value = '';
    dlg.hidden = false;
    setTimeout(() => input.focus(), 0);
    const done = (value) => {
      dlg.hidden = true;
      ok.removeEventListener('click', onOk);
      cancel.removeEventListener('click', onCancel);
      dlg.removeEventListener('mousedown', onBackdrop);
      document.removeEventListener('keydown', onKey, true);
      resolve(value);
    };
    const submit = () => {
      const v = input.value.trim();
      if (!v) { input.focus(); return; }
      done(v);
    };
    const onOk = () => submit();
    const onCancel = () => done(null);
    const onBackdrop = (e) => { if (e.target === dlg) done(null); };
    const onKey = (e) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); done(null); }
      else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); e.stopPropagation(); submit(); }
    };
    ok.addEventListener('click', onOk);
    cancel.addEventListener('click', onCancel);
    dlg.addEventListener('mousedown', onBackdrop);
    document.addEventListener('keydown', onKey, true);
  });
}

function setStatus(kind, label) {
  $status.textContent = label;
  $dot.className = `dot ${kind === 'ok' ? 'ok' : kind === 'warn' ? 'warn' : kind === 'err' ? 'err' : ''}`;
}

// Dokunmatik cihazda tam ekran açılınca yatayı kilitle (dikeyde 16:9 masaüstü şerit kalıyor).
function syncFullscreenOrientation() {
  const o = typeof screen !== 'undefined' ? screen.orientation : null;
  if (!o || typeof o.lock !== 'function') return;
  if (!document.fullscreenElement) { try { o.unlock?.(); } catch {} return; }
  if (!isCoarsePointer()) return;
  Promise.resolve().then(() => o.lock('landscape')).catch(() => {});
}

if (!id) {
  setStatus('err', 'Bağlantı kimliği yok');
} else {
  const wsProto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  const wsURL = `${wsProto}//${location.host}/api/vnc/ws?id=${encodeURIComponent(id)}`;
  setStatus('warn', 'Bağlanıyor…');
  try {
    const rfb = new RFB($host, wsURL);
    rfb.scaleViewport = scale;
    rfb.resizeSession = false;

    const $stage = document.getElementById('stage');
    const $keysBar = document.getElementById('keys-bar');
    const $typeInput = document.getElementById('type-input');
    const $btnMouse = document.getElementById('btn-mouse');
    const $btnKeys = document.getElementById('btn-keys');
    const $fabBar = document.getElementById('fab-bar');
    const $fabMode = document.getElementById('fab-mode');

    const touchpad = attachTouchpad({
      container: $stage,
      getCanvas: () => $host.querySelector('canvas'),
      enabled: mouseMode,
    });

    const syncMouseUI = () => {
      $btnMouse?.classList.toggle('primary', mouseMode);
      if ($btnMouse) $btnMouse.textContent = mouseMode ? 'Fare Modu' : 'Dokunmatik';
      $fabBar?.classList.toggle('is-mouse', mouseMode);
      $fabMode?.classList.toggle('primary', mouseMode);
      if ($fabMode) $fabMode.textContent = mouseMode ? 'Fare' : 'Dokun';
    };
    const setMouseMode = (on) => {
      mouseMode = !!on;
      try { localStorage.setItem('alcove_vnc_mouse_mode', mouseMode ? '1' : '0'); } catch {}
      touchpad.setEnabled(mouseMode);
      syncMouseUI();
    };
    syncMouseUI();

    const sendKeyWithMods = (ks, code) => {
      const mods = [...document.querySelectorAll('#keys-bar [data-mod].primary')].map((b) => {
        if (b.dataset.mod === 'ctrl') return [0xFFE3, 'ControlLeft'];
        if (b.dataset.mod === 'alt') return [0xFFE9, 'AltLeft'];
        return [0xFFEB, 'MetaLeft'];
      });
      try {
        for (const [mks, mcd] of mods) rfb.sendKey(mks, mcd, true);
        rfb.sendKey(ks, code || '');
        for (const [mks, mcd] of mods.slice().reverse()) rfb.sendKey(mks, mcd, false);
      } catch {}
    };

    const kbdCtrl = bindMobileKeyboardInput($typeInput, {
      onText: (txt) => sendUnicodeText(sendKeyWithMods, txt),
      onBackspace: () => sendKeyWithMods(0xFF08, 'Backspace'),
      onEnter: () => sendKeyWithMods(0xFF0D, 'Enter'),
    });

    const toggleKeyboard = () => {
      if (showKeys && document.activeElement === $typeInput) {
        showKeys = false;
        if ($keysBar) $keysBar.hidden = true;
        $btnKeys?.classList.remove('primary');
        kbdCtrl.blur();
        touchpad.syncCursor();
        return;
      }
      showKeys = true;
      if ($keysBar) $keysBar.hidden = false;
      $btnKeys?.classList.add('primary');
      kbdCtrl.focus();
      touchpad.syncCursor();
    };

    rfb.addEventListener('connect', () => {
      setStatus('ok', 'Bağlı');
      $auth.classList.remove('open');
      $authErr.textContent = '';
      const rb = document.getElementById('btn-reconnect');
      if (rb) rb.style.display = 'none';
      touchpad.syncCursor();
    });
    rfb.addEventListener('credentialsrequired', () => {
      setStatus('warn', 'Parola gerekli');
      $auth.classList.add('open');
      setTimeout(() => $authPass.focus(), 30);
    });
    rfb.addEventListener('securityfailure', (e) => {
      setStatus('err', `Güvenlik hatası: ${e.detail?.reason || 'parola doğrulanamadı'}`);
      $authErr.textContent = e.detail?.reason || 'Parola doğrulanamadı';
      $auth.classList.add('open');
    });
    rfb.addEventListener('disconnect', (e) => {
      if (e.detail?.clean) setStatus('', 'Bağlantı kapandı');
      else setStatus('err', 'Bağlantı koptu');
      const rb = document.getElementById('btn-reconnect');
      if (rb) { rb.style.display = ''; rb.onclick = () => location.reload(); }
    });
    rfb.addEventListener('clipboard', (e) => {
      if (e.detail?.text) incomingClipboard = String(e.detail.text);
    });

    document.getElementById('auth-form').addEventListener('submit', (e) => {
      e.preventDefault();
      try { rfb.sendCredentials({ password: $authPass.value || '' }); }
      catch (err) { $authErr.textContent = err.message || 'Parola gönderilemedi'; }
    });
    document.getElementById('btn-fit').addEventListener('click', (e) => {
      scale = !scale;
      e.currentTarget.classList.toggle('primary', scale);
      try { rfb.scaleViewport = scale; } catch {}
      touchpad.syncCursor();
    });
    $btnMouse?.addEventListener('click', () => setMouseMode(!mouseMode));
    $btnKeys?.addEventListener('click', toggleKeyboard);
    document.getElementById('fab-kbd')?.addEventListener('click', toggleKeyboard);
    document.getElementById('fab-mode')?.addEventListener('click', () => setMouseMode(!mouseMode));
    document.getElementById('fab-rclick')?.addEventListener('click', () => {
      if (!mouseMode) setMouseMode(true);
      touchpad.rightClick();
    });
    document.querySelectorAll('#keys-bar [data-k]').forEach((b) => b.addEventListener('click', () => {
      sendKeyWithMods(Number(b.dataset.ks) || 0, b.dataset.k || '');
      if (showKeys) kbdCtrl.focus();
    }));
    document.querySelectorAll('#keys-bar [data-mod]').forEach((b) => b.addEventListener('click', () => {
      b.classList.toggle('primary');
    }));
    document.getElementById('btn-cad').addEventListener('click', () => {
      try { rfb.sendCtrlAltDel(); } catch {}
    });
    document.getElementById('btn-paste').addEventListener('click', async () => {
      try {
        const txt = await navigator.clipboard.readText();
        if (txt) rfb.clipboardPasteFrom(txt);
        else setStatus('warn', 'Pano boş');
      } catch {
        const txt = await promptVncClipboard();
        if (txt) { try { rfb.clipboardPasteFrom(txt); } catch {} }
      }
    });
    document.getElementById('btn-copy').addEventListener('click', async () => {
      if (!incomingClipboard) return setStatus('warn', 'Gelen pano boş');
      try { await navigator.clipboard.writeText(incomingClipboard); setStatus('ok', 'Pano kopyalandı'); }
      catch { setStatus('err', 'Panoya kopyalanamadı'); }
    });
    document.getElementById('btn-full').addEventListener('click', () => {
      if (document.fullscreenElement) { const p = document.exitFullscreen?.(); p?.catch?.(() => {}); }
      else document.documentElement.requestFullscreen?.().then(syncFullscreenOrientation, () => {});
    });
    document.addEventListener('fullscreenchange', syncFullscreenOrientation);
    window.addEventListener('beforeunload', () => { touchpad.destroy(); kbdCtrl.destroy(); try { rfb.disconnect(); } catch {} });
    $screen.addEventListener('pointerdown', () => rfb.focus?.());
  } catch (err) {
    setStatus('err', err?.message || 'noVNC başlatılamadı');
  }
}
