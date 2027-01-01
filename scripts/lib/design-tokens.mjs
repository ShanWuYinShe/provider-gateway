// 设计令牌解析与规范化（style.css → Figma 变量模型）。
// 事实源始终是 style.css 手改的 :root，本模块只做单向解析，不回写 CSS。
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { join, resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

export const REPO = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');
export const CSS_PATH = join(REPO, 'desktop/frontend/src/style.css');
export const DESIGN_DIR = join(REPO, 'design');
export const TOKENS_PATH = join(DESIGN_DIR, 'tokens.json');
export const STATE_PATH = join(DESIGN_DIR, 'figma-state.json');
export const CONFIG_PATH = join(DESIGN_DIR, 'figma.json');
export const PLUGIN_DIR = join(DESIGN_DIR, 'figma-plugin');

export class TokenError extends Error {
  constructor(message, line) {
    super(line ? `${message} (style.css:${line})` : message);
    this.line = line || 0;
  }
}

// 去注释后按最外层花括号切块；:root 与平台覆盖块内部都没有嵌套花括号。
function splitBlocks(css) {
  const stripped = css.replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, ' '));
  const blocks = [];
  const re = /([^{}]+)\{([^{}]*)\}/g;
  let m;
  while ((m = re.exec(stripped))) {
    const selector = m[1].trim().split('\n').pop().trim();
    const line = stripped.slice(0, m.index).split('\n').length;
    blocks.push({ selector, body: m[2], line });
  }
  return blocks;
}

function hexToRgba(hex) {
  let h = hex.slice(1);
  if (h.length === 3 || h.length === 4) h = h.split('').map((c) => c + c).join('');
  if (h.length !== 6 && h.length !== 8) return null;
  const n = parseInt(h.slice(0, 6), 16);
  const a = h.length === 8 ? parseInt(h.slice(6, 8), 16) / 255 : 1;
  return { r: ((n >> 16) & 255) / 255, g: ((n >> 8) & 255) / 255, b: (n & 255) / 255, a };
}

function functionalToRgba(value) {
  const m = value.match(/^rgba?\(([^)]+)\)$/i);
  if (!m) return null;
  const parts = m[1].split(/[,\s/]+/).filter(Boolean).map(Number);
  if (parts.length < 3 || parts.some((n) => Number.isNaN(n))) return null;
  const [r, g, b, a = 1] = parts;
  return { r: r / 255, g: g / 255, b: b / 255, a: Math.min(Math.max(a, 0), 1) };
}

// 令牌名 → Figma 变量分组。分组名同时是 Figma 变量集合的语义分组。
// 颜色按值类型归类（kind === 'color'），不靠名字前缀猜：
// 否则新加的 --switch-track / --backdrop 这类名字会被塞进 FLOAT 的度量集合。
export function groupOf(name, kind) {
  if (kind === 'color') return 'color';
  if (/^(bg|line|ink|brand|success|warn|danger|info)(-|$)/.test(name)) return 'color';
  if (/^fs-/.test(name)) return 'font-size';
  if (/^sp-/.test(name)) return 'space';
  if (/^r-/.test(name)) return 'radius';
  if (name === 'sans' || name === 'mono') return 'font-family';
  if (/^shadow-/.test(name)) return 'shadow';
  return 'metric';
}

