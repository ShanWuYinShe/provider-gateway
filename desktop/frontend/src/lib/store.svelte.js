import { api, fmtQuotaReset } from './utils.js';

const MODEL_PAGE = 60;

function readLocal(key, fallback) {
  try { return localStorage.getItem(key) ?? fallback; } catch { return fallback; }
}
function writeLocal(key, value) {
  try { localStorage.setItem(key, value); } catch {}
}

export const ui = $state({
  state: null,
  stateUpdatedAt: '',
  activeView: ['providers', 'quotas', 'monitor', 'exports', 'settings'].includes(readLocal('providerGateway.activeView', 'providers')) ? readLocal('providerGateway.activeView', 'providers') : 'providers',
  activeProvider: readLocal('providerGateway.activeProvider', ''),
  onlyEnabled: readLocal('providerGateway.onlyEnabled', '0') === '1',
  searchText: '',
  providerSearchText: {},
  credText: {},
  busy: {},
  keyVisible: {},
  providerKeys: {},
  keyDirty: {},
  endpointKeyDirty: false,
  copied: {},
  appFocus: false,
  modelLimit: MODEL_PAGE,
  activeHarness: 'codex',
  exportPaths: {},
  harnessConfigPaths: {},
  exportResults: {},
  verifyResults: {},
  previewResults: {},
  exportFileResults: {},
  endpointEditingName: null,
  endpointError: '',
  endpointDialogOpen: false,
  presetDialogOpen: false,
  presetAddingName: '',
  aliasDialogOpen: false,
  aliasEditing: null,
  aliasValue: '',
  aliasError: '',
  contextDialogOpen: false,
  contextEditing: null,
  contextChoice: 0,
  contextError: '',
  checkOpen: false,
  checkBusy: false,
  checkReport: null,
  checkError: '',
  dialog: null,
  endpointForm: {
    name: '', baseUrl: '', protocols: ['openai'], protocolUrls: {},
    modelsUrl: '', quotaUrl: '', quotaFormat: '', quotaAuth: '', apiKey: '', apiKeySet: false
  },
  bindingError: ''
});

export const MODEL_PAGE_SIZE = MODEL_PAGE;

export async function refresh() {
  try { ui.state = await api().GetState(); } catch { return; }
  // 记下这次取状态的时间：监控页的「更新于」用它。
  ui.stateUpdatedAt = new Date().toISOString();
  if (!['providers', 'quotas', 'monitor', 'exports', 'settings'].includes(ui.activeView)) setView('providers');
  const providers = ui.state?.providers || [];
  if (providers.length && !providers.some((p) => p.name === ui.activeProvider)) {
    ui.activeProvider = providers[0].name;
    writeLocal('providerGateway.activeProvider', ui.activeProvider);
  }
}

export function errorText(e) {
  if (e == null) return '未知错误';
  if (typeof e === 'string') return e;
  if (typeof e === 'object' && e.message) return String(e.message);
  try { return JSON.stringify(e); } catch { return String(e); }
}

export function showDialog(opts = {}) {
  if (ui.dialog?.resolve) ui.dialog.resolve(false);
  return new Promise((resolve) => {
    ui.dialog = {
      kind: opts.kind || 'info',
      title: opts.title || '提示',
      message: opts.message || '',
      detail: opts.detail || '',
      confirmLabel: opts.confirmLabel || '确定',
      cancelLabel: opts.cancelLabel || '取消',
      hint: opts.hint || '',
      danger: Boolean(opts.danger),
      resolve
    };
  });
}

export function closeDialog(value = false) {
  const dialog = ui.dialog;
  ui.dialog = null;
  if (dialog?.resolve) dialog.resolve(value);
}

export function showError(title, err) {
  return showDialog({ kind: 'error', title, message: errorText(err) });
}

export function confirmDialog(message, opts = {}) {
  return showDialog({
    kind: 'confirm',
    title: opts.title || '请确认',
    message,
    hint: opts.hint || '',
    confirmLabel: opts.confirmLabel || '确定',
    cancelLabel: opts.cancelLabel || '取消',
    danger: Boolean(opts.danger)
  }).then(Boolean);
}

