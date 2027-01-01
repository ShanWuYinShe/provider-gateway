// Provider Gateway 设计系统同步插件
//
// 由 scripts/figma-plugin-build.mjs 生成 code.js：把 design/tokens.json 注入 DESIGN。
//
// Figma 是设计稿的上游：插件【不覆盖】已有变量的值（那是设计稿的地盘），
// 只补齐缺失的变量，并把 Figma 上的真实值导出到 Sync Manifest，
// 供 scripts/figma-sync.mjs 同步回 style.css、scripts/figma-verify.mjs 做校验。
//
// 规则：
//   1. 只写入自己生成的节点（setPluginData('pg:generated','1')），页面里有人工内容就跳过该页并报告；
//   2. 变量按（集合, 名称） upsert，不按名称，避免重名与重复；
//   3. 页面画板是"参考稿"，令牌才是事实源；阴影等无法变量化的内容只写文字，不建 effect style。
const DESIGN = /*__DESIGN_DATA__*/null;

const GENERATED_KEY = 'pg:generated';
const AUTORUN = typeof globalThis.PG_NO_AUTORUN === 'undefined';

function errText(e) {
  return e && e.message ? e.message : String(e);
}

function solid(rgba) {
  return [{ type: 'SOLID', color: { r: rgba.r, g: rgba.g, b: rgba.b } }];
}

function tok(group, name) {
  const g = DESIGN.groups[group];
  if (!g || !g[name]) throw new Error('缺少令牌 ' + group + '/' + name);
  return g[name];
}
const rgba = (group, name) => tok(group, name).rgba;
const num = (group, name) => tok(group, name).value;
const css = (group, name) => tok(group, name).source;

// ---------- 字体：PingFang SC 不在 Figma 字体列表时逐级兜底，避免第一个文本节点就崩 ----------
async function loadFonts() {
  const regularCandidates = [
    { family: 'PingFang SC', style: 'Regular' },
    { family: 'Noto Sans SC', style: 'Regular' },
    { family: 'Inter', style: 'Regular' }
  ];
  const boldCandidates = [
    { family: 'PingFang SC', style: 'Semibold' },
    { family: 'PingFang SC', style: 'Medium' },
    { family: 'Inter', style: 'Bold' }
  ];
  const pick = async (candidates) => {
    for (const c of candidates) {
      try {
        await figma.loadFontAsync(c);
        return c;
      } catch (e) {
        /* 字体不存在就换下一个 */
      }
    }
    return { family: 'Inter', style: 'Regular' };
  };
  return { regular: await pick(regularCandidates), bold: await pick(boldCandidates) };
}

// ---------- 导出模式：读出 Figma 变量的真实值 ----------
// 关键点：读的是 figma.variables 里设计师实际改过的值，而不是 CSS 派生的值。
// 之前清单里写的是 CSS 的哈希，校验时必然一致——那样的校验发现不了任何问题。
async function readActualVariables() {
  const local = await figma.variables.getLocalVariablesAsync();
  const out = [];
  for (const def of DESIGN.vars) {
    const colName = (DESIGN.collections.find((c) => c.key === def.collection) || {}).name;
    if (!colName) continue;
    let variable = null;
    let modeId = null;
    for (const v of Object.values(local)) {
      if (v.name !== def.name) continue;
      const col = await figma.variables.getVariableCollectionByIdAsync(v.variableCollectionId);
      if (col && col.name === colName) {
        variable = v;
        // defaultModeId 在【集合】上，不在变量上（Figma API：Variable 只有 valuesByMode）。
        modeId = col.defaultModeId;
        break;
      }
    }
    if (!variable) {
      out.push({ name: def.name, collection: def.collection, type: def.type, missing: true });
      continue;
    }
    const value = variable.valuesByMode[modeId];
    out.push({
      name: def.name,
      collection: def.collection,
      type: def.type,
      value: value === undefined ? null : value,
      missing: false
    });
  }
  return out;
}

