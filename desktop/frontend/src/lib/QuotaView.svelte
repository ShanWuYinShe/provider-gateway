<script>
  import { ui, refresh, selectProvider, showError, dailyCheckinMeta, isCheckinBusy, isDailyCheckinDone, setWorkBuddyDailyCheckin, runWorkBuddyCheckin } from './store.svelte.js';
  import { fmtQuotaTime, fmtQuotaReset, providerTypeLabel } from './utils.js';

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
  function windowMeters(q) {
    return (q.metrics || []).filter((m) => m.kind === 'window');
  }
  function meterBarClass(m) {
    if (m.status === 'rate-limited') return 'is-danger';
    if (typeof m.percent === 'number' && m.percent >= 80) return 'is-warn';
    return '';
  }
  function meterValueText(m) {
    if (typeof m.percent === 'number') return '已用 ' + Number(m.percent.toFixed(2)) + '%';
    if (m.status === 'rate-limited') return '已限流';
    return '—';
  }
  function bodyOf(q) {
    const meters = windowMeters(q);
    if (meters.length) {
      return { kind: 'windows', meters, hint: '' };
    }
    const m = (q.metrics || [])[0];
    if (m) {
      const pct = typeof m.percent === 'number' ? Math.max(0, Math.min(100, m.percent)) : null;
      return { kind: 'single', label: m.label || m.kind, text: m.text, percent: pct, resetsAt: m.resetsAt || '', hint: '' };
    }
    if (q.status === 'ok') return { kind: 'single', label: '', text: q.summary || '暂无额度明细', percent: null, resetsAt: '', hint: '' };
    if (q.status === 'no_key') return { kind: 'single', label: '', text: '—', percent: null, resetsAt: '', hint: '设置密钥后即可查询额度' };
    if (q.status === 'error') return { kind: 'single', label: '', text: '—', percent: null, resetsAt: '', hint: q.error || '额度查询失败', isError: true };
    if (q.status === 'unsupported') return { kind: 'single', label: '', text: '—', percent: null, resetsAt: '', hint: q.error || '该渠道没有配置额度接口' };
    return { kind: 'single', label: '', text: '—', percent: null, resetsAt: '', hint: '正在查询额度…' };
  }
  function busyKey(name) { return 'quota:' + name; }
  function quotaOf(p) { return p.quota || { status: 'loading' }; }
  function statusOfQuota(p) { return statusOf(quotaOf(p)); }
  function bodyOfQuota(p) { return bodyOf(quotaOf(p)); }
  function checkinMetaOf(p) { return dailyCheckinMeta(p.dailyCheckin); }
  function checkinDoneOf(p) { return isDailyCheckinDone(p.dailyCheckin); }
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
      <p class="export-lead">实时查看各渠道剩余额度与各周期限额用量，支持单独刷新指定渠道。</p>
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
          {#if bodyOfQuota(p).kind === 'windows'}
            <div class="quota-windows">
              {#each bodyOfQuota(p).meters as m (m.label)}
                <div class="quota-window" title={m.detail || ''}>
                  <div class="quota-window-head">
                    <span class="quota-window-label">{m.label}</span>
                    <span class={"quota-window-value" + (meterBarClass(m) ? ' ' + meterBarClass(m) : '')}>
                      {#if m.status === 'rate-limited'}<em>限流中</em>{/if}{meterValueText(m)}
                    </span>
                  </div>
                  {#if typeof m.percent === 'number'}
                    <div class={"quota-bar" + (meterBarClass(m) ? ' ' + meterBarClass(m) : '')} role="img" aria-label={m.label + ' 已用 ' + Math.round(m.percent) + '%'}>
                      <span style={'width:' + Math.max(0, Math.min(100, m.percent)) + '%'}></span>
                    </div>
                  {/if}
                  {#if m.resetsAt || m.detail}
                    <div class="quota-window-sub">{#if m.resetsAt}重置 {fmtQuotaReset(m.resetsAt)}{/if}{#if !m.resetsAt && m.detail}{m.detail}{/if}</div>
                  {/if}
                </div>
              {/each}
            </div>
          {:else}
            {#if bodyOfQuota(p).label}
              <div class="quota-metric-label">{bodyOfQuota(p).label}</div>
            {/if}
            <div class="quota-metric-text" title={bodyOfQuota(p).text}>{bodyOfQuota(p).text}</div>
            {#if bodyOfQuota(p).percent !== null}
              <div class="quota-bar" role="img" aria-label={'已用 ' + Math.round(bodyOfQuota(p).percent) + '%'}><span style={'width:' + bodyOfQuota(p).percent + '%'}></span></div>
            {/if}
            {#if bodyOfQuota(p).resetsAt}<div class="quota-metric-sub">重置：{fmtQuotaReset(bodyOfQuota(p).resetsAt)}</div>{/if}
            {#if bodyOfQuota(p).hint}<div class={"quota-metric-hint" + (bodyOfQuota(p).isError ? " is-error" : "")} title={bodyOfQuota(p).hint}>{bodyOfQuota(p).hint}</div>{/if}
          {/if}
        </div>
        {#if p.isWorkBuddy && p.dailyCheckin}
          <div class="quota-checkin" id={'quotaCheckin-' + p.name} role="group" aria-label={p.name + ' 每日签到'}>
            <div class="quota-checkin-head">
              <span class="quota-checkin-title">每日签到</span>
              <span class={"chip " + checkinMetaOf(p).chip}>{checkinMetaOf(p).label}</span>
              <label class="switch checkin-switch" title="按北京时间每天自动执行签到">
                <input type="checkbox" checked={p.dailyCheckin.enabled} aria-label={p.name + ' 每日自动签到'}
                  disabled={isCheckinBusy(p.name, 'config')}
                  onchange={(ev) => setWorkBuddyDailyCheckin(p.name, ev.currentTarget.checked, p.dailyCheckin.at)} />
                <span class="switch-track" aria-hidden="true"></span>
                <span class="switch-text">自动签到</span>
              </label>
            </div>
            <div class="quota-checkin-detail" aria-live="polite" title={checkinMetaOf(p).detail}>{checkinMetaOf(p).detail}</div>
            <div class="quota-checkin-controls">
              <label class="checkin-time" title="每日自动签到时间（北京时间 UTC+8）">
                <span>每天</span>
                <input type="time" value={p.dailyCheckin.at || '09:00'} aria-label={p.name + ' 每日签到时间（北京时间）'}
                  disabled={isCheckinBusy(p.name, 'config')}
                  onchange={(ev) => setWorkBuddyDailyCheckin(p.name, p.dailyCheckin.enabled, ev.currentTarget.value)} />
                <span>北京时间</span>
              </label>
              <button type="button" class="btn btn-small btn-primary checkin-run" id={'btnQuotaCheckin-' + p.name}
                disabled={isCheckinBusy(p.name, 'run') || checkinDoneOf(p)}
                title={checkinDoneOf(p) ? '今日已签到或活动已结束，无需重复领取' : '使用当前 WorkBuddy 桌面登录态立即签到'}
                onclick={() => runWorkBuddyCheckin(p.name)}>
                {isCheckinBusy(p.name, 'run') ? '签到中…' : '立即签到'}
              </button>
            </div>
          </div>
        {/if}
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
