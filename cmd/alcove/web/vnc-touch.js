// Shared mobile VNC touchpad (virtual mouse) and Android IME keyboard helpers.
// Works on top of noVNC's <canvas> without modifying vendor/novnc/rfb.js.

const SENTINEL = '\u200B';

export function charToX11Keysym(ch) {
  if (!ch) return 0;
  if (ch === '\n' || ch === '\r') return 0xFF0D;
  if (ch === '\t') return 0xFF09;
  if (ch === '\b') return 0xFF08;
  const cp = ch.codePointAt(0);
  if (cp == null) return 0;
  if ((cp >= 0x20 && cp <= 0x7E) || (cp >= 0xA0 && cp <= 0xFF)) return cp;
  if (cp >= 0x100) return 0x01000000 | cp;
  return 0;
}

export function sendUnicodeText(sendKey, text) {
  if (typeof sendKey !== 'function' || !text) return;
  for (const ch of String(text)) {
    const ks = charToX11Keysym(ch);
    if (ks) sendKey(ks, '');
  }
}

export function isCoarsePointer() {
  if (typeof window === 'undefined') return false;
  return !!(
    (window.matchMedia && window.matchMedia('(pointer: coarse)').matches) ||
    navigator.maxTouchPoints > 0
  );
}

export function bindMobileKeyboardInput(inputEl, { onText, onBackspace, onEnter }) {
  if (!inputEl) {
    return { focus() {}, blur() {}, reset() {}, destroy() {} };
  }
  let composing = false;
  let handledBeforeInput = false;

  const stripSentinel = (v) => String(v || '').replace(/\u200B/g, '');
  const reset = () => {
    try {
      inputEl.value = SENTINEL;
      if (document.activeElement === inputEl && typeof inputEl.setSelectionRange === 'function') {
        inputEl.setSelectionRange(1, 1);
      }
    } catch {}
  };

  const flushValue = () => {
    const raw = inputEl.value;
    if (raw === '') {
      onBackspace?.();
      reset();
      return;
    }
    const txt = stripSentinel(raw);
    if (txt) onText?.(txt);
    reset();
  };

  const onFocus = () => reset();
  const onCompStart = () => { composing = true; };
  const onCompEnd = () => {
    composing = false;
    flushValue();
  };
  const onBeforeInput = (e) => {
    handledBeforeInput = false;
    if (composing) return;
    if (e.inputType === 'deleteContentBackward') {
      e.preventDefault();
      handledBeforeInput = true;
      onBackspace?.();
      reset();
    } else if (e.inputType === 'insertLineBreak' || e.inputType === 'insertParagraph') {
      e.preventDefault();
      handledBeforeInput = true;
      onEnter?.();
      reset();
    }
  };
  const onInput = () => {
    if (handledBeforeInput) {
      handledBeforeInput = false;
      return;
    }
    if (composing) return;
    flushValue();
  };
  const onKeyDown = (e) => {
    if (composing) return;
    if (e.key === 'Enter') {
      e.preventDefault();
      onEnter?.();
      reset();
    } else if (e.key === 'Backspace' && stripSentinel(inputEl.value) === '') {
      e.preventDefault();
      onBackspace?.();
      reset();
    }
  };

  reset();
  inputEl.addEventListener('focus', onFocus);
  inputEl.addEventListener('compositionstart', onCompStart);
  inputEl.addEventListener('compositionend', onCompEnd);
  inputEl.addEventListener('beforeinput', onBeforeInput);
  inputEl.addEventListener('input', onInput);
  inputEl.addEventListener('keydown', onKeyDown);

  return {
    focus() {
      reset();
      try {
        inputEl.focus({ preventScroll: true });
        if (typeof inputEl.setSelectionRange === 'function') inputEl.setSelectionRange(1, 1);
      } catch {
        try { inputEl.focus(); } catch {}
      }
    },
    blur() {
      try { inputEl.blur(); } catch {}
    },
    reset,
    destroy() {
      inputEl.removeEventListener('focus', onFocus);
      inputEl.removeEventListener('compositionstart', onCompStart);
      inputEl.removeEventListener('compositionend', onCompEnd);
      inputEl.removeEventListener('beforeinput', onBeforeInput);
      inputEl.removeEventListener('input', onInput);
      inputEl.removeEventListener('keydown', onKeyDown);
    },
  };
}