// 把 Figma 变量值转回 CSS 字面量：颜色转 hex/rgba，数值转 px，字符串原样。
function figmaValueToCss(spec) {
  const v = spec.value;
  if (v === null || v === undefined) return null;
  if (spec.type === 'COLOR') {
    const c = v;
    if (!c || typeof c.r !== 'number') return null;
    const to255 = (x) => Math.round(x * 255);
    const hex = (x) => to255(x).toString(16).padStart(2, '0');
    const r = hex(c.r);
    const g = hex(c.g);
    const b = hex(c.b);
    const a = c.a === undefined ? 1 : c.a;
    if (a >= 0.999) return '#' + r + g + b;
    return 'rgba(' + to255(c.r) + ', ' + to255(c.g) + ', ' + to255(c.b) + ', ' + Number(a.toFixed(4)) + ')';
  }
  if (spec.type === 'FLOAT') {
    if (typeof v !== 'number' || !Number.isFinite(v)) return null;
    return Number.isInteger(v) ? v + 'px' : v + 'px';
  }
  if (typeof v === 'string') return v;
  return null;
}

// ---------- 变量：只补齐缺失的，绝不覆盖已有值 ----------
// Figma 是设计稿上游，变量值归设计稿管：插件只负责把新令牌补进 Figma，
// 已有变量的值一个都不改——否则设计师改完设计稿跑一次插件就被冲掉了。
async function ensureCollections() {
  const existing = await figma.variables.getLocalVariableCollectionsAsync();
  const byName = new Map(Object.values(existing).map((c) => [c.name, c]));
  const out = new Map();
  for (const def of DESIGN.collections) {
    let col = byName.get(def.name);
    if (!col) {
      col = await figma.variables.createVariableCollectionAsync(def.name);
    }
    out.set(def.key, col);
  }
  return out;
}

async function ensureVariables(collections) {
  const existing = await figma.variables.getLocalVariablesAsync();
  const index = new Map();
  for (const v of Object.values(existing)) {
    const col = await figma.variables.getVariableCollectionByIdAsync(v.variableCollectionId);
    index.set((col ? col.name : v.variableCollectionId) + '::' + v.name, v);
  }
  let created = 0;
  let kept = 0;
  for (const spec of DESIGN.vars) {
    const col = collections.get(spec.collection);
    const key = col.name + '::' + spec.name;
    const variable = index.get(key);
    if (variable) {
      kept++;
      continue; // 已有值不动：那是设计稿里设计师改的
    }
    const createdVar = await figma.variables.createVariableAsync(spec.name, col.id, spec.type);
    await figma.variables.setVariableForMode(createdVar.id, col.defaultModeId, spec.value);
    created++;
  }
  return { created, kept };
}

// ---------- 页面：只清自己生成的节点 ----------
function findPage(name) {
  const pages = figma.root.children.filter((n) => n.type === 'PAGE');
  return pages.find((p) => p.name === name) || null;
}

async function getOrCreatePage(name) {
  const found = findPage(name);
  if (found) return found;
  return await figma.createPageAsync(name);
}

function clearGenerated(page) {
  const children = page.children.slice();
  const manual = children.filter((n) => n.getPluginData(GENERATED_KEY) !== '1');
  if (manual.length > 0) {
    return { skipped: true, manual: manual.map((n) => n.name) };
  }
  for (const child of children) child.remove();
  return { skipped: false };
}

// ---------- 绘图助手 ----------
function makeFrame(name, mode, gap, padding, bg) {
  const f = figma.createFrame();
  f.name = name;
  f.layoutMode = mode;
  f.itemSpacing = gap;
  f.paddingLeft = padding;
  f.paddingRight = padding;
  f.paddingTop = padding;
  f.paddingBottom = padding;
  f.fills = bg ? solid(bg) : [];
  f.clipsContent = true;
  f.setPluginData(GENERATED_KEY, '1');
  return f;
}

async function makeText(fonts, content, size, color, bold) {
  const t = figma.createText();
  t.fontName = bold ? fonts.bold : fonts.regular;
  t.fontSize = size;
  t.characters = content;
  t.fills = solid(color);
  t.setPluginData(GENERATED_KEY, '1');
  return t;
}

function makeRect(w, h, bg, radius) {
  const r = figma.createRectangle();
  r.resize(w, h);
  r.fills = solid(bg);
  if (radius) r.cornerRadius = radius;
  r.setPluginData(GENERATED_KEY, '1');
  return r;
}

