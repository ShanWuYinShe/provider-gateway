<script>
  import { ui, refresh, call, copyText, confirmDialog, codexConfigGuideContent } from './store.svelte.js';
  import { fmtBytes } from './utils.js';
  import Icon from './Icon.svelte';
  import PageHeader from './PageHeader.svelte';

  function busyKey(h) { return 'harness:' + h.id; }
  function applyKey(h) { return 'harness-apply:' + h.id; }
  function restoreKey(h, b) { return 'harness-restore:' + h.id + ':' + b.id; }
  function hasOwn(obj, key) { return Object.prototype.hasOwnProperty.call(obj, key); }
  function exportPathOf(h) { return hasOwn(ui.exportPaths, h.id) ? ui.exportPaths[h.id] : (h.defaultPath || ''); }
  function configPathOf(h) { return hasOwn(ui.harnessConfigPaths, h.id) ? ui.harnessConfigPaths[h.id] : (h.configPath || ''); }
  function shortPath(p) { return String(p || '').replace(/^\/Users\/[^/]+/, '~'); }
  function fmtBackupTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
  }
  function configFieldHint(h) {
    if (!h) return '';
    if (h.id === 'codex') return '将更新 model_provider、model、model_catalog_json 与 [model_providers.provider-gateway] 区块，保留其它配置与注释；不会修改 Codex 原始 models.json。';
    return '将把带托管标记的 provider-gateway 补丁块写入此 cordis.patch.yml（保留其它补丁，重复应用自动替换旧块），DSH 下次启动即生效，无需再加 --patch。';
  }
  function resultMessage(res, fallback) {
    if (res?.message) return res.message;
    return fallback;
  }

  async function exportHarness(h) {
    if (!h) return;
    const key = busyKey(h);
    if (ui.busy[key]) return;
    const path = exportPathOf(h).trim();
    ui.busy[key] = true;
    try {
      const res = await window.go.main.App.ExportHarness(h.id, path);
      ui.exportPaths[h.id] = res.path || path;
      ui.exportResults[h.id] = {
        ok: true,
        msg: resultMessage(res, '已导出 ' + res.modelCount + ' 个模型（' + fmtBytes(res.bytes) + '）→ ' + res.path)
      };
    } catch (e) {
      ui.exportResults[h.id] = { ok: false, msg: '导出失败: ' + (e?.message || e) };
    } finally {
      delete ui.busy[key];
    }
    await refresh();
  }

  async function applyHarness(h) {
    if (!h) return;
    const key = applyKey(h);
    if (ui.busy[key]) return;
    const exportPath = exportPathOf(h).trim();
    const configPath = configPathOf(h).trim();
    if (!exportPath || !configPath) {
      ui.exportResults[h.id] = { ok: false, msg: '请先填写导出文件路径与 Harness 配置文件路径' };
      return;
    }
    const ok = await confirmDialog(
      '将直接修改以下文件（修改前自动备份，可随时一键还原）：\n\n1. ' + exportPath + '\n2. ' + configPath + '\n\n继续应用到 ' + (h.name || h.id) + '？',
      { title: '应用并备份', hint: '在目标配置中保留其它已有设置与注释', confirmLabel: '应用并备份' }
    );
    if (!ok) return;
    ui.busy[key] = true;
    try {
      const res = await window.go.main.App.ApplyHarness(h.id, exportPath, configPath);
      ui.exportPaths[h.id] = res.path || exportPath;
      ui.harnessConfigPaths[h.id] = configPath;
      ui.exportResults[h.id] = {
        ok: true,
        msg: resultMessage(res, '已应用到 ' + (h.name || h.id) + (res.backupId ? '，修改前状态已备份（' + res.backupId + '）' : ''))
      };
    } catch (e) {
      ui.exportResults[h.id] = { ok: false, msg: '应用失败: ' + (e?.message || e) };
    } finally {
      delete ui.busy[key];
    }
    await refresh();
  }

  async function restoreBackup(h, backup) {
    if (!h || !backup) return;
    const key = restoreKey(h, backup);
    if (ui.busy[key]) return;
    const fileList = (backup.files || []).map((f) => '· ' + f.path + (f.existed ? '' : '（还原时删除此文件）')).join('\n');
    const ok = await confirmDialog(
      '将把以下文件还原到备份「' + backup.label + '」（' + fmtBackupTime(backup.createdAt) + '）：\n\n' + fileList + '\n\n还原前会再次自动备份当前状态，继续还原？',
      { title: '还原 Harness 配置', hint: '还原后可随时使用「还原前自动备份」撤销本次还原', confirmLabel: '还原', danger: true }
    );
    if (!ok) return;
    ui.busy[key] = true;
    try {
      const res = await window.go.main.App.RestoreHarnessBackup(h.id, backup.id);
      ui.exportResults[h.id] = { ok: true, msg: resultMessage(res, '已还原到备份 ' + backup.id) };
    } catch (e) {
      ui.exportResults[h.id] = { ok: false, msg: '还原失败: ' + (e?.message || e) };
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
  let isApplying = $derived(Boolean(current && ui.busy[applyKey(current)]));
  let pathValue = $derived(current ? exportPathOf(current) : '');
  let configPathValue = $derived(current ? configPathOf(current) : '');
  let result = $derived(current ? ui.exportResults[current.id] : null);
  let backups = $derived(current?.backups || []);
  let disabled = $derived(!(current?.modelCount || 0));
  let guide = $derived(current && current.id === 'codex' ? codexConfigGuideContent(pathValue) : null);
</script>

<section class="harness-view" aria-labelledby="harnessExportsTitle">
  <PageHeader id="harnessExportsTitle" title="Harness 导出"
    subtitle={`按当前已启用的 ${ui.state?.enabledCount || 0} 个模型直接维护客户端配置：自动备份原文件、一键应用与还原。`}>
    {#if current}
      <button type="button" class="btn btn-primary" title={current.hint || '直接修改 Harness 配置并自动备份'} disabled={disabled || isApplying || isExporting} onclick={() => applyHarness(current)}>
        <Icon name="download" size={14} />
        <span>{disabled ? '没有已启用的模型' : isApplying ? '应用中…' : '应用并备份'}</span>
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
                {#if current.applied}<span class="chip chip-success">已应用</span>{/if}
              </div>
              <div class="harness-file">{current.fileName || ''} · 当前 {current.modelCount || 0} 个已启用模型</div>
            </div>
          </div>
          <div class="harness-body">
            <p class="harness-desc">{current.description || ''}</p>
            <label class="auto-sync-toggle" title="开启后，模型目录变化、启用状态或网关地址变化时自动更新已应用配置与导出文件">
              <input type="checkbox" checked={Boolean(current.autoSyncEnabled)}
                onchange={(ev) => call(() => window.go.main.App.SetHarnessAutoSync(current.id, ev.currentTarget.checked))} />
              <span class="switch-track" aria-hidden="true"></span>
              <span>自动同步（模型或配置变化时自动更新）</span>
            </label>
            <label class="harness-field" for={'harness-path-' + current.id}><span>导出文件路径</span>
              <input id={'harness-path-' + current.id} type="text" spellcheck="false" autocomplete="off"
                value={pathValue} placeholder={current.defaultPath || ''}
                oninput={(ev) => { ui.exportPaths[current.id] = ev.currentTarget.value; delete ui.exportResults[current.id]; }} />
            </label>
            <label class="harness-field" for={'harness-config-path-' + current.id}><span>Harness 配置文件（直接修改，自动备份）</span>
              <input id={'harness-config-path-' + current.id} type="text" spellcheck="false" autocomplete="off"
                value={configPathValue} placeholder={current.configPath || ''}
                oninput={(ev) => { ui.harnessConfigPaths[current.id] = ev.currentTarget.value; delete ui.exportResults[current.id]; }} />
              <small class="harness-field-hint">{configFieldHint(current)}</small>
            </label>
            {#if guide}
              <details class="config-guide-details">
                <summary>查看手动配置参考（{current.configPath || 'config.toml'}）</summary>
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
            <div class="harness-actions">
              <button type="button" class="btn btn-small" disabled={disabled || isExporting} onclick={() => exportHarness(current)}>
                <Icon name="download" size={13} />{isExporting ? '导出中…' : '仅导出文件（同样自动备份）'}
              </button>
            </div>
            {#if result}
              <div class={"export-result " + (result.ok ? "is-ok" : "is-error")} role={result.ok ? 'status' : 'alert'}>
                <Icon name={result.ok ? 'checkCircle' : 'alert'} size={14} /><span>{result.msg}</span>
              </div>
            {/if}
          </div>
        </article>

        <section class="card harness-backups-card" aria-labelledby={'harnessBackupsTitle-' + current.id}>
          <div class="harness-backups-head">
            <div>
              <h3 id={'harnessBackupsTitle-' + current.id}>备份历史</h3>
              <p>每次应用、覆盖导出或还原前自动创建备份，文件保存在 ~/.provider-gateway/harness-backups/ 下，最多保留 20 份。</p>
            </div>
            <span class="chip">{backups.length} 份</span>
          </div>
          {#if backups.length}
            <div class="harness-backups-list">
              {#each backups as backup (backup.id)}
                <div class="backup-row">
                  <div class="backup-main">
                    <div class="backup-title-line">
                      <span class="backup-label">{backup.label}</span>
                      <time class="backup-time" datetime={backup.createdAt}>{fmtBackupTime(backup.createdAt)}</time>
                    </div>
                    <ul class="backup-files">
                      {#each backup.files || [] as f (f.path)}
                        <li title={f.path}><code>{shortPath(f.path)}</code>{#if !f.existed}<span class="backup-missing">原文件不存在</span>{/if}</li>
                      {/each}
                    </ul>
                  </div>
                  <button type="button" class="btn btn-small" disabled={Boolean(ui.busy[restoreKey(current, backup)])} onclick={() => restoreBackup(current, backup)}>
                    {ui.busy[restoreKey(current, backup)] ? '还原中…' : '还原'}
                  </button>
                </div>
              {/each}
            </div>
          {:else}
            <p class="backup-empty">还没有备份。点击右上角「应用并备份」或下方「仅导出文件」时会自动备份原文件，之后可在这里一键还原。</p>
          {/if}
        </section>
      {:else}
        <div class="card empty"><div class="empty-title">暂无可导出的 harness</div><div class="empty-sub">后端注册导出器后会显示在这里。</div></div>
      {/if}
    </div>
  {:else}
    <div class="card empty"><div class="empty-title">暂无可导出的 harness</div><div class="empty-sub">后端注册导出器后会显示在这里。</div></div>
  {/if}
</section>
