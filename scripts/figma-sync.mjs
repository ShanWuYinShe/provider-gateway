#!/usr/bin/env node
// 把 Figma 设计稿上的令牌值同步回 style.css 的 :root。
//
// 流程（Figma 是上游）：
//   1. 在 Figma 里改设计稿
//   2. 跑一次插件 → 插件把 Figma 上的真实值导出到 Sync Manifest
//   3. 跑本脚本 → 把 Figma 的值写进 style.css
//   4. 跑 make ui-check → 确认 App 渲染与基线一致
//
// 不写任何 Figma 侧的东西：设计稿的归设计稿管，本脚本只改代码。
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { parseTokens, readCss, canonicalState, hashState, valuesEqual, CONFIG_PATH, DESIGN_DIR, TokenError } from './lib/design-tokens.mjs';
import { resolveFileKey, readManifest, manifestVars } from './lib/figma-manifest.mjs';

const fileKey = resolveFileKey();
if (!fileKey) {
  console.error('figma-sync: 没有 Figma 文件 key。请在 design/figma.json 里填 fileKey，或设置环境变量 FIGMA_FILE_KEY。');
  process.exit(1);
}
const manifest = readManifest({ fileKey });

// --- 读出当前 CSS 的令牌 ---
let css;
let tokens;
try {
  css = readCss();
  tokens = parseTokens(css);
} catch (e) {
  if (e instanceof TokenError) {
    console.error('figma-sync: style.css 解析失败：' + e.message);
    process.exit(1);
  }
  throw e;
}

// --- Figma 的值 → 令牌名 → 新 CSS 值 ---
const cssByName = new Map(tokens.variables.map((v) => [v.name, v]));
const changes = [];
for (const [name, rec] of manifestVars(manifest)) {
  const { type, value, missing } = rec;
  if (missing) {
    console.error(`figma-sync: Figma 上找不到变量 ${name}，请在 Figma 里运行一次插件补齐。`);
    process.exit(1);
  }
  if (value === null || value === undefined) continue;
  const token = cssByName.get(name);
  if (!token) {
    console.error(`figma-sync: style.css 里没有令牌 ${name}，无法同步。请先在 style.css 的 :root 里补上。`);
    process.exit(1);
  }
  // 用与 design-check 相同的判等口径：颜色按数值比，避免 Figma 往返一次
  // 就把 #f6f5f1 改写成 rgba(246, 245, 241) 这种无意义的格式变化。
  if (!valuesEqual(String(value), token.source, token.type)) {
    changes.push({ token: token.token, name, from: token.source, to: String(value) });
  }
}

// --- 写回 CSS：只替换 :root 里对应令牌的值 ---
if (!changes.length) {
  console.log(`figma-sync: Figma 与 style.css 已一致，无需修改（${tokens.variables.length} 个令牌）。`);
  process.exit(0);
}

if (process.argv.includes('--dry-run')) {
  console.log(`figma-sync: Figma 有 ${changes.length} 处与 style.css 不同（--dry-run，未写入）：`);
  for (const c of changes) console.log(`  --${c.token}: ${c.from} → ${c.to}`);
  process.exit(1);
}

let updated = css;
for (const c of changes) {
  const re = new RegExp('(--' + c.token.replace(/[.*+?^\${}()|[\]\\]/g, '\\$&') + '\\s*:\\s*)([^;]+);');
  if (!re.test(updated)) {
    console.error(`figma-sync: 在 style.css 里找不到令牌 --${c.token} 的声明，未修改。`);
    process.exit(1);
  }
  updated = updated.replace(re, (_, prefix) => prefix + c.to + ';');
}
writeFileSync(join(DESIGN_DIR, '..', 'desktop/frontend/src/style.css'), updated);
console.log(`figma-sync: 已把 Figma 的 ${changes.length} 处设计值同步进 style.css：`);
for (const c of changes) console.log(`  --${c.token}: ${c.from} → ${c.to}`);
console.log('  下一步：make design-tokens && make ui-check');