// chip：带圆角底色的小标签
async function makeChip(fonts, label, bg, fg) {
  const c = makeFrame('chip ' + label, 'HORIZONTAL', 4, 4, bg);
  c.cornerRadius = num('radius', 'r-sm');
  c.primaryAxisSizingMode = 'AUTO';
  c.counterAxisSizingMode = 'AUTO';
  const t = await makeText(fonts, label, num('font-size', 'fs-sm'), fg, false);
  c.appendChild(t);
  return c;
}

// 按钮：矩形 + 文案
async function makeButton(fonts, label, primary) {
  const bg = primary ? rgba('color', 'brand') : rgba('color', 'bg-surface');
  const fg = primary ? rgba('color', 'brand-ink') : rgba('color', 'ink-2');
  const b = makeFrame('btn ' + label, 'HORIZONTAL', 6, 8, bg);
  b.cornerRadius = num('radius', 'r-sm');
  b.primaryAxisSizingMode = 'AUTO';
  b.counterAxisSizingMode = 'AUTO';
  b.strokes = primary ? [] : solid(rgba('color', 'line'));
  b.strokeWeight = 1;
  const t = await makeText(fonts, label, num('font-size', 'fs-sm'), fg, false);
  b.appendChild(t);
  return b;
}

function card(rgbaBg, radius) {
  const c = makeFrame('card', 'VERTICAL', num('space', 'sp-3'), num('space', 'sp-4'), rgbaBg);
  c.cornerRadius = radius;
  c.strokes = solid(rgba('color', 'line'));
  c.strokeWeight = 1;
  return c;
}

async function addText(parent, fonts, content, size, color, bold) {
  const t = await makeText(fonts, content, size, color, bold);
  parent.appendChild(t);
  return t;
}

// ---------- 设计系统页：令牌总表 ----------
async function buildDesignPage(page, fonts) {
  const root = makeFrame('Design System', 'VERTICAL', num('space', 'sp-4'), num('space', 'sp-5'), rgba('color', 'bg'));
  root.layoutAlign = 'STRETCH';
  root.counterAxisSizingMode = 'FIXED';
  root.resize(900, 100);
  await addText(root, fonts, 'Provider Gateway 设计令牌', num('font-size', 'fs-h1'), rgba('color', 'ink'), true);
  await addText(root, fonts, '事实源：desktop/frontend/src/style.css 的 :root。改代码后跑 make design-tokens && make figma-plugin，再重跑本插件。', num('font-size', 'fs-sm'), rgba('color', 'ink-3'), false);

  const groups = {};
  for (const def of DESIGN.collections) groups[def.key] = [];
  for (const v of DESIGN.vars) groups[v.collection].push(v);

  for (const def of DESIGN.collections) {
    const list = groups[def.key] || [];
    if (!list.length) continue;
    const section = makeFrame('group ' + def.name, 'VERTICAL', num('space', 'sp-2'), 0, null);
    section.layoutAlign = 'STRETCH';
    section.counterAxisSizingMode = 'FIXED';
    section.resize(900, 40);
    await addText(section, fonts, def.name + '（' + def.type + '）', num('font-size', 'fs-lg'), rgba('color', 'ink'), true);
    for (const v of list) {
      const row = makeFrame('token ' + v.name, 'HORIZONTAL', num('space', 'sp-3'), 4, null);
      row.layoutAlign = 'STRETCH';
      row.counterAxisSizingMode = 'FIXED';
      row.resize(900, 28);
      if (v.type === 'COLOR') {
        const sw = makeRect(40, 20, v.value, num('radius', 'r-sm'));
        row.appendChild(sw);
      } else {
        const sw = makeRect(40, 20, rgba('color', 'bg-subtle'), num('radius', 'r-sm'));
        row.appendChild(sw);
      }
      await addText(row, fonts, v.name, num('font-size', 'fs-sm'), rgba('color', 'ink-2'), false);
      await addText(row, fonts, v.source, num('font-size', 'fs-sm'), rgba('color', 'ink-3'), false);
      section.appendChild(row);
    }
    root.appendChild(section);
  }

  // 无法变量化的内容（阴影、字体栈说明）只写文字，不建 effect style。
  if (DESIGN.repoOnly.length) {
    const section = makeFrame('group 仓库内记录', 'VERTICAL', num('space', 'sp-2'), 0, null);
    section.layoutAlign = 'STRETCH';
    section.counterAxisSizingMode = 'FIXED';
    section.resize(900, 40);
    await addText(section, fonts, '仓库内记录（Figma 变量装不下，只作文档）', num('font-size', 'fs-lg'), rgba('color', 'ink'), true);
    for (const item of DESIGN.repoOnly) {
      await addText(section, fonts, item.name + ' = ' + item.value, num('font-size', 'fs-sm'), rgba('color', 'ink-3'), false);
    }
    root.appendChild(section);
  }
  if (DESIGN.overrides.length) {
    const section = makeFrame('group 平台覆盖', 'VERTICAL', num('space', 'sp-2'), 0, null);
    section.layoutAlign = 'STRETCH';
    section.counterAxisSizingMode = 'FIXED';
    section.resize(900, 40);
    await addText(section, fonts, '平台覆盖', num('font-size', 'fs-lg'), rgba('color', 'ink'), true);
    for (const item of DESIGN.overrides) {
      await addText(section, fonts, item.selector + ' { --' + item.token + ': ' + item.source + ' }', num('font-size', 'fs-sm'), rgba('color', 'ink-3'), false);
    }
    root.appendChild(section);
  }

  page.appendChild(root);
}

