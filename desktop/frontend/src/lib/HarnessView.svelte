<script>
  import { ui, refresh, call, copyText, codexConfigGuideContent } from './store.svelte.js';
  import { fmtBytes } from './utils.js';
  import Icon from './Icon.svelte';

  function pathOf(h) {
    return Object.prototype.hasOwnProperty.call(ui.exportPaths, h.id) ? ui.exportPaths[h.id] : (h.defaultPath || '');
  }
  function busyKey(h) { return 'harness:' + h.id; }
  async function exportHarness(h) {
    const key = busyKey(h);
    if (ui.busy[key]) return;
    const path = (ui.exportPaths[h.id] ?? h.defaultPath ?? '').trim();
    ui.busy[key] = true;
    try {
      const res = await window.go.main.App.ExportHarness(h.id, path);
      ui.exportPaths[h.id] = res.path || path;
      ui.exportResults[h.id] = { ok: true, msg: '已导出 ' + res.modelCount + ' 个模型（' + fmtBytes(res.bytes) + '）→ ' + res.path };
    } catch (e) {
      ui.exportResults[h.id] = { ok: false, msg: '导出失败: ' + (e?.message || e) };
    } finally {
      delete ui.busy[key];
    }
    await refresh();
  }
  let harnesses = $derived(ui.state?.harnesses || []);
  let current = $derived(harnesses.find((h) => h.id === ui.activeHarness) || harnesses[0] || null);
  let isExporting = $derived(Boolean(current && ui.busy[busyKey(current)]));
  let h = $derived(current);
  let pathValue = $derived(h ? pathOf(h) : '');
  let result = $derived(h ? ui.exportResults[h.id] : null);
  let disabled = $derived(!(h?.modelCount || 0));
  let guide = $derived(h && h.id === 'codex' ? codexConfigGuideContent(pathValue) : null);
</script>

<section id="harnessExports" class="harness-exports" aria-labelledby="harnessExportsTitle">
  <header class="export-hero">
    <div class="export-hero-text">
      <h1 id="harnessExportsTitle">Harness 导出</h1>
      <p class="export-lead">按当前<b>已启用</b>的模型生成不同 harness 需要的文件。每个 harness 可单独开启自动同步，刷新模型列表或调整启用状态时自动更新对应导出文件；后续接入的 harness 会自动出现在这里。</p>
    </div>
    <div class="export-hero-actions">
      <div class="auto-sync-bulk" role="group" aria-label="自动同步导出文件批量开关">
        <span class="auto-sync-bulk-label">自动同步</span>
        <button type="button" class="btn btn-small" onclick={() => call(() => window.go.main.App.SetAllHarnessAutoSync(true))}>全部开启</button>
        <button type="button" class="btn btn-small" onclick={() => call(() => window.go.main.App.SetAllHarnessAutoSync(false))}>全部关闭</button>
      </div>
      <span class="hero-chip hero-chip-accent" id="exportEnabledSummary" role="status">已启用 {ui.state?.enabledCount || 0} 个模型</span>
    </div>
  </header>
  <div id="harnessTabs" class="harness-tabs" role="tablist" aria-label="选择 Harness">
    {#each harnesses as h (h.id)}
      <button type="button" class={"harness-tab" + (current && h.id === current.id ? " is-active" : "")} role="tab"
        aria-selected={current && h.id === current.id ? 'true' : 'false'} onclick={() => ui.activeHarness = h.id}>{h.name || h.id}</button>
    {/each}
  </div>
  <div id="harnessCards" class="harness-single" aria-live="polite">
    {#if current}
      <article class="card harness-card" data-harness={h.id} aria-labelledby={'harness-title-' + h.id}>
        <div class="harness-card-head">
          <div class="harness-icon" aria-hidden="true"><Icon name="download" size={18} /></div>
          <div class="harness-identity">
            <div class="harness-title-row">
              <h2 id={'harness-title-' + h.id}>{h.name || h.id}</h2>
              <span class="chip chip-info">{h.format || ''}</span>
              <span class={"chip " + (h.modelCount ? "chip-accent" : "chip-muted")}>已启用 {h.modelCount || 0} 个模型</span>
            </div>
            <div class="harness-file">{h.fileName || ''}</div>
          </div>
        </div>
        <div class="harness-body">
          <p class="harness-desc">{h.description || ''}</p>
          <label class="auto-sync-toggle" title="开启后，刷新模型列表或调整模型启用状态时自动更新该 harness 的导出文件">
            <input type="checkbox" checked={Boolean(h.autoSyncEnabled)}
              onchange={(ev) => call(() => window.go.main.App.SetHarnessAutoSync(h.id, ev.currentTarget.checked))} />
            <span class="switch-track" aria-hidden="true"></span>
            <span>自动同步导出文件</span>
          </label>
          <label class="harness-field" for={'harness-path-' + h.id}><span>导出路径</span>
            <input id={'harness-path-' + h.id} type="text" spellcheck="false" autocomplete="off"
              value={pathValue} placeholder={h.defaultPath || ''}
              oninput={(ev) => { ui.exportPaths[h.id] = ev.currentTarget.value; delete ui.exportResults[h.id]; }} />
          </label>
          {#if guide}
            <div class="harness-config-guide">
              <div class="harness-config-head"><span>Codex 配置（{h.configPath || 'config.toml'}）</span>
                <button type="button" class="btn btn-small btn-ghost" onclick={(ev) => copyText(guide.snippet, 'codex-guide')} title="复制配置"><Icon name="copy" size={13} />{ui.copied['codex-guide'] ? '已复制' : '复制'}</button>
              </div>
              <pre class="harness-config-code"><code>{guide.snippet}</code></pre>
              <p class="harness-config-note">{guide.note}</p>
            </div>
          {/if}
          <p class="harness-hint"><Icon name="info" size={13} /><span>{h.hint || ''}</span></p>
          <div class="harness-footer">
            <div class="harness-actions">
              <button type="button" class="btn btn-primary" disabled={disabled || isExporting} onclick={() => exportHarness(h)}>
                <Icon name="download" size={14} /><span>{disabled ? '没有已启用的模型' : isExporting ? '导出中…' : '导出文件'}</span>
              </button>
            </div>
            <div class="export-result-slot" aria-live="polite">
              {#if result}
                <div class={"export-result " + (result.ok ? "is-ok" : "is-error")} role={result.ok ? 'status' : 'alert'}>
                  <Icon name={result.ok ? 'check' : 'alert'} size={14} /><span>{result.msg}</span>
                </div>
              {/if}
            </div>
          </div>
        </div>
      </article>
    {:else}
      <div class="empty empty-card"><div class="empty-icon"><Icon name="download" size={18} /></div><div class="empty-title">暂无可导出的 harness</div><div class="empty-sub">后端注册导出器后会显示在这里。</div></div>
    {/if}
  </div>
</section>
