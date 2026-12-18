"use strict";
const api = () => window.go.main.App;
let stateCache = null;
let searchText = "";
const providerSearchText = {};
const credText = {};
let modelLimit = 60;
const MODEL_PAGE = 60;
let activeProvider = "";
let endpointEditingName = null;
try { activeProvider = localStorage.getItem("providerGateway.activeProvider") || ""; } catch (e) {}

function esc(s) {
  return String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}
function fmtCtx(n) {
  if (n >= 1000000) return (n / 1000000).toFixed(n % 1000000 ? 1 : 0) + "M";
  if (n >= 1000) return Math.round(n / 1000) + "k";
  return "" + n;
}
function providerVisibleModels(p) {
  const q = providerSearchText[p.name] || "";
  return (p.models || []).filter((m) => {
    if (!q) return true;
    const hay = (p.name + " " + (m.publicId || "") + " " + (m.id || "")).toLowerCase();
    return q.split(/\s+/).every((part) => hay.includes(part));
  });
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
function modelRow(p, m) {
  const badges = [];
  if ((m.input || []).includes("image")) badges.push('<span class="chip">图片</span>');
  if (m.reasoning) badges.push('<span class="chip chip-accent">思考</span>');
  const formatLabels = { openai: "OpenAI", anthropic: "Anthropic", responses: "Responses" };
  const direct = (m.formats || []).map((f) => formatLabels[f] || f);
  if (direct.length) badges.push('<span class="chip">直通: ' + esc(direct.join("·")) + '</span>');
  return '<div class="model-row' + (m.enabled ? "" : " disabled") + '">' +
    '<input type="checkbox" data-action="model-enabled" data-provider="' + esc(p.name) + '" data-model="' + esc(m.id) + '" aria-label="启用模型 ' + esc(m.publicId) + '" ' + (m.enabled ? "checked" : "") + ' />' +
    '<div><div class="m-id">' + esc(m.publicId) + '</div>' +
    '<div class="m-meta"><span>上下文 ' + esc(fmtCtx(m.contextWindow)) + '</span><span>最大输出 ' + esc(fmtCtx(m.maxTokens)) + '</span>' + badges.join("") + '</div></div>' +
    '<div class="m-actions">' +
    '<button class="btn btn-small btn-ghost" data-action="copy-model" data-model="' + esc(m.publicId) + '" aria-label="复制模型名 ' + esc(m.publicId) + '" title="复制模型名">复制</button>' +
    '</div></div>';
}
function providerCard(p) {
  const query = providerSearchText[p.name] || "";
  const all = p.models || [];
  const visible = providerVisibleModels(p);
  const shown = visible.slice(0, modelLimit);
  const remaining = visible.length - shown.length;
  const enabledCount = all.filter((m) => m.enabled).length;
  const noModels = all.length === 0;
  const allDisabled = noModels || enabledCount === all.length;
  const noneDisabled = noModels || enabledCount === 0;
  const typeLabels = { "openai-compatible": "OpenAI 兼容", "custom": "自定义端点" };
  const typeLabel = typeLabels[p.type] || p.type;
  const typeChip = (p.type && typeLabel.toLowerCase() !== p.name.toLowerCase())
    ? '<span class="chip">' + esc(typeLabel) + '</span>' : "";
  const keyEnvs = (p.keyEnvs && p.keyEnvs.length) ? '<span class="chip">' + esc(p.keyEnvs.join(" / ")) + '</span>' : "";
  const wbButtons = (p.isWorkBuddy || p.type === "openai-compatible" || p.type === "custom") ?
    '<button class="btn btn-small" data-action="refresh-catalog" data-provider="' + esc(p.name) + '" aria-label="刷新 ' + esc(p.name) + ' 的模型目录">刷新目录</button>' +
    (p.isWorkBuddy ? '<button class="btn btn-small" data-action="check-cred" data-provider="' + esc(p.name) + '" aria-label="检查 ' + esc(p.name) + ' 的登录状态">检查登录状态</button>' : "") : "";
  const keyRow = ((p.keyEnvs && p.keyEnvs.length) || p.type === "custom") ?
    '<div class="key-row"><input type="password" data-provider-key placeholder="上游 API Key（保存到配置文件，留空保存=清除）" autocomplete="off">' +
    '<button class="btn btn-small" data-action="set-provider-key" data-provider="' + esc(p.name) + '" aria-label="保存 ' + esc(p.name) + ' 的上游 API 密钥">保存密钥</button></div>' : "";
  const customButtons = p.type === "custom" ?
    '<button class="btn btn-small" data-action="edit-custom-endpoint" data-provider="' + esc(p.name) + '" aria-label="编辑 ' + esc(p.name) + ' 的自定义端点">编辑端点</button>' +
    '<button class="btn btn-small btn-danger" data-action="delete-custom-endpoint" data-provider="' + esc(p.name) + '" aria-label="删除 ' + esc(p.name) + ' 的自定义端点">删除</button>' : "";
  const keyChip = p.type === "custom" && p.endpoint
    ? '<span class="chip' + (p.endpoint.apiKeySet ? ' chip-accent' : '') + '">' + (p.endpoint.apiKeySet ? '密钥已设' : '未设密钥') + '</span>' : "";
  const endpoint = p.endpoint;
  const endpointLine = endpoint ? (() => {
    const labels = { openai: "OpenAI", anthropic: "Anthropic", responses: "Responses" };
    const protos = (endpoint.protocols || []).map((x) => labels[x] || x).join(" · ") || "—";
    let baseForModels = endpoint.baseUrl || "";
    while (baseForModels.endsWith("/")) baseForModels = baseForModels.slice(0, -1);
    const modelUrl = endpoint.modelsUrl || (baseForModels + "/models");
    const overrides = Object.entries(endpoint.protocolUrls || {}).map(([x, u]) => (labels[x] || x) + " = " + u).join("；");
    return '<div class="endpoint-line">' +
      '<span><b>Base URL</b> <code>' + esc(endpoint.baseUrl || "") + '</code></span>' +
      '<span><b>协议</b> ' + esc(protos) + '</span>' +
      '<span><b>模型 URL</b> <code>' + esc(modelUrl) + '</code></span>' +
      '<span><b>额度 URL</b> ' + (endpoint.quotaUrl ? '<code>' + esc(endpoint.quotaUrl) + '</code>' : '未配置') + '</span>' +
      (overrides ? '<span><b>协议 URL</b> ' + esc(overrides) + '</span>' : '') +
      '</div>';
  })() : "";
  const filterActions = query && visible.length
    ? '<span class="filter-actions">' +
      '<button class="btn btn-small" data-action="enable-filtered" data-provider="' + esc(p.name) + '" aria-label="启用 ' + esc(p.name) + ' 的 ' + visible.length + ' 个筛选结果" title="只新增启用当前筛选结果，不影响其它已启用模型"' + (visible.every((m) => m.enabled) ? " disabled" : "") + '>启用筛选结果</button>' +
      '<button class="btn btn-small" data-action="only-filtered" data-provider="' + esc(p.name) + '" aria-label="只启用 ' + esc(p.name) + ' 的 ' + visible.length + ' 个筛选结果，停用该渠道其它模型" title="停用该渠道其它模型，只保留当前筛选结果"' + (visible.every((m) => m.enabled) && enabledCount === visible.length ? " disabled" : "") + '>只启用筛选结果</button>' +
      '</span>'
    : "";
  const listMeta = (query || remaining > 0)
    ? '<div class="list-meta" aria-live="polite">' +
      '<span>' + (query ? '搜索 “' + esc(query) + '” 匹配 ' + visible.length + ' 个' : '') + (query && remaining > 0 ? ' · ' : '') + (remaining > 0 ? '已显示 ' + shown.length + ' / ' + visible.length + ' 个' : '') + '</span>' +
      filterActions +
      '</div>'
    : "";
  const listHtml = shown.length
    ? shown.map((m) => modelRow(p, m)).join("")
    : '<div class="empty">' + (query ? '没有匹配的模型<br><button class="btn btn-small" data-action="clear-search">清除搜索</button>' : '该渠道暂无模型') + '</div>';
  const moreBtn = remaining > 0 ? '<div class="load-more"><button class="btn" data-action="show-more">显示更多（还有 ' + remaining + ' 个）</button></div>' : "";
  return '<section class="card">' +
    '<div class="card-head">' +
    '<span class="p-name">' + esc(p.name) + '</span>' +
    typeChip + keyEnvs + keyChip +
    '<span class="chip">已启用 ' + enabledCount + ' / ' + all.length + '</span>' +
    '<span class="spacer"></span>' +
    '<div class="head-actions">' + customButtons + wbButtons +
    '<button class="btn btn-small" data-action="all" data-provider="' + esc(p.name) + '" aria-label="全部启用 ' + esc(p.name) + ' 的模型"' + (allDisabled ? " disabled" : "") + '>全部启用</button>' +
    '<button class="btn btn-small" data-action="none" data-provider="' + esc(p.name) + '" aria-label="全部停用 ' + esc(p.name) + ' 的模型"' + (noneDisabled ? " disabled" : "") + '>全部停用</button>' +
    '<label class="switch"><input type="checkbox" data-action="provider-enabled" data-provider="' + esc(p.name) + '" aria-label="启用渠道 ' + esc(p.name) + '" ' + (p.enabled ? "checked" : "") + ' /> 渠道启用</label>' +
    '</div></div>' +
    keyRow +
    endpointLine +
    (p.catalogErr ? '<div class="err-line">目录错误: ' + esc(p.catalogErr) + '</div>' : "") +
    (credText[p.name] ? '<div class="cred-line">' + esc(credText[p.name]) + '</div>' : "") +
    listMeta +
    '<div class="model-list">' + listHtml + '</div>' +
    moreBtn +
    '</section>';
}
function providerTab(p, index) {
  const all = p.models || [];
  const query = providerSearchText[p.name] || "";
  const match = providerVisibleModels(p).length;
  const count = query ? match + '/' + all.length : String(all.length);
  const selected = p.name === activeProvider;
  const label = p.name + "，" + (p.enabled ? "已启用" : "已停用") + "，" + all.length + " 个模型" + (query ? "，搜索匹配 " + match + " 个" : "");
  return '<button type="button" role="tab" id="provider-tab-' + index + '" class="provider-tab' + (selected ? ' is-active' : '') + (p.enabled ? '' : ' is-off') + '" aria-selected="' + (selected ? 'true' : 'false') + '" aria-controls="providerPanel" tabindex="' + (selected ? '0' : '-1') + '" data-action="select-provider" data-provider="' + esc(p.name) + '" aria-label="' + esc(label) + '" title="' + esc(label) + '">' +
    '<span class="tab-name">' + esc(p.name) + '</span>' +
    '<span class="tab-count">' + count + '</span>' +
    (p.enabled ? '' : '<span class="tab-off">停用</span>') +
    '</button>';
}
function selectProvider(name) {
  const st = stateCache;
  if (!st || !(st.providers || []).some((p) => p.name === name)) return;
  activeProvider = name;
  searchText = providerSearchText[name] || "";
  const searchInput = document.getElementById("searchInput");
  if (searchInput) searchInput.value = searchText;
  modelLimit = MODEL_PAGE;
  try { localStorage.setItem("providerGateway.activeProvider", name); } catch (e) {}
  render(st);
  const panel = document.getElementById("providerPanel");
  if (panel) panel.scrollTop = 0;
  const tab = document.querySelector('#providerTabs [aria-selected="true"]');
  if (tab) tab.focus({ preventScroll: true });
}
function clearProviderSearch() {
  searchText = "";
  if (activeProvider) providerSearchText[activeProvider] = "";
  modelLimit = MODEL_PAGE;
  const input = document.getElementById("searchInput");
  if (input) input.value = "";
  render(stateCache);
}
function render(st) {
  if (!st) return;
  const providers = st.providers || [];
  document.getElementById("statsText").textContent = providers.length + " 个渠道 · 已启用 " + st.enabledCount + " / " + st.totalCount + " 个模型 · 统一 API: " + st.apiBase + " · 入站支持 Chat / Anthropic / Responses 三协议";
  const gatewayStatus = document.getElementById("gatewayStatus");
  const gatewayStatusText = st.running ? "网关运行中" : "网关未启动";
  if (gatewayStatus.textContent !== gatewayStatusText) gatewayStatus.textContent = gatewayStatusText;
  const btn = document.getElementById("btnToggleGateway");
  btn.textContent = st.running ? "停止网关" : "启动网关";
  btn.className = "btn " + (st.running ? "btn-danger" : "btn-primary");
  btn.setAttribute("aria-label", st.running ? "停止网关（网关运行中）" : "启动网关（网关未启动）");
  btn.title = st.running ? "网关运行中，点击停止" : "网关未启动，点击启动";
  const listenInput = document.getElementById("listenInput");
  if (document.activeElement !== listenInput) listenInput.value = st.listen;
  const keyInput = document.getElementById("keyInput");
  if (document.activeElement !== keyInput) keyInput.placeholder = st.gatewayKeySet ? "已设置（保存空值=清除）" : "未设置，建议填写";
  const errEl = document.getElementById("serveErr");
  if (st.serveErr) { errEl.textContent = "网关错误: " + st.serveErr; errEl.classList.remove("hidden"); }
  else errEl.classList.add("hidden");
  let footerText = "配置文件: " + st.configPath;
  if (st.codexCatalogCount > 0) footerText += " · Codex 模型列表: " + st.codexCatalogCount + " 个（自动同步）";
  if (st.codexCatalogErr) footerText += " · Codex 模型列表同步失败: " + st.codexCatalogErr;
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
    searchInput.placeholder = activeProvider ? "搜索 " + activeProvider + " 的模型名…" : "搜索模型名";
    searchInput.setAttribute("aria-label", activeProvider ? "搜索 " + activeProvider + " 的模型" : "搜索模型");
  }
  document.getElementById("providerTabs").innerHTML = providers.map(providerTab).join("");
  const panel = document.getElementById("providerPanel");
  if (activeIndex >= 0) {
    panel.innerHTML = providerCard(providers[activeIndex]);
    panel.setAttribute("aria-labelledby", "provider-tab-" + activeIndex);
  } else {
    panel.innerHTML = '<div class="empty">没有可用的渠道</div>';
    panel.removeAttribute("aria-labelledby");
  }
}
function setEndpointError(message) {
  const el = document.getElementById("epError");
  if (!message) { el.textContent = ""; el.classList.add("hidden"); return; }
  el.textContent = message;
  el.classList.remove("hidden");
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
  };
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
  document.getElementById("epBaseUrl").value = ep ? (ep.baseUrl || "") : "";
  const urls = (ep && ep.protocolUrls) || {};
  document.getElementById("epUrlOpenai").value = urls.openai || "";
  document.getElementById("epUrlAnthropic").value = urls.anthropic || "";
  document.getElementById("epUrlResponses").value = urls.responses || "";
  document.getElementById("epModelsUrl").value = ep ? (ep.modelsUrl || "") : "";
  document.getElementById("epQuotaUrl").value = ep ? (ep.quotaUrl || "") : "";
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
  if (!editing) input.apiKey = document.getElementById("epKey").value.trim();
  const btn = document.getElementById("btnEndpointSave");
  btn.disabled = true;
  setEndpointError("");
  try {
    if (editing) await api().UpdateCustomEndpoint(editing, input);
    else await api().AddCustomEndpoint(name, input);
    closeEndpointDialog();
    activeProvider = editing || name;
    try { localStorage.setItem("providerGateway.activeProvider", activeProvider); } catch (e) {}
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
  document.getElementById("endpointDialog").addEventListener("click", (ev) => {
    if (ev.target === ev.currentTarget) closeEndpointDialog();
  });
}
async function copyText(text, btn) {
  try { await api().CopyText(text); }
  catch (e) { try { await navigator.clipboard.writeText(text); } catch (e2) { alert(text); return; } }
  if (btn) { const old = btn.textContent; btn.textContent = "已复制"; setTimeout(() => { btn.textContent = old; }, 1200); }
}
function bindEvents() {
  bindEndpointDialog();
  const root = document.getElementById("providersEl");
  root.addEventListener("change", (ev) => {
    const el = ev.target;
    const action = el.getAttribute("data-action");
    if (action === "model-enabled") {
      call(() => api().SetModelEnabled(el.getAttribute("data-provider"), el.getAttribute("data-model"), el.checked));
    } else if (action === "provider-enabled") {
      call(() => api().SetProviderEnabled(el.getAttribute("data-provider"), el.checked));
    }
  });
  root.addEventListener("click", async (ev) => {
    const el = ev.target.closest("[data-action]");
    if (!el) return;
    const action = el.getAttribute("data-action");
    const provider = el.getAttribute("data-provider");
    if (action === "select-provider") { selectProvider(provider); return; }
    if (action === "show-more") { modelLimit += MODEL_PAGE; render(stateCache); return; }
    if (action === "clear-search") { clearProviderSearch(); return; }
    if (action === "enable-filtered" || action === "only-filtered") {
      const st = stateCache;
      const p = st && (st.providers || []).find((x) => x.name === provider);
      if (!p) return;
      const all = p.models || [];
      const visible = providerVisibleModels(p);
      if (!visible.length) return;
      const visibleIds = new Set(visible.map((m) => m.id));
      let ids;
      if (action === "only-filtered") {
        const otherCount = all.length - visible.length;
        if (otherCount > 0 && !window.confirm("将在 " + p.name + " 中只启用当前筛选的 " + visible.length + " 个模型，并停用其余 " + otherCount + " 个模型。继续？")) return;
        ids = visible.map((m) => m.id);
      } else {
        ids = all.filter((m) => m.enabled || visibleIds.has(m.id)).map((m) => m.id);
      }
      try {
        await api().SetEnabledModels(provider, ids);
        credText[provider] = action === "only-filtered" ? "已只启用 " + visible.length + " 个筛选结果" : "已启用 " + visible.length + " 个筛选结果";
      } catch (e) {
        credText[provider] = "启用失败: " + e;
      }
      await refresh();
      return;
    }
    if (action === "copy") copyText(el.getAttribute("data-url"), el);
    else if (action === "copy-model") copyText(el.getAttribute("data-model"), el);
    else if (action === "all") call(() => api().SetAllModelsEnabled(provider, true));
    else if (action === "none") call(() => api().SetAllModelsEnabled(provider, false));
    else if (action === "refresh-catalog") {
      el.disabled = true;
      try { await api().RefreshCatalog(provider); credText[provider] = "目录已刷新"; }
      catch (e) { credText[provider] = "刷新失败: " + e; }
      el.disabled = false;
      await refresh();
    } else if (action === "check-cred") {
      try { credText[provider] = await api().CheckCredential(provider); }
      catch (e) { credText[provider] = "登录态异常: " + e; }
      render(stateCache);
    } else if (action === "edit-custom-endpoint") {
      const p = stateCache && (stateCache.providers || []).find((x) => x.name === provider);
      if (p) openEndpointDialog(p);
    } else if (action === "delete-custom-endpoint") {
      if (!window.confirm("删除自定义端点 " + provider + "？其模型与 URL 配置一并移除。")) return;
      try { await api().DeleteCustomEndpoint(provider); }
      catch (e) { alert("删除失败: " + e); return; }
      if (activeProvider === provider) activeProvider = "";
      try { localStorage.removeItem("providerGateway.activeProvider"); } catch (e) {}
      await refresh();
    } else if (action === "set-provider-key") {
      const input = el.closest("section") ? el.closest("section").querySelector("input[data-provider-key]") : null;
      try { await api().SetProviderAPIKey(provider, input ? input.value : ""); credText[provider] = "上游密钥已保存"; if (input) input.value = ""; }
      catch (e) { credText[provider] = "保存密钥失败: " + e; }
      await refresh();
    }
  });
  const tabsEl = document.getElementById("providerTabs");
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
  const searchInput = document.getElementById("searchInput");
  searchInput.addEventListener("input", (ev) => {
    searchText = ev.target.value.trim().toLowerCase();
    if (activeProvider) providerSearchText[activeProvider] = searchText;
    modelLimit = MODEL_PAGE;
    render(stateCache);
  });
  searchInput.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && searchText) {
      clearProviderSearch();
    }
  });
}
(async function init() {
  await waitBinding();
  bindEvents();
  await refresh();
  setInterval(() => {
    const active = document.activeElement;
    if (active && active.tagName === "INPUT" && (active.type === "text" || active.type === "password")) return;
    if (active && active.closest && active.closest("#providersEl")) return;
    refresh();
  }, 4000);
})();
