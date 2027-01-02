<script>
  import { ui, selectProvider, dailyCheckinMeta, isCheckinBusy, isDailyCheckinDone, setWorkBuddyDailyCheckin, runWorkBuddyCheckin, showError } from './store.svelte.js';
  import { fmtQuotaTime, fmtQuotaReset, providerTypeLabel } from './utils.js';
  import Icon from './Icon.svelte';
  import PageHeader from './PageHeader.svelte';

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
  function meterBarClass(m) {
    if (m.status === 'rate-limited' || (typeof m.percent === 'number' && m.percent >= 100)) return 'is-danger';
    if (typeof m.percent === 'number' && m.percent >= 80) return 'is-warn';
    return '';
  }
  function clampPct(v) {
    return Math.max(0, Math.min(100, v));
  }
  function windowText(m) {
    if (m.status === 'rate-limited' && !(m.text || '').includes('限流')) {
      return (m.text && m.text !== '—' ? m.text + ' · ' : '') + '已限流';
    }
    return m.text || (typeof m.percent === 'number' ? '已用 ' + Number(m.percent.toFixed(2)) + '%' : '—');
  }
  function quotaOf(p) { return p.quota || { status: 'loading' }; }
  // 后端额度提示多为英文，这里统一翻成中文；未识别的原样保留。
  const QUOTA_MESSAGES = {
    'no quotaUrl configured for this provider': '该渠道未配置额度查询接口',
    'response is not valid JSON': '响应不是合法 JSON'
  };
  function quotaMessage(text) {
    const raw = String(text || '').trim();
    if (!raw) return '';
    if (QUOTA_MESSAGES[raw]) return QUOTA_MESSAGES[raw];
    const key = raw.match(/^(.*?)\s+api key not configured$/);
    if (key) return (key[1] ? key[1] + ' ' : '') + '未配置 API 密钥';
    const fmt = raw.match(/^quotaFormat:\s*(.+)$/);
    if (fmt) return '额度解析失败：' + (QUOTA_MESSAGES[fmt[1]] || fmt[1]);
    // 业务错误是前缀 + 自由文本，不能走整串精确匹配的表。
    const biz = raw.match(/^quota endpoint error:\s*(.+)$/);
    if (biz) return '额度接口返回错误：' + biz[1];
    return raw;
  }
  function hasCheckin(p) { return Boolean(p.isWorkBuddy && p.dailyCheckin); }
  // 渠道类型行的完整文案：截断时用 title 兜底。
  function quotaTypeText(p) {
    const t = providerTypeLabel(p);
    return t && t !== p.name && t !== (p.label || p.name) ? p.name + ' · ' + t : p.name;
  }
  function busyKey(name) { return 'quota:' + name; }
  function valuesEntries(q) {
    return q && q.values ? Object.entries(q.values) : [];
  }

  async function refreshQuotas() {
    if (ui.busy[busyKey('all')]) return;
    ui.busy[busyKey('all')] = true;
    try { await window.go.main.App.RefreshQuotas(); }
    catch (e) { await showError('刷新额度失败', e); }
    finally { delete ui.busy[busyKey('all')]; }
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

<section class="quota-view" aria-labelledby="quotaViewTitle">
  <PageHeader id="quotaViewTitle" title="额度总览" subtitle="实时查看各渠道剩余额度、周期限额与每日签到状态">
    <span class="meta-inline"><span class="mini-dot is-on"></span>
      更新于 {fmtQuotaTime(ui.state?.quotaUpdatedAt)}{#if ui.state?.quotaRefreshIntervalSeconds} · 每 {Math.round(ui.state.quotaRefreshIntervalSeconds / 60)} 分钟自动刷新{/if}
    </span>
    <button id="btnRefreshQuotas" type="button" class="btn btn-primary" disabled={Boolean(ui.busy[busyKey('all')])} onclick={refreshQuotas}>
      <span class={ui.busy[busyKey('all')] ? 'spin' : ''}><Icon name="refresh" size={14} /></span>
      <span>{ui.busy[busyKey('all')] ? '刷新中…' : '刷新额度'}</span>
    </button>
  </PageHeader>

  <div class="quota-grid">
    {#each ui.state?.providers || [] as p (p.name)}
      <article class="card quota-card" aria-label={p.name + ' 额度'}>
        <div class="quota-card-head">
          <div class="quota-title-box">
            <div class="quota-provider" title={p.label || p.name}>{p.label || p.name}</div>
            <div class="quota-type" title={quotaTypeText(p)}>{quotaTypeText(p)}</div>
          </div>
          <span class={"chip " + statusOf(quotaOf(p))[1]}>{statusOf(quotaOf(p))[0]}</span>
        </div>

        <div class={"quota-body" + (hasCheckin(p) ? " with-checkin" : " without-checkin")}>
          {#if quotaOf(p).status === 'loading'}
            <div class="quota-skeleton" aria-label="正在查询额度">
              <span></span><span></span>
            </div>
          {:else if quotaOf(p).status === 'no_key'}
            <div class="quota-empty-state">
              <div class="quota-placeholder">—</div>
              <p>{quotaMessage(quotaOf(p).error) || '设置密钥后即可查询额度'}</p>
              <button type="button" class="btn btn-small" onclick={() => selectProvider(p.name)}>去配置密钥</button>
            </div>
          {:else if quotaOf(p).status === 'error'}
            <div class="quota-error-text">{quotaMessage(quotaOf(p).error || quotaOf(p).summary) || '额度查询失败'}</div>
          {:else if quotaOf(p).status === 'unsupported'}
            <div class="quota-muted-text">{quotaMessage(quotaOf(p).summary || quotaOf(p).error) || '该渠道不支持额度查询'}</div>
          {:else}
            {@const others = (quotaOf(p).metrics || []).filter((m) => m.kind !== 'window')}
            {@const windows = (quotaOf(p).metrics || []).filter((m) => m.kind === 'window')}
            {#if others.length}
              <div class="quota-metrics-list">
                {#each others as m, i (`${m.label}-${i}`)}
                  <div class={"quota-metric-line" + (i === 0 ? " is-primary" : "")} title={m.detail || m.text || ''}>
                    {#if m.label && !(m.text || '').includes(m.label)}
                      <span class="quota-metric-label">{m.label}</span>
                    {/if}
                    <span class="quota-metric-value">{m.text || '—'}</span>
                    {#if m.kind === 'used' && typeof m.percent === 'number'}
                      <div class={"quota-bar " + meterBarClass(m)} role="img" aria-label={m.label + ' 已用 ' + Math.round(m.percent) + '%'}>
                        <span style={'width:' + clampPct(m.percent) + '%'}></span>
                      </div>
                    {/if}
                    {#if m.resetsAt}<div class="quota-sub-line">重置 {fmtQuotaReset(m.resetsAt)}</div>{/if}
                  </div>
                {/each}
              </div>
            {/if}
            {#if windows.length}
              <div class="quota-windows">
                {#each windows as m, i (`${m.label}-${i}`)}
                  <div class="quota-window" title={m.detail || ''}>
                    <div class="quota-window-head">
                      <span class="quota-window-label">{m.label}</span>
                      <span class={"quota-window-value " + meterBarClass(m)}>{windowText(m)}</span>
                    </div>
                    {#if typeof m.percent === 'number'}
                      <div class={"quota-bar " + meterBarClass(m)} role="img" aria-label={m.label + ' ' + windowText(m)}>
                        <span style={'width:' + clampPct(m.percent) + '%'}></span>
                      </div>
                    {/if}
                    {#if m.resetsAt || (m.detail && m.status === 'rate-limited')}
                      <div class="quota-window-sub">{#if m.resetsAt}重置 {fmtQuotaReset(m.resetsAt)}{#if m.status === 'rate-limited' && m.detail} · {/if}{/if}{#if m.status === 'rate-limited' && m.detail}{m.detail}{/if}</div>
                    {/if}
                  </div>
                {/each}
              </div>
            {/if}
            {#if !others.length && !windows.length}
              <div class="quota-metric-value">{quotaOf(p).summary || '暂无额度明细'}</div>
            {/if}
            {#if valuesEntries(quotaOf(p)).length}
              <dl class="quota-values">
                {#each valuesEntries(quotaOf(p)) as [k, v] (`${k}`)}
                  <div class="quota-value-item"><dt>{k}</dt><dd>{v}</dd></div>
                {/each}
              </dl>
            {/if}
          {/if}
        </div>

        {#if p.isWorkBuddy && p.dailyCheckin}
          <div class="quota-checkin" id={'quotaCheckin-' + p.name} role="group" aria-label={p.name + ' 每日签到'}>
            <div class="quota-checkin-head">
              <span class="quota-checkin-title">每日签到</span>
              <span class={"chip " + dailyCheckinMeta(p.dailyCheckin).chip}>{dailyCheckinMeta(p.dailyCheckin).label}</span>
            </div>
            <div class="quota-checkin-detail" aria-live="polite" title={dailyCheckinMeta(p.dailyCheckin).detail}>{dailyCheckinMeta(p.dailyCheckin).detail}</div>
            <div class="quota-checkin-controls">
              <label class="switch switch-compact" title="按北京时间每天自动执行签到" aria-label={p.name + ' 每日自动签到'}>
                <input type="checkbox" checked={p.dailyCheckin.enabled} aria-label={p.name + ' 每日自动签到'}
                  disabled={isCheckinBusy(p.name, 'config')}
                  onchange={(ev) => setWorkBuddyDailyCheckin(p.name, ev.currentTarget.checked, p.dailyCheckin.at)} />
                <span class="switch-track" aria-hidden="true"></span>
              </label>
              <label class="checkin-time" title="每日自动签到时间（北京时间 UTC+8）">
                <input type="time" value={p.dailyCheckin.at || '09:00'} aria-label={p.name + ' 每日签到时间（北京时间）'}
                  disabled={isCheckinBusy(p.name, 'config')}
                  onchange={(ev) => setWorkBuddyDailyCheckin(p.name, p.dailyCheckin.enabled, ev.currentTarget.value)} />
              </label>
              <button type="button" class={"btn btn-small checkin-run-btn " + (isDailyCheckinDone(p.dailyCheckin) ? '' : 'btn-primary')}
                disabled={isCheckinBusy(p.name, 'run') || isDailyCheckinDone(p.dailyCheckin)}
                title={isDailyCheckinDone(p.dailyCheckin) ? '今日已签到或活动已结束，无需重复领取' : '使用当前 WorkBuddy 桌面登录态立即签到（北京时间）'}
                onclick={() => runWorkBuddyCheckin(p.name)}>
                {isCheckinBusy(p.name, 'run') ? '签到中…' : isDailyCheckinDone(p.dailyCheckin) ? '今日无需签到' : '立即签到'}
              </button>
            </div>
          </div>
        {/if}

        <div class="quota-card-foot">
          <span class="quota-provider-state"><span class={"mini-dot " + (p.enabled ? 'is-on' : 'is-off')}></span>{p.enabled ? '渠道已启用' : '渠道已停用'}</span>
          <div class="quota-card-actions">
            <button type="button" class="btn btn-small btn-ghost btn-icon" aria-label={'刷新 ' + p.name + ' 额度'} title="刷新该渠道额度" disabled={Boolean(ui.busy[busyKey(p.name)])} onclick={() => refreshProvider(p.name)}>
              <Icon name="refresh" size={13} />
            </button>
            <button type="button" class="btn btn-small btn-ghost" onclick={() => selectProvider(p.name)}>管理渠道</button>
          </div>
        </div>
      </article>
    {/each}
  </div>
</section>