export async function call(fn) {
  try { await fn(); } catch (e) { await showError('操作失败', e); }
  await refresh();
}

export function openPresetDialog() {
  ui.endpointEditingName = null;
  ui.endpointError = '';
  ui.endpointForm = {
    name: '', baseUrl: '', protocols: ['openai'], protocolUrls: {},
    modelsUrl: '', quotaUrl: '', quotaFormat: '', quotaAuth: '', apiKey: '', apiKeySet: false
  };
  ui.presetDialogOpen = true;
}

export function closePresetDialog() {
  ui.presetDialogOpen = false;
  ui.presetAddingName = '';
}

export function openCustomEndpointDialog() {
  ui.presetDialogOpen = false;
  ui.presetAddingName = '';
  ui.endpointEditingName = null;
  ui.endpointError = '';
  ui.endpointForm = {
    name: '', baseUrl: '', protocols: ['openai'], protocolUrls: {},
    modelsUrl: '', quotaUrl: '', quotaFormat: '', quotaAuth: '', apiKey: '', apiKeySet: false
  };
  ui.endpointDialogOpen = true;
}

export async function addBuiltinPreset(name) {
  if (!name || ui.presetAddingName) return;
  ui.presetAddingName = name;
  try {
    await api().AddBuiltinProvider(name);
    ui.presetDialogOpen = false;
    ui.presetAddingName = '';
    await refresh();
    selectProvider(name);
  } catch (e) {
    ui.presetAddingName = '';
    await showError('添加预设渠道失败', e);
  }
}

// 打开「检查一下」面板并立刻跑一遍体检。
export function openCheck() {
  ui.checkOpen = true;
  ui.checkReport = null;
  ui.checkError = '';
  runCheck();
}

export function closeCheck() {
  ui.checkOpen = false;
}

// runDiagnostics 跑一遍体检：只读检查，不改任何东西。
export async function runCheck() {
  if (ui.checkBusy) return;
  ui.checkBusy = true;
  ui.checkError = '';
  try {
    ui.checkReport = await api().RunDiagnostics();
  } catch (e) {
    ui.checkReport = null;
    ui.checkError = errorText(e);
  } finally {
    ui.checkBusy = false;
  }
}

// checkAction 处理体检结果里的「去处理」：能就地修的就地修，修不了的把人带到对应页面。
export async function checkAction(action) {
  if (action === 'start_gateway') {
    try {
      await api().StartGateway();
    } catch (e) {
      await showError('启动网关失败', e);
      return;
    }
    await refresh();
    await runCheck();
    return;
  }
  if (action === 'open_settings') { closeCheck(); setView('settings'); return; }
  if (action === 'open_providers') { closeCheck(); setView('providers'); return; }
  if (action === 'open_exports') { closeCheck(); setView('exports'); return; }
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
  ui.providerKeys = {};
  ui.keyDirty = {};
  ui.endpointKeyDirty = false;
  ui.searchText = ui.providerSearchText[name] || '';
  ui.modelLimit = MODEL_PAGE;
  writeLocal('providerGateway.activeProvider', name);
}

export function enabledCountOf(p) {
  return (p.models || []).filter((m) => m.enabled).length;
}

function fmtCreditNumber(value) {
  const n = Number(value);
  if (!Number.isFinite(n)) return '0';
  return Number.isInteger(n) ? String(n) : n.toFixed(2).replace(/0+$/, '').replace(/\.$/, '');
}

