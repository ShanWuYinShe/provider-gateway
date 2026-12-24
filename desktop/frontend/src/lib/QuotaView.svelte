<script>
  import { ui, refresh, selectProvider, showError } from './store.svelte.js';
  import { fmtQuotaTime, providerTypeLabel } from './utils.js';

  function statusOf(q) {
    const map = {
      ok: ['正常', 'chip-success'],
      no_key: ['未设置密钥', 'chip-muted'],
      error: ['查询失败', 'chip-danger'],
      unsupported: ['不支持', 'chip-muted'],
      loading: ['查询中…', 'chip-muted']
    };
    return map[q.status] || [q.status || '未知', 'chip-muted'];
  }
  function bodyOf(q) {
    const m = (q.metrics || [])[0];
    if (m) {
      const pct = typeof m.percent === 'number' ? Math.max(0, Math.min(100, m.percent)) : null;
      return { label: m.label || m.kind, text: m.text, percent: pct, resetsAt: m.resetsAt || '', hint: '' };
    }
    if (q.status === 'ok') return { label: '', text: q.summary || '暂无额度明细', percent: null, resetsAt: '', hint: '' };
    if (q.status === 'no_key') return { label: '', text: '—', percent: null, resetsAt: '', hint: '设置密钥后即可查询额度' };
    if (q.status === 'error') return { label: '', text: '—', percent: null, resetsAt: '', hint: q.error || '额度查询失败', isError: true };
    if (q.status === 'unsupported') return { label: '', text: '—', percent: null, resetsAt: '', hint: q.error || '该渠道没有配置额度接口' };
    return { label: '', text: '—', percent: null, resetsAt: '', hint: '正在查询额度…' };
  }
  function busyKey(name) { return 'quota:' + name; }
  function quotaOf(p) { return p.quota || { status: 'loading' }; }
  function statusOfQuota(p) { return statusOf(quotaOf(p)); }
  function bodyOfQuota(p) { return bodyOf(quotaOf(p)); }
  async function refreshQuotas() {
    if (ui.busy[busyKey('all')]) return;
    ui.busy[busyKey('all')] = true;
    try { await window.go.main.App.RefreshQuotas(); }
    catch (e) { await showError('刷新额度失败', e); }
    finally { delete ui.busy[busyKey('all')]; }
    await refresh();
  }
  async function refreshProvider(name) {
    const key = busyKey(name);
    if (ui.busy[key]) return;
    ui.busy[key] = true;
    try {
      const view = await window.go.main.App.RefreshProviderQuota(name);
      const provider = (ui.state?.providers || []).find((p) => p.name === name);
      if (provider) provider.quota = view;
      if (ui.state) ui.state.quotaUpdatedAt = new Date().toISOString();
    } catch (e) {
      await showError('刷新 ' + name + ' 额度失败', e);
    } finally {
      delete ui.busy[key];
    }
  }
</script>

<section id="quotaView" class="quota-view" aria-labelledby="quotaViewTitle">
  <header class="export-hero">
    <div class="export-hero-text">
      <h1 id="quotaViewTitle">Provider 额度总览</h1>
      <p class="export-lead">实时查看各渠道剩余额度；没有额度数据时会如实标明，不会显示估算值。</p>
    </div>
    <div class="quota-hero-actions">
      <span class="hero-chip" id="quotaUpdatedText">更新于 {fmtQuotaTime(ui.state?.quotaUpdatedAt)}</span>
      {#if ui.state?.quotaRefreshIntervalSeconds}
        <span class="hero-chip" title="自动刷新额度">每 {Math.round(ui.state.quotaRefreshIntervalSeconds / 60)} 分钟自动刷新</span>
      {/if}
      <button id="btnRefreshQuotas" type="button" class="btn btn-small btn-primary" disabled={Boolean(ui.busy[busyKey('all')])} onclick={refreshQuotas}>{ui.busy[busyKey('all')] ? '刷新中…' : '刷新额度'}</button>
    </div>
  </header>
  <div id="quotaGrid" class="quota-grid" aria-live="polite">
    {#each ui.state?.providers || [] as p (p.name)}
      <article class="card quota-card" aria-label={p.name + ' 额度'}>
        <div class="quota-card-head">
          <div>
            <div class="quota-provider">{p.name}</div>
            <div class="quota-type">{p.label || providerTypeLabel(p)}</div>
          </div>
          <span class={"chip " + statusOfQuota(p)[1]} title={quotaOf(p).error || quotaOf(p).summary || ''}>{statusOfQuota(p)[0]}</span>
        </div>
        <div class="quota-metric">
          {#if bodyOfQuota(p).label}
            <div class="quota-metric-label">{bodyOfQuota(p).label}</div>
          {/if}
          <div class="quota-metric-text" title={bodyOfQuota(p).text}>{bodyOfQuota(p).text}</div>
          {#if bodyOfQuota(p).percent !== null}
            <div class="quota-bar" role="img" aria-label={'已用 ' + Math.round(bodyOfQuota(p).percent) + '%'}><span style={'width:' + bodyOfQuota(p).percent + '%'}></span></div>
          {/if}
          {#if bodyOfQuota(p).resetsAt}<div class="quota-metric-sub">重置：{bodyOfQuota(p).resetsAt}</div>{/if}
          {#if bodyOfQuota(p).hint}<div class={"quota-metric-hint" + (bodyOfQuota(p).isError ? " is-error" : "")} title={bodyOfQuota(p).hint}>{bodyOfQuota(p).hint}</div>{/if}
        </div>
        <div class="quota-card-foot">
          <span>{p.enabled ? '渠道已启用' : '渠道已停用'}</span>
          <div class="quota-card-actions">
            <button class="btn btn-small btn-ghost btn-icon" aria-label={'刷新 ' + p.name + ' 额度'} title="刷新该渠道额度" disabled={Boolean(ui.busy[busyKey(p.name)])} onclick={() => refreshProvider(p.name)}>
              <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12a9 9 0 0 0-15.5-6.36L3 8"/><path d="M3 3v5h5"/><path d="M3 12a9 9 0 0 0 15.5 6.36L21 16"/><path d="M21 21v-5h-5"/></svg>
            </button>
            <button class="btn btn-small btn-ghost" onclick={() => selectProvider(p.name)}>管理渠道</button>
          </div>
        </div>
      </article>
    {/each}
  </div>
</section>