export function attachTouchpad({ container, getCanvas, enabled = false }) {
  if (!container) {
    return { setEnabled() {}, rightClick() {}, leftClick() {}, syncCursor() {}, destroy() {} };
  }

  const layer = document.createElement('div');
  layer.className = 'novnc-touchpad-layer';
  layer.setAttribute('aria-hidden', 'true');
  layer.hidden = !enabled;

  const cursorEl = document.createElement('div');
  cursorEl.className = 'novnc-vcursor';
  cursorEl.innerHTML = `<svg width="22" height="22" viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 3l7.2 17.2 2.4-6.4 6.4-2.4L4 3z" fill="#ffffff" stroke="#090d16" stroke-width="2" stroke-linejoin="round"/></svg>`;
  layer.appendChild(cursorEl);
  container.appendChild(layer);

  let active = !!enabled;
  let nx = 0.5;
  let ny = 0.5;
  let initialized = false;

  // Active gesture state
  let mode = 'none'; // none | one | two
  let startX = 0;
  let startY = 0;
  let lastX = 0;
  let lastY = 0;
  let totalDist = 0;
  let startAt = 0;
  let draggingLeft = false;
  let pendingDoubleDrag = false;
  let lastTapAt = 0;
  let lastTapX = 0;
  let lastTapY = 0;
  let wheelAccum = 0;
  let pressedCanvas = null;

  const clamp01 = (v) => Math.max(0, Math.min(1, v));

  function canvasMetrics() {
    const canvas = typeof getCanvas === 'function' ? getCanvas() : null;
    if (!canvas) return null;
    const rect = canvas.getBoundingClientRect();
    if (rect.width < 10 || rect.height < 10) return null;
    const contRect = container.getBoundingClientRect();
    return { canvas, rect, contRect };
  }

  function cursorClientCoords(m) {
    return {
      clientX: m.rect.left + nx * Math.max(1, m.rect.width - 1),
      clientY: m.rect.top + ny * Math.max(1, m.rect.height - 1),
    };
  }

  function syncCursor() {
    if (!active) return;
    const m = canvasMetrics();
    if (!m) {
      cursorEl.style.opacity = '0';
      return;
    }
    const { clientX, clientY } = cursorClientCoords(m);
    const x = clientX - m.contRect.left;
    const y = clientY - m.contRect.top;
    cursorEl.style.opacity = '1';
    cursorEl.style.transform = `translate3d(${x.toFixed(1)}px, ${y.toFixed(1)}px, 0)`;
  }

  function emitMouse(type, button = 0, buttons = 0) {
    const m = canvasMetrics();
    const canvas = type === 'mouseup' ? (pressedCanvas || m?.canvas) : m?.canvas;
    if (!canvas) return;
    if (type === 'mousedown') pressedCanvas = canvas;
    if (type === 'mouseup') pressedCanvas = null;
    const { clientX, clientY } = m ? cursorClientCoords(m) : { clientX: 0, clientY: 0 };
    const ev = new MouseEvent(type, {
      bubbles: true,
      cancelable: true,
      view: window,
      clientX,
      clientY,
      button,
      buttons,
    });
    // noVNC forwards mouseup from its capture layer and then releases it.
    // Direct delivery to the canvas leaves the layer swallowing the next touch.
    const capture = type === 'mouseup' && document.captureElement === canvas
      ? document.getElementById('noVNC_mouse_capture_elem') : null;
    (capture || canvas).dispatchEvent(ev);
  }

  function emitWheel(deltaY) {
    const m = canvasMetrics();
    if (!m) return;
    const { clientX, clientY } = cursorClientCoords(m);
    const ev = new WheelEvent('wheel', {
      bubbles: true,
      cancelable: true,
      view: window,
      clientX,
      clientY,
      deltaX: 0,
      deltaY,
      deltaMode: 0,
    });
    m.canvas.dispatchEvent(ev);
  }

  function flashCursor(cls) {
    cursorEl.classList.remove('is-click', 'is-rclick');
    void cursorEl.offsetWidth;
    cursorEl.classList.add(cls);
    setTimeout(() => cursorEl.classList.remove(cls), 180);
  }

  function leftClick() {
    emitMouse('mousemove', 0, 0);
    emitMouse('mousedown', 0, 1);
    emitMouse('mouseup', 0, 0);
    flashCursor('is-click');
  }

  function rightClick() {
    emitMouse('mousemove', 0, 0);
    emitMouse('mousedown', 2, 2);
    emitMouse('mouseup', 2, 0);
    flashCursor('is-rclick');
  }

  function midPoint(t0, t1) {
    return { x: (t0.clientX + t1.clientX) / 2, y: (t0.clientY + t1.clientY) / 2 };
  }

  const onTouchStart = (e) => {
    if (!active) return;
    e.preventDefault();
    const n = e.touches.length;
    if (n === 1) {
      const t = e.touches[0];
      mode = 'one';
      startX = lastX = t.clientX;
      startY = lastY = t.clientY;
      totalDist = 0;
      startAt = Date.now();
      const dt = startAt - lastTapAt;
      const distPrev = Math.hypot(t.clientX - lastTapX, t.clientY - lastTapY);
      pendingDoubleDrag = dt > 0 && dt < 320 && distPrev < 36;
      draggingLeft = false;
      syncCursor();
    } else if (n === 2) {
      if (draggingLeft) {
        emitMouse('mouseup', 0, 0);
        draggingLeft = false;
      }
      pendingDoubleDrag = false;
      const mp = midPoint(e.touches[0], e.touches[1]);
      mode = 'two';
      startX = lastX = mp.x;
      startY = lastY = mp.y;
      totalDist = 0;
      wheelAccum = 0;
      startAt = Date.now();
    }
  };

  const onTouchMove = (e) => {
    if (!active) return;
    e.preventDefault();
    const m = canvasMetrics();
    if (!m) return;

    if (mode === 'one' && e.touches.length === 1) {
      const t = e.touches[0];
      const dx = t.clientX - lastX;
      const dy = t.clientY - lastY;
      lastX = t.clientX;
      lastY = t.clientY;
      totalDist += Math.hypot(dx, dy);

      if (pendingDoubleDrag && !draggingLeft && totalDist > 6) {
        draggingLeft = true;
        pendingDoubleDrag = false;
        emitMouse('mousemove', 0, 0);
        emitMouse('mousedown', 0, 1);
      }

      const sensitivity = 1.25;
      nx = clamp01(nx + (dx * sensitivity) / Math.max(1, m.rect.width));
      ny = clamp01(ny + (dy * sensitivity) / Math.max(1, m.rect.height));
      syncCursor();
      emitMouse('mousemove', 0, draggingLeft ? 1 : 0);
    } else if (mode === 'two' && e.touches.length >= 2) {
      const mp = midPoint(e.touches[0], e.touches[1]);
      const dx = mp.x - lastX;
      const dy = mp.y - lastY;
      lastX = mp.x;
      lastY = mp.y;
      totalDist += Math.hypot(dx, dy);
      wheelAccum += -dy * 2.2;
      if (Math.abs(wheelAccum) >= 12) {
        emitWheel(wheelAccum);
        wheelAccum = 0;
      }
    }
  };

  const onTouchEnd = (e) => {
    if (!active) return;
    e.preventDefault();
    const now = Date.now();
    const elapsed = now - startAt;

    if (mode === 'two') {
      if (e.touches.length === 0) {
        if (totalDist <= 16 && elapsed < 340) rightClick();
        mode = 'none';
      }
      return;
    }

    if (mode === 'one' && e.touches.length === 0) {
      if (draggingLeft) {
        emitMouse('mouseup', 0, 0);
        draggingLeft = false;
        lastTapAt = 0;
      } else if (totalDist <= 9 && elapsed < 300) {
        leftClick();
        lastTapAt = now;
        lastTapX = startX;
        lastTapY = startY;
      }
      pendingDoubleDrag = false;
      mode = 'none';
    }
  };

  function resetGesture() {
    if (draggingLeft) emitMouse('mouseup', 0, 0);
    draggingLeft = false;
    pendingDoubleDrag = false;
    lastTapAt = 0;
    wheelAccum = 0;
    mode = 'none';
  }

  const onTouchCancel = (e) => {
    if (!active) return;
    e.preventDefault();
    resetGesture();
  };

  layer.addEventListener('touchstart', onTouchStart, { passive: false });
  layer.addEventListener('touchmove', onTouchMove, { passive: false });
  layer.addEventListener('touchend', onTouchEnd, { passive: false });
  layer.addEventListener('touchcancel', onTouchCancel, { passive: false });

  const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(() => syncCursor()) : null;
  ro?.observe(container);
  window.addEventListener('resize', syncCursor);

  if (active) {
    initialized = true;
    requestAnimationFrame(() => { syncCursor(); emitMouse('mousemove', 0, 0); });
  }

  return {
    setEnabled(next) {
      resetGesture();
      active = !!next;
      layer.hidden = !active;
      if (active) {
        if (!initialized) {
          nx = 0.5;
          ny = 0.5;
          initialized = true;
        }
        syncCursor();
        emitMouse('mousemove', 0, 0);
      }
    },
    rightClick,
    leftClick,
    syncCursor,
    destroy() {
      resetGesture();
      layer.removeEventListener('touchstart', onTouchStart);
      layer.removeEventListener('touchmove', onTouchMove);
      layer.removeEventListener('touchend', onTouchEnd);
      layer.removeEventListener('touchcancel', onTouchCancel);
      ro?.disconnect();
      window.removeEventListener('resize', syncCursor);
      if (layer.parentElement) layer.parentElement.removeChild(layer);
    },
  };
}
