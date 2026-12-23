"use strict";
const api = () => window.go.main.App;
let stateCache = null;
let searchText = "";
const providerSearchText = {};
const credText = {};
const keyVisible = {};
let modelLimit = 60;
const MODEL_PAGE = 60;
let activeProvider = "";
let onlyEnabled = false;
let endpointEditingName = null;
let activeView = "providers";
const exportPaths = {};
let activeHarness = "codex";
const exportResults = {};
try {
  activeProvider = localStorage.getItem("providerGateway.activeProvider") || "";
  onlyEnabled = localStorage.getItem("providerGateway.onlyEnabled") === "1";
} catch (e) {}

const ICON_PATHS = {
  copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
  refresh: '<path d="M21 12a9 9 0 0 0-15.5-6.36L3 8"/><path d="M3 3v5h5"/><path d="M3 12a9 9 0 0 0 15.5 6.36L21 16"/><path d="M21 21v-5h-5"/>',
  key: '<circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6"/><path d="m15.5 7.5 3 3L22 7l-3-3"/>',
  eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>',
  eyeOff: '<path d="m3 3 18 18"/><path d="M10.58 10.58a2 2 0 0 0 2.83 2.83"/><path d="M9.88 5.09A10.94 10.94 0 0 1 12 5c6.5 0 10 7 10 7a18.48 18.48 0 0 1-4.06 5.06"/><path d="M6.61 6.61A18.48 18.48 0 0 0 2 12s3.5 7 10 7a10.94 10.94 0 0 0 4.12-.91"/>',
  edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"/>',
  trash: '<path d="M3 6h18"/><path d="M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><path d="M10 11v6M14 11v6"/>',
  alert: '<path d="M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0Z"/><path d="M12 9v4"/><path d="M12 17h.01"/>',
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  layers: '<path d="m12 2 9 5-9 5-9-5 9-5Z"/><path d="m3 12 9 5 9-5"/><path d="m3 17 9 5 9-5"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  download: '<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"/>'
};
function icon(name, size) {
  const path = ICON_PATHS[name] || "";
  const s = size || 14;
  return '<svg viewBox="0 0 24 24" width="' + s + '" height="' + s + '" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">' + path + '</svg>';
}
function esc(s) {
  return String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}
