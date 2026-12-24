<script>
  import { ui, displayModelName, showDialog } from './store.svelte.js';
  import { providerTypeLabel } from './utils.js';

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

  function fmtCompact(n) {
    const v = Number(n || 0);
    if (v >= 1000000000) return (v / 1000000000).toFixed(1) + 'B';
    if (v >= 1000000) return (v / 1000000).toFixed(1) + 'M';
    if (v >= 1000) return (v / 1000).toFixed(1) + 'k';
    return String(Math.round(v));
  }
  function fmtRate(rate) {
    return rate == null ? '—' : Number(rate).toFixed(1) + '%';
  }
  function fmtCacheRate(rate) {
    return rate == null ? '—' : Number(rate).toFixed(3) + '%';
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
    const today = new Date();
    if (d.toDateString() === today.toDateString()) return d.toLocaleTimeString();
    return d.toLocaleString(undefined, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
  }
  function providerStatus(metric) {
    if (!metric || !metric.requests) return ['暂无请求', 'chip-muted'];
    if (metric.lastStatus >= 400) return ['最近失败', 'chip-danger'];
    if (metric.errors > 0) return ['部分异常', 'chip-warn'];
    return ['正常', 'chip-success'];
  }
  function protocolLabel(p) {
    return ({ openai: 'Chat', anthropic: 'Anthropic', responses: 'Responses' })[p] || p || '—';
  }
</script>

<section id="monitorView" class="monitor-view" aria-labelledby="monitorViewTitle">
  <header class="export-hero">
    <div class="export-hero-text">
      <h1 id="monitorViewTitle">Provider 调用监控</h1>
      <p class="export-lead">展示本次运行期间的请求状态、Token 消耗、缓存命中率和客户端使用情况。</p>
    </div>
    <div class="quota-hero-actions">
      <span class="hero-chip">自动刷新</span>
    </div>
  </header>

  <div class="monitor-summary">
    <div class="card monitor-summary-card">
      <span class="monitor-summary-label">累计请求</span>
      <strong>{fmtCompact(summary.requests)}</strong>
      <span class="monitor-summary-sub">成功率 {fmtRate(summary.successRate)}</span>
    </div>
    <div class="card monitor-summary-card">
      <span class="monitor-summary-label">平均耗时</span>
      <strong>{fmtDuration(summary.avgDuration)}</strong>
      <span class="monitor-summary-sub">请求处理耗时</span>
    </div>
    <div class="card monitor-summary-card">
      <span class="monitor-summary-label">Token 消耗</span>
      <strong>{fmtCompact((summary.input || 0) + (summary.output || 0))}</strong>
      <span class="monitor-summary-sub">输入 {fmtCompact(summary.input)} · 输出 {fmtCompact(summary.output)}</span>
    </div>
    <div class="card monitor-summary-card">
      <span class="monitor-summary-label">缓存命中率</span>
      <strong>{fmtCacheRate(summary.cacheHitRate)}</strong>
      <span class="monitor-summary-sub">按服务商返回的数据计算</span>
    </div>
  </div>

  <section class="card monitor-section" aria-labelledby="providerMetricsTitle">
    <div class="monitor-section-head">
      <div>
        <h2 id="providerMetricsTitle">Provider 状态</h2>
        <p>各渠道的请求状态与用量。</p>
      </div>
    </div>
    <div class="monitor-table-wrap">
      <table class="monitor-table monitor-provider-table">
        <thead>
          <tr>
            <th>Provider</th>
            <th>状态</th>
            <th class="num">请求</th>
            <th class="num">成功率</th>
            <th class="num">平均耗时</th>
            <th class="num">输入 / 输出</th>
            <th class="num">缓存命中</th>
            <th>最近请求</th>
          </tr>
        </thead>
        <tbody>
          {#each providerRows as row (row.provider.name)}
            <tr>
              <td>
                <div class="monitor-primary">{row.provider.name}</div>
                <div class="monitor-secondary">{row.provider.label || providerTypeLabel(row.provider)}</div>
              </td>
              <td><span class="chip {providerStatus(row.metric)[1]}" title={row.metric?.lastError || ''}>{providerStatus(row.metric)[0]}</span></td>
              <td class="num">{fmtCompact(row.metric?.requests)}</td>
              <td class="num">{fmtRate(row.metric?.requests ? row.metric.successRate : null)}</td>
              <td class="num">{fmtDuration(row.metric?.requests ? row.metric.avgDurationMs : null)}</td>
              <td class="num">{row.metric ? fmtCompact(row.metric.inputTokens) + ' / ' + fmtCompact(row.metric.outputTokens) : '—'}</td>
              <td class="num" title={row.metric?.cacheHitRate == null ? '该渠道暂未提供缓存统计' : ''}>{fmtCacheRate(row.metric?.cacheHitRate)}</td>
              <td>{fmtAt(row.metric?.lastRequestAt)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </section>

  <div class="monitor-two-col">
    <section class="card monitor-section" aria-labelledby="clientMetricsTitle">
      <div class="monitor-section-head">
        <div>
          <h2 id="clientMetricsTitle">客户端使用</h2>
          <p>按最近 {monitoring.recentLimit} 条请求统计。</p>
        </div>
      </div>
      {#if (monitoring.clients || []).length}
        <div class="monitor-table-wrap monitor-clients-scroll">
          <table class="monitor-table monitor-table-compact">
            <thead>
              <tr>
                <th>客户端</th>
                <th class="num">请求</th>
                <th class="num">成功率</th>
                <th class="num">Token</th>
                <th class="num">缓存命中</th>
                <th>最近使用</th>
              </tr>
            </thead>
            <tbody>
              {#each monitoring.clients as c (c.client)}
                <tr>
                  <td><div class="monitor-primary">{c.client}</div></td>
                  <td class="num">{fmtCompact(c.requests)}</td>
                  <td class="num">{fmtRate(c.requests ? c.successRate : null)}</td>
                  <td class="num">{fmtCompact((c.inputTokens || 0) + (c.outputTokens || 0))}</td>
                  <td class="num">{fmtCacheRate(c.cacheHitRate)}</td>
                  <td>{fmtAt(c.lastSeenAt)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {:else}
        <div class="monitor-empty">还没有客户端请求。</div>
      {/if}
    </section>

    <section class="card monitor-section" aria-labelledby="recentLimitTitle">
      <div class="monitor-section-head">
        <div>
          <h2 id="recentLimitTitle">统计说明</h2>
          <p>统计数据仅保存在本机，重启应用后清空。</p>
        </div>
      </div>
      <div class="monitor-bounds">
        <div><b>最近请求</b><span>保留最近 {monitoring.recentLimit} 条</span></div>
        <div><b>渠道统计</b><span>按渠道累计</span></div>
        <div><b>客户端统计</b><span>按最近请求统计</span></div>
        <div><b>错误提示</b><span>过长内容自动省略</span></div>
      </div>
    </section>
  </div>

  <section class="card monitor-section" aria-labelledby="recentRequestsTitle">
    <div class="monitor-section-head">
      <div>
        <h2 id="recentRequestsTitle">最近请求</h2>
        <p>最近 {monitoring.recentLimit} 条请求，包含失败请求；不会保存请求正文或提示词。</p>
      </div>
    </div>
    {#if (monitoring.recent || []).length}
      <div class="monitor-table-wrap">
        <table class="monitor-table monitor-recent-table">
          <thead>
            <tr>
              <th>时间</th>
              <th>模型</th>
              <th>客户端</th>
              <th class="num">状态</th>
              <th class="num">耗时</th>
              <th class="num">输入 / 输出</th>
              <th class="num">缓存命中</th>
              <th>错误</th>
            </tr>
          </thead>
          <tbody>
            {#each monitoring.recent as r (r.id)}
              <tr>
                <td class="mono">{fmtAt(r.startedAt)}</td>
                <td>
                  <div class="monitor-primary" title={r.model || ''}><span class="mono">{displayModelName(ui.state, r.provider, r.model)}</span></div>
                  <div class="monitor-secondary">{protocolLabel(r.protocol)} · {r.stream ? '流式' : '非流式'}</div>
                </td>
                <td>{r.client}</td>
                <td class="num"><span class="monitor-status {r.status >= 400 ? 'is-error' : ''}">{r.status}</span></td>
                <td class="num">{fmtDuration(r.durationMs)}</td>
                <td class="num">{fmtCompact(r.inputTokens)} / {fmtCompact(r.outputTokens)}</td>
                <td class="num">{fmtCacheRate(r.cacheHitRate)}</td>
                <td class="monitor-error">
                  {#if r.error}
                    <button type="button" class="monitor-error-btn" title={r.error} onclick={() => showDialog({ kind: 'error', title: '请求失败详情（HTTP ' + r.status + '）', message: r.error, detail: '模型：' + displayModelName(ui.state, r.provider, r.model) + '\n客户端：' + r.client + '\n时间：' + fmtAt(r.startedAt) })}>{r.error}</button>
                  {:else}—{/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <div class="monitor-empty">还没有模型请求。启动网关并调用任意已启用模型后，这里会显示最近请求。</div>
    {/if}
  </section>
</section>