// ---------- 同步清单：只读侧（get_figma_data）也能读回来做校验 ----------
// 导出模式：清单里放 Figma 变量的真实值（设计师改过的那份），校验才有意义。
// 应用模式：清单里放 CSS 派生的值，用于确认"这次写回的内容是什么"。
function buildManifest(page, fonts, actualVars) {
  const vars = actualVars.map((v) => [v.name, v.type, figmaValueToCss(v), v.missing ? 1 : 0]);
  const payload = JSON.stringify({
    mode: 'export',
    hash: DESIGN.hash,
    generatedAt: DESIGN.generatedAt,
    vars,
    repoOnly: DESIGN.repoOnly.map((v) => [v.name, v.value]),
    overrides: DESIGN.overrides.map((o) => [o.selector, o.token, o.source])
  });
  const t = figma.createText();
  t.name = 'Sync Manifest';
  t.fontName = fonts.regular;
  t.fontSize = 8;
  t.characters = 'pg-design-manifest:' + payload;
  t.fills = solid(rgba('color', 'ink-3'));
  t.setPluginData(GENERATED_KEY, '1');
  page.appendChild(t);
  return t;
}

// ---------- 界面页：真实渲染图 ----------
// 设计稿里放的是 App 的真实截图（由 scripts/ui-snapshot.mjs 用无头 Chrome 渲染真实组件产出），
// 而不是手绘的近似稿——设计稿要能反映 App 的真实样子，才谈得上"按设计稿改 UI"。
// 图片在构建时以 base64 注入 code.js，不需要联网。
async function buildScreenshots() {
  const frames = [];
  const shots = DESIGN.screenshots || [];
  if (!shots.length) return frames;
  for (const shot of shots) {
    const frame = figma.createFrame();
    frame.name = shot.label;
    frame.resize(shot.width, shot.height);
    frame.fills = solid(rgba('color', 'bg'));
    frame.clipsContent = true;
    const bytes = Uint8Array.from(atob(shot.data), (ch) => ch.charCodeAt(0));
    const image = figma.createImage(bytes);
    const rect = figma.createRectangle();
    rect.name = shot.label + ' 截图';
    rect.resize(shot.width, shot.height);
    rect.fills = [{ type: 'IMAGE', scaleMode: 'FILL', imageHash: image.hash }];
    frame.appendChild(rect);
    // 标注尺寸与产出时间，方便对照真机窗口大小。
    const caption = figma.createText();
    caption.name = '说明';
    caption.fontSize = 10;
    caption.characters = shot.note || '';
    caption.fills = solid(rgba('color', 'ink-3'));
    caption.x = 0;
    caption.y = shot.height + 6;
    frame.appendChild(caption);
    frame.setPluginData(GENERATED_KEY, '1');
    frames.push(frame);
  }
  return frames;
}

