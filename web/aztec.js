// Encoder of Aztec codes (ISO/IEC 24778). The way of building the symbol follows the encoder of
// ZXing (Apache-2.0). Text is stored as bytes, which is not the shortest form, but addresses on
// labels fit to the same size anyway.

// The error correction has about as many bits as the data, so a quarter of the code can be damaged.
const FIELDS = { 4: 0x13, 6: 0x43, 8: 0x12d, 10: 0x409, 12: 0x1069 }; // word size -> polynomial
const MAX_LAYERS = 32;

const wordSize = (layers) => (layers <= 2 ? 6 : layers <= 8 ? 8 : layers <= 22 ? 10 : 12);

// number returns the value as a list of bits.
const number = (value, length) => Array.from({ length }, (_, i) => (value >> (length - 1 - i)) & 1);

function dataBits(text) {
  const bytes = new TextEncoder().encode(text);
  if (bytes.length > 2078) throw new Error("Text se do Aztec kódu nevejde.");
  const length = bytes.length < 32 ? number(bytes.length, 5) : [...number(0, 5), ...number(bytes.length - 31, 11)];
  return [...number(31, 5), ...length, ...[...bytes].flatMap((b) => number(b, 8))]; // 31 starts bytes
}

// words splits bits to words. None may be all zeros or all ones, so a bit is put into those.
function words(bits, size) {
  const out = [];
  const almostAll = (1 << size) - 2;
  for (let i = 0; i < bits.length; i += size) {
    let word = 0;
    for (let j = 0; j < size; j++) word = (word << 1) | (bits[i + j] ?? 1);
    if ((word & almostAll) === almostAll) {
      word &= almostAll;
      i--;
    } else if ((word & almostAll) === 0) {
      word |= 1;
      i--;
    }
    out.push(word);
  }
  return out;
}

// withCheck adds Reed-Solomon check words up to the total number.
function withCheck(data, total, size) {
  const order = 1 << size;
  const exp = [1];
  for (let i = 1; i < order; i++) exp.push((exp[i - 1] << 1) ^ (exp[i - 1] >= order / 2 ? FIELDS[size] : 0));
  const log = [];
  for (let i = 0; i < order - 1; i++) log[exp[i]] = i;
  const multiply = (a, b) => (a && b ? exp[(log[a] + log[b]) % (order - 1)] : 0);

  const count = total - data.length;
  let generator = [1];
  for (let i = 1; i <= count; i++) {
    const next = [...generator, 0];
    generator.forEach((g, j) => { next[j + 1] ^= multiply(g, exp[i]); });
    generator = next;
  }
  const rest = [...data, ...new Array(count).fill(0)];
  for (let i = 0; i < data.length; i++) {
    const factor = rest[i];
    generator.forEach((g, j) => { rest[i + j] ^= multiply(g, factor); });
  }
  return [...data, ...rest.slice(data.length)];
}

const toBits = (list, size) => list.flatMap((w) => number(w, size));

// aztec returns rows of the code, where true is black.
export function aztec(text) {
  const bits = dataBits(text);
  const check = bits.length + 11;

  // The smallest symbol: up to 4 layers there is a compact form without the reference grid.
  let compact;
  let layers;
  let total;
  let data;
  for (let i = 0; ; i++) {
    if (i > MAX_LAYERS) throw new Error("Text se do Aztec kódu nevejde.");
    compact = i <= 3;
    layers = compact ? i + 1 : i;
    total = ((compact ? 88 : 112) + 16 * layers) * layers;
    data = words(bits, wordSize(layers));
    if (compact && data.length > 64) continue;
    if (data.length * wordSize(layers) + check <= total - (total % wordSize(layers))) break;
  }
  const size = wordSize(layers);
  const message = [...new Array(total % size).fill(0), ...toBits(withCheck(data, Math.floor(total / size), size), size)];
  const mode = compact
    ? toBits(withCheck(split([...number(layers - 1, 2), ...number(data.length - 1, 6)]), 7, 4), 4)
    : toBits(withCheck(split([...number(layers - 1, 5), ...number(data.length - 1, 11)]), 10, 4), 4);

  // Large symbols have a reference grid at every 16th line, which the data skip.
  const inner = (compact ? 11 : 14) + layers * 4;
  const width = compact ? inner : inner + 1 + 2 * Math.floor((inner / 2 - 1) / 15);
  const center = width >> 1;
  const position = Array.from({ length: inner }, (_, i) => i);
  if (!compact) {
    for (let i = 0; i < inner / 2; i++) {
      const offset = i + Math.floor(i / 15) + 1;
      position[inner / 2 - i - 1] = center - offset;
      position[inner / 2 + i] = center + offset;
    }
  }
  const rows = Array.from({ length: width }, () => new Array(width).fill(false));
  const black = (x, y) => { rows[y][x] = true; };

  // Data go around in layers two squares wide, from the outside.
  let start = 0;
  for (let i = 0; i < layers; i++) {
    const side = (layers - i) * 4 + (compact ? 9 : 12);
    const near = 2 * i;
    const far = inner - 1 - 2 * i;
    for (let j = 0; j < side; j++) {
      for (let k = 0; k < 2; k++) {
        const bit = start + 2 * j + k;
        if (message[bit]) black(position[near + k], position[near + j]);
        if (message[bit + 2 * side]) black(position[near + j], position[far - k]);
        if (message[bit + 4 * side]) black(position[far - k], position[far - j]);
        if (message[bit + 6 * side]) black(position[far - j], position[near + k]);
      }
    }
    start += side * 8;
  }

  // The mode message around the center says how many layers and words there are.
  const reach = compact ? 5 : 7;
  const length = mode.length / 4;
  for (let i = 0; i < length; i++) {
    const at = compact ? center - 3 + i : center - 5 + i + Math.floor(i / 5);
    if (mode[i]) black(at, center - reach);
    if (mode[i + length]) black(center + reach, at);
    if (mode[3 * length - 1 - i]) black(at, center + reach);
    if (mode[4 * length - 1 - i]) black(center - reach, at);
  }

  if (!compact) {
    for (let line = 0; line <= center; line += 16) {
      for (let k = center % 2; k < width; k += 2) {
        for (const at of [center - line, center + line]) {
          black(at, k);
          black(k, at);
        }
      }
    }
  }

  // Squares in the center, and marks of the orientation in three corners.
  for (let i = 0; i < reach; i += 2) {
    for (let j = center - i; j <= center + i; j++) {
      black(j, center - i);
      black(j, center + i);
      black(center - i, j);
      black(center + i, j);
    }
  }
  for (const [x, y] of [[-reach, -reach], [1 - reach, -reach], [-reach, 1 - reach], [reach, -reach], [reach, 1 - reach], [reach, reach - 1]]) {
    black(center + x, center + y);
  }
  return rows;
}

// split makes words of 4 bits for the mode message, where nothing is put between them.
function split(bits) {
  const out = [];
  for (let i = 0; i < bits.length; i += 4) out.push(parseInt(bits.slice(i, i + 4).join(""), 2));
  return out;
}
