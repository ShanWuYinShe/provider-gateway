<script>
  import { ui, displayModelName, showDialog } from './store.svelte.js';
  import { providerTypeLabel, fmtQuotaTime } from './utils.js';
  import PageHeader from './PageHeader.svelte';

  const empty = { recentLimit: 100, totalRequests: 0, providers: [], clients: [], recent: [] };
  let monitoring = $derived(ui.state?.monitoring || empty);
  let providerRows = $derived.by(() => {
    const byName = new Map((monitoring.providers || []).map((m) => [m.provider, m]));
    return (ui.state?.providers || []).map((p) => ({ provider: p, metric: byName.get(p.name) || null }));
  });
  let summary = $derived.by(() => {
    const rows = monitoring.providers || [];
    let requests = monitoring.totalRequests || 0;
    let providerRequests = 0, successful = 0, duration = 0, input = 0, output = 0, cached = 0, cacheInput = 0;
    for (const m of rows) {
      providerRequests += m.requests || 0;
      successful += m.successful || 0;
      duration += (m.avgDurationMs || 0) * (m.requests || 0);
      input += m.inputTokens || 0;
      output += m.outputTokens || 0;
      if (m.cacheHitRate != null) {
        cached += m.cachedTokens || 0;
        cacheInput += m.inputTokens || 0;
      }
    }
    return {
      requests,
      successRate: requests ? successful * 100 / requests : null,
      avgDuration: providerRequests ? duration / providerRequests : null,
      input,
      output,
      cacheHitRate: cacheInput ? cached * 100 / cacheInput : null
    };
  });

  function trim1(n) {
    const s = Number(n).toFixed(1);
    return s.endsWith('.0') ? s.slice(0, -2) : s;
  }
  function fmtCompact(n) {
    const v = Number(n || 0);
    if (v >= 1000000000) return trim1(v / 1000000000) + 'B';
    if (v >= 1000000) return trim1(v / 1000000) + 'M';
    if (v >= 1000) return trim1(v / 1000) + 'k';
    return String(Math.round(v));
  }
  function fmtRate(rate) {
    return rate == null ? '—' : trim1(Number(rate)) + '%';
  }
  function fmtCacheRate(rate) {
    return rate == null ? '—' : Number(rate).toFixed(1) + '%';
  }
  function fmtDuration(ms) {
    if (ms == null) return '—';
    if (ms < 1000) return Math.max(0, Math.round(ms)) + ' ms';
    return (ms / 1000).toFixed(ms < 10000 ? 2 : 1) + ' s';
  }
  function fmtAt(s) {
    if (!s) return '—';
    const d = new Date(s);
    if (isNaN(d.getTime())) return s;
    const pad = (n) => String(n).padStart(2, '0');
    const hm = pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds());
    const today = new Date();
    if (d.toDateString() === today.toDateString()) return hm;
    return pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
  }
  function providerStatus(metric) {
    if (!metric || !metric.requests) return ['暂无请求', 'chip-muted'];
    if (metric.lastStatus >= 400) return ['最近失败', 'chip-danger'];
    if ((metric.successRate || 0) < 95) return ['成功率偏低', 'chip-warn'];
    return ['正常', 'chip-success'];
  }
  function protocolLabel(p) {
    return ({ openai: 'Chat', anthropic: 'Anthropic', responses: 'Responses' })[p] || p || '—';
  }
  function openErrorDetail(r) {
    showDialog({
      kind: 'error',
      title: '请求失败详情（HTTP ' + r.status + '）',
      message: r.error || '',
      detail: '模型：' + displayModelName(ui.state, r.provider, r.model) + '\n客户端：' + r.client + '\n时间：' + fmtAt(r.startedAt)
    });
  }
</script>

