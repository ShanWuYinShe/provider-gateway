#!/usr/bin/env node
// 从 Figma 读回 Sync Manifest（插件写入的清单），与本地 style.css 解析结果比对。
// 只有真正读回成功才会写 design/figma-state.json —— 这个文件是 design-check 的唯一比对基准，
// 因此不能由本地生成冒充。
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { parseTokens, readCss, canonicalState, hashState, valuesEqual, STATE_PATH, CONFIG_PATH, DESIGN_DIR, TokenError } from './lib/design-tokens.mjs';

const readJson = (path) => JSON.parse(readFileSync(path, 'utf8'));

const config = existsSync(CONFIG_PATH) ? readJson(CONFIG_PATH) : {};
const fileKey = (process.env.FIGMA_FILE_KEY || config.fileKey || '').trim();
if (!fileKey) {
  console.error('figma-verify: 没有 Figma 文件 key。请在 design/figma.json 里填 fileKey，或设置环境变量 FIGMA_FILE_KEY。');
  process.exit(1);
}
const manifestName = config.manifestNodeName || 'Sync Manifest';

function callFigma(args) {
  try {
    const out = execFileSync('mcode-tools', ['connector', 'call', 'connector__figma__get_figma_data', '--args', JSON.stringify(args)], {
      encoding: 'utf8',
      maxBuffer: 64 * 1024 * 1024
    });
    return out;
  } catch (e) {
    const raw = ((e.stderr || '') + '\n' + (e.message || '')).toString();
    // 去掉 node/undici 的实验性告警，只留真正的失败原因。
    const lines = raw.split('\n').filter((l) => l.trim() && !/UNDICI-EHPA|trace-warnings/.test(l));
    console.error('figma-verify: 调用 Figma 读取失败：' + (lines.join(' ') || '未知错误').slice(0, 400));
    console.error('            请确认 design/figma.json 的 fileKey 正确，且该文件对当前 Figma 账号可见。');
    process.exit(1);
  }
}

// 在返回的 JSON 里递归找名为 Sync Manifest 的文本节点。
function findManifest(node, manifestName) {
  if (!node || typeof node !== 'object') return null;
  if (Array.isArray(node)) {
    for (const item of node) {
      const hit = findManifest(item, manifestName);
      if (hit) return hit;
    }
    return null;
  }
  if (node.name === manifestName) {
    const text = node.characters ?? node.text ?? node.content ?? node.value;
    if (typeof text === 'string' && text.includes('pg-design-manifest:')) return text;
  }
  for (const value of Object.values(node)) {
    const hit = findManifest(value, manifestName);
    if (hit) return hit;
  }
  return null;
}

const raw = callFigma({ fileKey });
let parsed;
try {
  parsed = JSON.parse(raw);
} catch {
  parsed = raw; // 有些返回是带前缀的文本，退化成整段扫描
}
const manifestText = findManifest(parsed, manifestName);
if (!manifestText) {
  console.error(`figma-verify: 在 Figma 文件 ${fileKey} 里没找到 "${manifestName}" 文本节点。请先在 Figma 里运行 design/figma-plugin 插件。`);
  process.exit(1);
}
const payloadText = manifestText.slice(manifestText.indexOf('pg-design-manifest:') + 'pg-design-manifest:'.length);
let manifest;
try {
  manifest = JSON.parse(payloadText.trim());
} catch (e) {
  console.error('figma-verify: Sync Manifest 内容不是合法 JSON（可能被截断）：' + e.message);
  process.exit(1);
}

let current;
try {
  current = canonicalState(parseTokens(readCss()));
} catch (e) {
  if (e instanceof TokenError) {
    console.error('figma-verify: style.css 解析失败：' + e.message);
    process.exit(1);
  }
  throw e;
}
const currentHash = hashState(current);

// 清单里的变量：导出模式是 Figma 上的真实值（设计师改过的），应用模式是 CSS 派生值。
// 逐项比对真实值与 CSS——只比哈希的话，插件写进去什么就读到什么，永远一致，查不出问题。
const manifestVars = new Map();
for (const row of manifest.vars || []) {
  manifestVars.set(row[0], { type: row[1], value: row[2], missing: Boolean(row[3]) });
}
const cssByName = new Map();
for (const v of current.variables) cssByName.set(v.name, v);

const diffs = [];
if (manifest.mode === 'export' || !manifest.mode) {
  for (const [name, rec] of manifestVars) {
    const css = cssByName.get(name);
    if (!css) {
      diffs.push({ kind: 'figma-only', name, figma: rec.value });
      continue;
    }
    if (rec.missing) {
      diffs.push({ kind: 'missing', name, figma: null });
      continue;
    }
    const cssSource = css.source || '';
    if (!valuesEqual(rec.value, cssSource, css.type)) {
      diffs.push({ kind: 'changed', name, figma: rec.value, css: cssSource });
    }
  }
  for (const [name] of cssByName) {
    if (!manifestVars.has(name)) diffs.push({ kind: 'css-only', name, css: cssByName.get(name).source });
  }
} else if (manifest.hash !== currentHash) {
  console.error(`figma-verify: Figma 上的设计与当前 style.css 不一致（Figma ${String(manifest.hash).slice(0, 16)} vs CSS ${currentHash.slice(0, 16)}）。`);
  console.error('            先跑 make design-tokens && make figma-plugin，再在 Figma 里重跑插件，然后重新校验。');
  process.exit(1);
}

if (diffs.length) {
  console.error(`figma-verify: Figma 与 style.css 有 ${diffs.length} 处令牌不一致（设计稿没有同步到代码）：`);
  for (const d of diffs) {
    if (d.kind === 'changed') console.error(`  [${d.name}] Figma=${d.figma}  CSS=${d.css}`);
    else if (d.kind === 'missing') console.error(`  [${d.name}] Figma 上找不到这个变量`);
    else if (d.kind === 'figma-only') console.error(`  [${d.name}] Figma 有、CSS 没有 → 值 ${d.figma}`);
    else console.error(`  [${d.name}] CSS 有、Figma 没有 → 值 ${d.css}`);
  }
  console.error('  按"先改设计稿、再改 UI"的流程：跑 make figma-sync 把 Figma 的值同步进 style.css');
  console.error('  → make design-tokens → make ui-check 确认渲染没跑偏。');
  process.exit(1);
}

mkdirSync(DESIGN_DIR, { recursive: true });
// 记的是 Figma 上的【真实值】，不是 CSS 派生值——
// 否则 design-check 拿 CSS 和 CSS 比，设计师改了设计稿它照样绿。
const figmaValues = {};
for (const [name, rec] of manifestVars) {
  if (rec.missing || rec.value === null || rec.value === undefined) continue;
  figmaValues[name] = { type: rec.type, value: rec.value };
}
const state = {
  source: 'figma-readback',
  fileKey,
  verifiedAt: new Date().toISOString(),
  manifestGeneratedAt: manifest.generatedAt || '',
  // 哈希只用于"这份记录对应哪次同步"，一致性判断靠下面的 figmaValues。
  hash: manifest.hash,
  figmaValues
};
writeFileSync(STATE_PATH, JSON.stringify(state, null, 2) + '\n');
console.log(`figma-verify: 已读回 Figma 文件 ${fileKey}，${Object.keys(figmaValues).length} 个变量与 style.css 一致。`);
console.log(`  写入 ${STATE_PATH}`);
