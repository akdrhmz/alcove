// Bağımsız terminal penceresi: aynı oturum çereziyle /api/terminal/ws PTY oturumu açar.
const params = new URLSearchParams(location.search);
const target = params.get('target') || 'host';
const cwd = params.get('cwd') || '~';
const title = params.get('title') || (target === 'host' ? 'Ana Makine Terminali' : target);
let fontSize = Math.max(10, Math.min(24, Number(params.get('font')) || 14));
let term = null;
let fitAddon = null;
let ws = null;
let keepaliveTimer = null;
let reconnectTimer = null;
let replacedByOther = false;
let autoSuppressed = false;

const sessionKey = `alcove_term_session:${target}`;
function loadSessionId() {
  try { return localStorage.getItem(sessionKey) || ''; } catch { return ''; }
}
function saveSessionId(id) {
  try {
    if (id) localStorage.setItem(sessionKey, id);
    else localStorage.removeItem(sessionKey);
  } catch {}
}

const $title = document.getElementById('title');
const $status = document.getElementById('status');
const $dot = document.getElementById('dot');
const $host = document.getElementById('host');
const $fontSize = document.getElementById('font-size');

$title.textContent = title;
document.title = `${title} — Alcove`;

function setStatus(kind, label) {
  $status.textContent = label;
  $dot.className = `dot ${kind === 'ok' ? 'ok' : kind === 'warn' ? 'warn' : kind === 'err' ? 'err' : ''}`;
}

function updateFontLabel() {
  $fontSize.textContent = `${fontSize}px`;
}

function ensureTerminal() {
  if (term) return;
  const FitCtor = window.FitAddon?.FitAddon || window.FitAddon;
  term = new window.Terminal({
    cursorBlink: true,
    fontSize,
    fontFamily: '"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace',
    scrollback: 5000,
    convertEol: false,
    theme: {
      background: '#0c1018',
      foreground: '#e2e8f0',
      cursor: '#38bdf8',
      cursorAccent: '#0c1018',
      selectionBackground: 'rgba(56,189,248,0.28)',
      black: '#1e293b', red: '#f87171', green: '#34d399', yellow: '#fbbf24',
      blue: '#60a5fa', magenta: '#c084fc', cyan: '#22d3ee', white: '#e2e8f0',
      brightBlack: '#64748b', brightRed: '#fca5a5', brightGreen: '#6ee7b7',
      brightYellow: '#fde68a', brightBlue: '#93c5fd', brightMagenta: '#d8b4fe',
      brightCyan: '#67e8f9', brightWhite: '#ffffff',
    },
  });
  if (typeof FitCtor === 'function') {
    fitAddon = new FitCtor();
    term.loadAddon(fitAddon);
  }
  term.onData((data) => {
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'input', data }));
  });
  term.onResize(({ cols, rows }) => {
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'resize', cols, rows }));
  });
  $host.innerHTML = '';
  term.open($host);
  updateFontLabel();
  if (typeof ResizeObserver === 'function') {
    new ResizeObserver(() => setTimeout(fit, 30)).observe($host);
  }
  setTimeout(fit, 0);
}

function fit() {
  try { fitAddon?.fit(); } catch {}
}

function stopKeepalive() {
  if (keepaliveTimer) { clearInterval(keepaliveTimer); keepaliveTimer = null; }
}

function startKeepalive(sock) {
  stopKeepalive();
  keepaliveTimer = setInterval(() => {
    if (ws !== sock || sock.readyState !== WebSocket.OPEN) {
      stopKeepalive();
      return;
    }
    try { sock.send('{"type":"ping"}'); } catch {}
  }, 25000);
}

function closeSocket() {
  stopKeepalive();
  if (!ws) return;
  const old = ws;
  ws = null;
  try { old.onclose = null; old.onerror = null; old.onmessage = null; old.close(); } catch {}
}

function clearReconnect() {
  if (reconnectTimer) { clearTimeout(reconnectTimer); reconnectTimer = null; }
}

function scheduleReconnect(delay = 2500) {
  if (reconnectTimer || autoSuppressed) return;
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null;
    if (document.visibilityState !== 'visible' || ws || autoSuppressed) return;
    connect();
  }, delay);
}

