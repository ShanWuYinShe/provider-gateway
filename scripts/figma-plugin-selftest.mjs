#!/usr/bin/env node
// 用桩 figma API 跑一遍插件构建逻辑，验证插件代码正确（不需要 Figma 账号）。
// 断言：变量/集合创建正确、同步清单哈希与本地一致、三个页面画板存在、重跑幂等、人工内容不会被删。
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { parseTokens, readCss, canonicalState, hashState, PLUGIN_DIR, TokenError } from './lib/design-tokens.mjs';

let failed = 0;
const ok = (cond, msg) => {
  if (cond) {
    console.log('  ✓ ' + msg);
  } else {
    failed++;
    console.error('  ✗ ' + msg);
  }
};

function makeNode(type) {
  const node = {
    type,
    name: '',
    children: [],
    parent: null,
    pluginData: {},
    appendChild(child) {
      if (child.parent) child.parent.children = child.parent.children.filter((c) => c !== child);
      child.parent = this;
      this.children.push(child);
      return child;
    },
    remove() {
      if (this.parent) this.parent.children = this.parent.children.filter((c) => c !== this);
    },
    setPluginData(key, value) {
      this.pluginData[key] = value;
    },
    getPluginData(key) {
      return Object.prototype.hasOwnProperty.call(this.pluginData, key) ? this.pluginData[key] : '';
    },
    resize(w, h) {
      this.width = w;
      this.height = h;
    }
  };
  return node;
}

function makeStub() {
  const root = makeNode('DOCUMENT');
  const collections = new Map();
  const variables = new Map();
  const notifications = [];
  let varSeq = 0;
  const stub = {
    root,
    currentPage: null,
    notifications,
    variables: {
      async getLocalVariableCollectionsAsync() {
        const out = {};
        for (const [id, col] of collections) out[id] = col;
        return out;
      },
      async createVariableCollectionAsync(name) {
        const id = 'col-' + (collections.size + 1);
        const col = { id, name, defaultModeId: id + ':mode', type: 'VARIABLE_COLLECTION' };
        collections.set(id, col);
        return col;
      },
      async getLocalVariablesAsync() {
        const out = {};
        for (const [id, v] of variables) out[id] = v;
        return out;
      },
      // 自测用：直接拿到变量表，模拟"设计师改了 Figma 上的值"
      __all: () => [...variables.values()],
      async createVariableAsync(name, collectionId, resolvedType) {
        const id = 'var-' + ++varSeq;
        // 真实 Figma API：Variable 上没有 defaultModeId（它在 VariableCollection 上），
        // 值放在 valuesByMode 里，按 modeId 索引。
        // 故意不给桩的变量加 defaultModeId——真实 API 也没有，
        // 这样插件若误用 variable.defaultModeId，自测会立刻变红。
        const v = {
          id,
          name,
          variableCollectionId: collectionId,
          resolvedType,
          valuesByMode: {}
        };
        variables.set(id, v);
        return v;
      },
      async getVariableCollectionByIdAsync(id) {
        return collections.get(id) || null;
      },
      async setVariableForMode(variableId, modeId, value) {
        const v = variables.get(variableId);
        if (!v) throw new Error('未知变量 ' + variableId);
        v.valuesByMode[modeId] = value;
      }
    },
    async loadFontAsync(font) {
      stub.loadedFonts = stub.loadedFonts || [];
      stub.loadedFonts.push(font);
      return font;
    },
    async loadAllPagesAsync() {
      stub.loadAllPagesCalled = true;
    },
    async createPageAsync(name) {
      const page = makeNode('PAGE');
      page.name = name;
      page.id = 'page-' + (root.children.length + 1);
      root.appendChild(page);
      stub.currentPage = page;
      return page;
    },
    createFrame() {
      return makeNode('FRAME');
    },
    createText() {
      return makeNode('TEXT');
    },
    createRectangle() {
      return makeNode('RECTANGLE');
    },
    // 图片：真实 API 是 figma.createImage(bytes) → { hash }
    createImage(bytes) {
      const hash = 'img-' + (bytes ? bytes.length : 0);
      stub.images = stub.images || [];
      stub.images.push({ hash, size: bytes ? bytes.length : 0 });
      return { hash };
    },
    notify(msg) {
      notifications.push(msg);
    }
  };
  return stub;
}

function loadPlugin(figma) {
  const src = readFileSync(join(PLUGIN_DIR, 'code.js'), 'utf8');
  const factory = new Function('figma', 'globalThis', src + '\n;return { main, DESIGN };');
  return factory(figma, globalThis);
}

const tokens = parseTokens(readCss());
const expectedHash = hashState(canonicalState(tokens));

const figma = makeStub();
globalThis.PG_NO_AUTORUN = true;
const plugin = loadPlugin(figma);

console.log('figma-plugin-selftest');
const first = await plugin.main();
ok(first.hash === expectedHash, '插件内置哈希与本地 style.css 解析一致');
ok(first.stats.created === tokens.variables.length, `变量全部新建（${first.stats.created}/${tokens.variables.length}）`);

