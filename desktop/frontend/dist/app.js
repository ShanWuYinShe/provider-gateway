"use strict";
const api = () => window.go.main.App;
let stateCache = null;
let searchText = "";
const credText = {};
let modelLimit = 60;
const MODEL_PAGE = 60;
let activeProvider = "";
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
  const q = searchText;
  return (p.models || []).filter((m) =>
    !q || (m.publicId || "").toLowerCase().includes(q) || (m.id || "").toLowerCase().includes(q) || p.name.toLowerCase().includes(q)
  );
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
  const all = p.models || [];
  const visible = providerVisibleModels(p);
  const shown = visible.slice(0, modelLimit);
  const remaining = visible.length - shown.length;
  const enabledCount = all.filter((m) => m.enabled).length;
  const noModels = all.length === 0;
  const allDisabled = noModels || enabledCount === all.length;
  const noneDisabled = noModels || enabledCount === 0;
  const typeLabels = { "openai-compatible": "OpenAI 兼容" };
  const typeLabel = typeLabels[p.type] || p.type;
  const typeChip = (p.type && typeLabel.toLowerCase() !== p.name.toLowerCase())
    ? '<span class="chip">' + esc(typeLabel) + '</span>' : "";
  const keyEnvs = (p.keyEnvs && p.keyEnvs.length) ? '<span class="chip">' + esc(p.keyEnvs.join(" / ")) + '</span>' : "";
  const wbButtons = (p.isWorkBuddy || p.type === "openai-compatible") ?
    '<button class="btn btn-small" data-action="refresh-catalog" data-provider="' + esc(p.name) + '" aria-label="刷新 ' + esc(p.name) + ' 的模型目录">刷新目录</button>' +
    (p.isWorkBuddy ? '<button class="btn btn-small" data-action="check-cred" data-provider="' + esc(p.name) + '" aria-label="检查 ' + esc(p.name) + ' 的登录状态">检查登录状态</button>' : "") : "";
  const keyRow = (p.keyEnvs && p.keyEnvs.length) ?
    '<div class="key-row"><input type="password" data-provider-key placeholder="上游 API Key（保存到配置文件，留空保存=清除）" autocomplete="off">' +
    '<button class="btn btn-small" data-action="set-provider-key" data-provider="' + esc(p.name) + '" aria-label="保存 ' + esc(p.name) + ' 的上游 API 密钥">保存密钥</button></div>' : "";
  const listMeta = (searchText || remaining > 0)
    ? '<div class="list-meta" aria-live="polite">' +
      (searchText ? '<span>搜索 “' + esc(searchText) + '” 匹配 ' + visible.length + ' 个</span>' : '') +
      (remaining > 0 ? '<span>已显示 ' + shown.length + ' / ' + visible.length + ' 个</span>' : '') +
      '</div>'
    : "";
  const listHtml = shown.length
    ? shown.map((m) => modelRow(p, m)).join("")
    : '<div class="empty">' + (searchText ? '没有匹配的模型<br><button class="btn btn-small" data-action="clear-search">清除搜索</button>' : '该渠道暂无模型') + '</div>';
  const moreBtn = remaining > 0 ? '<div class="load-more"><button class="btn" data-action="show-more">显示更多（还有 ' + remaining + ' 个）</button></div>' : "";
  return '<section class="card">' +
    '<div class="card-head">' +
    '<span class="p-name">' + esc(p.name) + '</span>' +
    typeChip + keyEnvs +
    '<span class="chip">已启用 ' + enabledCount + ' / ' + all.length + '</span>' +
    '<span class="spacer"></span>' +
    '<div class="head-actions">' + wbButtons +
    '<button class="btn btn-small" data-action="all" data-provider="' + esc(p.name) + '" aria-label="全部启用 ' + esc(p.name) + ' 的模型"' + (allDisabled ? " disabled" : "") + '>全部启用</button>' +
    '<button class="btn btn-small" data-action="none" data-provider="' + esc(p.name) + '" aria-label="全部停用 ' + esc(p.name) + ' 的模型"' + (noneDisabled ? " disabled" : "") + '>全部停用</button>' +
    '<label class="switch"><input type="checkbox" data-action="provider-enabled" data-provider="' + esc(p.name) + '" aria-label="启用渠道 ' + esc(p.name) + '" ' + (p.enabled ? "checked" : "") + ' /> 渠道启用</label>' +
    '</div></div>' +
    keyRow +
    (p.catalogErr ? '<div class="err-line">目录错误: ' + esc(p.catalogErr) + '</div>' : "") +
    (credText[p.name] ? '<div class="cred-line">' + esc(credText[p.name]) + '</div>' : "") +
    listMeta +
    '<div class="model-list">' + listHtml + '</div>' +
    moreBtn +
    '</section>';
}
function providerTab(p, index) {
  const all = p.models || [];
  const match = providerVisibleModels(p).length;
  const count = searchText ? match + '/' + all.length : String(all.length);
  const selected = p.name === activeProvider;
  const label = p.name + "，" + (p.enabled ? "已启用" : "已停用") + "，" + all.length + " 个模型" + (searchText ? "，搜索匹配 " + match + " 个" : "");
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
  modelLimit = MODEL_PAGE;
  try { localStorage.setItem("providerGateway.activeProvider", name); } catch (e) {}
  render(st);
  const panel = document.getElementById("providerPanel");
  if (panel) panel.scrollTop = 0;
  const tab = document.querySelector('#providerTabs [aria-selected="true"]');
  if (tab) tab.focus({ preventScroll: true });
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
  document.getElementById("configPathText").textContent = "配置文件: " + st.configPath;
  let activeIndex = providers.findIndex((p) => p.name === activeProvider);
  if (activeIndex < 0) {
    activeIndex = providers.length ? 0 : -1;
    activeProvider = activeIndex >= 0 ? providers[activeIndex].name : "";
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
async function copyText(text, btn) {
  try { await api().CopyText(text); }
  catch (e) { try { await navigator.clipboard.writeText(text); } catch (e2) { alert(text); return; } }
  if (btn) { const old = btn.textContent; btn.textContent = "已复制"; setTimeout(() => { btn.textContent = old; }, 1200); }
}
function bindEvents() {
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
    if (action === "clear-search") { document.getElementById("searchInput").value = ""; searchText = ""; modelLimit = MODEL_PAGE; render(stateCache); return; }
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
    modelLimit = MODEL_PAGE;
    render(stateCache);
  });
  searchInput.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && searchText) {
      ev.target.value = "";
      searchText = "";
      modelLimit = MODEL_PAGE;
      render(stateCache);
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
