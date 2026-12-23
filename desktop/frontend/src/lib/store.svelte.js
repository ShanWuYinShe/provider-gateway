import { api } from './utils.js';

const MODEL_PAGE = 60;

function readLocal(key, fallback) {
  try { return localStorage.getItem(key) ?? fallback; } catch { return fallback; }
}
function writeLocal(key, value) {
  try { localStorage.setItem(key, value); } catch {}
}

export const ui = $state({
  state: null,
  activeView: ['providers', 'quotas', 'exports'].includes(readLocal('providerGateway.activeView', 'providers')) ? readLocal('providerGateway.activeView', 'providers') : 'providers',
  activeProvider: readLocal('providerGateway.activeProvider', ''),
  onlyEnabled: readLocal('providerGateway.onlyEnabled', '0') === '1',
  searchText: '',
  providerSearchText: {},
  credText: {},
  keyVisible: {},
  modelLimit: MODEL_PAGE,
  activeHarness: 'codex',
  exportPaths: {},
  exportResults: {},
  endpointEditingName: null,
  endpointError: '',
  endpointDialogOpen: false,
  endpointForm: {
    name: '', baseUrl: '', protocols: ['openai'], protocolUrls: {},
    modelsUrl: '', quotaUrl: '', quotaFormat: '', apiKey: ''
  },
  bindingError: ''
});

export const MODEL_PAGE_SIZE = MODEL_PAGE;

export async function refresh() {
  try { ui.state = await api().GetState(); } catch { return; }
  if (ui.activeView !== 'providers' && ui.activeView !== 'quotas' && ui.activeView !== 'exports') setView('providers');
  const providers = ui.state?.providers || [];
  if (providers.length && !providers.some((p) => p.name === ui.activeProvider)) {
    ui.activeProvider = providers[0].name;
    writeLocal('providerGateway.activeProvider', ui.activeProvider);
  }
}

export async function call(fn) {
  try { await fn(); } catch (e) { alert('操作失败: ' + e); }
  await refresh();
}

export function setView(view) {
  ui.activeView = view;
  writeLocal('providerGateway.activeView', view);
}

export function selectProvider(name) {
  const st = ui.state;
  if (!st || !(st.providers || []).some((p) => p.name === name)) return;
  setView('providers');
  ui.activeProvider = name;
  ui.keyVisible = {};
  ui.searchText = ui.providerSearchText[name] || '';
  ui.modelLimit = MODEL_PAGE;
  writeLocal('providerGateway.activeProvider', name);
  const el = document.getElementById('providersEl');
  if (el) el.scrollTop = 0;
  const tab = document.querySelector('#providerTabs [aria-selected="true"]');
  if (tab) tab.focus({ preventScroll: true });
}

export function enabledCountOf(p) {
  return (p.models || []).filter((m) => m.enabled).length;
}

export function providerSearchMatches(p) {
  const q = (ui.providerSearchText[p.name] || '').trim();
  const all = p.models || [];
  if (!q) return all;
  const parts = q.toLowerCase().split(/\s+/).filter(Boolean);
  return all.filter((m) => {
    const hay = (p.name + ' ' + (m.publicId || '') + ' ' + (m.id || '')).toLowerCase();
    return parts.every((part) => hay.includes(part));
  });
}

export function providerVisibleModels(p) {
  const matches = providerSearchMatches(p);
  return ui.onlyEnabled ? matches.filter((m) => m.enabled) : matches;
}

export function clearProviderSearch() {
  ui.searchText = '';
  if (ui.activeProvider) ui.providerSearchText[ui.activeProvider] = '';
  ui.modelLimit = MODEL_PAGE;
  const input = document.getElementById('searchInput');
  if (input) input.focus();
}

export function firstEnabledModel(st) {
  if (!st) return '';
  for (const p of (st.providers || [])) {
    for (const m of (p.models || [])) {
      if (m.enabled) return m.publicId || (p.name + '/' + m.id);
    }
  }
  return '';
}

export function codexConfigGuideContent(pathValue) {
  const raw = String(pathValue == null ? '' : pathValue).trim();
  const codex = ((ui.state && ui.state.harnesses) || []).find((h) => h.id === 'codex');
  const catalog = raw || (codex && codex.defaultPath) || '';
  const baseUrl = (ui.state && ui.state.apiBase) || 'http://127.0.0.1:11435/v1';
  const gatewayKeySet = Boolean(ui.state && ui.state.gatewayKeySet);
  const model = firstEnabledModel(ui.state) || 'provider/model';
  const lines = [
    'model_provider = "provider-gateway"',
    'model_catalog_json = ' + tomlPathLiteralLocal(catalog),
    'model = ' + tomlBasicStringLocal(model),
    '',
    '[model_providers.provider-gateway]',
    'name = "Provider Gateway"',
    'base_url = ' + tomlBasicStringLocal(baseUrl),
    'wire_api = "responses"',
  ];
  if (gatewayKeySet) lines.push('http_headers = { Authorization = "Bearer <网关 key>" }');
  lines.push('', '[desktop]', 'enabled-reasoning-efforts = ["low", "medium", "high", "xhigh", "ultra", "max"]');
  const note = gatewayKeySet
    ? '把 <网关 key> 换成网关密钥（网关设置中可重新设置），重启 Codex 即可在模型列表中选择导出的模型。'
    : '网关当前未设置密钥，无需 http_headers；重启 Codex 即可在模型列表中选择导出的模型。';
  return { snippet: lines.join('\n'), note };
}
function tomlPathLiteralLocal(s) {
  if (s && !s.includes("'") && !/[\r\n]/.test(s)) return "'" + s + "'";
  return '"' + s.replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\r/g, '\\r').replace(/\n/g, '\\n') + '"';
}
function tomlBasicStringLocal(s) {
  return '"' + s.replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\r/g, '\\r').replace(/\n/g, '\\n') + '"';
}

export async function copyText(text, btn) {
  try { await api().CopyText(text); }
  catch { try { await navigator.clipboard.writeText(text); } catch { alert(text); return; } }
  if (!btn) return;
  const original = btn.dataset.originalHtml;
  if (original === undefined) {
    btn.dataset.originalHtml = btn.innerHTML;
    btn.dataset.originalTitle = btn.title || '';
    btn.dataset.originalAria = btn.getAttribute('aria-label') || '';
  }
  if (btn.classList.contains('btn-icon')) {
    btn.innerHTML = iconCheck();
    btn.title = '已复制';
    btn.setAttribute('aria-label', '已复制');
  } else {
    btn.textContent = '已复制';
    btn.setAttribute('aria-label', '已复制');
  }
  clearTimeout(btn._copyTimer);
  btn._copyTimer = setTimeout(() => {
    btn.innerHTML = btn.dataset.originalHtml || '';
    btn.title = btn.dataset.originalTitle || '';
    btn.setAttribute('aria-label', btn.dataset.originalAria || '');
    delete btn.dataset.originalHtml;
    delete btn.dataset.originalTitle;
    delete btn.dataset.originalAria;
  }, 1200);
}
function iconCheck() {
  return '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>';
}
