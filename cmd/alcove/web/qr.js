// Zero-dependency ISO/IEC 18004 QR Code SVG generator (Byte mode, EC Level M, Versions 1..10).
// Produces crisp vector SVGs with a 4-module quiet zone for reliable mobile scanning.

const QUIET_ZONE = 4;
const FORMAT_MASK = 0x5412;
const FORMAT_GEN = 0x537;
const VERSION_GEN = 0x1f25;
const EC_LEVEL_M_BITS = 0b00; // ISO/IEC 18004 Table 12: L=01, M=00, Q=11, H=10

// EC Level M RS block specification for Versions 1..10 (ISO/IEC 18004 Table 9):
// [totalDataCodewords, ecPerBlock, g1Blocks, g1DataPerBlock, g2Blocks, g2DataPerBlock]
const VERSION_SPECS_M = [
  null,
  [16,  10, 1, 16, 0,  0], // V1  (21x21, max 14 bytes)
  [28,  16, 1, 28, 0,  0], // V2  (25x25, max 26 bytes)
  [44,  26, 1, 44, 0,  0], // V3  (29x29, max 42 bytes)
  [64,  18, 2, 32, 0,  0], // V4  (33x33, max 62 bytes)
  [86,  24, 2, 43, 0,  0], // V5  (37x37, max 84 bytes)
  [108, 16, 4, 27, 0,  0], // V6  (41x41, max 106 bytes)
  [124, 18, 4, 31, 0,  0], // V7  (45x45, max 122 bytes)
  [154, 22, 2, 38, 2, 39], // V8  (49x49, max 152 bytes)
  [182, 22, 3, 36, 2, 37], // V9  (53x53, max 180 bytes)
  [216, 26, 4, 43, 1, 44], // V10 (57x57, max 213 bytes)
];

// Alignment pattern center coordinates (ISO/IEC 18004 Annex E)
const ALIGN_CENTERS = [
  null,
  [],
  [6, 18],
  [6, 22],
  [6, 26],
  [6, 30],
  [6, 34],
  [6, 22, 38],
  [6, 24, 42],
  [6, 26, 46],
  [6, 28, 50],
];

// GF(256) with primitive polynomial x^8 + x^4 + x^3 + x^2 + 1 (0x11d)
const GF_EXP = new Uint8Array(512);
const GF_LOG = new Uint8Array(256);
(() => {
  let x = 1;
  for (let i = 0; i < 255; i++) {
    GF_EXP[i] = x;
    GF_LOG[x] = i;
    x <<= 1;
    if (x & 0x100) x ^= 0x11d;
  }
  for (let i = 255; i < 512; i++) GF_EXP[i] = GF_EXP[i - 255];
})();

function gfMul(a, b) {
  if (a === 0 || b === 0) return 0;
  return GF_EXP[GF_LOG[a] + GF_LOG[b]];
}

function rsGeneratorPoly(degree) {
  let poly = new Uint8Array([1]);
  for (let i = 0; i < degree; i++) {
    const next = new Uint8Array(poly.length + 1);
    const factor = GF_EXP[i];
    for (let j = 0; j < poly.length; j++) {
      next[j] ^= poly[j];
      next[j + 1] ^= gfMul(poly[j], factor);
    }
    poly = next;
  }
  return poly;
}

function rsComputeEC(data, ecLen) {
  const gen = rsGeneratorPoly(ecLen);
  const rem = new Uint8Array(ecLen);
  for (let i = 0; i < data.length; i++) {
    const factor = data[i] ^ rem[0];
    rem.copyWithin(0, 1);
    rem[ecLen - 1] = 0;
    if (factor !== 0) {
      for (let j = 0; j < ecLen; j++) {
        rem[j] ^= gfMul(gen[j + 1], factor);
      }
    }
  }
  return rem;
}

function selectVersion(byteLen) {
  for (let v = 1; v < VERSION_SPECS_M.length; v++) {
    const totalData = VERSION_SPECS_M[v][0];
    const countBits = v <= 9 ? 8 : 16;
    const overheadBits = 4 + countBits;
    const totalBits = totalData * 8;
    if (overheadBits + byteLen * 8 <= totalBits) return v;
  }
  throw new RangeError(`QR verisi çok uzun (${byteLen} bayt, en fazla 213 bayt)`);
}