function checkinTimeText(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString('zh-CN', { timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', hour12: false });
}

// 把后端签到视图归一化成桌面 UI 的标签、状态色与说明。
export function dailyCheckinMeta(view) {
  const v = view || {};
  const status = v.status || '';
  const at = v.at || '09:00';
  const time = checkinTimeText(v.checkedAt);
  const streak = Number(v.streakDays) > 0 ? '连续 ' + v.streakDays + ' 天' : '';
  if (status === 'claimed') {
    const parts = [];
    if (Number(v.credit) > 0) parts.push('+' + fmtCreditNumber(v.credit) + ' 积分');
    if (streak) parts.push(streak);
    if (time) parts.push(time);
    return { chip: 'chip-success', label: '今日已领取', detail: parts.join(' · ') || v.message || '已领取今日积分' };
  }
  if (status === 'already') {
    const parts = [streak, time].filter(Boolean);
    return { chip: 'chip-success', label: '今日已签到', detail: parts.join(' · ') || '今日已完成' };
  }
  if (status === 'inactive') {
    return { chip: 'chip-muted', label: '活动未开启', detail: '今日跳过，次日重新检查' + (time ? ' · ' + time : '') };
  }
  if (status === 'ineligible') {
    return { chip: 'chip-warn', label: '不可参与', detail: v.message || '当前账号不满足活动条件' };
  }
  if (status === 'pending') {
    return { chip: 'chip-warn', label: '处理中', detail: v.nextRetryAt ? '将在 ' + fmtQuotaReset(v.nextRetryAt) + ' 重试' : '上游处理中，稍后重试' };
  }
  if (status === 'failed') {
    const detail = v.error || v.message || '签到失败';
    return { chip: 'chip-danger', label: '签到失败', detail: v.nextRetryAt ? detail + ' · 将在 ' + fmtQuotaReset(v.nextRetryAt) + ' 重试' : detail };
  }
  if (!v.enabled) {
    return { chip: 'chip-muted', label: '今日未签到', detail: '自动签到已关闭，可点击「立即签到」' };
  }
  if (v.runnable === false) {
    return { chip: 'chip-muted', label: '今日未签到', detail: '渠道已停用，启用渠道后自动执行；可点击「立即签到」' };
  }
  return { chip: 'chip-muted', label: '今日未签到', detail: '将于每天 ' + at + '（北京时间）自动执行' };
}

export function isCheckinBusy(name, action) {
  return Boolean(ui.busy[name + ':checkin:' + action]);
}

export function isDailyCheckinDone(view) {
  if (typeof view?.canRun === 'boolean') return !view.canRun;
  return view?.status === 'claimed' || view?.status === 'already';
}

export async function setWorkBuddyDailyCheckin(name, enabled, at) {
  const key = name + ':checkin:config';
  if (ui.busy[key]) return;
  ui.busy[key] = true;
  try {
    await api().SetWorkBuddyDailyCheckin(name, Boolean(enabled), String(at || '09:00'));
  } catch (e) {
    await showError('保存每日签到设置失败', e);
  } finally {
    delete ui.busy[key];
    await refresh();
  }
}

export async function runWorkBuddyCheckin(name) {
  const key = name + ':checkin:run';
  if (ui.busy[key]) return;
  const provider = (ui.state?.providers || []).find((p) => p.name === name);
  if (isDailyCheckinDone(provider?.dailyCheckin)) return;
  ui.busy[key] = true;
  try {
    await api().RunWorkBuddyCheckin(name);
  } catch (e) {
    await showError('签到未成功', e);
  } finally {
    delete ui.busy[key];
    await refresh();
  }
}

// 按监控记录的 provider/model 查找展示别名（未返回别名时保持原 ID）。
export function displayModelName(state, provider, model) {
  if (!provider || !model) return model || '—';
  const publicId = provider && !model.startsWith(provider + '/') ? provider + '/' + model : model;
  for (const p of (state?.providers || [])) {
    if (p.name !== provider) continue;
    for (const m of (p.models || [])) {
      if (m.publicId === publicId || m.id === model) return m.displayName || m.displayAlias || publicId;
    }
  }
  return publicId;
}

export function providerSearchMatches(p) {
  const q = (ui.providerSearchText[p.name] || '').trim();
  const all = p.models || [];
  if (!q) return all;
  const parts = q.toLowerCase().split(/\s+/).filter(Boolean);
  return all.filter((m) => {
    const hay = (p.name + ' ' + (m.publicId || '') + ' ' + (m.displayName || '') + ' ' + (m.id || '')).toLowerCase();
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

export async function copyText(text, key) {
  try { await api().CopyText(text); }
  catch { try { await navigator.clipboard.writeText(text); } catch { await showError('复制失败', text); return; } }
  if (!key) return;
  ui.copied[key] = true;
  setTimeout(() => { delete ui.copied[key]; }, 1200);
}
