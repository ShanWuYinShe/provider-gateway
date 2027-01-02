#!/usr/bin/env node
// 对比度检查：从 :root 令牌纯计算 WCAG 对比度，拦住在改动主题色时悄悄破坏可读性。
//
// 为什么需要：颜色改对了、组件也能跑，但文字和背景的对比度可能掉到 4.5:1 以下，
// 肉眼在设计稿上不一定看得出来，截图回归也未必覆盖到每一处配色组合。
// 这里把"哪些前景色会落在哪些背景色上"显式列出来，改色后立刻能算出来。
import { parseTokens, readCss, TokenError } from './lib/design-tokens.mjs';

// 前景色 → 可能落在哪些背景上（对应 CSS 里真实存在的组合）。
// large=true 表示大号文字（≥18.66px 粗体或 ≥24px），门槛按 3:1。
const PAIRS = [
  { fg: 'ink', bg: 'bg', note: '正文' },
  { fg: 'ink-2', bg: 'bg', note: '次级文字' },
  { fg: 'ink-3', bg: 'bg', note: '弱化文字' },
  { fg: 'ink', bg: 'bg-surface', note: '卡片正文' },
  { fg: 'ink-2', bg: 'bg-surface', note: '卡片次级文字' },
  { fg: 'ink-3', bg: 'bg-surface', note: '卡片弱化文字' },
  { fg: 'ink-2', bg: 'bg-subtle', note: '弱底色上的次级文字' },
  { fg: 'ink-3', bg: 'bg-sidebar', note: '侧栏弱化文字' },
  { fg: 'brand-text', bg: 'bg', note: '品牌文字' },
  { fg: 'brand-text', bg: 'bg-surface', note: '卡片里的品牌文字' },
  { fg: 'brand-ink', bg: 'brand-solid', note: '主按钮文字', large: true },
  { fg: 'brand-ink', bg: 'brand-solid-hover', note: '主按钮 hover 文字', large: true },
  { fg: 'danger-ink', bg: 'danger-solid', note: '危险按钮文字', large: true },
  { fg: 'danger-ink', bg: 'danger-solid-hover', note: '危险按钮 hover 文字', large: true },
  { fg: 'success', bg: 'bg', note: '成功状态文字' },
  { fg: 'success', bg: 'success-soft', note: '成功状态标签' },
  { fg: 'warn', bg: 'bg', note: '警告状态文字' },
  { fg: 'warn', bg: 'bg-subtle', note: '导出文件与当前设置不一致的提示文字' },
  { fg: 'warn', bg: 'warn-soft', note: '警告状态标签' },
  { fg: 'danger', bg: 'bg', note: '危险状态文字' },
  { fg: 'danger', bg: 'danger-soft', note: '危险状态标签' },
  { fg: 'info', bg: 'bg', note: '信息状态文字' },
  { fg: 'info', bg: 'info-soft', note: '信息状态标签' }
];

function parseColor(value) {
  const v = value.trim();
  let m = v.match(/^rgba?\(([^)]+)\)$/i);
  if (m) {
    const parts = m[1].split(/[,/\s]+/).filter(Boolean).map(Number);
    return { rgb: [parts[0], parts[1], parts[2]], a: parts[3] === undefined ? 1 : parts[3] };
  }
  m = v.match(/^#([0-9a-f]{3,8})$/i);
  if (m) {
    let h = m[1];
    if (h.length === 3 || h.length === 4) h = h.split('').map((c) => c + c).join('');
    const n = parseInt(h.slice(0, 6), 16);
    return {
      rgb: [(n >> 16) & 255, (n >> 8) & 255, n & 255],
      a: h.length === 8 ? parseInt(h.slice(6, 8), 16) / 255 : 1
    };
  }
  return null;
}

// 把半透明色叠在底色上，得到实际显示的颜色。
function composite(fg, bg) {
  return fg.rgb.map((c, i) => Math.round(c * fg.a + bg[i] * (1 - fg.a)));
}