function encodeDataCodewords(bytes, version) {
  const totalData = VERSION_SPECS_M[version][0];
  const bits = [];
  const pushBits = (val, len) => {
    for (let i = len - 1; i >= 0; i--) bits.push((val >>> i) & 1);
  };

  // Byte mode indicator (0100) + character count
  pushBits(0b0100, 4);
  pushBits(bytes.length, version <= 9 ? 8 : 16);
  for (let i = 0; i < bytes.length; i++) pushBits(bytes[i], 8);

  const maxBits = totalData * 8;
  // Terminator (up to 4 zero bits)
  const termLen = Math.min(4, maxBits - bits.length);
  for (let i = 0; i < termLen; i++) bits.push(0);

  // Align to byte boundary
  while (bits.length % 8 !== 0) bits.push(0);

  const codewords = new Uint8Array(totalData);
  const dataBytes = bits.length / 8;
  for (let i = 0; i < dataBytes; i++) {
    let b = 0;
    for (let j = 0; j < 8; j++) b = (b << 1) | bits[i * 8 + j];
    codewords[i] = b;
  }

  // Pad codewords alternating 0xEC, 0x11
  for (let i = dataBytes, p = 0; i < totalData; i++, p++) {
    codewords[i] = (p & 1) === 0 ? 0xec : 0x11;
  }
  return codewords;
}

function buildFinalCodewords(dataCodewords, version) {
  const [, ecPerBlock, g1Blocks, g1Data, g2Blocks, g2Data] = VERSION_SPECS_M[version];
  const dataBlocks = [];
  const ecBlocks = [];
  let offset = 0;

  for (let i = 0; i < g1Blocks; i++) {
    const blk = dataCodewords.subarray(offset, offset + g1Data);
    offset += g1Data;
    dataBlocks.push(blk);
    ecBlocks.push(rsComputeEC(blk, ecPerBlock));
  }
  for (let i = 0; i < g2Blocks; i++) {
    const blk = dataCodewords.subarray(offset, offset + g2Data);
    offset += g2Data;
    dataBlocks.push(blk);
    ecBlocks.push(rsComputeEC(blk, ecPerBlock));
  }

  const maxDataLen = Math.max(g1Data, g2Data);
  const out = [];
  for (let i = 0; i < maxDataLen; i++) {
    for (const blk of dataBlocks) {
      if (i < blk.length) out.push(blk[i]);
    }
  }
  for (let i = 0; i < ecPerBlock; i++) {
    for (const ec of ecBlocks) {
      out.push(ec[i]);
    }
  }
  return new Uint8Array(out);
}

function computeFormatBits(mask) {
  const data = (EC_LEVEL_M_BITS << 3) | (mask & 7);
  let rem = data << 10;
  for (let i = 14; i >= 10; i--) {
    if (rem & (1 << i)) rem ^= FORMAT_GEN << (i - 10);
  }
  return ((data << 10) | rem) ^ FORMAT_MASK;
}

function computeVersionBits(version) {
  let rem = version << 12;
  for (let i = 17; i >= 12; i--) {
    if (rem & (1 << i)) rem ^= VERSION_GEN << (i - 12);
  }
  return (version << 12) | rem;
}

