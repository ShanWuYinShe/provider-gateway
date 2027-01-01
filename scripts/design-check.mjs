#!/usr/bin/env node
// 防漂移检查：style.css 解析结果 vs 上次从 Figma 读回的记录。
// 比对基准是 design/figma-state.json——正常流程只有 figma-verify 真读回 Figma 才会写它。
// 它是提交进仓库的普通 JSON，技术上可以手工改；真正的防线是这种改动会出现在 PR diff 里，靠评审发现。
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { parseTokens, readCss, canonicalState, hashState, valuesEqual, STATE_PATH, CONFIG_PATH, DESIGN_DIR, TokenError } from './lib/design-tokens.mjs';

const readJson = (path) => {
  try {
    return JSON.parse(readFileSync(path, 'utf8'));
  } catch (e) {
    console.error(`design-check: 无法读取 ${path}：${e.message}`);
    process.exit(1);
  }
};

const keyOfVar = (v) => v.name;
const keyOfOverride = (o) => `${o.selector}|${o.token}`;

function diffList(cur, rec, label, keyFn) {
  const diffs = [];
  const ci = new Map(cur.map((i) => [keyFn(i), i]));
  const ri = new Map(rec.map((i) => [keyFn(i), i]));
  for (const [k, c] of ci) {
    const r = ri.get(k);
    if (!r) {
      diffs.push({ kind: 'added', label, name: c.name || c.token, from: undefined, to: c.value });
    } else if (JSON.stringify(c.value) !== JSON.stringify(r.value)) {
      diffs.push({ kind: 'changed', label, name: c.name || c.token, from: r.value, to: c.value });
    }
  }
  for (const [k, r] of ri) {
    if (!ci.has(k)) diffs.push({ kind: 'removed', label, name: r.name || r.token, from: r.value, to: undefined });
  }
  return diffs;
}

let current;
try {
  current = canonicalState(parseTokens(readCss()));
} catch (e) {
  if (e instanceof TokenError) {
    console.error(`design-check: style.css 解析失败：${e.message}`);
    process.exit(1);
  }
  throw e;
}

const config = existsSync(CONFIG_PATH) ? readJson(CONFIG_PATH) : { fileKey: '' };
const fileKey = (config.fileKey || '').trim();

if (!existsSync(STATE_PATH)) {
  if (!fileKey) {
    console.warn('design-check: 尚未配置 Figma 文件（design/figma.json 的 fileKey 为空），本次未做 Figma 侧校验。');
    console.warn('            配置后请跑 make figma-verify（正常流程只有读回 Figma 才会写入 figma-state.json）。');
    process.exit(0);
  }
  console.error('design-check: Figma 侧尚未读回验证过——design/figma-state.json 不存在。');
  console.error('            CSS 与 Figma 是否一致目前无从判断，请跑：make figma-verify');
  process.exit(1);
}

const state = readJson(STATE_PATH);
// 记录里的 fileKey 与当前配置不一致 = 读回的是另一个 Figma 文件，记录不可信。
// 只有两边都填了才比较（环境变量 FIGMA_FILE_KEY 可以覆盖配置里的值）。
if (fileKey && (state.fileKey || '') !== fileKey) {
  console.error(`design-check: 读回记录指向的文件与当前配置不一致（${state.fileKey} vs ${fileKey}），请重新跑 make figma-verify`);
  process.exit(1);
}

// 比对 Figma 上记录的真实值 ↔ 当前 style.css 的值。
// 之前这里比的是"CSS 派生哈希 ↔ CSS 派生哈希"，必然一致，查不出任何东西。
const currentHash = hashState(current);
const recorded = state.figmaValues || {};
if (!Object.keys(recorded).length) {
  console.error('design-check: design/figma-state.json 里没有 Figma 的真实值记录，请重新跑 make figma-verify。');
  process.exit(1);
}
const cssByName = new Map(current.variables.map((v) => [v.name, v]));
const diffs = [];
for (const [name, rec] of Object.entries(recorded)) {
  const css = cssByName.get(name);
  if (!css) {
    diffs.push({ kind: 'figma-only', name, figma: rec.value });
    continue;
  }
  if (!valuesEqual(rec.value, css.source, css.type)) {
    diffs.push({ kind: 'changed', name, figma: rec.value, css: css.source });
  }
}
for (const [name] of cssByName) {
  if (!recorded[name]) diffs.push({ kind: 'css-only', name, css: cssByName.get(name).source });
}

if (diffs.length) {
  console.error(`design-check: style.css 与 Figma 设计稿有 ${diffs.length} 处令牌不一致（设计稿没同步到代码）：`);
  for (const d of diffs) {
    if (d.kind === 'changed') console.error(`  [${d.name}] Figma=${d.figma}  CSS=${d.css}`);
    else if (d.kind === 'figma-only') console.error(`  [${d.name}] Figma 有、CSS 没有 → 值 ${d.figma}`);
    else console.error(`  [${d.name}] CSS 有、Figma 没有 → 值 ${d.css}`);
  }
  console.error('  修复：make figma-sync（把 Figma 的值同步进 style.css）→ make design-tokens → make ui-check');
  console.error('        若设计稿本身还没更新，先在 Figma 里跑一次插件。');
  process.exit(1);
}

console.log(`design-check: style.css 与 Figma 设计稿一致（${Object.keys(recorded).length} 个令牌，读回于 ${state.verifiedAt}）。`);

// design/tokens.json 是解析产物：与 CSS 不一致说明改完 CSS 忘了重新生成。
// 放在 Figma 比对之后："设计稿和代码对不上"才是本次检查的重点，
// tokens.json 过期只是收尾的流程提示。
const TOKENS_JSON = join(DESIGN_DIR, 'tokens.json');
if (!existsSync(TOKENS_JSON)) {
  console.error('design-check: 缺少 design/tokens.json，请跑：make design-tokens');
  process.exit(1);
}
const tokensJson = readJson(TOKENS_JSON);
if (tokensJson.hash !== hashState(current)) {
  console.error('design-check: design/tokens.json 已过期（style.css 改过），请跑：make design-tokens');
  process.exit(1);
}