function fmtCtx(n) {
  if (!n) return "—";
  if (n >= 1000000) return (n / 1000000).toFixed(n % 1000000 ? 1 : 0) + "M";
  if (n >= 1000) return Math.round(n / 1000) + "k";
  return "" + n;
}
function providerTypeLabel(p) {
  if (p.type === "workbuddy") return p.name === "workbuddy-ai" ? "WorkBuddy 国际版" : "WorkBuddy 国内版";
  const map = { "deepseek": "DeepSeek 官方", "opencode-go": "OpenCode Go", "openai-compatible": "OpenAI 兼容", "custom": "自定义端点" };
  return map[p.type] || map[p.name] || p.type || "渠道";
}
function enabledCountOf(p) {
  return (p.models || []).filter((m) => m.enabled).length;
}
function providerSearchMatches(p) {
  const q = (providerSearchText[p.name] || "").trim();
  const all = p.models || [];
  if (!q) return all;
  const parts = q.toLowerCase().split(/\s+/).filter(Boolean);
  return all.filter((m) => {
    const hay = (p.name + " " + (m.publicId || "") + " " + (m.id || "")).toLowerCase();
    return parts.every((part) => hay.includes(part));
  });
}
function providerVisibleModels(p) {
  const matches = providerSearchMatches(p);
  return onlyEnabled ? matches.filter((m) => m.enabled) : matches;
}
async function waitBinding() {
  for (let i = 0; i < 100; i++) {
    if (window.go && window.go.main && window.go.main.App) return;
    await new Promise((r) => setTimeout(r, 100));
  }
  document.getElementById("statsText").textContent = "等待桌面运行时绑定…请通过 Wails 应用启动本页面。";
}
async function refresh() {
  try { stateCache = await api().GetState(); } catch (e) { return; }
  render(stateCache);
}
async function call(fn) {
  try { await fn(); } catch (e) { alert("操作失败: " + e); }
  await refresh();
}
function publicIdMarkup(p, m) {
  const full = String(m.publicId == null ? (p.name + "/" + m.id) : m.publicId);
  const prefix = p.name + "/";
  if (full.startsWith(prefix)) {
    // 当前渠道内省略与渠道名重复的前缀，全名仍通过 title 与复制按钮提供
    return '<div class="m-id" title="' + esc(full) + '"><span class="m-model-name">' + esc(full.slice(prefix.length)) + '</span></div>';
  }
  return '<div class="m-id" title="' + esc(full) + '"><span class="m-model-name">' + esc(full) + '</span></div>';
}
function modelRow(p, m) {
  const badges = [];
  if ((m.input || []).includes("image")) badges.push('<span class="chip">图片输入</span>');
  if (m.reasoning) badges.push('<span class="chip chip-accent">思考</span>');
  const formatLabels = { openai: "OpenAI", anthropic: "Anthropic", responses: "Responses" };
  const direct = (m.formats || []).map((f) => formatLabels[f] || f);
  if (direct.length) badges.push('<span class="chip chip-info" title="直通协议: ' + esc(direct.join(" · ")) + '">直通 ' + direct.length + ' 协议</span>');
  return '<div class="model-row' + (m.enabled ? " is-enabled" : " disabled") + '">' +
    '<input type="checkbox" class="row-check" data-action="model-enabled" data-provider="' + esc(p.name) + '" data-model="' + esc(m.id) + '" aria-label="启用模型 ' + esc(m.publicId) + '" ' + (m.enabled ? "checked" : "") + ' />' +
    '<div class="m-main">' + publicIdMarkup(p, m) +
    '<div class="m-meta">' +
    '<span class="meta-item">上下文 <b>' + esc(fmtCtx(m.contextWindow)) + '</b></span>' +
    '<span class="meta-item">最大输出 <b>' + esc(fmtCtx(m.maxTokens)) + '</b></span>' +
    badges.join("") +
    '</div></div>' +
    '<div class="m-actions">' +
    '<button class="btn btn-small btn-ghost" data-action="copy-model" data-model="' + esc(m.publicId) + '" aria-label="复制模型名 ' + esc(m.publicId) + '" title="复制模型名">' + icon("copy", 13) + '<span>复制</span></button>' +
    '</div></div>';
}
function updateKeyToggleButton(btn, provider, visible) {
  if (!btn) return;
  btn.innerHTML = icon(visible ? "eyeOff" : "eye", 15);
  btn.classList.toggle("is-visible", visible);
  btn.setAttribute("aria-pressed", visible ? "true" : "false");
  btn.setAttribute("aria-label", (visible ? "隐藏 " : "显示 ") + provider + " 的上游 API 密钥");
  btn.title = visible ? "隐藏密钥" : "显示密钥";
}
async function loadProviderKeyInput(provider) {
  if (!provider || !provider.apiKeySet) return;
  const input = document.getElementById("provider-key-" + provider.name);
  if (!input || document.activeElement === input) return;
  if (input.value) {
    input.dataset.keyLoaded = "1";
    return;
  }
  try {
    const key = await api().GetProviderAPIKey(provider.name);
    if (!document.body.contains(input) || document.activeElement === input) return;
    input.value = key || "";
    input.dataset.keyLoaded = "1";
  } catch (e) {
    // 读取失败时保留占位圆点，用户可重新输入并保存。
  }
}
function providerCard(p) {
  const query = (providerSearchText[p.name] || "").trim();
  const all = p.models || [];
  const searchMatches = providerSearchMatches(p);
  const visible = providerVisibleModels(p);
  const shown = visible.slice(0, modelLimit);
  const remaining = visible.length - shown.length;
  const enabledCount = enabledCountOf(p);
  const noModels = all.length === 0;
  const allEnabled = noModels || enabledCount === all.length;
  const noneEnabled = noModels || enabledCount === 0;
  const typeLabel = providerTypeLabel(p);
  const initial = (p.name || "?").slice(0, 1).toUpperCase();
  const keyEnvs = (p.keyEnvs || []).map((e) => '<span class="chip chip-code" title="环境变量回退: ' + esc(e) + '">' + esc(e) + '</span>').join("");
  const showKeyRow = Boolean((p.keyEnvs && p.keyEnvs.length) || p.type === "custom" || p.apiKeySet);
  const keyChip = showKeyRow
    ? '<span class="chip' + (p.apiKeySet ? ' chip-accent' : ' chip-muted') + '"' +
      (p.apiKeyFromEnv ? ' title="由环境变量 ' + esc(p.apiKeyFromEnv) + ' 提供"' : '') + '>' +
      (p.apiKeySet ? '密钥已设' : '未设密钥') + '</span>'
    : "";

  const buttons = [];
  if (p.type === "custom") {
    buttons.push('<button class="btn btn-small" data-action="edit-custom-endpoint" data-provider="' + esc(p.name) + '" aria-label="编辑 ' + esc(p.name) + ' 的自定义端点">' + icon("edit", 13) + '编辑端点</button>');
  }
  if (p.isWorkBuddy || p.type === "openai-compatible" || p.type === "custom") {
    buttons.push('<button class="btn btn-small" data-action="refresh-catalog" data-provider="' + esc(p.name) + '" aria-label="刷新 ' + esc(p.name) + ' 的模型目录">' + icon("refresh", 13) + '刷新目录</button>');
  }
  if (p.isWorkBuddy) {
    buttons.push('<button class="btn btn-small" data-action="check-cred" data-provider="' + esc(p.name) + '" aria-label="检查 ' + esc(p.name) + ' 的登录状态">' + icon("key", 13) + '检查登录状态</button>');
  }
  if (p.type === "custom") {
    buttons.push('<button class="btn btn-small btn-danger" data-action="delete-custom-endpoint" data-provider="' + esc(p.name) + '" aria-label="删除 ' + esc(p.name) + ' 的自定义端点">' + icon("trash", 13) + '删除</button>');
  }
  const actionsLeft = buttons.length ? '<div class="actions-left">' + buttons.join("") + '</div>' : "";
  const actionsRight = '<div class="actions-right">' +
    '<button class="btn btn-small" data-action="all" data-provider="' + esc(p.name) + '" aria-label="全部启用 ' + esc(p.name) + ' 的模型"' + (allEnabled ? " disabled" : "") + '>全部启用</button>' +
    '<button class="btn btn-small" data-action="none" data-provider="' + esc(p.name) + '" aria-label="全部停用 ' + esc(p.name) + ' 的模型"' + (noneEnabled ? " disabled" : "") + '>全部停用</button>' +
    '</div>';
  // 没有左侧渠道专属操作时，把右侧操作并入同一行，避免出现空的动作条带
  const cardActions = buttons.length
    ? '<div class="card-actions">' + actionsLeft + actionsRight + '</div>'
    : '<div class="card-actions card-actions-slim">' + actionsRight + '</div>';
  const progressPct = all.length ? Math.round((enabledCount / all.length) * 100) : 0;

  const keyStatusText = !p.apiKeySet ? "未配置" : (p.apiKeyFromEnv ? "已配置 · 环境变量" : "已配置");
  const keyVisibleNow = Boolean(keyVisible[p.name]);
  const keyPlaceholder = p.apiKeySet ? "••••••••••••" : "未配置，输入新的 API Key";
  const keyInputTitle = p.apiKeySet
    ? (p.apiKeyFromEnv
      ? "当前由环境变量 " + p.apiKeyFromEnv + " 提供；输入新 Key 可保存到配置并覆盖"
      : "输入新 Key 可替换；清空并保存 = 清除")
    : "";
  const keyToggle = p.apiKeySet
    ? '<button type="button" class="key-reveal' + (keyVisibleNow ? ' is-visible' : '') + '" data-action="toggle-provider-key" data-provider="' + esc(p.name) + '" aria-label="' + esc((keyVisibleNow ? "隐藏 " : "显示 ") + p.name + " 的上游 API 密钥") + '" aria-pressed="' + (keyVisibleNow ? "true" : "false") + '" title="' + (keyVisibleNow ? "隐藏密钥" : "显示密钥") + '">' + icon(keyVisibleNow ? "eyeOff" : "eye", 15) + '</button>'
    : "";
  const keyRow = showKeyRow
    ? '<div class="key-row"><label class="key-row-label" for="provider-key-' + esc(p.name) + '">上游 API 密钥</label>' +
      '<span class="key-status ' + (p.apiKeySet ? 'is-set' : 'is-unset') + '"' + (p.apiKeyFromEnv ? ' title="环境变量 ' + esc(p.apiKeyFromEnv) + '"' : '') + '>' + esc(keyStatusText) + '</span>' +
      '<div class="key-input-wrap' + (p.apiKeySet ? ' has-toggle' : '') + '">' +
        '<input id="provider-key-' + esc(p.name) + '" type="' + (keyVisibleNow ? 'text' : 'password') + '" data-provider-key placeholder="' + esc(keyPlaceholder) + '"' + (keyInputTitle ? ' title="' + esc(keyInputTitle) + '"' : '') + ' autocomplete="off" spellcheck="false">' +
        keyToggle +
      '</div>' +
      '<button class="btn btn-small" data-action="set-provider-key" data-provider="' + esc(p.name) + '" aria-label="保存 ' + esc(p.name) + ' 的上游 API 密钥">保存密钥</button></div>'
    : "";

  const endpoint = p.endpoint;
  const endpointPanel = endpoint ? (() => {
    const labels = { openai: "OpenAI", anthropic: "Anthropic", responses: "Responses" };
    const protos = (endpoint.protocols || []).map((x) => labels[x] || x).join(" · ") || "—";
    let baseForModels = endpoint.baseUrl || "";
    while (baseForModels.endsWith("/")) baseForModels = baseForModels.slice(0, -1);
    const modelUrl = endpoint.modelsUrl || (baseForModels + "/models");
    const overrides = Object.entries(endpoint.protocolUrls || {}).map(([x, u]) => (labels[x] || x) + " · " + u).join("；");
    const quotaFormatKeys = endpoint.quotaFormat ? Object.keys(endpoint.quotaFormat).filter((k) => k !== "label" && k !== "unit") : [];
    return '<div class="endpoint-panel">' +
      '<div class="endpoint-item"><span class="endpoint-label">统一 BASE URL</span><span class="endpoint-value">' + esc(endpoint.baseUrl || "") + '</span></div>' +
      '<div class="endpoint-item"><span class="endpoint-label">支持协议</span><span class="endpoint-value plain">' + esc(protos) + '</span></div>' +
      '<div class="endpoint-item"><span class="endpoint-label">模型列表 URL</span><span class="endpoint-value">' + esc(modelUrl) + '</span></div>' +
      '<div class="endpoint-item"><span class="endpoint-label">额度 URL</span><span class="endpoint-value">' + (endpoint.quotaUrl ? esc(endpoint.quotaUrl) : "未配置") + '</span></div>' +
      '<div class="endpoint-item"><span class="endpoint-label">额度解析</span><span class="endpoint-value plain">' + (endpoint.quotaFormat ? "自定义 · " + esc(quotaFormatKeys.join(" / ")) : "未配置（原文输出）") + '</span></div>' +
      (overrides ? '<div class="endpoint-item endpoint-item-wide"><span class="endpoint-label">协议 BASE URL 覆盖</span><span class="endpoint-value">' + esc(overrides) + '</span></div>' : "") +
      '</div>';
  })() : "";

  const catalogNotice = p.catalogErr
    ? '<div class="notice notice-error" role="alert">' + icon("alert", 15) + '<div><span class="notice-title">目录刷新失败</span>' + esc(p.catalogErr) + '</div></div>'
    : "";
  const credNotice = credText[p.name]
    ? '<div class="notice notice-info" role="status">' + icon("info", 15) + '<div>' + esc(credText[p.name]) + '</div></div>'
    : "";

  let listHtml;
  if (shown.length) {
    listHtml = shown.map((m) => modelRow(p, m)).join("");
  } else {
    let title, sub, actions;
    if (noModels) {
      title = "该渠道暂无模型";
      sub = "可以点击上方「刷新目录」，或检查端点配置后重试。";
      actions = "";
    } else if (query && onlyEnabled) {
      title = "没有同时匹配且已启用的模型";
      sub = "当前搜索 “" + esc(query) + "” 并开启了「只显示已启用」。";
      actions = '<button class="btn btn-small" data-action="clear-search">清除搜索</button>' +
        '<button class="btn btn-small" data-action="clear-enabled-filter">显示全部模型</button>';
    } else if (query) {
      title = "没有匹配的模型";
      sub = "没有找到与 “" + esc(query) + "” 匹配的模型。";
      actions = '<button class="btn btn-small" data-action="clear-search">清除搜索</button>';
    } else {
      title = "该渠道还没有已启用的模型";
      sub = "关闭「只显示已启用」后可勾选要启用的模型，或点击上方「全部启用」。";
      actions = '<button class="btn btn-small" data-action="clear-enabled-filter">显示全部模型</button>' +
        '<button class="btn btn-small btn-primary" data-action="all" data-provider="' + esc(p.name) + '">全部启用</button>';
    }
    listHtml = '<div class="empty">' +
      '<div class="empty-icon">' + icon("layers", 18) + '</div>' +
      '<div class="empty-title">' + title + '</div>' +
      '<div class="empty-sub">' + sub + '</div>' +
      (actions ? '<div class="empty-actions">' + actions + '</div>' : "") +
      '</div>';
  }
  const moreBtn = remaining > 0
    ? '<div class="load-more"><button class="btn" data-action="show-more">显示更多（还有 ' + remaining + ' 个）</button></div>'
    : "";

  return '<section class="card provider-card" aria-label="' + esc(p.name) + ' 渠道">' +
    '<div class="card-head">' +
    '<div class="p-avatar" aria-hidden="true">' + esc(initial) + '</div>' +
    '<div class="p-identity">' +
    '<div class="p-name-row"><span class="p-name">' + esc(p.name) + '</span>' +
    '<span class="chip' + (p.enabled ? ' chip-accent' : ' chip-muted') + '">' + (p.enabled ? '已启用' : '已停用') + '</span>' +
    '</div>' +
    '<div class="p-sub"><span>' + esc(typeLabel) + '</span>' + keyEnvs + keyChip +
    '<span class="chip chip-muted">已启用 ' + enabledCount + ' / ' + all.length + '</span></div>' +
    '<div class="p-progress" role="img" aria-label="已启用 ' + enabledCount + ' 个，共 ' + all.length + ' 个模型，' + progressPct + '%"><span style="width:' + progressPct + '%"></span></div>' +
    '</div>' +
    '<span class="spacer"></span>' +
    '<label class="switch" title="启用或停用整个渠道"><input type="checkbox" data-action="provider-enabled" data-provider="' + esc(p.name) + '" aria-label="启用渠道 ' + esc(p.name) + '" ' + (p.enabled ? "checked" : "") + ' /><span class="switch-track" aria-hidden="true"></span><span class="switch-text">渠道启用</span></label>' +
    '</div>' +
    cardActions +
    keyRow + endpointPanel + catalogNotice + credNotice +
    '<div class="model-section">' +
    (shown.length ? '<div class="model-list">' + listHtml + '</div>' : listHtml) +
    moreBtn +
    '</div>' +
    '</section>';
}
function providerTab(p, index) {
  const all = p.models || [];
  const enabled = enabledCountOf(p);
  const selected = p.name === activeProvider && activeView === "providers";
  const type = providerTypeLabel(p);
  const label = p.name + "，" + (p.enabled ? "已启用" : "已停用") + "，已启用 " + enabled + " / 共 " + all.length + " 个模型";
  return '<button type="button" role="tab" id="provider-tab-' + index + '" class="provider-tab' + (selected ? ' is-active' : '') + (p.enabled ? '' : ' is-off') + '" aria-selected="' + (selected ? 'true' : 'false') + '" aria-controls="providerPanel" tabindex="' + (selected ? '0' : '-1') + '" data-action="select-provider" data-provider="' + esc(p.name) + '" aria-label="' + esc(label) + '" title="' + esc(label) + '">' +
    '<span class="tab-dot" aria-hidden="true"></span>' +
    '<span class="tab-info"><span class="tab-name">' + esc(p.name) + '</span><span class="tab-type">' + esc(type) + (p.enabled ? '' : ' · <span class="tab-off-dot">已停用</span>') + '</span></span>' +
    '<span class="tab-count" title="已启用 / 总数">' + enabled + '/' + all.length + '</span>' +
    '</button>';
}
function selectProvider(name) {
  const st = stateCache;
  if (!st || !(st.providers || []).some((p) => p.name === name)) return;
  activeView = "providers";
  activeProvider = name;
  Object.keys(keyVisible).forEach((k) => delete keyVisible[k]);
  searchText = providerSearchText[name] || "";
  const searchInput = document.getElementById("searchInput");
  if (searchInput) searchInput.value = searchText;
  modelLimit = MODEL_PAGE;
  try { localStorage.setItem("providerGateway.activeProvider", name); } catch (e) {}
  render(st);
  const panel = document.getElementById("providersEl");
  if (panel) panel.scrollTop = 0;
  const tab = document.querySelector('#providerTabs [aria-selected="true"]');
  if (tab) tab.focus({ preventScroll: true });
}
function clearProviderSearch() {
  searchText = "";
  const active = stateCache && (stateCache.providers || []).find((p) => p.name === activeProvider);
  if (active) providerSearchText[activeProvider] = "";
  modelLimit = MODEL_PAGE;
  const input = document.getElementById("searchInput");
  if (input) input.value = "";
  render(stateCache);
  if (input) input.focus();
}
function updateFilterActions(p) {
  const el = document.getElementById("filterActions");
  if (!el) return;
  const query = p ? (providerSearchText[p.name] || "").trim() : "";
  if (!p || !query) { el.innerHTML = ""; return; }
  const matches = providerSearchMatches(p);
  if (!matches.length) { el.innerHTML = ""; return; }
  const enabledCount = enabledCountOf(p);
  const allMatchedEnabled = matches.every((m) => m.enabled);
  const onlyDisabled = allMatchedEnabled && enabledCount === matches.length;
  el.innerHTML =
    '<button class="btn btn-small" data-action="enable-filtered" data-provider="' + esc(p.name) + '" aria-label="启用 ' + esc(p.name) + ' 的 ' + matches.length + ' 个筛选结果" title="只新增启用当前搜索匹配的模型，不影响其它已启用模型"' + (allMatchedEnabled ? " disabled" : "") + '>启用筛选结果</button>' +
    '<button class="btn btn-small" data-action="only-filtered" data-provider="' + esc(p.name) + '" aria-label="只启用 ' + esc(p.name) + ' 的 ' + matches.length + ' 个筛选结果，停用该渠道其它模型" title="停用该渠道其它模型，只保留当前搜索匹配的模型"' + (onlyDisabled ? " disabled" : "") + '>只启用筛选结果</button>';
}
function fmtBytes(n) {
  if (!n) return "0 B";
  if (n >= 1048576) return (n / 1048576).toFixed(2) + " MB";
  if (n >= 1024) return (n / 1024).toFixed(1) + " KB";
  return n + " B";
}
function tomlPathLiteral(path) {
  const s = String(path == null ? "" : path);
  // 优先用 TOML 单引号字面量，Windows 反斜杠无需转义，展示值与路径输入框一致。
  if (s && !s.includes("'") && !/[\r\n]/.test(s)) return "'" + s + "'";
  return '"' + s.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\r/g, "\\r").replace(/\n/g, "\\n") + '"';
}
function tomlBasicString(value) {
  const s = String(value == null ? "" : value);
  return '"' + s.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\r/g, "\\r").replace(/\n/g, "\\n") + '"';
}
function firstEnabledModel(st) {
  if (!st) return "";
  for (const p of (st.providers || [])) {
    for (const m of (p.models || [])) {
      if (m.enabled) return m.publicId || (p.name + "/" + m.id);
    }
  }
  return "";
}
function codexCatalogPathForGuide(pathValue) {
  const raw = String(pathValue == null ? "" : pathValue).trim();
  if (raw) return raw;
  const codex = ((stateCache && stateCache.harnesses) || []).find((h) => h.id === "codex");
  return codex && codex.defaultPath ? codex.defaultPath : "";
}
function codexConfigGuideContent(pathValue) {
  const catalog = codexCatalogPathForGuide(pathValue);
  const baseUrl = (stateCache && stateCache.apiBase) || "http://127.0.0.1:11435/v1";
  const gatewayKeySet = Boolean(stateCache && stateCache.gatewayKeySet);
  const model = firstEnabledModel(stateCache) || "provider/model";
  const lines = [
    'model_provider = "provider-gateway"',
    'model_catalog_json = ' + tomlPathLiteral(catalog),
    'model = ' + tomlBasicString(model),
    '',
    '[model_providers.provider-gateway]',
    'name = "Provider Gateway"',
    'base_url = ' + tomlBasicString(baseUrl),
    'wire_api = "responses"',
  ];
  if (gatewayKeySet) lines.push('http_headers = { Authorization = "Bearer <网关 key>" }');
  lines.push('', '[desktop]', 'enabled-reasoning-efforts = ["low", "medium", "high", "xhigh", "ultra", "max"]');
  const note = gatewayKeySet
    ? "把 <网关 key> 换成网关密钥（网关设置中可重新设置），重启 Codex 即可在模型列表中选择导出的模型。"
    : "网关当前未设置密钥，无需 http_headers；重启 Codex 即可在模型列表中选择导出的模型。";
  return { snippet: lines.join("\n"), note };
}
function harnessCodexGuide(h, pathValue) {
  const guide = codexConfigGuideContent(pathValue);
  const configPath = h.configPath || "config.toml";
  return '<div class="harness-config-guide">' +
    '<div class="harness-config-head"><span>Codex 配置（' + esc(configPath) + '）</span>' +
      '<button type="button" class="btn btn-small btn-ghost" data-action="copy-text" data-copy="' + esc(guide.snippet) + '" title="复制配置">' + icon("copy", 13) + '<span>复制</span></button>' +
    '</div>' +
    '<pre class="harness-config-code"><code>' + esc(guide.snippet) + '</code></pre>' +
    '<p class="harness-config-note">' + esc(guide.note) + '</p>' +
  '</div>';
}
function updateHarnessCodexGuide(card, pathValue) {
  if (!card || card.getAttribute("data-harness") !== "codex") return;
  const guide = codexConfigGuideContent(pathValue);
  const code = card.querySelector(".harness-config-code code");
  if (code) code.textContent = guide.snippet;
  const note = card.querySelector(".harness-config-note");
  if (note) note.textContent = guide.note;
  const copy = card.querySelector('.harness-config-head [data-action="copy-text"]');
  if (copy) copy.setAttribute("data-copy", guide.snippet);
}
function harnessCard(h) {
  const id = h.id;
  const pathValue = Object.prototype.hasOwnProperty.call(exportPaths, id) ? exportPaths[id] : (h.defaultPath || "");
  const result = exportResults[id];
  const count = h.modelCount || 0;
  const disabled = count === 0;
  const resultHtml = result
    ? '<div class="export-result ' + (result.ok ? 'is-ok' : 'is-error') + '" role="' + (result.ok ? 'status' : 'alert') + '">' + icon(result.ok ? 'check' : 'alert', 14) + '<span>' + esc(result.msg) + '</span></div>'
    : '';
  const configGuide = id === "codex" ? harnessCodexGuide(h, pathValue) : '';
  return '<article class="card harness-card" data-harness="' + esc(id) + '" aria-labelledby="harness-title-' + esc(id) + '">' +
    '<div class="harness-card-head">' +
      '<div class="harness-icon" aria-hidden="true">' + icon("download", 18) + '</div>' +
      '<div class="harness-identity">' +
        '<div class="harness-title-row">' +
          '<h2 id="harness-title-' + esc(id) + '">' + esc(h.name || id) + '</h2>' +
          '<span class="chip chip-info">' + esc(h.format || '') + '</span>' +
          '<span class="chip ' + (count ? 'chip-accent' : 'chip-muted') + '">已启用 ' + count + ' 个模型</span>' +
        '</div>' +
        '<div class="harness-file">' + esc(h.fileName || '') + '</div>' +
      '</div>' +
    '</div>' +
    '<div class="harness-body">' +
      '<p class="harness-desc">' + esc(h.description || '') + '</p>' +
      '<label class="harness-field" for="harness-path-' + esc(id) + '"><span>导出路径</span>' +
        '<input id="harness-path-' + esc(id) + '" type="text" spellcheck="false" autocomplete="off" data-harness-path="' + esc(id) + '" value="' + esc(pathValue) + '" placeholder="' + esc(h.defaultPath || '') + '" />' +
      '</label>' +
      configGuide +
      '<p class="harness-hint">' + icon("info", 13) + '<span>' + esc(h.hint || '') + '</span></p>' +
      '<div class="harness-footer">' +
        '<div class="harness-actions">' +
          '<button type="button" class="btn btn-primary" data-action="export-harness" data-harness="' + esc(id) + '"' + (disabled ? ' disabled' : '') + '>' + icon("download", 14) + '<span>' + (disabled ? '没有已启用的模型' : '导出文件') + '</span></button>' +
        '</div>' +
        '<div class="export-result-slot" aria-live="polite">' + resultHtml + '</div>' +
      '</div>' +
    '</div>' +
  '</article>';
}
function renderHarnesses(st) {
  const harnesses = st.harnesses || [];
  const count = st.enabledCount || 0;
  const summary = document.getElementById("exportEnabledSummary");
  if (summary) summary.textContent = "已启用 " + count + " 个模型";
  const sidebarCount = document.getElementById("exportEnabledCount");
  if (sidebarCount) sidebarCount.textContent = String(count);
  const tabs = document.getElementById("harnessTabs");
  const cards = document.getElementById("harnessCards");
  if (!cards) return;
  if (!harnesses.length) {
    if (tabs) tabs.innerHTML = "";
    cards.innerHTML = '<div class="empty empty-card"><div class="empty-icon">' + icon("download", 18) + '</div><div class="empty-title">暂无可导出的 harness</div><div class="empty-sub">后端注册导出器后会显示在这里。</div></div>';
    return;
  }
  if (!harnesses.some((h) => h.id === activeHarness)) activeHarness = harnesses[0].id;
  if (tabs) {
    tabs.innerHTML = harnesses.map((h) =>
      '<button type="button" class="harness-tab' + (h.id === activeHarness ? ' is-active' : '') + '" role="tab" ' +
      'aria-selected="' + (h.id === activeHarness ? 'true' : 'false') + '" data-action="harness-tab" data-harness="' + esc(h.id) + '">' +
      esc(h.name || h.id) + '</button>'
    ).join("");
  }
  const current = harnesses.find((h) => h.id === activeHarness) || harnesses[0];
  cards.innerHTML = harnessCard(current);
}
function quotaChip(q) {
  if (!q) return "";
  if (q.status === "ok") return '<span class="chip chip-success" title="' + esc(q.summary || q.error || "") + '">额度可用</span>';
  if (q.status === "error") return '<span class="chip chip-danger" title="' + esc(q.error || "") + '">额度异常</span>';
  return "";
}
function fmtQuotaTime(s) {
  if (!s) return "尚未刷新";
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  return d.toLocaleTimeString();
}
function quotaCard(p) {
  const q = p.quota || { status: "loading" };
  const statusMap = {
    ok: ["正常", "chip-success"],
    error: ["查询失败", "chip-danger"],
    unsupported: ["不支持", "chip-muted"],
    loading: ["查询中…", "chip-muted"],
  };
  const [statusText, statusClass] = statusMap[q.status] || [q.status || "未知", "chip-muted"];
  const metrics = q.metrics || [];
  let body;
  if (metrics.length) {
    body = '<div class="quota-metrics">' + metrics.map((m) => {
      const pct = typeof m.percent === "number" ? Math.max(0, Math.min(100, m.percent)) : null;
      const bar = pct !== null
        ? '<div class="quota-bar" role="img" aria-label="已用 ' + Math.round(pct) + '%"><span style="width:' + pct + '%"></span></div>'
        : "";
      return '<div class="quota-metric">' +
        '<div class="quota-metric-top"><span class="quota-metric-label">' + esc(m.label || m.kind) + '</span>' +
        '<b class="quota-metric-text">' + esc(m.text) + '</b></div>' +
        bar +
        (m.resetsAt ? '<div class="quota-metric-sub">重置：' + esc(m.resetsAt) + '</div>' : "") +
        (m.detail ? '<div class="quota-metric-sub">' + esc(m.detail) + '</div>' : "") +
        '</div>';
    }).join("") + '</div>';
  } else if (q.status === "ok") {
    body = '<div class="quota-metric"><b class="quota-metric-text">' + esc(q.summary || "HTTP 200（无明细）") + '</b></div>';
  } else if (q.status === "error") {
    body = '<div class="quota-error">' + esc(q.error || "额度查询失败") + '</div>';
  } else if (q.status === "unsupported") {
    body = '<div class="quota-unsupported">' + esc(q.error || "该渠道没有配置额度接口") + '</div>';
  } else {
    body = '<div class="quota-unsupported">正在查询额度…</div>';
  }
  const values = q.values ? Object.entries(q.values).slice(0, 8) : [];
  const valuesHtml = values.length
    ? '<div class="quota-values">' + values.map(([k, v]) => '<span class="chip chip-code">' + esc(k) + ": " + esc(typeof v === "object" ? JSON.stringify(v) : v) + '</span>').join("") + '</div>'
    : "";
  return '<article class="card quota-card" aria-label="' + esc(p.name) + ' 额度">' +
    '<div class="quota-card-head"><div><div class="quota-provider">' + esc(p.name) + '</div>' +
    '<div class="quota-type">' + esc(p.label || providerTypeLabel(p)) + ' · ' + esc(q.kind || p.type) + '</div></div>' +
    '<span class="chip ' + statusClass + '">' + esc(statusText) + '</span></div>' +
    body + valuesHtml +
    '<div class="quota-card-foot"><span>' + (p.enabled ? "渠道已启用" : "渠道已停用") + '</span>' +
    '<button class="btn btn-small btn-ghost" data-action="select-provider" data-provider="' + esc(p.name) + '">管理渠道</button></div>' +
    '</article>';
}
function presetCard(pr) {
  const done = pr.added;
  return '<div class="preset-card' + (done ? ' is-added' : '') + '">' +
    '<div class="preset-info"><div class="preset-name">' + esc(pr.label || pr.name) +
    (done ? '<span class="chip chip-success">已添加</span>' : '') + '</div>' +
    '<div class="preset-desc">' + esc(pr.description || "") + '</div></div>' +
    (done ? '' : '<button class="btn btn-small btn-primary" data-action="add-preset" data-preset="' + esc(pr.name) + '">一键启用</button>') +
    '</div>';
}
function renderQuotas(st) {
  const providers = st.providers || [];
  const grid = document.getElementById("quotaGrid");
  if (grid) grid.innerHTML = providers.map(quotaCard).join("");
  const presetsEl = document.getElementById("presetCards");
  if (presetsEl) {
    const pending = (st.presets || []).filter((pr) => !pr.added);
    presetsEl.innerHTML = pending.length ? pending.map(presetCard).join("") : "";
    presetsEl.classList.toggle("hidden", !pending.length);
  }
  const okCount = providers.filter((p) => p.quota && p.quota.status === "ok").length;
  const countEl = document.getElementById("quotaOkCount");
  if (countEl) countEl.textContent = String(okCount);
  const updatedEl = document.getElementById("quotaUpdatedText");
  if (updatedEl) updatedEl.textContent = "更新于 " + fmtQuotaTime(st.quotaUpdatedAt);
}
function applyViewVisibility() {
  const isExports = activeView === "exports";
  const isQuotas = activeView === "quotas";
  const providersEl = document.getElementById("providersEl");
  const exportsEl = document.getElementById("harnessExports");
  const quotasEl = document.getElementById("quotaView");
  if (providersEl) providersEl.classList.toggle("hidden", isExports || isQuotas);
  if (exportsEl) exportsEl.classList.toggle("hidden", !isExports);
  if (quotasEl) quotasEl.classList.toggle("hidden", !isQuotas);
  for (const [id, view] of [["btnOpenExports", "exports"], ["btnOpenQuotas", "quotas"]]) {
    const btn = document.getElementById(id);
    if (btn) {
      btn.classList.toggle("is-active", activeView === view);
      if (activeView === view) btn.setAttribute("aria-current", "page");
      else btn.removeAttribute("aria-current");
    }
  }
}
async function exportHarness(id, button) {
  const card = button.closest(".harness-card");
  const input = card ? card.querySelector("[data-harness-path]") : null;
  const path = input ? input.value.trim() : "";
  if (input) exportPaths[id] = input.value;
  if (button) button.disabled = true;
  try {
    const res = await api().ExportHarness(id, path);
    exportPaths[id] = res.path || path;
    exportResults[id] = { ok: true, msg: "已导出 " + res.modelCount + " 个模型（" + fmtBytes(res.bytes) + "）→ " + res.path };
  } catch (e) {
    exportResults[id] = { ok: false, msg: "导出失败: " + (e && e.message ? e.message : e) };
  }
  await refresh();
}
function render(st) {
  if (!st) return;
  const providers = st.providers || [];
  applyViewVisibility();
  renderHarnesses(st);
  renderQuotas(st);
  document.getElementById("statsText").textContent = providers.length + " 个渠道 · 已启用 " + st.enabledCount + " / " + st.totalCount + " 个模型";
  const providerCountText = document.getElementById("providerCountText");
  if (providerCountText) providerCountText.textContent = "共 " + providers.length + " 个";
  const apiBaseText = document.getElementById("apiBaseText");
  if (apiBaseText) {
    apiBaseText.textContent = st.apiBase || "";
    apiBaseText.title = st.apiBase || "";
  }
  const gatewayStatus = document.getElementById("gatewayStatus");
  const gatewayStatusBadge = document.getElementById("gatewayStatusBadge");
  const gatewayStatusText = st.running ? "网关运行中" : "网关未启动";
  if (gatewayStatus.textContent !== gatewayStatusText) gatewayStatus.textContent = gatewayStatusText;
  if (gatewayStatusBadge) {
    gatewayStatusBadge.classList.toggle("is-running", !!st.running);
    gatewayStatusBadge.classList.toggle("is-stopped", !st.running);
  }
  const btn = document.getElementById("btnToggleGateway");
  btn.textContent = st.running ? "停止网关" : "启动网关";
  btn.className = "btn " + (st.running ? "btn-danger" : "btn-primary");
  btn.setAttribute("aria-label", st.running ? "停止网关（网关运行中）" : "启动网关（网关未启动）");
  btn.title = st.running ? "网关运行中，点击停止" : "网关未启动，点击启动";
  const listenInput = document.getElementById("listenInput");
  if (listenInput && document.activeElement !== listenInput) listenInput.value = st.listen;
  const keyInput = document.getElementById("keyInput");
  if (keyInput && document.activeElement !== keyInput) keyInput.placeholder = st.gatewayKeySet ? "已设置（保存空值=清除）" : "未设置，建议填写";
  const errEl = document.getElementById("serveErr");
  if (st.serveErr) { errEl.textContent = "网关错误: " + st.serveErr; errEl.classList.remove("hidden"); }
  else errEl.classList.add("hidden");
  let footerText = "配置文件: " + st.configPath;
  if (st.codexCatalogCount > 0) footerText += " · Codex 模型目录 " + st.codexCatalogCount + " 个（自动同步）";
  if (st.codexCatalogErr) footerText += " · Codex 模型目录同步失败: " + st.codexCatalogErr;
  document.getElementById("configPathText").textContent = footerText;

  let activeIndex = providers.findIndex((p) => p.name === activeProvider);
  if (activeIndex < 0) {
    activeIndex = providers.length ? 0 : -1;
    activeProvider = activeIndex >= 0 ? providers[activeIndex].name : "";
  }
  searchText = providerSearchText[activeProvider] || "";
  const searchInput = document.getElementById("searchInput");
  if (searchInput) {
    if (document.activeElement !== searchInput) searchInput.value = searchText;
    searchInput.placeholder = activeProvider ? "搜索 " + activeProvider + " 的模型名…" : "搜索模型名…";
    searchInput.setAttribute("aria-label", activeProvider ? "搜索 " + activeProvider + " 的模型" : "搜索模型");
  }
  const clearBtn = document.getElementById("btnClearSearch");
  if (clearBtn) clearBtn.classList.toggle("hidden", !searchText);
  const toggle = document.getElementById("enabledOnlyToggle");
  if (toggle) toggle.checked = onlyEnabled;
  const active = activeIndex >= 0 ? providers[activeIndex] : null;
  const summaryEl = document.getElementById("modelSummaryText");
  if (summaryEl) {
    if (!active) {
      summaryEl.textContent = "";
    } else {
      const total = (active.models || []).length;
      const enabledCount = enabledCountOf(active);
      const query = (providerSearchText[active.name] || "").trim();
      const visibleCount = providerVisibleModels(active).length;
      const parts = [];
      if (query) parts.push("搜索 “" + esc(query) + "”");
      if (onlyEnabled) parts.push("仅已启用");
      if (query || onlyEnabled) parts.push("匹配 <b>" + visibleCount + "</b> 个");
      else parts.push("共 <b>" + total + "</b> 个模型");
      if (query || onlyEnabled) parts.push("已启用 <b>" + enabledCount + "</b> / " + total);
      summaryEl.innerHTML = parts.join(" · ");
    }
  }
  updateFilterActions(active);
  document.getElementById("providerTabs").innerHTML = providers.map(providerTab).join("");
  const panel = document.getElementById("providerPanel");
  if (activeIndex >= 0) {
    panel.innerHTML = providerCard(active);
    panel.setAttribute("aria-labelledby", "provider-tab-" + activeIndex);
    loadProviderKeyInput(active);
  } else {
    panel.innerHTML = '<div class="empty empty-card"><div class="empty-icon">' + icon("layers", 18) + '</div><div class="empty-title">没有可用的渠道</div><div class="empty-sub">点击左侧「添加自定义端点」接入一个 API 端点。</div></div>';
    panel.removeAttribute("aria-labelledby");
  }
}
function setEndpointError(message) {
  const el = document.getElementById("epError");
  if (!message) { el.textContent = ""; el.classList.add("hidden"); return; }
  el.textContent = message;
  el.classList.remove("hidden");
}
function quotaFormatFromForm() {
  const raw = document.getElementById("epQuotaFormat").value.trim();
  if (!raw) return null;
  let parsed;
  try { parsed = JSON.parse(raw); }
  catch (e) { throw new Error("额度解析格式不是合法 JSON：" + (e && e.message ? e.message : e)); }
  if (parsed === null) return null;
  if (Array.isArray(parsed) || typeof parsed !== "object") throw new Error("额度解析格式必须是一个 JSON 对象");
  return parsed;
}
function endpointInputFromForm() {
  const protocolURLs = {};
  const pairs = [["openai", "epUrlOpenai"], ["anthropic", "epUrlAnthropic"], ["responses", "epUrlResponses"]];
  for (const [proto, id] of pairs) {
    const value = document.getElementById(id).value.trim();
    if (value) protocolURLs[proto] = value;
  }
  return {
    baseUrl: document.getElementById("epBaseUrl").value.trim(),
    protocols: Array.from(document.querySelectorAll('input[name="epProtocol"]:checked')).map((el) => el.value),
    protocolUrls: protocolURLs,
    modelsUrl: document.getElementById("epModelsUrl").value.trim(),
    quotaUrl: document.getElementById("epQuotaUrl").value.trim(),
    quotaFormat: null,
  };
}
function syncProtocolOptionState() {
  document.querySelectorAll(".protocol-option").forEach((label) => {
    const cb = label.querySelector('input[name="epProtocol"]');
    if (cb) label.classList.toggle("is-checked", cb.checked);
  });
}
function openEndpointDialog(provider) {
  endpointEditingName = provider ? provider.name : null;
  const ep = provider && provider.endpoint ? provider.endpoint : null;
  document.getElementById("endpointDialogTitle").textContent = provider ? "编辑自定义 API 端点" : "添加自定义 API 端点";
  document.getElementById("btnEndpointSave").textContent = provider ? "保存修改" : "添加端点";
  const nameInput = document.getElementById("epName");
  nameInput.value = provider ? provider.name : "";
  nameInput.disabled = Boolean(provider);
  document.getElementById("epKeyRow").classList.toggle("hidden", Boolean(provider));
  document.getElementById("epKey").value = "";
  const selected = ep ? (ep.protocols || []) : ["openai"];
  document.querySelectorAll('input[name="epProtocol"]').forEach((el) => { el.checked = selected.includes(el.value); });
  syncProtocolOptionState();
  document.getElementById("epBaseUrl").value = ep ? (ep.baseUrl || "") : "";
  const urls = (ep && ep.protocolUrls) || {};
  document.getElementById("epUrlOpenai").value = urls.openai || "";
  document.getElementById("epUrlAnthropic").value = urls.anthropic || "";
  document.getElementById("epUrlResponses").value = urls.responses || "";
  document.getElementById("epModelsUrl").value = ep ? (ep.modelsUrl || "") : "";
  document.getElementById("epQuotaUrl").value = ep ? (ep.quotaUrl || "") : "";
  document.getElementById("epQuotaFormat").value = ep && ep.quotaFormat ? JSON.stringify(ep.quotaFormat, null, 2) : "";
  setEndpointError("");
  const dialog = document.getElementById("endpointDialog");
  if (!dialog.open) dialog.showModal();
  (provider ? document.getElementById("epBaseUrl") : nameInput).focus();
}
function closeEndpointDialog() {
  const dialog = document.getElementById("endpointDialog");
  if (dialog.open) dialog.close();
}
async function submitEndpointForm(ev) {
  ev.preventDefault();
  const editing = endpointEditingName;
  const name = document.getElementById("epName").value.trim();
  const input = endpointInputFromForm();
  if (!name) { setEndpointError("请填写渠道名称"); return; }
  if (!input.protocols.length) { setEndpointError("至少选择一种支持协议"); return; }
  if (!input.baseUrl) { setEndpointError("请填写统一 Base URL"); return; }
  try { input.quotaFormat = quotaFormatFromForm(); }
  catch (e) { setEndpointError(e.message); return; }
  if (!editing) input.apiKey = document.getElementById("epKey").value.trim();
  const btn = document.getElementById("btnEndpointSave");
  btn.disabled = true;
  setEndpointError("");
  try {
    if (editing) await api().UpdateCustomEndpoint(editing, input);
    else await api().AddCustomEndpoint(name, input);
    closeEndpointDialog();
    activeView = "providers";
    activeProvider = editing || name;
    try { localStorage.setItem("providerGateway.activeProvider", activeProvider); } catch (e) {}
    providerSearchText[activeProvider] = "";
    searchText = "";
    modelLimit = MODEL_PAGE;
    await refresh();
  } catch (e) {
    setEndpointError("保存失败: " + (e && e.message ? e.message : e));
  } finally {
    btn.disabled = false;
  }
}
function bindEndpointDialog() {
  document.getElementById("btnAddEndpoint").addEventListener("click", () => openEndpointDialog(null));
  document.getElementById("btnEndpointClose").addEventListener("click", closeEndpointDialog);
  document.getElementById("btnEndpointCancel").addEventListener("click", closeEndpointDialog);
  document.getElementById("endpointForm").addEventListener("submit", submitEndpointForm);
  document.querySelectorAll('input[name="epProtocol"]').forEach((el) => el.addEventListener("change", syncProtocolOptionState));
  document.getElementById("endpointDialog").addEventListener("click", (ev) => {
    if (ev.target === ev.currentTarget) closeEndpointDialog();
  });
}
async function copyText(text, btn) {
  try { await api().CopyText(text); }
  catch (e) { try { await navigator.clipboard.writeText(text); } catch (e2) { alert(text); return; } }
  if (!btn) return;
  if (!btn.dataset.originalHtml) {
    btn.dataset.originalHtml = btn.innerHTML;
    btn.dataset.originalTitle = btn.title || "";
    btn.dataset.originalAria = btn.getAttribute("aria-label") || "";
  }
  if (btn.classList.contains("btn-icon")) {
    btn.innerHTML = icon("check", 14);
    btn.title = "已复制";
    btn.setAttribute("aria-label", "已复制");
  } else {
    btn.textContent = "已复制";
    btn.setAttribute("aria-label", "已复制");
  }
  window.clearTimeout(btn._copyTimer);
  btn._copyTimer = window.setTimeout(() => {
    btn.innerHTML = btn.dataset.originalHtml || "";
    btn.title = btn.dataset.originalTitle || "";
    btn.setAttribute("aria-label", btn.dataset.originalAria || "");
    delete btn.dataset.originalHtml;
    delete btn.dataset.originalTitle;
    delete btn.dataset.originalAria;
  }, 1200);
}
async function onActionClick(ev) {
  const el = ev.target.closest("[data-action]");
  if (!el) return;
  const action = el.getAttribute("data-action");
  const provider = el.getAttribute("data-provider");
  if (action === "select-provider") { selectProvider(provider); return; }
  if (action === "add-preset") {
    const name = el.getAttribute("data-preset");
    el.disabled = true;
    try {
      await api().AddBuiltinProvider(name);
      await refresh();
      selectProvider(name);
      try { credText[name] = "已按内置预设启用 " + name + "（协议、目录与额度配置已自动内置）"; } catch (e) {}
    } catch (e) { alert("启用内置 Provider 失败: " + e); el.disabled = false; }
    return;
  }
  if (action === "show-more") { modelLimit += MODEL_PAGE; render(stateCache); return; }
  if (action === "clear-search") { clearProviderSearch(); return; }
  if (action === "clear-enabled-filter") {
    onlyEnabled = false;
    try { localStorage.setItem("providerGateway.onlyEnabled", "0"); } catch (e) {}
    modelLimit = MODEL_PAGE;
    render(stateCache);
    const toggle = document.getElementById("enabledOnlyToggle");
    if (toggle) toggle.focus({ preventScroll: true });
    return;
  }
  if (action === "enable-filtered" || action === "only-filtered") {
    const st = stateCache;
    const p = st && (st.providers || []).find((x) => x.name === provider);
    if (!p) return;
    const all = p.models || [];
    const matches = providerSearchMatches(p);
    if (!matches.length) return;
    const matchIds = new Set(matches.map((m) => m.id));
    let ids;
    if (action === "only-filtered") {
      const otherCount = all.length - matches.length;
      if (otherCount > 0 && !window.confirm("将在 " + p.name + " 中只启用当前搜索匹配的 " + matches.length + " 个模型，并停用其余 " + otherCount + " 个模型。继续？")) return;
      ids = matches.map((m) => m.id);
    } else {
      ids = all.filter((m) => m.enabled || matchIds.has(m.id)).map((m) => m.id);
    }
    try {
      await api().SetEnabledModels(provider, ids);
      credText[provider] = action === "only-filtered" ? "已只启用 " + matches.length + " 个搜索匹配模型" : "已启用 " + matches.length + " 个搜索匹配模型";
    } catch (e) {
      credText[provider] = "启用失败: " + e;
    }
    await refresh();
    return;
  }
  if (action === "copy-model") copyText(el.getAttribute("data-model"), el);
  else if (action === "all") call(() => api().SetAllModelsEnabled(provider, true));
  else if (action === "none") call(() => api().SetAllModelsEnabled(provider, false));
  else if (action === "refresh-catalog") {
    el.disabled = true;
    try {
      const n = await api().RefreshCatalog(provider);
      credText[provider] = "模型目录已刷新" + (typeof n === "number" ? "（" + n + " 个模型）" : "");
    } catch (e) {
      credText[provider] = "刷新失败: " + (e && e.message ? e.message : e);
    }
    el.disabled = false;
    await refresh();
  } else if (action === "check-cred") {
    try { credText[provider] = await api().CheckCredential(provider); }
    catch (e) { credText[provider] = "登录态异常: " + (e && e.message ? e.message : e); }
    render(stateCache);
  } else if (action === "edit-custom-endpoint") {
    const p = stateCache && (stateCache.providers || []).find((x) => x.name === provider);
    if (p) openEndpointDialog(p);
  } else if (action === "delete-custom-endpoint") {
    if (!window.confirm("删除自定义端点 " + provider + "？其模型与 URL 配置一并移除。")) return;
    try { await api().DeleteCustomEndpoint(provider); }
    catch (e) { alert("删除失败: " + e); return; }
    if (activeProvider === provider) activeProvider = "";
    delete providerSearchText[provider];
    try { localStorage.removeItem("providerGateway.activeProvider"); } catch (e) {}
    await refresh();
  } else if (action === "toggle-provider-key") {
    const card = el.closest("section");
    const input = card ? card.querySelector("input[data-provider-key]") : null;
    const providerState = stateCache && (stateCache.providers || []).find((x) => x.name === provider);
    if (!input) return;
    const show = input.type === "password";
    if (show && !input.value && !input.dataset.keyLoaded && providerState && providerState.apiKeySet) {
      try {
        const key = await api().GetProviderAPIKey(provider);
        if (!document.body.contains(input)) return;
        input.value = key;
        input.dataset.keyLoaded = "1";
      } catch (e) {
        credText[provider] = "读取上游密钥失败: " + (e && e.message ? e.message : e);
        render(stateCache);
        return;
      }
    }
    keyVisible[provider] = show;
    input.type = show ? "text" : "password";
    updateKeyToggleButton(el, provider, show);
    input.focus();
  } else if (action === "set-provider-key") {
    const card = el.closest("section");
    const input = card ? card.querySelector("input[data-provider-key]") : null;
    let value = input ? input.value.trim() : "";
    if (input && !value && !input.dataset.keyLoaded) {
      const providerState = stateCache && (stateCache.providers || []).find((x) => x.name === provider);
      if (providerState && providerState.apiKeySet) {
        try {
          input.value = await api().GetProviderAPIKey(provider);
          input.dataset.keyLoaded = "1";
          value = input.value.trim();
        } catch (e) {
          credText[provider] = "读取上游密钥失败: " + (e && e.message ? e.message : e);
          render(stateCache);
          return;
        }
      }
    }
    try {
      await api().SetProviderAPIKey(provider, value);
      delete keyVisible[provider];
      if (input) input.value = "";
      await refresh();
      const updated = stateCache && (stateCache.providers || []).find((x) => x.name === provider);
      if (value) credText[provider] = "上游密钥已保存";
      else if (updated && updated.apiKeySet && updated.apiKeyFromEnv) credText[provider] = "已清除配置中的上游密钥，当前仍使用环境变量 " + updated.apiKeyFromEnv;
      else if (updated && updated.apiKeySet) credText[provider] = "上游密钥已保存";
      else credText[provider] = "上游密钥已清除";
      render(stateCache);
    } catch (e) {
      credText[provider] = "保存密钥失败: " + (e && e.message ? e.message : e);
      render(stateCache);
    }
  }
}
function bindEvents() {
  bindEndpointDialog();
  const root = document.getElementById("providersEl");
  const tabsEl = document.getElementById("providerTabs");
  const btnExports = document.getElementById("btnOpenExports");
  if (btnExports) btnExports.addEventListener("click", () => {
    activeView = "exports";
    render(stateCache);
    const section = document.getElementById("harnessExports");
    if (section) section.scrollTop = 0;
  });
  const btnQuotas = document.getElementById("btnOpenQuotas");
  if (btnQuotas) btnQuotas.addEventListener("click", () => {
    activeView = "quotas";
    render(stateCache);
    const section = document.getElementById("quotaView");
    if (section) section.scrollTop = 0;
  });
  const btnRefreshQuotas = document.getElementById("btnRefreshQuotas");
  if (btnRefreshQuotas) btnRefreshQuotas.addEventListener("click", async () => {
    btnRefreshQuotas.disabled = true;
    try { await api().RefreshQuotas(); } catch (e) { alert("刷新额度失败: " + e); }
    btnRefreshQuotas.disabled = false;
    await refresh();
  });
  const harnessRoot = document.getElementById("harnessExports");
  if (harnessRoot) {
    harnessRoot.addEventListener("input", (ev) => {
      const el = ev.target.closest("[data-harness-path]");
      if (!el) return;
      const id = el.getAttribute("data-harness-path");
      exportPaths[id] = el.value;
      delete exportResults[id];
      const card = el.closest(".harness-card");
      const slot = card ? card.querySelector(".export-result-slot") : null;
      if (slot) slot.innerHTML = "";
      updateHarnessCodexGuide(card, el.value);
    });
    harnessRoot.addEventListener("click", (ev) => {
      const el = ev.target.closest("[data-action]");
      if (!el) return;
      if (el.getAttribute("data-action") === "harness-tab") {
        activeHarness = el.getAttribute("data-harness");
        renderHarnesses(stateCache);
        return;
      }
      if (el.getAttribute("data-action") === "export-harness") exportHarness(el.getAttribute("data-harness"), el);
      if (el.getAttribute("data-action") === "copy-text") copyText(el.getAttribute("data-copy"), el);
    });
  }
  root.addEventListener("change", (ev) => {
    const el = ev.target;
    const action = el.getAttribute("data-action");
    if (action === "enabled-only") {
      onlyEnabled = el.checked;
      try { localStorage.setItem("providerGateway.onlyEnabled", onlyEnabled ? "1" : "0"); } catch (e) {}
      modelLimit = MODEL_PAGE;
      render(stateCache);
    } else if (action === "model-enabled") {
      call(() => api().SetModelEnabled(el.getAttribute("data-provider"), el.getAttribute("data-model"), el.checked));
    } else if (action === "provider-enabled") {
      call(() => api().SetProviderEnabled(el.getAttribute("data-provider"), el.checked));
    }
  });
  root.addEventListener("click", onActionClick);
  tabsEl.addEventListener("click", onActionClick);
  tabsEl.addEventListener("keydown", (ev) => {
    if (ev.altKey || ev.ctrlKey || ev.metaKey) return;
    const tabs = Array.from(tabsEl.querySelectorAll('[role="tab"]'));
    const i = tabs.indexOf(document.activeElement);
    if (i < 0) return;
    let j = i;
    if (ev.key === "ArrowRight" || ev.key === "ArrowDown") j = (i + 1) % tabs.length;
    else if (ev.key === "ArrowLeft" || ev.key === "ArrowUp") j = (i - 1 + tabs.length) % tabs.length;
    else if (ev.key === "Home") j = 0;
    else if (ev.key === "End") j = tabs.length - 1;
    else return;
    ev.preventDefault();
    const name = tabs[j].getAttribute("data-provider");
    if (name) selectProvider(name);
  });
  document.getElementById("btnToggleGateway").addEventListener("click", () => {
    if (stateCache && stateCache.running) call(() => api().StopGateway());
    else call(() => api().StartGateway());
  });
  document.getElementById("btnListen").addEventListener("click", () => {
    const v = document.getElementById("listenInput").value;
    call(() => api().SetListen(v));
  });
  document.getElementById("btnKey").addEventListener("click", () => {
    const v = document.getElementById("keyInput").value;
    call(async () => { await api().SetGatewayAPIKey(v); document.getElementById("keyInput").value = ""; });
  });
  document.getElementById("btnClearSearch").addEventListener("click", (ev) => { ev.preventDefault(); clearProviderSearch(); });
  document.getElementById("btnCopyApi").addEventListener("click", (ev) => {
    if (stateCache && stateCache.apiBase) copyText(stateCache.apiBase, ev.currentTarget);
  });
  const searchInput = document.getElementById("searchInput");
  searchInput.addEventListener("input", (ev) => {
    searchText = ev.target.value.trim();
    if (activeProvider) providerSearchText[activeProvider] = searchText;
    modelLimit = MODEL_PAGE;
    render(stateCache);
  });
  searchInput.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && searchText) clearProviderSearch();
  });
}
(async function init() {
  await waitBinding();
  bindEvents();
  await refresh();
  setInterval(() => {
    const active = document.activeElement;
    if (active && active.tagName === "INPUT" && (active.type === "text" || active.type === "password")) return;
    if (active && active.closest && (active.closest("#providersEl") || active.closest("#harnessExports"))) return;
    const dialog = document.getElementById("endpointDialog");
    if (dialog && dialog.open) return;
    refresh();
  }, 4000);
})();