function createBaseMatrix(version) {
  const size = 17 + 4 * version;
  const grid = Array.from({ length: size }, () => new Uint8Array(size));
  const reserved = Array.from({ length: size }, () => new Uint8Array(size));

  const setFixed = (r, c, dark) => {
    if (r < 0 || c < 0 || r >= size || c >= size) return;
    grid[r][c] = dark ? 1 : 0;
    reserved[r][c] = 1;
  };

  // Finder patterns + 1-module white separator
  const placeFinder = (top, left) => {
    for (let dr = -1; dr <= 7; dr++) {
      for (let dc = -1; dc <= 7; dc++) {
        const r = top + dr;
        const c = left + dc;
        if (r < 0 || c < 0 || r >= size || c >= size) continue;
        const inOuter = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6;
        let dark = false;
        if (inOuter) {
          dark = dr === 0 || dr === 6 || dc === 0 || dc === 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4);
        }
        setFixed(r, c, dark);
      }
    }
  };
  placeFinder(0, 0);
  placeFinder(0, size - 7);
  placeFinder(size - 7, 0);

  // Timing patterns
  for (let i = 8; i < size - 8; i++) {
    const dark = (i & 1) === 0;
    setFixed(6, i, dark);
    setFixed(i, 6, dark);
  }

  // Alignment patterns (skip only the three corners overlapping finder patterns)
  const centers = ALIGN_CENTERS[version];
  for (const cr of centers) {
    for (const cc of centers) {
      if ((cr <= 8 && cc <= 8) || (cr <= 8 && cc >= size - 9) || (cr >= size - 9 && cc <= 8)) continue;
      for (let dr = -2; dr <= 2; dr++) {
        for (let dc = -2; dc <= 2; dc++) {
          const dark = Math.max(Math.abs(dr), Math.abs(dc)) !== 1;
          setFixed(cr + dr, cc + dc, dark);
        }
      }
    }
  }

  // Reserve format info areas around finders
  for (let i = 0; i <= 8; i++) {
    if (i !== 6) {
      reserved[8][i] = 1;
      reserved[i][8] = 1;
    }
  }
  for (let i = 0; i < 8; i++) {
    reserved[8][size - 1 - i] = 1;
    reserved[size - 1 - i][8] = 1;
  }

  // Always-dark module
  setFixed(4 * version + 9, 8, true);

  // Reserve & write version info for V7+
  if (version >= 7) {
    const vbits = computeVersionBits(version);
    for (let k = 0; k < 18; k++) {
      const dark = ((vbits >>> k) & 1) === 1;
      const a = size - 11 + (k % 3);
      const b = Math.floor(k / 3);
      setFixed(a, b, dark); // bottom-left
      setFixed(b, a, dark); // top-right
    }
  }

  return { size, grid, reserved };
}

function writeFormatInfo(grid, size, mask) {
  const fmt = computeFormatBits(mask);
  const bit = (i) => (fmt >>> i) & 1;

  // Copy 1 (top-left finder)
  const coords1 = [
    [8, 0], [8, 1], [8, 2], [8, 3], [8, 4], [8, 5],
    [8, 7], [8, 8], [7, 8],
    [5, 8], [4, 8], [3, 8], [2, 8], [1, 8], [0, 8],
  ];
  for (let idx = 0; idx < 15; idx++) {
    const [r, c] = coords1[idx];
    grid[r][c] = bit(14 - idx);
  }

  // Copy 2 (bottom-left vertical + top-right horizontal)
  for (let i = 0; i < 7; i++) {
    grid[size - 1 - i][8] = bit(14 - i);
  }
  for (let i = 0; i < 8; i++) {
    grid[8][size - 8 + i] = bit(7 - i);
  }
}

function placeDataBits(grid, reserved, size, codewords) {
  let bitIdx = 0;
  const totalBits = codewords.length * 8;
  let goingUp = true;

  for (let col = size - 1; col >= 1; col -= 2) {
    if (col === 6) col = 5; // skip vertical timing pattern column
    for (let step = 0; step < size; step++) {
      const r = goingUp ? size - 1 - step : step;
      for (let dc = 0; dc < 2; dc++) {
        const c = col - dc;
        if (reserved[r][c]) continue;
        let dark = 0;
        if (bitIdx < totalBits) {
          dark = (codewords[bitIdx >>> 3] >>> (7 - (bitIdx & 7))) & 1;
          bitIdx++;
        }
        grid[r][c] = dark;
      }
    }
    goingUp = !goingUp;
  }
}