// 值形状 → 令牌类别。无法判定就报错，不静默跳过。
export function classify(value) {
  const v = value.trim();
  if (/^#[0-9a-fA-F]{3,8}$/.test(v)) return 'color';
  if (/^rgba?\(/i.test(v)) return 'color';
  if (/^-?\d+(\.\d+)?px$/.test(v)) return 'length';
  if (/^-?\d+(\.\d+)?$/.test(v)) return 'number';
  // 多段阴影：含空格且混有 px 与 rgba。
  if (/\s/.test(v) && /px/.test(v) && /rgba?\(/i.test(v)) return 'shadow';
  if (/\s/.test(v) && /px/.test(v)) return 'shadow';
  return 'string';
}

export function toFigmaColor(value) {
  const rgba = hexToRgba(value.trim()) || functionalToRgba(value.trim());
  if (!rgba) return null;
  return {
    r: Number(rgba.r.toFixed(6)),
    g: Number(rgba.g.toFixed(6)),
    b: Number(rgba.b.toFixed(6)),
    a: Number(rgba.a.toFixed(6))
  };
}

// 解析 style.css，产出可写入 Figma 的变量表 + 仓库内记录项。
export function parseTokens(cssText) {
  const blocks = splitBlocks(cssText);
  // 只关心声明了 CSS 变量的块；普通样式规则（* { box-sizing } 之类）与令牌无关。
  const varBlocks = blocks.filter((b) => /--[a-zA-Z0-9-]+\s*:/.test(b.body));
  const root = varBlocks.find((b) => b.selector === ':root');
  if (!root) throw new TokenError('style.css 里找不到 :root 块');
  const variables = [];
  const repoOnly = [];
  const seen = new Map();

  const declRe = /--([a-zA-Z0-9-]+)\s*:\s*([^;]+);/g;
  let m;
  while ((m = declRe.exec(root.body))) {
    const name = m[1];
    const raw = m[2].trim();
    const line = root.line + root.body.slice(0, m.index).split('\n').length;
    // --wails-* 是 Wails 运行时属性（拖拽区等），不是设计令牌。
    if (name.startsWith('wails-')) continue;
    if (seen.has(name)) throw new TokenError(`令牌 --${name} 重复定义`, line);
    seen.set(name, true);
    const kind = classify(raw);
    const group = groupOf(name, kind);
    if (kind === 'color') {
      const color = toFigmaColor(raw);
      if (!color) throw new TokenError(`无法解析颜色：${raw}`, line);
      variables.push({ name: `${group}/${name}`, token: name, group, type: 'COLOR', value: color, source: raw });
    } else if (kind === 'length' || kind === 'number') {
      const num = Number(raw.replace('px', '').trim());
      if (!Number.isFinite(num)) throw new TokenError(`无法解析数值：${raw}`, line);
      variables.push({ name: `${group}/${name}`, token: name, group, type: 'FLOAT', value: num, source: raw });
    } else if (kind === 'shadow') {
      // Figma 变量装不下 effect style：只作为仓库内记录项进清单。
      repoOnly.push({ name: `${group}/${name}`, token: name, reason: 'effect-style', value: raw });
    } else {
      variables.push({ name: `${group}/${name}`, token: name, group, type: 'STRING', value: raw, source: raw });
    }
  }

  // 平台覆盖块（如 html[data-platform="other"]）单独建模，不并进主变量表。
  const overrides = [];
  for (const block of varBlocks) {
    if (block.selector === ':root') continue;
    const re = /--([a-zA-Z0-9-]+)\s*:\s*([^;]+);/g;
    const decls = [];
    let om;
    while ((om = re.exec(block.body))) {
      if (om[1].startsWith('wails-')) continue;
      decls.push({ name: om[1], raw: om[2].trim(), offset: om.index });
    }
    if (!decls.length) continue; // 只声明了 Wails 运行时属性的块与令牌无关
    if (!/^html\[data-platform="[a-z]+"\]$/.test(block.selector)) {
      throw new TokenError(`发现未知的 CSS 块 ${block.selector}，请在解析器里显式处理`, block.line);
    }
    for (const decl of decls) {
      const name = decl.name;
      const raw = decl.raw;
      const line = block.line + block.body.slice(0, decl.offset).split('\n').length;
      const kind = classify(raw);
      if (kind !== 'length' && kind !== 'number' && kind !== 'color') {
        throw new TokenError(`平台覆盖值无法解析：${raw}`, line);
      }
      overrides.push({
        selector: block.selector,
        token: name,
        value: kind === 'color' ? toFigmaColor(raw) : Number(raw.replace('px', '').trim()),
        source: raw
      });
    }
  }

  variables.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  repoOnly.sort((a, b) => (a.name < b.name ? -1 : 1));
  overrides.sort((a, b) => ((a.token + a.selector) < (b.token + b.selector) ? -1 : 1));
  return { variables, repoOnly, overrides };
}

export function readCss() {
  return readFileSync(CSS_PATH, 'utf8');
}

// 规范化状态：变量 + 仓库内记录项 + 平台覆盖，用于哈希与逐项比对。
export function canonicalState(tokens) {
  return {
    // source 是 CSS 里的原始字面量（如 "#f6f5f1"、"8px"）：
    // 与 Figma 上的值做比对时需要它（要按通道比颜色，而不是比解析后的浮点）。
    // 它不参与哈希计算，哈希只看 name/type/value。
    variables: tokens.variables.map((v) => ({ name: v.name, type: v.type, value: v.value, source: v.source })),
    repoOnly: tokens.repoOnly.map((v) => ({ name: v.name, value: v.value, source: v.value })),
    overrides: tokens.overrides.map((o) => ({ selector: o.selector, token: o.token, value: o.value, source: o.source }))
  };
}

export function hashState(state) {
  // 只取参与一致性判断的字段参与哈希：source 是给人看的字面量，
  // 不该因为它变化就认为"设计变了"。
  const canonical = {
    variables: state.variables.map((v) => ({ name: v.name, type: v.type, value: v.value })),
    repoOnly: state.repoOnly.map((v) => ({ name: v.name, value: v.value })),
    overrides: state.overrides.map((o) => ({ selector: o.selector, token: o.token, value: o.value }))
  };
  return createHash('sha256').update(JSON.stringify(canonical)).digest('hex');
}

// ---- Figma 值 ↔ CSS 字面量的比较与转换 ----
// figma-sync（写回 CSS）、figma-verify / design-check（比对）共用同一套口径，
// 否则两个脚本各判各的，会互相打架。

export function parseCssColor(value) {
  if (typeof value !== 'string') return null;
  const v = value.trim();
  let m = v.match(/^rgba?\(([^)]+)\)$/i);
  if (m) {
    const p = m[1].split(/[,/\s]+/).filter(Boolean).map(Number);
    return { r: p[0], g: p[1], b: p[2], a: p[3] === undefined ? 1 : p[3] };
  }
  m = v.match(/^#([0-9a-f]{3,8})$/i);
  if (m) {
    let h = m[1];
    if (h.length === 3 || h.length === 4) h = h.split('').map((c) => c + c).join('');
    const n = parseInt(h.slice(0, 6), 16);
    return {
      r: (n >> 16) & 255,
      g: (n >> 8) & 255,
      b: n & 255,
      a: h.length === 8 ? parseInt(h.slice(6, 8), 16) / 255 : 1
    };
  }
  return null;
}

// 判断 Figma 上的值与 CSS 字面量是否等价。
// 颜色按通道数值比（Figma 存 0~1 浮点，往返会有 1/255 误差）；数值按 px 比；字符串直接比。
export function valuesEqual(figmaValue, cssSource, type) {
  if (figmaValue === null || figmaValue === undefined) return false;
  if (type === 'COLOR') {
    const a = parseCssColor(figmaValue);
    const b = parseCssColor(cssSource);
    if (!a || !b) return String(figmaValue) === String(cssSource);
    const close = (x, y) => Math.abs(x - y) <= 1;
    return close(a.r, b.r) && close(a.g, b.g) && close(a.b, b.b) && Math.abs(a.a - b.a) <= 0.005;
  }
  if (type === 'FLOAT') {
    const n = parseFloat(String(figmaValue));
    const m = parseFloat(String(cssSource));
    if (Number.isNaN(n) || Number.isNaN(m)) return String(figmaValue) === String(cssSource);
    return Math.abs(n - m) < 0.001;
  }
  return String(figmaValue).trim() === String(cssSource).trim();
}