<section class="monitor-view" aria-labelledby="monitorViewTitle">
  <PageHeader id="monitorViewTitle" title="调用监控" subtitle="本次运行的请求统计、Token 用量与缓存命中率（重启应用后清空）">
    <span class="meta-inline"><span class="mini-dot is-on"></span>更新于 {fmtQuotaTime(ui.stateUpdatedAt)} · 每 4 秒自动刷新</span>
  </PageHeader>

  <div class="monitor-summary">
    <div class="card monitor-summary-card" title={summary.requests ? '本次运行期间观测到的请求总数' : '还没有观测到任何请求'}>
      <span class="monitor-summary-label">累计请求</span>
      <strong>{fmtCompact(summary.requests)}</strong>
      <span class="monitor-summary-sub">成功率 {fmtRate(summary.successRate)}</span>
    </div>
    <div class="card monitor-summary-card" title={summary.avgDuration == null ? '还没有请求，算不出平均耗时' : '每次请求的平均处理耗时'}>
      <span class="monitor-summary-label">平均耗时</span>
      <strong>{fmtDuration(summary.avgDuration)}</strong>
      <span class="monitor-summary-sub">请求处理耗时</span>
    </div>
    <div class="card monitor-summary-card" title={summary.input + summary.output ? '本次运行期间消耗的 Token 总数' : '还没有消耗 Token（没有请求，或请求没有上报用量）'}>
      <span class="monitor-summary-label">Token 消耗</span>
      <strong>{fmtCompact((summary.input || 0) + (summary.output || 0))}</strong>
      <span class="monitor-summary-sub">入 {fmtCompact(summary.input)} / 出 {fmtCompact(summary.output)}</span>
    </div>
    <div class="card monitor-summary-card" title={summary.cacheHitRate == null ? '还没有可用的缓存数据' : '按服务商返回数据计算'}>
      <span class="monitor-summary-label">缓存命中率</span>
      <strong>{fmtCacheRate(summary.cacheHitRate)}</strong>
      <span class="monitor-summary-sub">按服务商返回数据计算</span>
    </div>
  </div>

  <section class="card monitor-section" aria-labelledby="providerMetricsTitle">
    <div class="monitor-section-head">
      <div>
        <h2 id="providerMetricsTitle">渠道状态</h2>
        <p>本次运行期间按渠道累计的请求状态与用量。</p>
      </div>
    </div>
    <div class="monitor-table-wrap">
      <table class="monitor-table monitor-table-providers">
        <thead>
          <tr>
            <th>渠道</th>
            <th>状态</th>
            <th class="num">请求</th>
            <th class="num">成功率</th>
            <th class="num">耗时</th>
            <th class="num">输入 / 输出</th>
            <th class="num">缓存</th>
            <th class="num">最近请求</th>
          </tr>
        </thead>
        <tbody>
          {#each providerRows as row (row.provider.name)}
            <tr>
              <td>
                <div class="monitor-primary cell-ellipsis">{row.provider.label || row.provider.name}</div>
                <div class="monitor-secondary cell-ellipsis">{row.provider.name}</div>
              </td>
              <td><span class="chip {providerStatus(row.metric)[1]}" title={row.metric?.lastError || (row.metric ? '累计错误 ' + (row.metric.errors || 0) + ' 次' : '')}>{providerStatus(row.metric)[0]}</span></td>
              <td class="num">{fmtCompact(row.metric?.requests)}</td>
              <td class="num">{fmtRate(row.metric?.requests ? row.metric.successRate : null)}</td>
              <td class="num">{fmtDuration(row.metric?.requests ? row.metric.avgDurationMs : null)}</td>
              <td class="num">{row.metric ? fmtCompact(row.metric.inputTokens) + ' / ' + fmtCompact(row.metric.outputTokens) : '—'}</td>
              <td class="num">{fmtCacheRate(row.metric?.cacheHitRate)}</td>
              <td class="num">{fmtAt(row.metric?.lastRequestAt)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </section>

  <section class="card monitor-section" aria-labelledby="clientMetricsTitle">
    <div class="monitor-section-head">
      <div>
        <h2 id="clientMetricsTitle">客户端使用</h2>
        <p>按最近 {monitoring.recentLimit} 条请求实时统计。</p>
      </div>
    </div>
    {#if (monitoring.clients || []).length}
      <div class="monitor-table-wrap monitor-clients-scroll">
        <table class="monitor-table monitor-table-clients">
          <thead>
            <tr>
              <th>客户端</th>
              <th class="num">请求</th>
              <th class="num">成功率</th>
              <th class="num">Token</th>
              <th class="num">缓存</th>
              <th class="num">最近使用</th>
            </tr>
          </thead>
          <tbody>
            {#each monitoring.clients as c (c.client)}
              <tr>
                <td><div class="monitor-primary cell-ellipsis">{c.client}</div></td>
                <td class="num">{fmtCompact(c.requests)}</td>
                <td class="num">{fmtRate(c.requests ? c.successRate : null)}</td>
                <td class="num">{fmtCompact((c.inputTokens || 0) + (c.outputTokens || 0))}</td>
                <td class="num">{fmtCacheRate(c.cacheHitRate)}</td>
                <td class="num">{fmtAt(c.lastSeenAt)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <div class="empty">
        <div class="empty-title">还没有客户端请求</div>
        <div class="empty-sub">调用网关后，这里会按客户端统计请求数、成功率与 Token 用量。</div>
      </div>
    {/if}
  </section>

  <section class="card monitor-section" aria-labelledby="recentRequestsTitle">
    <div class="monitor-section-head">
      <div>
        <h2 id="recentRequestsTitle">最近请求</h2>
        <p>最近 {monitoring.recentLimit} 条请求（含失败）；失败记录可点击查看错误详情，不保存请求正文。</p>
      </div>
    </div>
    {#if (monitoring.recent || []).length}
      <div class="monitor-table-wrap">
        <table class="monitor-table monitor-table-recent">
          <thead>
            <tr>
              <th>时间</th>
              <th>模型</th>
              <th>客户端</th>
              <th>状态</th>
              <th class="num">耗时</th>
              <th class="num">输入 / 输出</th>
              <th class="num">缓存</th>
            </tr>
          </thead>
          <tbody>
            {#each monitoring.recent as r (r.id)}
              <tr>
                <td class="mono">{fmtAt(r.startedAt)}</td>
                <td>
                  <div class="monitor-primary cell-ellipsis model-cell" title={displayModelName(ui.state, r.provider, r.model)}><span class="mono">{displayModelName(ui.state, r.provider, r.model)}</span></div>
                  <div class="monitor-secondary">{protocolLabel(r.protocol)} · {r.stream ? '流式' : '非流式'}</div>
                </td>
                <td><div class="cell-ellipsis client-cell" title={r.client}>{r.client}</div></td>
                <td>
                  <div class="status-cell">
                    <span class={"monitor-status " + (r.status >= 400 ? 'is-error' : '')}>{r.status}</span>
                    {#if r.error}
                      <button type="button" class="error-detail-link" title={r.error} onclick={() => openErrorDetail(r)}>详情</button>
                    {/if}
                  </div>
                </td>
                <td class="num">{fmtDuration(r.durationMs)}</td>
                <td class="num">{fmtCompact(r.inputTokens)} / {fmtCompact(r.outputTokens)}</td>
                <td class="num">{fmtCacheRate(r.cacheHitRate)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <div class="empty">
        <div class="empty-title">还没有模型请求</div>
        <div class="empty-sub">启动网关并调用任意已启用模型后，这里会显示最近请求。</div>
      </div>
    {/if}
  </section>
</section>