function maskCondition(mask, r, c) {
  switch (mask) {
    case 0: return ((r + c) & 1) === 0;
    case 1: return (r & 1) === 0;
    case 2: return c % 3 === 0;
    case 3: return (r + c) % 3 === 0;
    case 4: return ((Math.floor(r / 2) + Math.floor(c / 3)) & 1) === 0;
    case 5: return ((r * c) % 2) + ((r * c) % 3) === 0;
    case 6: return (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
    case 7: return (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
    default: return false;
  }
}

function applyMask(baseGrid, reserved, size, mask) {
  const out = baseGrid.map((row) => row.slice());
  for (let r = 0; r < size; r++) {
    for (let c = 0; c < size; c++) {
      if (!reserved[r][c] && maskCondition(mask, r, c)) {
        out[r][c] ^= 1;
      }
    }
  }
  writeFormatInfo(out, size, mask);
  return out;
}

function penaltyScore(grid, size) {
  let score = 0;

  // Rule 1: runs of 5+ same-color modules in rows and columns
  const checkLine = (get) => {
    let runColor = get(0);
    let runLen = 1;
    for (let i = 1; i < size; i++) {
      const v = get(i);
      if (v === runColor) {
        runLen++;
      } else {
        if (runLen >= 5) score += 3 + (runLen - 5);
        runColor = v;
        runLen = 1;
      }
    }
    if (runLen >= 5) score += 3 + (runLen - 5);
  };
  for (let r = 0; r < size; r++) checkLine((c) => grid[r][c]);
  for (let c = 0; c < size; c++) checkLine((r) => grid[r][c]);

  // Rule 2: 2x2 blocks of same color
  for (let r = 0; r < size - 1; r++) {
    for (let c = 0; c < size - 1; c++) {
      const v = grid[r][c];
      if (v === grid[r][c + 1] && v === grid[r + 1][c] && v === grid[r + 1][c + 1]) {
        score += 3;
      }
    }
  }

  // Rule 3: finder-like patterns 10111010000 or 00001011101
  const matchFinder = (get) => {
    for (let i = 0; i <= size - 11; i++) {
      const p1 =
        get(i) === 1 && get(i + 1) === 0 && get(i + 2) === 1 && get(i + 3) === 1 &&
        get(i + 4) === 1 && get(i + 5) === 0 && get(i + 6) === 1 &&
        get(i + 7) === 0 && get(i + 8) === 0 && get(i + 9) === 0 && get(i + 10) === 0;
      const p2 =
        get(i) === 0 && get(i + 1) === 0 && get(i + 2) === 0 && get(i + 3) === 0 &&
        get(i + 4) === 1 && get(i + 5) === 0 && get(i + 6) === 1 && get(i + 7) === 1 &&
        get(i + 8) === 1 && get(i + 9) === 0 && get(i + 10) === 1;
      if (p1 || p2) score += 40;
    }
  };
  for (let r = 0; r < size; r++) matchFinder((c) => grid[r][c]);
  for (let c = 0; c < size; c++) matchFinder((r) => grid[r][c]);

  // Rule 4: balance of dark vs light modules
  let dark = 0;
  for (let r = 0; r < size; r++) {
    for (let c = 0; c < size; c++) dark += grid[r][c];
  }
  const pct = (dark * 100) / (size * size);
  const k = Math.min(Math.abs(Math.floor(pct / 5) * 5 - 50), Math.abs(Math.ceil(pct / 5) * 5 - 50));
  score += Math.floor(k / 5) * 10;

  return score;
}

export function encodeQRMatrix(text) {
  const bytes = new TextEncoder().encode(String(text ?? ''));
  const version = selectVersion(bytes.length);
  const dataCW = encodeDataCodewords(bytes, version);
  const finalCW = buildFinalCodewords(dataCW, version);

  const { size, grid, reserved } = createBaseMatrix(version);
  placeDataBits(grid, reserved, size, finalCW);

  let bestGrid = null;
  let bestMask = 0;
  let bestScore = Infinity;
  for (let mask = 0; mask < 8; mask++) {
    const candidate = applyMask(grid, reserved, size, mask);
    const sc = penaltyScore(candidate, size);
    if (sc < bestScore) {
      bestScore = sc;
      bestMask = mask;
      bestGrid = candidate;
    }
  }
  return { version, size, mask: bestMask, grid: bestGrid };
}

export function qrSVG(text, size = 168) {
  const { size: dim, grid } = encodeQRMatrix(text);
  const total = dim + QUIET_ZONE * 2;
  const px = Math.max(64, Number(size) || 168);

  const parts = [];
  for (let r = 0; r < dim; r++) {
    let c = 0;
    while (c < dim) {
      if (!grid[r][c]) {
        c++;
        continue;
      }
      const start = c;
      while (c < dim && grid[r][c]) c++;
      const run = c - start;
      parts.push(`M${start + QUIET_ZONE} ${r + QUIET_ZONE}h${run}v1h-${run}z`);
    }
  }

  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${total} ${total}" width="${px}" height="${px}" role="img" aria-label="QR Kod" shape-rendering="crispEdges"><rect width="${total}" height="${total}" fill="#ffffff"/><path d="${parts.join('')}" fill="#0f172a"/></svg>`;
}

// Export internal helpers for unit verification (no effect on bundle size)
export const _qrInternals = {
  VERSION_SPECS_M,
  ALIGN_CENTERS,
  computeFormatBits,
  computeVersionBits,
  createBaseMatrix,
  encodeDataCodewords,
  buildFinalCodewords,
  rsComputeEC,
  gfMul,
  GF_EXP,
  GF_LOG,
};