// ---------- 界面页：真实渲染图 ----------
async function buildChannelPage(fonts) {
  const frame = makeFrame('渠道页 · 结构参考', 'HORIZONTAL', 0, 0, rgba('color', 'bg'));
  frame.counterAxisSizingMode = 'FIXED';
  frame.resize(1120, 780);

  const side = makeFrame('侧栏', 'VERTICAL', num('space', 'sp-2'), num('space', 'sp-3'), rgba('color', 'bg-sidebar'));
  side.counterAxisSizingMode = 'FIXED';
  side.resize(220, 780);
  side.layoutAlign = 'STRETCH';
  await addText(side, fonts, 'Provider Gateway', num('font-size', 'fs-lg'), rgba('color', 'ink'), true);
  const channels = [
    ['opencode-go', 'OpenCode Go', '1/46'],
    ['workbuddy', 'WorkBuddy 国内版', '4/23'],
    ['workbuddy-ai', 'WorkBuddy 国际版', '5/31'],
    ['minimax', 'MiniMax 海螺', '0/0']
  ];
  for (const [name, label, count] of channels) {
    const item = makeFrame('渠道 ' + name, 'VERTICAL', 2, 6, rgba('color', 'bg-surface'));
    item.layoutAlign = 'STRETCH';
    item.counterAxisSizingMode = 'FIXED';
    item.resize(196, 44);
    item.cornerRadius = num('radius', 'r-md');
    await addText(item, fonts, label, num('font-size', 'fs-md'), rgba('color', 'ink'), true);
    await addText(item, fonts, name + '  ' + count, num('font-size', 'fs-xs'), rgba('color', 'ink-3'), false);
    side.appendChild(item);
  }
  const add = await makeButton(fonts, '添加渠道', false);
  side.appendChild(add);
  frame.appendChild(side);

  const main = makeFrame('主区', 'VERTICAL', num('space', 'sp-4'), num('space', 'sp-4'), rgba('color', 'bg'));
  main.layoutAlign = 'STRETCH';
  main.counterAxisSizingMode = 'FIXED';
  main.resize(900, 780);

  const topbar = makeFrame('顶栏', 'HORIZONTAL', num('space', 'sp-2'), 6, null);
  topbar.layoutAlign = 'STRETCH';
  topbar.counterAxisSizingMode = 'FIXED';
  topbar.resize(892, 36);
  topbar.appendChild(await makeChip(fonts, '网关运行中', rgba('color', 'success-soft'), rgba('color', 'success')));
  await addText(topbar, fonts, '统一 API  http://127.0.0.1:11435/v1', num('font-size', 'fs-sm'), rgba('color', 'ink-2'), false);
  main.appendChild(topbar);

  const head = makeFrame('页头', 'HORIZONTAL', num('space', 'sp-2'), 0, null);
  head.layoutAlign = 'STRETCH';
  head.counterAxisSizingMode = 'FIXED';
  head.resize(892, 44);
  await addText(head, fonts, 'OpenCode Go', num('font-size', 'fs-h1'), rgba('color', 'ink'), true);
  head.appendChild(await makeButton(fonts, '刷新模型列表', false));
  head.appendChild(await makeButton(fonts, '编辑端点', false));
  main.appendChild(head);

  const summary = card(rgba('color', 'bg-surface'), num('radius', 'r-md'));
  summary.layoutAlign = 'STRETCH';
  summary.counterAxisSizingMode = 'FIXED';
  summary.resize(892, 160);
  const sumRow = makeFrame('密钥行', 'HORIZONTAL', num('space', 'sp-2'), 0, null);
  sumRow.layoutAlign = 'STRETCH';
  sumRow.counterAxisSizingMode = 'FIXED';
  sumRow.resize(860, 32);
  await addText(sumRow, fonts, '上游 API 密钥', num('font-size', 'fs-sm'), rgba('color', 'ink-3'), false);
  sumRow.appendChild(await makeChip(fonts, '已配置', rgba('color', 'success-soft'), rgba('color', 'success')));
  await addText(sumRow, fonts, 'OPENCODE_GO_API_KEY', num('font-size', 'fs-xs'), rgba('color', 'ink-3'), false);
  summary.appendChild(sumRow);

  const keyRow = makeFrame('密钥展示', 'HORIZONTAL', num('space', 'sp-2'), 0, null);
  keyRow.layoutAlign = 'STRETCH';
  keyRow.counterAxisSizingMode = 'FIXED';
  keyRow.resize(860, 34);
  const keyField = makeFrame('密钥输入', 'HORIZONTAL', 6, 8, rgba('color', 'bg-surface'));
  keyField.primaryAxisSizingMode = 'FIXED';
  keyField.counterAxisSizingMode = 'FIXED';
  keyField.resize(520, 34);
  keyField.cornerRadius = num('radius', 'r-sm');
  keyField.strokes = solid(rgba('color', 'line'));
  keyField.strokeWeight = 1;
  await addText(keyField, fonts, '••••••••••••', num('font-size', 'fs-md'), rgba('color', 'ink-2'), false);
  keyRow.appendChild(keyField);
  keyRow.appendChild(await makeButton(fonts, '修改密钥', false));
  keyRow.appendChild(await makeButton(fonts, '清除密钥', false));
  summary.appendChild(keyRow);
  await addText(summary, fonts, '密钥已配置：点眼睛显示明文，「修改密钥」可替换，「清除密钥」会移除。', num('font-size', 'fs-xs'), rgba('color', 'ink-3'), false);
  main.appendChild(summary);

  await addText(main, fonts, '模型列表（示意）', num('font-size', 'fs-lg'), rgba('color', 'ink'), true);
  const panel = card(rgba('color', 'bg-surface'), num('radius', 'r-md'));
  panel.layoutAlign = 'STRETCH';
  panel.counterAxisSizingMode = 'FIXED';
  panel.resize(892, 300);
  await addText(panel, fonts, 'deepseek-v4.1-flash   上下文 1M  输出 384k', num('font-size', 'fs-sm'), rgba('color', 'ink-2'), false);
  main.appendChild(panel);

  await addText(frame, fonts, '参考稿 · 令牌才是事实源', num('font-size', 'fs-xs'), rgba('color', 'ink-3'), false);
  return frame;
}

