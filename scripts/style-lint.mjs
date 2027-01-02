#!/usr/bin/env node
// 令牌覆盖门禁：确保所有颜色都来自 :root 里的令牌，而不是散落的字面量。
//
// 理由：:root 是设计令牌唯一的事实源，界面只允许通过 var(--token) 引用它。
// 如果有一处颜色写死了字面量，之后换主题时它不会跟着变，界面会悄悄走样。
// 所以这里要求：:root 之外不得出现任何颜色字面量；组件里也不得写死颜色。
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
// 仓库根目录统一从 lib 里取：它用 fileURLToPath 换算过，Windows 上也拿得到。
// 这里原先用 URL 的 pathname，在 Windows 上拼出来的路径不存在，
// 组件扫描会扫不到任何文件，门禁变成只会检查 style.css 的假通过。
import { parseTokens, readCss, TokenError, REPO } from './lib/design-tokens.mjs';

// 颜色字面量：hex、rgb()/rgba()/hsl()/hsla()。不含 transparent/currentColor 等关键字，
// 它们是"没有颜色"，语义上等于 var(--transparent)，不构成漂移源。
const COLOR_LITERAL = /#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(/;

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
  // 令牌块的选择器：:root、平台覆盖块 html[data-platform="xxx"]、
  // 主题覆盖块 html[data-theme="xxx"]。三者内部允许出现颜色字面量。
  const TOKEN_BLOCK = /(:root|html\[data-platform="[a-z]+"\]|html\[data-theme="[a-z]+"\])\s*\{/g;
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
// 阴影令牌归入 cssOnly（整段值，不拆成单一数值），但它们同样是合法令牌。
for (const item of tokens.cssOnly) defined.add(item.token);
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

// 4) 暗色主题块必须存在，且必须覆盖全部颜色令牌
//
// 理由：主题块整个删掉时，令牌表里只剩浅色一套，界面会静默退回浅色而没有任何
// 门禁报错；某个颜色漏写时，它会沿用浅色取值，在深色底上对比度往往不达标，
// 但只有正好撞上被检查的那几组才会被发现。
// 少数颜色两套主题本来就该相同（macOS 固定的三色交通灯），列在 SAME_ACROSS_THEMES 里。
const SAME_ACROSS_THEMES = new Set(['win-btn-close', 'win-btn-min', 'win-btn-zoom']);
const DARK_SELECTOR = 'html[data-theme="dark"]';
const darkOverrides = new Set(
  tokens.overrides.filter((o) => o.kind === 'theme' && o.selector === DARK_SELECTOR).map((o) => o.token)
);
if (darkOverrides.size === 0) {
  problems.push(`style.css 缺少 ${DARK_SELECTOR} 主题块：暗色模式会静默失效，界面退回浅色`);
}
for (const v of tokens.variables) {
  if (v.type !== 'COLOR') continue;
  if (SAME_ACROSS_THEMES.has(v.token)) continue;
  if (!darkOverrides.has(v.token)) {
    problems.push(`暗色主题没有覆盖颜色令牌 --${v.token}：会沿用浅色取值`);
  }
}

// 5) 报告：定义了但没被任何地方使用的令牌（多半是改完 CSS 留下的孤儿）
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
  console.error('  修复：颜色请先加进 style.css 的 :root 令牌区（主题差异写进 html[data-theme="..."] 块），再引用 var(--token)。');
  process.exit(1);
}

console.log(`style-lint: 通过（${tokens.variables.length} 个令牌，颜色全部走令牌，无未定义引用）`);
if (notes.length) {
  console.log('  提示：' + notes.length + ' 个令牌未被引用：');
  for (const n of notes) console.log('    - ' + n);
}
