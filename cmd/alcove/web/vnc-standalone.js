import RFB from '/vendor/novnc/rfb.js';

const params = new URLSearchParams(location.search);
const id = params.get('id') || '';
const name = params.get('name') || 'Uzak Masaüstü';
let scale = params.get('scale') !== '0';
let incomingClipboard = '';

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

    rfb.addEventListener('connect', () => {
      setStatus('ok', 'Bağlı');
      $auth.classList.remove('open');
      $authErr.textContent = '';
      const rb = document.getElementById('btn-reconnect');
      if (rb) rb.style.display = 'none';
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
    });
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
      else document.documentElement.requestFullscreen?.().catch(() => {});
    });
    window.addEventListener('beforeunload', () => { try { rfb.disconnect(); } catch {} });
    $screen.addEventListener('pointerdown', () => rfb.focus?.());
  } catch (err) {
    setStatus('err', err?.message || 'noVNC başlatılamadı');
  }
}
