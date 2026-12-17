"use strict";
const api = () => window.go.main.App;
let stateCache = null;
let searchText = "";
const credText = {};

function esc(s) {
  return String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}
function fmtCtx(n) {
  if (n >= 1000000) return (n / 1000000).toFixed(n % 1000000 ? 1 : 0) + "M";
  if (n >= 1000) return Math.round(n / 1000) + "k";
  return "" + n;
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
    '<input type="checkbox" data-action="model-enabled" data-provider="' + esc(p.name) + '" data-model="' + esc(m.id) + '" ' + (m.enabled ? "checked" : "") + ' />' +
    '<div><div class="m-id">' + esc(m.publicId) + '</div>' +
    '<div class="m-meta"><span>上下文 ' + esc(fmtCtx(m.contextWindow)) + '</span><span>最大输出 ' + esc(fmtCtx(m.maxTokens)) + '</span>' + badges.join("") + '</div></div>' +
    '<div class="m-actions">' +
    '<button class="btn btn-small" data-action="copy-model" data-model="' + esc(m.publicId) + '">复制模型名</button>' +
    '</div></div>';
}
function providerCard(p) {
  const visible = (p.models || []).filter((m) => !searchText || m.id.toLowerCase().includes(searchText) || p.name.toLowerCase().includes(searchText));
  const keyEnvs = (p.keyEnvs && p.keyEnvs.length) ? '<span class="chip">' + esc(p.keyEnvs.join(" / ")) + '</span>' : "";
  const wbButtons = (p.isWorkBuddy || p.type === "openai-compatible") ?
    '<button class="btn btn-small" data-action="refresh-catalog" data-provider="' + esc(p.name) + '">刷新目录</button>' +
    (p.isWorkBuddy ? '<button class="btn btn-small" data-action="check-cred" data-provider="' + esc(p.name) + '">检查登录态</button>' : "") : "";
  const keyRow = (p.keyEnvs && p.keyEnvs.length) ?
    '<div class="key-row"><input type="password" data-provider-key placeholder="上游 API Key（保存到配置文件，留空保存=清除）" autocomplete="off">' +
    '<button class="btn btn-small" data-action="set-provider-key" data-provider="' + esc(p.name) + '">保存密钥</button></div>' : "";
  return '<section class="card">' +
    '<div class="card-head">' +
    '<span class="p-name">' + esc(p.name) + '</span>' +
    '<span class="chip">' + esc(p.type) + '</span>' + keyEnvs +
    '<span class="spacer"></span>' +
    '<div class="head-actions">' + wbButtons +
    '<button class="btn btn-small" data-action="all" data-provider="' + esc(p.name) + '">全部激活</button>' +
    '<button class="btn btn-small" data-action="none" data-provider="' + esc(p.name) + '">全部停用</button>' +
    '<label class="switch"><input type="checkbox" data-action="provider-enabled" data-provider="' + esc(p.name) + '" ' + (p.enabled ? "checked" : "") + ' /> 渠道启用</label>' +
    '</div></div>' +
    keyRow +
    (p.catalogErr ? '<div class="err-line">目录错误: ' + esc(p.catalogErr) + '</div>' : "") +
    (credText[p.name] ? '<div class="cred-line">' + esc(credText[p.name]) + '</div>' : "") +
    '<div class="model-list">' + (visible.length ? visible.map((m) => modelRow(p, m)).join("") : '<div class="empty">没有匹配的模型（搜索条件或目录为空）</div>') + '</div>' +
    '</section>';
}
function render(st) {
  if (!st) return;
  document.getElementById("statsText").textContent = "已激活 " + st.enabledCount + " / 全部 " + st.totalCount + " 个模型 · 统一 API: " + st.apiBase + " · 入站支持 Chat / Anthropic / Responses 三协议";
  const pill = document.getElementById("runPill");
  pill.textContent = st.running ? "网关运行中" : "未启动";
  pill.className = "pill " + (st.running ? "pill-on" : "pill-off");
  const btn = document.getElementById("btnToggleGateway");
  btn.textContent = st.running ? "停止网关" : "启动网关";
  const listenInput = document.getElementById("listenInput");
  if (document.activeElement !== listenInput) listenInput.value = st.listen;
  const keyInput = document.getElementById("keyInput");
  if (document.activeElement !== keyInput) keyInput.placeholder = st.gatewayKeySet ? "已设置（保存空值=清除）" : "未设置，建议填写";
  const errEl = document.getElementById("serveErr");
  if (st.serveErr) { errEl.textContent = "网关错误: " + st.serveErr; errEl.classList.remove("hidden"); }
  else errEl.classList.add("hidden");
  document.getElementById("configPathText").textContent = "配置文件: " + st.configPath;
  document.getElementById("providersEl").innerHTML = (st.providers || []).map(providerCard).join("");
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
  document.getElementById("searchInput").addEventListener("input", (ev) => {
    searchText = ev.target.value.trim().toLowerCase();
    render(stateCache);
  });
}
(async function init() {
  await waitBinding();
  bindEvents();
  await refresh();
  setInterval(() => {
    const tag = document.activeElement && document.activeElement.tagName;
    if (tag === "INPUT" && (document.activeElement.type === "text" || document.activeElement.type === "password")) return;
    refresh();
  }, 4000);
})();