async function buildQuotaPage(fonts) {
  const frame = makeFrame('额度总览 · 结构参考', 'VERTICAL', num('space', 'sp-4'), num('space', 'sp-4'), rgba('color', 'bg'));
  frame.counterAxisSizingMode = 'FIXED';
  frame.resize(1120, 780);
  const head = makeFrame('页头', 'HORIZONTAL', num('space', 'sp-2'), 0, null);
  head.layoutAlign = 'STRETCH';
  head.counterAxisSizingMode = 'FIXED';
  head.resize(1088, 44);
  await addText(head, fonts, '额度总览', num('font-size', 'fs-h1'), rgba('color', 'ink'), true);
  head.appendChild(await makeButton(fonts, '刷新额度', true));
  frame.appendChild(head);

  // 同行卡片等高：两张卡片共用固定高度，底部操作行贴底。
  const cardH = 220;
  const cardW = 528;
  const data = [
    ['OpenCode Go', '正常', ['5 小时  已用 0%', '每周  已用 25%', '每月  已用 13%']],
    ['WorkBuddy 国内版', '正常', ['剩余积分  100', '每日签到  今日已领取']],
    ['WorkBuddy 国际版', '正常', ['剩余积分  25', '每日签到  今日已签到']],
    ['MiniMax 海螺', '不支持', ['该渠道未配置额度查询接口']]
  ];
  let row = null;
  let rowIndex = 0;
  for (const [title, status, lines] of data) {
    if (rowIndex % 2 === 0) {
      row = makeFrame('卡片行 ' + (rowIndex / 2 + 1), 'HORIZONTAL', num('space', 'sp-4'), 0, null);
      row.layoutAlign = 'STRETCH';
      row.counterAxisSizingMode = 'FIXED';
      row.resize(1088, cardH);
      frame.appendChild(row);
    }
    const c = card(rgba('color', 'bg-surface'), num('radius', 'r-md'));
    c.primaryAxisSizingMode = 'FIXED';
    c.counterAxisSizingMode = 'FIXED';
    c.resize(cardW, cardH);
    const titleRow = makeFrame('标题', 'HORIZONTAL', num('space', 'sp-2'), 0, null);
    titleRow.layoutAlign = 'STRETCH';
    titleRow.counterAxisSizingMode = 'FIXED';
    titleRow.resize(cardW - 32, 32);
    await addText(titleRow, fonts, title, num('font-size', 'fs-md'), rgba('color', 'ink'), true);
    titleRow.appendChild(await makeChip(fonts, status, rgba('color', 'success-soft'), rgba('color', 'success')));
    c.appendChild(titleRow);
    const body = makeFrame('内容', 'VERTICAL', num('space', 'sp-2'), 0, null);
    body.layoutAlign = 'STRETCH';
    body.counterAxisSizingMode = 'FIXED';
    body.resize(cardW - 32, 110);
    for (const line of lines) {
      await addText(body, fonts, line, num('font-size', 'fs-sm'), rgba('color', 'ink-2'), false);
    }
    c.appendChild(body);
    const foot = makeFrame('操作行', 'HORIZONTAL', num('space', 'sp-2'), 0, null);
    foot.layoutAlign = 'STRETCH';
    foot.counterAxisSizingMode = 'FIXED';
    foot.resize(cardW - 32, 30);
    await addText(foot, fonts, '渠道已启用', num('font-size', 'fs-sm'), rgba('color', 'ink-3'), false);
    foot.appendChild(await makeButton(fonts, '管理渠道', false));
    c.appendChild(foot);
    row.appendChild(c);
    rowIndex++;
  }
  await addText(frame, fonts, '参考稿 · 令牌才是事实源', num('font-size', 'fs-xs'), rgba('color', 'ink-3'), false);
  return frame;
}

