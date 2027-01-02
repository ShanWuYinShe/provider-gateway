// 设计令牌解析（style.css 的 :root → 令牌表）。
// 事实源始终是 style.css 手改的 :root，本模块只做单向解析，不回写 CSS。
import { readFileSync } from 'node:fs';
import { join, resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

export const REPO = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');
export const CSS_PATH = join(REPO, 'desktop/frontend/src/style.css');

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

// 令牌名 → 语义分组（颜色 / 字号 / 间距 / 圆角 / 字体 / 度量）。
// 颜色按值类型归类（kind === 'color'），不靠名字前缀猜：
// 否则新加的 --switch-track / --backdrop 这类名字会被塞进度量组。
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

export function toColorValue(value) {
  const rgba = hexToRgba(value.trim()) || functionalToRgba(value.trim());
  if (!rgba) return null;
  return {
    r: Number(rgba.r.toFixed(6)),
    g: Number(rgba.g.toFixed(6)),
    b: Number(rgba.b.toFixed(6)),
    a: Number(rgba.a.toFixed(6))
  };
}

// 解析 style.css，产出令牌表 + 只存在于 CSS 的令牌（阴影这类放不进变量表的）。
export function parseTokens(cssText) {
  const blocks = splitBlocks(cssText);
  // 只关心声明了 CSS 变量的块；普通样式规则（* { box-sizing } 之类）与令牌无关。
  const varBlocks = blocks.filter((b) => /--[a-zA-Z0-9-]+\s*:/.test(b.body));
  const root = varBlocks.find((b) => b.selector === ':root');
  if (!root) throw new TokenError('style.css 里找不到 :root 块');
  const variables = [];
  const cssOnly = [];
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
      const color = toColorValue(raw);
      if (!color) throw new TokenError(`无法解析颜色：${raw}`, line);
      variables.push({ name: `${group}/${name}`, token: name, group, type: 'COLOR', value: color, source: raw });
    } else if (kind === 'length' || kind === 'number') {
      const num = Number(raw.replace('px', '').trim());
      if (!Number.isFinite(num)) throw new TokenError(`无法解析数值：${raw}`, line);
      variables.push({ name: `${group}/${name}`, token: name, group, type: 'FLOAT', value: num, source: raw });
    } else if (kind === 'shadow') {
      // 阴影是整段值，不拆成单一数值：只作为 CSS 侧的记录项。
      cssOnly.push({ name: `${group}/${name}`, token: name, reason: 'effect-style', value: raw });
    } else {
      variables.push({ name: `${group}/${name}`, token: name, group, type: 'STRING', value: raw, source: raw });
    }
  }

  // 覆盖块（平台差异 / 主题差异）单独建模，不并进主表。
  // 平台块：html[data-platform="xxx"]；主题块：html[data-theme="dark"]。
  // 两者形状一样，区别只在语义：平台块改的是度量，主题块改的是颜色。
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
    const isPlatform = /^html\[data-platform="[a-z]+"\]$/.test(block.selector);
    const isTheme = /^html\[data-theme="[a-z]+"\]$/.test(block.selector);
    if (!isPlatform && !isTheme) {
      throw new TokenError('发现未知的 CSS 块 ' + block.selector + '，请在解析器里显式处理', block.line);
    }
    for (const decl of decls) {
      const name = decl.name;
      const raw = decl.raw;
      const line = block.line + block.body.slice(0, decl.offset).split('\n').length;
      const kind = classify(raw);
      // 主题块里可以覆盖阴影令牌（多段值），它们是合法的整段值。
      if (kind !== 'length' && kind !== 'number' && kind !== 'color' && kind !== 'shadow') {
        throw new TokenError('覆盖值无法解析：' + raw, line);
      }
      overrides.push({
        selector: block.selector,
        kind: isTheme ? 'theme' : 'platform',
        token: name,
        value: kind === 'color' ? toColorValue(raw) : (kind === 'length' || kind === 'number') ? Number(raw.replace('px', '').trim()) : raw,
        source: raw
      });
    }
  }

  variables.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  cssOnly.sort((a, b) => (a.name < b.name ? -1 : 1));
  overrides.sort((a, b) => ((a.token + a.selector) < (b.token + b.selector) ? -1 : 1));
  return { variables, cssOnly, overrides };
}

export function readCss() {
  return readFileSync(CSS_PATH, 'utf8');
}