const designPage = figma.root.children.find((p) => p.name === plugin.DESIGN.pageNames.design);
const uiPage = figma.root.children.find((p) => p.name === plugin.DESIGN.pageNames.ui);
ok(Boolean(designPage), '设计页已创建');
ok(Boolean(uiPage), '界面页已创建');

const manifestPage = figma.root.children.find((p) => p.name === plugin.DESIGN.pageNames.manifest);
ok(Boolean(manifestPage), '同步清单页已创建（独立于设计页，人工标注不会污染它）');
const manifestNode = manifestPage ? manifestPage.children.find((n) => n.name === 'Sync Manifest') : null;
ok(Boolean(manifestNode), '同步清单节点存在');
ok(Boolean(figma.loadAllPagesCalled), '已预加载全部页面（dynamic-page 需要）');
if (manifestNode) {
  const payload = manifestNode.characters.slice(manifestNode.characters.indexOf('pg-design-manifest:') + 'pg-design-manifest:'.length);
  const parsed = JSON.parse(payload);
  ok(parsed.hash === expectedHash, '同步清单里的哈希与本地一致');
  ok(parsed.vars.length === tokens.variables.length, '同步清单收录全部变量');
}

// 界面页 = 3 张真实渲染图（不再有手绘参考稿）
const uiFrames = uiPage.children.filter((n) => n.type === 'FRAME');
const shotFrames = uiFrames.filter((f) => f.name === '渠道页' || f.name === '额度总览' || f.name === '设置');
ok(shotFrames.length === 3, `界面页有三个真实渲染画板（${shotFrames.length}）`);
ok(uiFrames.length === 3, `界面页只有渲染图，没有多余画板（${uiFrames.length}）`);

// 渲染图确实是图片填充（不是空框）
const shotFrame = uiFrames.find((f) => f.name === '渠道页');
const shotRect = shotFrame && shotFrame.children.find((c) => c.type === 'RECTANGLE');
ok(Boolean(shotRect && shotRect.fills && shotRect.fills[0] && shotRect.fills[0].type === 'IMAGE'), '渲染图画板里是真实图片填充');

// 重跑幂等：不应产生重复画板。
const second = await plugin.main();
const uiFramesAfter = uiPage.children.filter((n) => n.type === 'FRAME');
ok(uiFramesAfter.length === uiFrames.length, `重跑后画板不重复（${uiFramesAfter.length}）`);
ok(second.stats.created === 0 && second.stats.kept === tokens.variables.length, '重跑时不重建变量');

// 核心保证：插件【不覆盖】已有变量的值。
// 模拟设计师改了 Figma 上的一个变量值，再跑插件——这个值必须原样保留。
const brandVar = figma.variables.__all().find((v) => v.name === 'color/brand');
const brandCol = await figma.variables.getVariableCollectionByIdAsync(brandVar.variableCollectionId);
const brandModeId = brandCol.defaultModeId;
brandVar.valuesByMode[brandModeId] = { r: 0.9, g: 0.1, b: 0.1, a: 1 };
const fourth = await plugin.main();
ok(
  brandVar.valuesByMode[brandModeId].r === 0.9,
  '重跑不覆盖设计师在 Figma 上改过的变量值（Figma 是上游）'
);
ok(fourth.stats.created === 0, '重跑不重建已有变量');
// 清单里导出的必须是这个被改过的真实值，而不是 CSS 里的原值。
const manifestPage2 = figma.root.children.find((p) => p.name === plugin.DESIGN.pageNames.manifest);
const manifestNode2 = manifestPage2.children.find((n) => n.name === 'Sync Manifest');
const parsed2 = JSON.parse(
  manifestNode2.characters.slice(manifestNode2.characters.indexOf('pg-design-manifest:') + 'pg-design-manifest:'.length)
);
const brandRow = parsed2.vars.find((v) => v[0] === 'color/brand');
// 0.9/0.1/0.1 → 229.5/25.5/25.5 → 取整 230/26/26 → #e61a1a
ok(Boolean(brandRow) && brandRow[2] === '#e61a1a', `清单导出的是 Figma 上的真实值（${brandRow && brandRow[2]}）`);

// 人工内容不能被删：页面里放一个未打标的节点，重跑应跳过该页并报告。
const manual = makeNode('FRAME');
manual.name = '设计师手改的画板';
uiPage.appendChild(manual);
const third = await plugin.main();
ok(uiPage.children.includes(manual), '人工内容没有被删除');
ok(third.report.some((r) => r.includes('界面页')), '跳过了含人工内容的页面并报告');
ok(figma.notifications.length >= 3, '每次运行都有结果通知');

delete globalThis.PG_NO_AUTORUN;
if (failed) {
  console.error(`figma-plugin-selftest: ${failed} 项断言失败`);
  process.exit(1);
}
console.log('figma-plugin-selftest: 全部通过');
