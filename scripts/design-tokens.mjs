#!/usr/bin/env node
// 解析 style.css 的 :root → design/tokens.json（单向，CSS 仍是唯一手改事实源）。
import { writeFileSync, mkdirSync } from 'node:fs';
import { dirname } from 'node:path';
import { parseTokens, readCss, canonicalState, hashState, TOKENS_PATH, DESIGN_DIR, TokenError } from './lib/design-tokens.mjs';

try {
  const tokens = parseTokens(readCss());
  const state = canonicalState(tokens);
  const payload = {
    source: 'desktop/frontend/src/style.css',
    hash: hashState(state),
    variables: tokens.variables,
    repoOnly: tokens.repoOnly,
    overrides: tokens.overrides
  };
  mkdirSync(DESIGN_DIR, { recursive: true });
  writeFileSync(TOKENS_PATH, JSON.stringify(payload, null, 2) + '\n');
  const counts = tokens.variables.reduce((acc, v) => {
    acc[v.type] = (acc[v.type] || 0) + 1;
    return acc;
  }, {});
  console.log(`design-tokens: 写入 ${TOKENS_PATH}`);
  console.log(`  变量 ${tokens.variables.length} 个（${Object.entries(counts).map(([k, v]) => k + ' ' + v).join(' / ')}）`);
  console.log(`  仓库内记录 ${tokens.repoOnly.length} 项，平台覆盖 ${tokens.overrides.length} 项`);
  console.log(`  状态哈希 ${payload.hash.slice(0, 16)}`);
} catch (e) {
  if (e instanceof TokenError) {
    console.error(`design-tokens: 解析失败：${e.message}`);
    process.exit(1);
  }
  throw e;
}
