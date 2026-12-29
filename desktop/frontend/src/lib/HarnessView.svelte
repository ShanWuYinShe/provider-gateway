<script>
  import { ui, refresh, call, copyText, codexConfigGuideContent } from './store.svelte.js';
  import { fmtBytes } from './utils.js';
  import Icon from './Icon.svelte';
  import PageHeader from './PageHeader.svelte';

  function busyKey(h) { return 'harness:' + h.id; }
  async function exportHarness(h) {
    if (!h) return;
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
  function onTabKeydown(ev) {
    if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(ev.key)) return;
    ev.preventDefault();
    const idx = harnesses.indexOf(current);
    let next = idx;
    if (ev.key === 'ArrowRight') next = (idx + 1) % harnesses.length;
    else if (ev.key === 'ArrowLeft') next = (idx - 1 + harnesses.length) % harnesses.length;
    else if (ev.key === 'Home') next = 0;
    else if (ev.key === 'End') next = harnesses.length - 1;
    const target = harnesses[next];
    if (target) {
      ui.activeHarness = target.id;
      document.getElementById('harness-tab-' + target.id)?.focus();
    }
  }

  let harnesses = $derived(ui.state?.harnesses || []);
  let current = $derived(harnesses.find((h) => h.id === ui.activeHarness) || harnesses[0] || null);
  let isExporting = $derived(Boolean(current && ui.busy[busyKey(current)]));
  let pathValue = $derived(current ? (Object.prototype.hasOwnProperty.call(ui.exportPaths, current.id) ? ui.exportPaths[current.id] : (current.defaultPath || '')) : '');
  let result = $derived(current ? ui.exportResults[current.id] : null);
  let disabled = $derived(!(current?.modelCount || 0));
  let guide = $derived(current && current.id === 'codex' ? codexConfigGuideContent(pathValue) : null);
</script>

<section class="harness-view" aria-labelledby="harnessExportsTitle">
  <PageHeader id="harnessExportsTitle" title="Harness 导出" subtitle={`按当前已启用的 ${ui.state?.enabledCount || 0} 个模型生成对应客户端配置文件；开启自动同步后随模型启用状态自动更新。`}>
    {#if current}
      <button type="button" class="btn btn-primary" disabled={disabled || isExporting} onclick={() => exportHarness(current)}>
        <Icon name="download" size={14} />
        <span>{disabled ? '没有已启用的模型' : isExporting ? '导出中…' : '导出文件'}</span>
      </button>
    {/if}
  </PageHeader>

  {#if harnesses.length}
    <div class="harness-tabs" role="tablist" aria-label="选择 Harness" tabindex="0" onkeydown={onTabKeydown}>
      {#each harnesses as h (h.id)}
        <button type="button" id={'harness-tab-' + h.id} class={"harness-tab" + (current && h.id === current.id ? " is-active" : "")} role="tab"
          aria-selected={current && h.id === current.id ? 'true' : 'false'} aria-controls="harnessPanel"
          tabindex={current && h.id === current.id ? 0 : -1}
          onclick={() => ui.activeHarness = h.id}>{h.name || h.id}</button>
      {/each}
    </div>

    <div id="harnessPanel" role="tabpanel" aria-labelledby={current ? 'harness-tab-' + current.id : undefined}>
      {#if current}
        <article class="card harness-card" data-harness={current.id}>
          <div class="harness-card-head">
            <div class="harness-icon" aria-hidden="true"><Icon name="download" size={18} /></div>
            <div class="harness-identity">
              <div class="harness-title-row">
                <h2>{current.name || current.id}</h2>
                <span class="chip">{current.format || ''}</span>
              </div>
              <div class="harness-file">{current.fileName || ''} · 将导出 {current.modelCount || 0} 个已启用模型</div>
            </div>
          </div>
          <div class="harness-body">
            <p class="harness-desc">{current.description || ''}</p>
            <label class="auto-sync-toggle" title="开启后，刷新模型列表或调整模型启用状态时自动更新该 harness 的导出文件">
              <input type="checkbox" checked={Boolean(current.autoSyncEnabled)}
                onchange={(ev) => call(() => window.go.main.App.SetHarnessAutoSync(current.id, ev.currentTarget.checked))} />
              <span class="switch-track" aria-hidden="true"></span>
              <span>自动同步导出文件</span>
            </label>
            <label class="harness-field" for={'harness-path-' + current.id}><span>导出路径</span>
              <input id={'harness-path-' + current.id} type="text" spellcheck="false" autocomplete="off"
                value={pathValue} placeholder={current.defaultPath || ''}
                oninput={(ev) => { ui.exportPaths[current.id] = ev.currentTarget.value; delete ui.exportResults[current.id]; }} />
            </label>
            {#if guide}
              <details class="config-guide-details">
                <summary>查看 Codex 配置片段（{current.configPath || 'config.toml'}）</summary>
                <div class="harness-config-guide">
                  <div class="harness-config-head">
                    <span>config.toml</span>
                    <button type="button" class="btn btn-small btn-ghost" onclick={() => copyText(guide.snippet, 'codex-guide')}>
                      <Icon name="copy" size={13} />{ui.copied['codex-guide'] ? '已复制' : '复制'}
                    </button>
                  </div>
                  <pre class="harness-config-code"><code>{guide.snippet}</code></pre>
                  <p class="harness-config-note">{guide.note}</p>
                </div>
              </details>
            {/if}
            <p class="harness-hint"><Icon name="info" size={14} /><span>{current.hint || ''}</span></p>
            {#if result}
              <div class={"export-result " + (result.ok ? "is-ok" : "is-error")} role={result.ok ? 'status' : 'alert'}>
                <Icon name={result.ok ? 'checkCircle' : 'alert'} size={14} /><span>{result.msg}</span>
              </div>
            {/if}
          </div>
        </article>
      {:else}
        <div class="card empty"><div class="empty-title">暂无可导出的 harness</div><div class="empty-sub">后端注册导出器后会显示在这里。</div></div>
      {/if}
    </div>
  {:else}
    <div class="card empty"><div class="empty-title">暂无可导出的 harness</div><div class="empty-sub">后端注册导出器后会显示在这里。</div></div>
  {/if}
</section>
