#!/usr/bin/env node
// 令牌覆盖门禁：确保所有颜色都来自 :root 里的令牌，而不是散落的字面量。
//
// 理由：Figma 侧只能同步令牌。如果 App 里有一处颜色写死了字面量，
// 那一处在 Figma 上就不存在，两边会悄悄分叉——这正是「设计稿与代码不一致」最常见的成因。
// 所以这里要求：:root 之外不得出现任何颜色字面量；组件里也不得写死颜色。
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { parseTokens, readCss, TokenError } from './lib/design-tokens.mjs';

// 颜色字面量：hex、rgb()/rgba()/hsl()/hsla()。不含 transparent/currentColor 等关键字，
// 它们是"没有颜色"，语义上等于 var(--transparent)，不构成漂移源。
const COLOR_LITERAL = /#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(/;

const REPO = new URL('..', import.meta.url).pathname.replace(/\/$/, '');

function stripComments(css) {
  return css.replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, ' '));
}

// 找出 :root 与平台覆盖块之外的部分（这些部分的颜色必须走令牌）。
// 找出令牌块（:root 与平台覆盖块）之外、含有颜色字面量的行。
// 用整块正则提取而不是逐字符跟踪花括号：单行与多行写法都要一致地算作"块内"，
// 否则同一份内容换个写法就会被误报。
function outsideTokenBlocks(css) {
  const stripped = stripComments(css);
  const lines = stripped.split('\n');
  // 令牌块的选择器：:root 与 html[data-platform="xxx"]。
  const TOKEN_BLOCK = /(:root|html\[data-platform="[a-z]+"\])\s*\{/g;
  const ranges = [];
  let m;
  while ((m = TOKEN_BLOCK.exec(stripped))) {
    const start = m.index;
    const open = stripped.indexOf('{', start);
    // 花括号配对：找到与之匹配的 '}'
    let depth = 0;
    let end = stripped.length;
    for (let i = open; i < stripped.length; i++) {
      if (stripped[i] === '{') depth++;
      else if (stripped[i] === '}') {
        depth--;
        if (depth === 0) {
          end = i + 1;
          break;
        }
      }
    }
    ranges.push([start, end]);
  }
  // 行首偏移，用来判断某行是否落在令牌块内。
  const lineStart = [];
  let acc = 0;
  for (const line of lines) {
    lineStart.push(acc);
    acc += line.length + 1;
  }
  const out = [];
  lines.forEach((line, i) => {
    if (!COLOR_LITERAL.test(line)) return;
    const start = lineStart[i];
    const end = start + line.length;
    const insideTokenBlock = ranges.some(([s, e]) => start >= s && end <= e);
    if (!insideTokenBlock) out.push({ line: i + 1, text: line.trim() });
  });
  return out;
}

function walk(dir, ext, acc = []) {
  let entries;
  try {
    entries = readdirSync(dir);
  } catch {
    return acc;
  }
  for (const name of entries) {
    if (name === 'node_modules' || name.startsWith('.')) continue;
    const full = join(dir, name);
    const st = statSync(full);
    if (st.isDirectory()) walk(full, ext, acc);
    else if (name.endsWith(ext)) acc.push(full);
  }
  return acc;
}

const problems = [];
const notes = [];

// 1) style.css：令牌块之外不得有颜色字面量
let css = '';
try {
  css = readCss();
} catch (e) {
  console.error('style-lint: 读取 style.css 失败：' + e.message);
  process.exit(1);
}
for (const hit of outsideTokenBlocks(css)) {
  problems.push(`style.css:${hit.line} 令牌块之外出现颜色字面量 → ${hit.text}`);
}

// 2) 组件文件：<style> 块与 style 属性里不得写死颜色
const svelteDir = join(REPO, 'desktop/frontend/src');
for (const file of walk(svelteDir, '.svelte')) {
  const rel = relative(REPO, file);
  const src = readFileSync(file, 'utf8');
  // 整块取出 <style>…</style>：逐行判断"这行是不是样式行"会漏掉
  // 多行块里的规则（.foo { color: #f00 } 与 <style> 不在同一行）。
  const styleBlocks = [...src.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)];
  const styleRanges = styleBlocks.map((m) => [m.index, m.index + m[0].length]);
  const lines = src.split('\n');
  // 每行起始偏移，用来判断某行落在哪个 style 块里。
  const lineStart = [];
  let acc = 0;
  for (const line of lines) {
    lineStart.push(acc);
    acc += line.length + 1;
  }
  lines.forEach((line, i) => {
    if (!COLOR_LITERAL.test(line)) return;
    const start = lineStart[i];
    const end = start + line.length;
    // 落在某个 <style> 块内 → 组件样式里写死了颜色。
    const inStyleBlock = styleRanges.some(([s, e]) => start >= s && end <= e);
    // style="…" / style={…} 属性也要查。
    const inStyleAttr = /\bstyle\s*=/.test(line);
    if (inStyleBlock || inStyleAttr) {
      problems.push(`${rel}:${i + 1} 组件内写死颜色 → ${line.trim().slice(0, 120)}`);
    }
  });
}

// 3) 所有 var(--x) 引用都必须有定义（拼错的令牌在 CSS 里会静默失效）
let tokens;
try {
  tokens = parseTokens(css);
} catch (e) {
  if (e instanceof TokenError) {
    console.error('style-lint: style.css 解析失败：' + e.message);
    process.exit(1);
  }
  throw e;
}
const defined = new Set(tokens.variables.map((v) => v.token));
// 阴影令牌归入 repoOnly（Figma 变量装不下 effect style），但它们同样是合法令牌。
for (const item of tokens.repoOnly) defined.add(item.token);
defined.add('transparent');
defined.add('currentColor');
const used = new Set();
for (const m of css.matchAll(/var\(\s*--([a-zA-Z0-9-]+)/g)) used.add(m[1]);
for (const u of used) {
  if (!defined.has(u)) problems.push(`style.css 引用了未定义的令牌 --${u}`);
}
for (const file of walk(svelteDir, '.svelte')) {
  const rel = relative(REPO, file);
  const src = readFileSync(file, 'utf8');
  for (const m of src.matchAll(/var\(\s*--([a-zA-Z0-9-]+)/g)) {
    if (!defined.has(m[1])) problems.push(`${rel} 引用了未定义的令牌 --${m[1]}`);
  }
}

// 4) 报告：定义了但没被任何地方使用的令牌（多半是改完 CSS 留下的孤儿）
const allUsed = new Set(used);
for (const file of walk(svelteDir, '.svelte')) {
  for (const m of readFileSync(file, 'utf8').matchAll(/var\(\s*--([a-zA-Z0-9-]+)/g)) allUsed.add(m[1]);
}
for (const v of tokens.variables) {
  if (!allUsed.has(v.token)) notes.push(`未使用的令牌 --${v.token}（${v.source}）`);
}

if (problems.length) {
  console.error('style-lint: 发现 ' + problems.length + ' 处问题：');
  for (const p of problems) console.error('  - ' + p);
  console.error('  修复：颜色请先加进 style.css 的 :root 令牌区，再引用 var(--token)。');
  process.exit(1);
}

console.log(`style-lint: 通过（${tokens.variables.length} 个令牌，颜色全部走令牌，无未定义引用）`);
if (notes.length) {
  console.log('  提示：' + notes.length + ' 个令牌未被引用：');
  for (const n of notes) console.log('    - ' + n);
}