function relativeLuminance([r, g, b]) {
  const f = (c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}

function contrastRatio(a, b) {
  const l1 = relativeLuminance(a);
  const l2 = relativeLuminance(b);
  const hi = Math.max(l1, l2);
  const lo = Math.min(l1, l2);
  return (hi + 0.05) / (lo + 0.05);
}

let tokens;
try {
  tokens = parseTokens(readCss());
} catch (e) {
  if (e instanceof TokenError) {
    console.error('contrast-check: style.css 解析失败：' + e.message);
    process.exit(1);
  }
  throw e;
}

// 每套主题一张令牌表：基础表 + 该主题的覆盖。
// 主题块（html[data-theme="dark"]）只覆盖部分令牌，其余沿用基础表 —— 与浏览器里的
// 级联行为一致，所以这里不能只取主题块，必须先铺基础表再盖覆盖。
const baseTokens = new Map();
for (const v of tokens.variables) baseTokens.set(v.token, v.source);
for (const item of tokens.cssOnly) baseTokens.set(item.token, item.value);

const themes = [{ name: '浅色', selector: null }];
const themeBlocks = new Map();
for (const ov of tokens.overrides) {
  if (ov.kind !== 'theme') continue;
  if (!themeBlocks.has(ov.selector)) themeBlocks.set(ov.selector, []);
  themeBlocks.get(ov.selector).push(ov);
}
for (const [selector, list] of themeBlocks) {
  const raw = selector.replace(/^html\[data-theme="([a-z]+)"\]$/, '$1');
  // 主题名用中文，报告里两套并排看得懂。
  const label = { dark: '暗色', light: '浅色' };
  const name = label[raw] || raw;
  themes.push({ name, selector, overrides: list });
}

const failures = [];
const themeSummaries = [];

for (const theme of themes) {
  const byToken = new Map(baseTokens);
  if (theme.overrides) {
    for (const ov of theme.overrides) byToken.set(ov.token, ov.source);
  }
  const page = parseColor(byToken.get('bg') || '#ffffff');
  const rows = [];

  for (const pair of PAIRS) {
    const fgRaw = byToken.get(pair.fg);
    const bgRaw = byToken.get(pair.bg);
    if (!fgRaw || !bgRaw) {
      failures.push(`[${theme.name}] 令牌缺失：--${!fgRaw ? pair.fg : pair.bg}（配对 ${pair.fg} on ${pair.bg}）`);
      continue;
    }
    const fg = parseColor(fgRaw);
    const bg = parseColor(bgRaw);
    if (!fg || !bg) {
      failures.push(`[${theme.name}] 无法解析颜色：--${pair.fg}=${fgRaw} / --${pair.bg}=${bgRaw}`);
      continue;
    }
    // 背景若带透明度，先叠到页面底色上，得到真实显示色。
    const effectiveBg = bg.a < 1 ? composite(bg, page.rgb) : bg.rgb;
    const effectiveFg = fg.a < 1 ? composite(fg, effectiveBg) : fg.rgb;
    const ratio = contrastRatio(effectiveFg, effectiveBg);
    const min = pair.large ? 3 : 4.5;
    const ok = ratio >= min;
    rows.push({ pair, ratio, min, ok });
    if (!ok) {
      failures.push(
        `[${theme.name}] --${pair.fg} on --${pair.bg}（${pair.note}）对比度 ${ratio.toFixed(2)}:1，低于 ${min}:1`
      );
    }
  }
  if (rows.length) {
    const worst = rows.reduce((m, r) => (r.ratio < m.ratio ? r : m), rows[0]);
    themeSummaries.push({ name: theme.name, count: rows.length, worst });
  }
}

if (failures.length) {
  console.error('contrast-check: ' + failures.length + ' 处对比度不达标：');
  for (const f of failures) console.error('  - ' + f);
  process.exit(1);
}

const summary = themeSummaries
  .map((t) => `${t.name} ${t.count} 组最低 ${t.worst.ratio.toFixed(2)}:1（--${t.worst.pair.fg} on --${t.worst.pair.bg}）`)
  .join('；');
console.log(
  `contrast-check: 通过（${themeSummaries.length} 套主题：${summary}）`
);
