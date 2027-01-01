#!/usr/bin/env node
// 生成 Figma 插件包：把 style.css 解析出的令牌注入插件源码 → design/figma-plugin/code.js。
import { readFileSync, writeFileSync, mkdirSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { parseTokens, readCss, canonicalState, hashState, DESIGN_DIR, PLUGIN_DIR, CONFIG_PATH, TokenError } from './lib/design-tokens.mjs';

const COLLECTIONS = [
  { key: 'color', name: '颜色', type: 'COLOR' },
  { key: 'font-size', name: '字号', type: 'FLOAT' },
  { key: 'space', name: '间距', type: 'FLOAT' },
  { key: 'radius', name: '圆角', type: 'FLOAT' },
  { key: 'font-family', name: '字体', type: 'STRING' },
  { key: 'metric', name: '度量', type: 'FLOAT' }
];

const config = existsSync(CONFIG_PATH) ? JSON.parse(readFileSync(CONFIG_PATH, 'utf8')) : {};
const pageNames = {
  design: config.designPage || 'Provider Gateway 设计系统',
  ui: config.uiPage || '界面',
  manifest: config.manifestPage || 'Provider Gateway 同步清单'
};

let tokens;
try {
  tokens = parseTokens(readCss());
} catch (e) {
  if (e instanceof TokenError) {
    console.error('figma-plugin-build: style.css 解析失败：' + e.message);
    process.exit(1);
  }
  throw e;
}

const state = canonicalState(tokens);
const groups = {};
for (const v of tokens.variables) {
  const g = groups[v.group] || (groups[v.group] = {});
  g[v.token] = v.type === 'COLOR'
    ? { source: v.source, rgba: v.value }
    : { source: v.source, value: v.value };
}

// 真实渲染图：注入插件，让 Figma 里的设计稿就是 App 的真实样子。
// 体积不大（三张 1120×780 PNG 约 390KB，base64 后约 520KB），构建时直接嵌入，
// 插件运行时不需要联网，也不用先起本地服务。
const SHOT_VIEWS = [
  { view: 'providers', label: '渠道页', note: '真实渲染 · 1120×780 · 与 App 窗口同尺寸' },
  { view: 'quotas', label: '额度总览', note: '真实渲染 · 1120×780 · 与 App 窗口同尺寸' },
  { view: 'settings', label: '设置', note: '真实渲染 · 1120×780 · 与 App 窗口同尺寸' }
];
const screenshots = [];
for (const item of SHOT_VIEWS) {
  const file = join(DESIGN_DIR, 'screenshots', item.view + '.png');
  if (!existsSync(file)) {
    console.warn('figma-plugin-build: 缺少渲染图 ' + file + '，该画板不会出现在设计稿里（先跑 make ui-baseline）。');
    continue;
  }
  const buf = readFileSync(file);
  screenshots.push({
    view: item.view,
    label: item.label,
    note: item.note,
    width: 1120,
    height: 780,
    data: buf.toString('base64')
  });
}
const design = {
  hash: hashState(state),
  generatedAt: new Date().toISOString(),
  pageNames,
  screenshots,
  collections: COLLECTIONS.filter((c) => (tokens.variables || []).some((v) => v.group === c.key)),
  vars: tokens.variables.map((v) => ({
    collection: v.group,
    name: v.name,
    type: v.type,
    value: v.value,
    source: v.source
  })),
  repoOnly: tokens.repoOnly.map((v) => ({ name: v.name, value: v.value })),
  overrides: tokens.overrides.map((o) => ({ selector: o.selector, token: o.token, source: o.source, value: o.value })),
  groups
};

const templatePath = join(PLUGIN_DIR, 'src', 'plugin.js');
const template = readFileSync(templatePath, 'utf8');
const marker = '/*__DESIGN_DATA__*/null';
if (!template.includes(marker)) {
  console.error('figma-plugin-build: 插件源码里找不到数据占位符 ' + marker);
  process.exit(1);
}
const code = template.replace(marker, JSON.stringify(design));
mkdirSync(PLUGIN_DIR, { recursive: true });
writeFileSync(join(PLUGIN_DIR, 'code.js'), code);
console.log('figma-plugin-build: 已生成 ' + join(PLUGIN_DIR, 'code.js'));
console.log('  变量 ' + design.vars.length + ' 个，集合 ' + design.collections.length + ' 个，仓库内记录 ' + design.repoOnly.length + ' 项');
console.log('  真实渲染图 ' + design.screenshots.length + ' 张 → 界面页');
console.log('  状态哈希 ' + design.hash.slice(0, 16) + '，生成于 ' + design.generatedAt);
console.log('  在 Figma Desktop 里：Plugins → Development → Import plugin from manifest… → 选 ' + join(PLUGIN_DIR, 'manifest.json'));