async function buildSettingsPage(fonts) {
  const frame = makeFrame('设置 · 结构参考', 'VERTICAL', num('space', 'sp-4'), num('space', 'sp-4'), rgba('color', 'bg'));
  frame.counterAxisSizingMode = 'FIXED';
  frame.resize(1120, 780);
  const head = makeFrame('页头', 'HORIZONTAL', 0, 0, null);
  head.layoutAlign = 'STRETCH';
  head.counterAxisSizingMode = 'FIXED';
  head.resize(1088, 44);
  await addText(head, fonts, '设置', num('font-size', 'fs-h1'), rgba('color', 'ink'), true);
  frame.appendChild(head);

  const proxy = card(rgba('color', 'bg-surface'), num('radius', 'r-md'));
  proxy.layoutAlign = 'STRETCH';
  proxy.counterAxisSizingMode = 'FIXED';
  proxy.resize(1088, 140);
  await addText(proxy, fonts, '上游代理', num('font-size', 'fs-lg'), rgba('color', 'ink'), true);
  const proxyRow = makeFrame('代理输入', 'HORIZONTAL', num('space', 'sp-2'), 0, null);
  proxyRow.layoutAlign = 'STRETCH';
  proxyRow.counterAxisSizingMode = 'FIXED';
  proxyRow.resize(1056, 34);
  const proxyField = makeFrame('字段', 'HORIZONTAL', 6, 8, rgba('color', 'bg-surface'));
  proxyField.primaryAxisSizingMode = 'FIXED';
  proxyField.counterAxisSizingMode = 'FIXED';
  proxyField.resize(900, 34);
  proxyField.cornerRadius = num('radius', 'r-sm');
  proxyField.strokes = solid(rgba('color', 'line'));
  proxyField.strokeWeight = 1;
  await addText(proxyField, fonts, 'socks5://127.0.0.1:10808', num('font-size', 'fs-md'), rgba('color', 'ink-2'), false);
  proxyRow.appendChild(proxyField);
  proxyRow.appendChild(await makeButton(fonts, '保存', false));
  proxy.appendChild(proxyRow);
  frame.appendChild(proxy);

  const gateway = card(rgba('color', 'bg-surface'), num('radius', 'r-md'));
  gateway.layoutAlign = 'STRETCH';
  gateway.counterAxisSizingMode = 'FIXED';
  gateway.resize(1088, 220);
  await addText(gateway, fonts, '网关接入', num('font-size', 'fs-lg'), rgba('color', 'ink'), true);
  const keyRow = makeFrame('网关密钥行', 'HORIZONTAL', num('space', 'sp-2'), 0, null);
  keyRow.layoutAlign = 'STRETCH';
  keyRow.counterAxisSizingMode = 'FIXED';
  keyRow.resize(1056, 34);
  const keyField = makeFrame('密钥输入', 'HORIZONTAL', 6, 8, rgba('color', 'bg-surface'));
  keyField.primaryAxisSizingMode = 'FIXED';
  keyField.counterAxisSizingMode = 'FIXED';
  keyField.resize(520, 34);
  keyField.cornerRadius = num('radius', 'r-sm');
  keyField.strokes = solid(rgba('color', 'line'));
  keyField.strokeWeight = 1;
  await addText(keyField, fonts, '••••••••••••', num('font-size', 'fs-md'), rgba('color', 'ink-2'), false);
  keyRow.appendChild(keyField);
  keyRow.appendChild(await makeButton(fonts, '修改', false));
  keyRow.appendChild(await makeButton(fonts, '清除', false));
  gateway.appendChild(keyRow);
  await addText(gateway, fonts, '已配置密钥时点眼睛可显示明文，「修改」可替换、「清除」会移除。', num('font-size', 'fs-xs'), rgba('color', 'ink-3'), false);
  frame.appendChild(gateway);

  await addText(frame, fonts, '参考稿 · 令牌才是事实源', num('font-size', 'fs-xs'), rgba('color', 'ink-3'), false);
  return frame;
}