function connect() {
  closeSocket();
  clearReconnect();
  ensureTerminal();
  fit();
  const resumeId = loadSessionId();
  if (resumeId) term.reset();
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  const q = new URLSearchParams({
    target,
    cwd,
    cols: String(term.cols || 100),
    rows: String(term.rows || 30),
  });
  if (resumeId) q.set('session', resumeId);
  setStatus('warn', 'Bağlanıyor…');
  let opened = false;
  replacedByOther = false;
  try {
    const sock = new WebSocket(`${proto}//${location.host}/api/terminal/ws?${q}`);
    sock.binaryType = 'arraybuffer';
    ws = sock;
    sock.onopen = () => {
      if (ws !== sock) return;
      opened = true;
      setStatus('ok', 'Bağlı');
      fit();
      if (ws === sock && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols || 100, rows: term.rows || 30 }));
      }
      startKeepalive(sock);
      term.focus();
    };
    sock.onmessage = (ev) => {
      if (ws !== sock) return;
      if (typeof ev.data === 'string') {
        let msg = null;
        try { msg = JSON.parse(ev.data); } catch { msg = null; }
        if (msg && msg.type === 'session') { if (msg.id) saveSessionId(msg.id); return; }
        if (msg && msg.type === 'detached') { if (msg.reason === 'replaced') replacedByOther = true; return; }
        term.write(ev.data);
        return;
      }
      term.write(new Uint8Array(ev.data));
    };
    sock.onerror = () => {
      if (ws !== sock) return;
      stopKeepalive();
      setStatus('err', opened ? 'Bağlantı hatası' : 'PTY bağlantısı kurulamadı');
      if (!opened) term.write('\r\n\x1b[31m[WebSocket PTY bağlantısı kurulamadı]\x1b[0m\r\n');
    };
    sock.onclose = () => {
      if (ws !== sock) return;
      stopKeepalive();
      ws = null;
      const replaced = replacedByOther;
      replacedByOther = false;
      if (replaced) autoSuppressed = true;
      setStatus('', replaced ? 'Başka pencerede devralındı' : 'Bağlantı koptu');
      if (opened) {
        term.write(replaced
          ? '\r\n\x1b[90m[Oturum başka pencerede devralındı]\x1b[0m\r\n'
          : '\r\n\x1b[90m[Bağlantı koptu — kaldığın yerden devam etmek için Yeniden Bağlan]\x1b[0m\r\n');
      }
      if (opened && !replaced) scheduleReconnect();
    };
  } catch (err) {
    setStatus('err', err?.message || 'Bağlantı kurulamadı');
  }
}

document.addEventListener('visibilitychange', () => {
  if (!document.hidden && !ws && !autoSuppressed) connect();
});
window.addEventListener('online', () => { if (!ws && !autoSuppressed) connect(); });

document.getElementById('btn-font-dec').addEventListener('click', () => {
  fontSize = Math.max(10, fontSize - 1);
  if (term) term.options.fontSize = fontSize;
  updateFontLabel();
  fit();
  sockResize();
});
document.getElementById('btn-font-inc').addEventListener('click', () => {
  fontSize = Math.min(24, fontSize + 1);
  if (term) term.options.fontSize = fontSize;
  updateFontLabel();
  fit();
  sockResize();
});
function sockResize() {
  if (ws && ws.readyState === WebSocket.OPEN) {
    ws.send(JSON.stringify({ type: 'resize', cols: term?.cols || 100, rows: term?.rows || 30 }));
  }
}
document.getElementById('btn-reconnect').addEventListener('click', () => {
  autoSuppressed = false;
  term?.reset();
  connect();
});
document.getElementById('btn-full').addEventListener('click', () => {
  if (document.fullscreenElement) document.exitFullscreen?.().catch(() => {});
  else document.documentElement.requestFullscreen?.().catch(() => {});
});
document.getElementById('btn-close').addEventListener('click', () => window.close());
window.addEventListener('beforeunload', closeSocket);

connect();
