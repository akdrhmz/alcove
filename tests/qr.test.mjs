// node --test tests/qr.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { qrSVG, encodeQRMatrix, _qrInternals } from '../cmd/alcove/web/qr.js';

function assertFinderAt(grid, top, left) {
  for (let r = 0; r < 7; r++) {
    for (let c = 0; c < 7; c++) {
      const want = r === 0 || r === 6 || c === 0 || c === 6 || (r >= 2 && r <= 4 && c >= 2 && c <= 4) ? 1 : 0;
      assert.equal(grid[top + r][left + c], want, `finder mismatch at (${top + r},${left + c})`);
    }
  }
}

function gfEvalPoly(coeffs, x) {
  let y = 0;
  for (const c of coeffs) {
    y = _qrInternals.gfMul(y, x) ^ c;
  }
  return y;
}

test('ISO/IEC 18004 EC-M kapasite ve ham modül sayıları (V1..V10)', () => {
  const { VERSION_SPECS_M, createBaseMatrix } = _qrInternals;
  for (let v = 1; v <= 10; v++) {
    const [totalData, ecPerBlk, g1, g1Data, g2, g2Data] = VERSION_SPECS_M[v];
    assert.equal(g1 * g1Data + g2 * g2Data, totalData, `V${v} data sum mismatch`);
    const totalCW = totalData + (g1 + g2) * ecPerBlk;

    const { size, reserved } = createBaseMatrix(v);
    let avail = 0;
    for (let r = 0; r < size; r++) {
      for (let c = 0; c < size; c++) {
        if (!reserved[r][c]) avail++;
      }
    }
    assert.equal(Math.floor(avail / 8), totalCW, `V${v} raw codeword capacity mismatch (avail=${avail})`);
  }
});

test('Format bilgisi ve V7+ sürüm bilgisi BCH doğruluğu', () => {
  const { computeFormatBits, computeVersionBits } = _qrInternals;
  // EC Level M (00), mask 0 (000) -> 0x5412
  assert.equal(computeFormatBits(0), 0x5412);
  // EC Level M (00), mask 1 (001) -> 0x5125
  assert.equal(computeFormatBits(1), 0x5125);
  // EC Level M (00), mask 2 (010) -> 0x5e7c
  assert.equal(computeFormatBits(2), 0x5e7c);
  // EC Level M (00), mask 7 (111) -> 0x4aa0
  assert.equal(computeFormatBits(7), 0x4aa0);
  // V7 version info from ISO/IEC 18004 Annex D: 0x07C94
  assert.equal(computeVersionBits(7), 0x07c94);
  // V10 version info from ISO/IEC 18004 Annex D: 0x0A4D3
  assert.equal(computeVersionBits(10), 0x0a4d3);
});

test('Reed-Solomon sendromları sıfır', () => {
  const { rsComputeEC, GF_EXP } = _qrInternals;
  const data = new Uint8Array([0x10, 0x20, 0x0c, 0x56, 0x61, 0x80, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11]);
  const ec = rsComputeEC(data, 10);
  const full = [...data, ...ec];
  for (let i = 0; i < 10; i++) {
    assert.equal(gfEvalPoly(full, GF_EXP[i]), 0, `syndrome ${i} non-zero`);
  }
});

test('Kısa URL, uzun Tailscale URL ve UTF-8 SVG QR üretimi', () => {
  const shortUrl = 'http://x/s/aB3d';
  const m1 = encodeQRMatrix(shortUrl);
  assert.equal(m1.version, 2);
  assert.equal(m1.size, 25);
  assertFinderAt(m1.grid, 0, 0);
  assertFinderAt(m1.grid, 0, m1.size - 7);
  assertFinderAt(m1.grid, m1.size - 7, 0);
  assert.equal(m1.grid[4 * m1.version + 9][8], 1); // dark module

  // Timing patterns
  for (let i = 8; i < m1.size - 8; i++) {
    assert.equal(m1.grid[6][i], (i & 1) === 0 ? 1 : 0);
    assert.equal(m1.grid[i][6], (i & 1) === 0 ? 1 : 0);
  }

  const svg1 = qrSVG(shortUrl, 168);
  assert.match(svg1, /^<svg [^>]*viewBox="0 0 33 33"[^>]*width="168"[^>]*height="168"[^>]*role="img"[^>]*aria-label="QR Kod"/);
  assert.ok(svg1.includes('<path d="M'));

  // Long Tailscale URL (requires V5-V7)
  const tailscaleUrl = 'https://ev-sunucusu-home.tailnet-abc123.ts.net:8443/s/proje-sunum-2026-final-rapor';
  const m2 = encodeQRMatrix(tailscaleUrl);
  assert.ok(m2.version >= 4 && m2.version <= 10);
  assertFinderAt(m2.grid, 0, 0);
  assertFinderAt(m2.grid, 0, m2.size - 7);
  assertFinderAt(m2.grid, m2.size - 7, 0);
  const svg2 = qrSVG(tailscaleUrl, 220);
  const dim2 = m2.size + 8;
  assert.ok(svg2.includes(`viewBox="0 0 ${dim2} ${dim2}"`));
  assert.ok(svg2.includes('width="220" height="220"'));

  // UTF-8 Turkish text
  const utf8Text = 'https://home.example.com/s/güzel-sunum-ğüşiöç';
  const m3 = encodeQRMatrix(utf8Text);
  assertFinderAt(m3.grid, 0, 0);
  assert.ok(qrSVG(utf8Text).endsWith('</svg>'));

  // Overflow beyond V10 EC-M byte capacity (213 bytes) throws RangeError
  assert.throws(() => qrSVG('a'.repeat(214)), RangeError);
});