// ---------- 主流程 ----------
async function main() {
  const report = [];

  // dynamic-page 下非当前页的子节点要先加载；预加载失败不该中断同步，只记录。
  try {
    if (typeof figma.loadAllPagesAsync === 'function') await figma.loadAllPagesAsync();
  } catch (e) {
    report.push('预加载页面失败（可能只同步了当前页）：' + errText(e));
  }

  const fonts = await loadFonts();

  // 补齐 Figma 上缺失的变量（不覆盖已有值），再读出所有变量的真实值。
  const collections = await ensureCollections();
  const stats = await ensureVariables(collections);
  const actualVars = await readActualVariables();
  report.push('读取了 ' + actualVars.length + ' 个变量的当前值（已有值未改动）');

  // 同步清单单独放一页：这一页由插件独占，人工内容不会把它弄脏，
  // 读回校验也不会因为设计页/界面页被人工标注而失效。
  try {
    const manifestPage = await getOrCreatePage(DESIGN.pageNames.manifest);
    const clearedManifest = clearGenerated(manifestPage);
    if (clearedManifest.skipped) {
      report.push('同步清单页存在人工内容，已跳过（未删除）：' + clearedManifest.manual.join('、'));
    } else {
      buildManifest(manifestPage, fonts, actualVars);
    }
  } catch (e) {
    report.push('同步清单写入失败：' + errText(e));
  }

  // 设计页与界面页各自独立失败：变量已经同步成功，页面失败只报告，不影响其它产物。
  try {
    const designPage = await getOrCreatePage(DESIGN.pageNames.design);
    const cleared = clearGenerated(designPage);
    if (cleared.skipped) {
      report.push('设计页存在人工内容，已跳过（未删除）：' + cleared.manual.join('、'));
    } else {
      await buildDesignPage(designPage, fonts);
    }
  } catch (e) {
    report.push('设计页生成失败：' + errText(e));
  }

  try {
    const uiPage = await getOrCreatePage(DESIGN.pageNames.ui);
    const clearedUi = clearGenerated(uiPage);
    if (clearedUi.skipped) {
      report.push('界面页存在人工内容，已跳过（未删除）：' + clearedUi.manual.join('、'));
    } else {
      // 界面页放 App 的真实渲染图：设计稿里看到的就是 App 的真实样子。
      for (const shot of await buildScreenshots()) uiPage.appendChild(shot);
      report.push('界面页含 ' + (DESIGN.screenshots || []).length + ' 张真实渲染图');
    }
  } catch (e) {
    report.push('界面页生成失败：' + errText(e));
  }

  const summary = 'Provider Gateway 设计稿同步完成：补齐变量 ' + stats.created + ' / 保留 ' + stats.kept +
    (report.length ? '；' + report.join('；') : '');
  figma.notify(summary);
  return { stats, report, hash: DESIGN.hash };
}

if (AUTORUN) {
  main().catch((e) => {
    figma.notify('设计同步失败：' + (e && e.message ? e.message : e));
  });
}
