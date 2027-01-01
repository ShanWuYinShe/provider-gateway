// 极简 PNG 解码与像素对比（只用 Node 内置 zlib，不引第三方依赖）。
// Chrome 无头输出的是 8bit、非隔行的 RGB/RGBA，够用。
import { inflateSync, deflateSync } from 'node:zlib';

function paeth(a, b, c) {
  const p = a + b - c;
  const pa = Math.abs(p - a);
  const pb = Math.abs(p - b);
  const pc = Math.abs(p - c);
  if (pa <= pb && pa <= pc) return a;
  if (pb <= pc) return b;
  return c;
}

export function decodePNG(buf) {
  if (buf.readUInt32BE(0) !== 0x89504e47) throw new Error('不是 PNG 文件');
  let pos = 8;
  let width = 0;
  let height = 0;
  let bitDepth = 0;
  let colorType = 0;
  let interlace = 0;
  const idat = [];
  while (pos < buf.length) {
    const len = buf.readUInt32BE(pos);
    const type = buf.toString('ascii', pos + 4, pos + 8);
    const data = buf.subarray(pos + 8, pos + 8 + len);
    if (type === 'IHDR') {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      bitDepth = data[8];
      colorType = data[9];
      interlace = data[12];
    } else if (type === 'IDAT') {
      idat.push(data);
    } else if (type === 'IEND') {
      break;
    }
    pos += 12 + len;
  }
  if (bitDepth !== 8) throw new Error('暂只支持 8bit PNG，实际 ' + bitDepth);
  if (interlace !== 0) throw new Error('暂不支持隔行 PNG');
  const channels = colorType === 6 ? 4 : colorType === 2 ? 3 : colorType === 0 ? 1 : colorType === 4 ? 2 : 0;
  if (!channels) throw new Error('暂不支持的 PNG 颜色类型 ' + colorType);
  const raw = inflateSync(Buffer.concat(idat));
  const stride = width * channels;
  const out = Buffer.alloc(height * stride);
  let prev = Buffer.alloc(stride);
  let rp = 0;
  for (let y = 0; y < height; y++) {
    const filter = raw[rp++];
    const line = raw.subarray(rp, rp + stride);
    rp += stride;
    const cur = Buffer.alloc(stride);
    for (let x = 0; x < stride; x++) {
      const a = x >= channels ? cur[x - channels] : 0;
      const b = prev[x];
      const c = x >= channels ? prev[x - channels] : 0;
      const v = line[x];
      switch (filter) {
        case 0: cur[x] = v; break;
        case 1: cur[x] = (v + a) & 255; break;
        case 2: cur[x] = (v + b) & 255; break;
        case 3: cur[x] = (v + ((a + b) >> 1)) & 255; break;
        case 4: cur[x] = (v + paeth(a, b, c)) & 255; break;
        default: throw new Error('未知的 PNG 行滤波类型 ' + filter);
      }
    }
    cur.copy(out, y * stride);
    prev = cur;
  }
  return { width, height, channels, data: out };
}

// PNG 编码：把 RGBA 像素写成 PNG 文件，用于输出差异图。
// 只支持 8bit 非隔行 RGBA（颜色类型 6），够用来存 diff 图。
function crc32(buf) {
  let c;
  const table = crc32.table || (crc32.table = (() => {
    const t = new Int32Array(256);
    for (let n = 0; n < 256; n++) {
      c = n;
      for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
      t[n] = c;
    }
    return t;
  })());
  let crc = -1;
  for (let i = 0; i < buf.length; i++) crc = table[(crc ^ buf[i]) & 0xff] ^ (crc >>> 8);
  return (crc ^ -1) >>> 0;
}

function chunk(type, data) {
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length, 0);
  const body = Buffer.concat([Buffer.from(type, 'ascii'), data]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(body), 0);
  return Buffer.concat([len, body, crc]);
}

export function encodePNG({ width, height, channels = 4, data }) {
  if (channels !== 4) throw new Error('encodePNG 只支持 RGBA（channels=4）');
  const raw = Buffer.alloc(height * (1 + width * 4));
  for (let y = 0; y < height; y++) {
    const o = y * (1 + width * 4);
    raw[o] = 0; // filter: None
    data.copy(raw, o + 1, y * width * 4, (y + 1) * width * 4);
  }
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8;   // bit depth
  ihdr[9] = 6;   // color type: RGBA
  ihdr[10] = 0;  // compression
  ihdr[11] = 0;  // filter
  ihdr[12] = 0;  // interlace
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', ihdr),
    chunk('IDAT', deflateSync(raw, { level: 9 })),
    chunk('IEND', Buffer.alloc(0))
  ]);
}

// 逐像素对比，返回差异统计；阈值按单通道最大差容忍。
export function diffPNG(a, b, tolerance = 8) {
  if (a.width !== b.width || a.height !== b.height) {
    return { sizeMismatch: true, a: { width: a.width, height: a.height }, b: { width: b.width, height: b.height } };
  }
  const channels = Math.min(a.channels, b.channels);
  const total = a.width * a.height;
  let changed = 0;
  let maxDelta = 0;
  let minX = a.width;
  let minY = a.height;
  let maxX = -1;
  let maxY = -1;
  const mask = Buffer.alloc(total * 4);
  for (let i = 0; i < total; i++) {
    const ai = i * a.channels;
    const bi = i * b.channels;
    let delta = 0;
    for (let c = 0; c < 3; c++) {
      const d = Math.abs(a.data[ai + c] - b.data[bi + c]);
      if (d > delta) delta = d;
    }
    if (delta > maxDelta) maxDelta = delta;
    const o = i * 4;
    if (delta > tolerance) {
      changed++;
      const x = i % a.width;
      const y = Math.floor(i / a.width);
      if (x < minX) minX = x;
      if (y < minY) minY = y;
      if (x > maxX) maxX = x;
      if (y > maxY) maxY = y;
      mask[o] = 255; mask[o + 1] = 0; mask[o + 2] = 0; mask[o + 3] = 255;
    } else {
      const g = (a.data[ai] * 0.299 + a.data[ai + 1] * 0.587 + a.data[ai + 2] * 0.114) * 0.25 + 190;
      mask[o] = g; mask[o + 1] = g; mask[o + 2] = g; mask[o + 3] = 255;
    }
  }
  return {
    sizeMismatch: false,
    width: a.width,
    height: a.height,
    total,
    changed,
    ratio: changed / total,
    maxDelta,
    box: maxX < 0 ? null : { x: minX, y: minY, w: maxX - minX + 1, h: maxY - minY + 1 },
    mask
  };
}
