<script>
  import { ui, refresh, call, copyText, confirmDialog, codexConfigGuideContent } from './store.svelte.js';
  import { fmtBytes } from './utils.js';
  import Icon from './Icon.svelte';
  import PageHeader from './PageHeader.svelte';

  function busyKey(h) { return 'harness:' + h.id; }
  function applyKey(h) { return 'harness-apply:' + h.id; }
  function verifyKey(h) { return 'harness-verify:' + h.id; }
  function previewKey(h) { return 'harness-preview:' + h.id; }
  function fileKey(h) { return 'harness-file:' + h.id; }
  function restoreKey(h, b) { return 'harness-restore:' + h.id + ':' + b.id; }
  function hasOwn(obj, key) { return Object.prototype.hasOwnProperty.call(obj, key); }
  // 路径字段的初值：用户在本次会话里改过的优先；否则用视图给的路径
  // （后端已经把「已应用」的实际路径算进去了，重启后不会悄悄回到默认路径）。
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
    return '会保证 Codex 的配置指向这份导出文件、并把请求交给网关；已经指向网关的 provider 段只就地更新（保留你的其它设置），导出列表里已有的模型也会保留；不会改动 Codex 自带的模型目录文件。';
  }
  // DSH 的写入目标是「每个 profile 一份补丁文件」，由界面勾选决定；
  // Codex 只有一个固定目标（它自己的 config.toml），仍用路径输入框。
  function hasTargets(h) { return Array.isArray(h?.targets) && h.targets.length > 0; }
  function selectedTargets(h) { return (h?.targets || []).filter((t) => t.selected); }
  function targetLabel(t) { return t.kind === 'profile' ? (t.displayName || t.label) : shortPath(t.label); }
  // 导出文件路径这块的含义每个 harness 不同（Codex 是模型目录，DSH 是独立补丁文件）：
  // 说明放进输入框的 tooltip，不占页面正文。
  function exportFieldHint(h) {
    if (!h) return '';
    if (h.id === 'dsh') {
      return '独立导出文件：里面是这次导出的全部模型，可用 dsh --profile <name> --patch <文件> 加载（<name> 是 DSH 里的名字，比如 web）；也可以直接并进上面勾选的 DSH 应用里。';
    }
    return 'Codex 的模型目录文件：Codex 的模型选择器用的是这份目录里的模型。';
  }
  function toggleTarget(h, t, checked) {
    if (!h) return;
    const next = new Set(selectedTargets(h).map((x) => x.path));
    if (checked) next.add(t.path); else next.delete(t.path);
    // 勾选只是草稿：真正写盘要再点「应用并备份」。
    // 目标变了，之前那份预览与校验结果就不再作数。
    delete ui.previewResults[h.id];
    delete ui.verifyResults[h.id];
    call(() => window.go.main.App.SetHarnessTargets(h.id, Array.from(next)));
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
      // 导出后磁盘现状变了，预览与校验结果都是针对旧内容的，不再作数。
      delete ui.previewResults[h.id];
      delete ui.verifyResults[h.id];
      delete ui.exportFileResults[h.id];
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
    const usesTargets = hasTargets(h);
    const configPath = usesTargets ? '' : configPathOf(h).trim();
    if (!exportPath || (!usesTargets && !configPath)) {
      ui.exportResults[h.id] = { ok: false, msg: usesTargets ? '请先填写导出文件路径' : '请先填写导出文件路径与 Harness 配置文件路径' };
      return;
    }
    const targetLines = usesTargets
      ? selectedTargets(h).map((t) => '· ' + targetLabel(t) + '（' + t.path + '）').join('\n')
      : '2. ' + configPath;
    const ok = await confirmDialog(
      '将直接修改以下文件（修改前自动备份，可随时一键还原）：\n\n1. ' + exportPath + '\n' + targetLines + '\n\n继续应用到 ' + (h.name || h.id) + '？',
      { title: '应用并备份', hint: '在目标配置中保留其它已有设置与注释', confirmLabel: '应用并备份' }
    );
    if (!ok) return;
    ui.busy[key] = true;
    try {
      const res = await window.go.main.App.ApplyHarness(h.id, exportPath, configPath);
      ui.exportPaths[h.id] = res.path || exportPath;
      if (!usesTargets) ui.harnessConfigPaths[h.id] = configPath;
      // 应用后磁盘现状变了，预览与校验结果都是针对旧内容的，不再作数。
      delete ui.previewResults[h.id];
      delete ui.verifyResults[h.id];
      delete ui.exportFileResults[h.id];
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

  // 用真实客户端校验：Codex 自带 `codex debug models`，能渲染它实际加载的模型目录。
  // 这比「文件写成功了」更能说明导出真的被用上了。
  async function verifyHarness(h) {
    if (!h) return;
    const key = verifyKey(h);
    if (ui.busy[key]) return;
    ui.busy[key] = true;
    delete ui.verifyResults[h.id];
    try {
      const res = await window.go.main.App.VerifyHarness(h.id);
      // wiring 要一起存下来：接线问题单列一块，漏了这个字段真机上就看不到。
      // profiles 同样是：DSH 一次维护好几个 profile，各自有结论，漏了只剩一行汇总。
      ui.verifyResults[h.id] = { status: res?.status || 'unavailable', msg: res?.summary || '校验完成', issues: res?.issues || [], wiring: res?.wiring || [], profiles: res?.profiles || [] };
    } catch (e) {
      ui.verifyResults[h.id] = { status: 'unavailable', msg: '校验失败: ' + (e?.message || e), issues: [], wiring: [] };
    } finally {
      delete ui.busy[key];
    }
    await refresh();
  }

  // 预览：写之前先看看会改哪些文件、动哪些行。
  // 只算不写，用的是和真正应用完全相同的计算路径。
  async function previewHarness(h) {
    if (!h) return;
    const key = previewKey(h);
    if (ui.busy[key]) return;
    ui.busy[key] = true;
    delete ui.previewResults[h.id];
    try {
      const res = await window.go.main.App.PreviewHarness(h.id, exportPathOf(h), hasTargets(h) ? '' : configPathOf(h));
      ui.previewResults[h.id] = { files: res?.files || [], err: '', sig: res?.sig || h.sig };
    } catch (e) {
      ui.previewResults[h.id] = { files: [], err: '预览失败: ' + (e?.message || e), sig: h.sig };
    } finally {
      delete ui.busy[key];
    }
    await refresh();
  }

  // 查看导出文件在磁盘上的真实内容：导出页不再列模型，
  // 这里给的是「磁盘上现在是什么」——与即将写入的内容对不上时一眼能看出来。
  async function showExportFile(h) {
    if (!h) return;
    const key = fileKey(h);
    if (ui.busy[key]) return;
    ui.busy[key] = true;
    delete ui.exportFileResults[h.id];
    try {
      const res = await window.go.main.App.ExportFileContent(h.id);
      ui.exportFileResults[h.id] = {
        path: res?.path || '',
        exists: Boolean(res?.exists),
        content: res?.content || '',
        bytes: res?.bytes || 0,
        truncated: Boolean(res?.truncated),
        masked: Boolean(res?.masked),
        stale: Boolean(res?.stale),
        expectedBytes: res?.expectedBytes || 0,
        modifiedAt: res?.modifiedAt || '',
        err: ''
      };
    } catch (e) {
      ui.exportFileResults[h.id] = { path: '', exists: false, content: '', bytes: 0, truncated: false, masked: false, stale: false, expectedBytes: 0, modifiedAt: '', err: '读取失败: ' + (e?.message || e) };
    } finally {
      delete ui.busy[key];
    }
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
      // 还原把磁盘写回旧状态：预览与校验结果都是针对还原前那份内容的，必须作废。
      delete ui.previewResults[h.id];
      delete ui.verifyResults[h.id];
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
  let verifyResult = $derived(current ? ui.verifyResults[current.id] : null);
  let previewStored = $derived(current ? ui.previewResults[current.id] : null);
  let fileResult = $derived(current ? ui.exportFileResults[current.id] : null);
  // 指纹由后端给（导出内容、网关地址、密钥都在里面）：对不上说明内容变了，这份预览已过期。
  let previewResult = $derived(previewStored && previewStored.sig === current?.sig ? previewStored : null);
  let previewStale = $derived(Boolean(previewStored) && !previewResult);
  let backups = $derived(current?.backups || []);
  let disabled = $derived(!(current?.modelCount || 0));
  let guide = $derived(current && current.id === 'codex' ? codexConfigGuideContent(pathValue) : null);
  // 自动同步开关用 bind:checked 双向绑定：
  // 只写 checked=... 的话，用户点过之后开关的画面会停在旧状态（后端改了也不动）。
  let autoSyncOn = $state(false);
  $effect(() => {
    autoSyncOn = Boolean(current?.autoSyncEnabled);
  });
</script>

<section class="harness-view" aria-labelledby="harnessExportsTitle">
  <PageHeader id="harnessExportsTitle" title="Harness 导出"
    subtitle="按当前已启用的模型直接维护客户端配置：自动备份原文件、一键应用与还原。">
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
                {#if current.appliedStale}
                  <span class="chip chip-warn" title="已应用的配置还是旧内容（模型、网关地址或密钥变了）。重新点「应用并备份」把它更新成最新的。">需重新应用</span>
                {:else if current.applied}
                  <span class="chip chip-success">已应用</span>
                {/if}
              </div>
            </div>
          </div>
          <div class="harness-body">
            <p class="harness-desc">{current.description || ''}</p>
            <label class="auto-sync-toggle" title="开启后，模型目录变化、启用状态或网关地址变化时自动更新已应用配置与导出文件">
              <input type="checkbox" bind:checked={autoSyncOn}
                onchange={(ev) => call(() => window.go.main.App.SetHarnessAutoSync(current.id, ev.currentTarget.checked))} />
              <span class="switch-track" aria-hidden="true"></span>
              <span>自动同步（模型或配置变化时自动更新）</span>
            </label>
            {#if ui.state?.exportRewriteErr}
              <div class="notice notice-error" role="alert"><Icon name="alert" size={14} /><div><strong>导出文件重写失败：</strong>{ui.state.exportRewriteErr}</div></div>
            {/if}
            {#if ui.state?.exportSyncErr}
              <div class="notice notice-error" role="alert"><Icon name="alert" size={14} /><div><strong>自动同步没能更新导出文件：</strong>{ui.state.exportSyncErr}</div></div>
            {/if}
            <label class="harness-field" for={'harness-path-' + current.id}><span>导出文件路径</span>
              <input id={'harness-path-' + current.id} type="text" spellcheck="false" autocomplete="off"
                value={pathValue} placeholder={current.defaultPath || ''} title={exportFieldHint(current)}
                oninput={(ev) => { ui.exportPaths[current.id] = ev.currentTarget.value; delete ui.exportResults[current.id]; delete ui.previewResults[current.id]; delete ui.exportFileResults[current.id]; }} />
            </label>
            {#if hasTargets(current)}
              <section class="harness-targets" aria-label="导出到哪些 DSH 应用">
                <div class="harness-targets-head">
                  <h3 title="DSH 的配置按应用分开：勾上哪个应用，「应用并备份」就把这份配置写进那个应用自己的 cordis.patch.yml（文件里的其它内容原样保留）。勾选只是记住你的选择，真正写盘要再点「应用并备份」。某个应用若没有开启配置热监视（dsh-hmr），改动要重启 DSH 才生效。">导出到哪些 DSH 应用</h3>
                </div>
                <div class="harness-target-list">
                  {#each current.targets as t (t.path)}
                    <label class="harness-target" class:is-custom={t.kind !== 'profile'} title={(t.kind === 'profile' && t.label !== targetLabel(t) ? t.label + ' · ' : '') + t.path}>
                      <input type="checkbox" checked={t.selected} onchange={(ev) => toggleTarget(current, t, ev.currentTarget.checked)} />
                      <span class="harness-target-name">{targetLabel(t)}</span>
                      {#if t.kind !== 'profile'}<span class="harness-target-path">{shortPath(t.path)}</span>{/if}
                    </label>
                  {/each}
                </div>
              </section>
            {:else}
              <label class="harness-field" for={'harness-config-path-' + current.id}><span>Harness 配置文件（直接修改，自动备份）</span>
                <input id={'harness-config-path-' + current.id} type="text" spellcheck="false" autocomplete="off"
                  value={configPathValue} placeholder={current.configPath || ''} title={configFieldHint(current)}
                  oninput={(ev) => { ui.harnessConfigPaths[current.id] = ev.currentTarget.value; delete ui.exportResults[current.id]; delete ui.previewResults[current.id]; delete ui.exportFileResults[current.id]; }} />
              </label>
            {/if}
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
              <button type="button" class="btn btn-small" title="写之前先看看会改哪些文件、动哪些行（只算不写）"
                disabled={Boolean(ui.busy[previewKey(current)])} onclick={() => previewHarness(current)}>
                <Icon name="eye" size={13} />{ui.busy[previewKey(current)] ? '预览中…' : '预览将写入的内容'}
              </button>
              <button type="button" class="btn btn-small" title="看导出文件在磁盘上的真实内容"
                disabled={Boolean(ui.busy[fileKey(current)])} onclick={() => showExportFile(current)}>
                <Icon name="card" size={13} />{ui.busy[fileKey(current)] ? '读取中…' : '查看导出文件'}
              </button>
              {#if current.verifyLabel}
                <button type="button" class="btn btn-small" title={current.verifyHint || '用真实客户端校验导出结果'}
                  disabled={Boolean(ui.busy[verifyKey(current)])} onclick={() => verifyHarness(current)}>
                  <Icon name="checkCircle" size={13} />{ui.busy[verifyKey(current)] ? '校验中…' : current.verifyLabel}
                </button>
              {/if}
            </div>
            {#if previewResult || previewStale}
              <div class="export-result verify-result is-skip preview-panel" role="status">
                <Icon name="info" size={14} />
                <div class="preview-body">
                  {#if previewStale}
                    <strong>这份预览已过期：</strong>
                    <p class="preview-note">模型或设置已经变了，重新点一次「预览将写入的内容」看最新改动。</p>
                  {:else if previewResult?.err}
                    <strong>预览失败：</strong>
                    <p class="preview-err">{previewResult.err}</p>
                  {:else}
                    <strong>点「应用并备份」将写入：</strong>
                    <p class="preview-note">磁盘现状以预览这一刻为准；真正写入前会再核对一遍。</p>
                    {#each previewResult.files as file (file.path)}
                    <div class="preview-file">
                      <div class="preview-file-head">
                        <code>{file.path}</code>
                        <span class="preview-tag">{file.role === 'export' ? '整份生成' : file.role === 'credential' ? 'DSH 凭据' : '你的配置文件'}</span>
                        <span class="preview-tag">{file.changed ? '有改动' : '与磁盘一致'}</span>
                      </div>
                      {#if file.blockAdded}
                        <details class="preview-block">
                          <summary>{file.blockRemoved ? '替换本应用的配置' : '写入本应用的配置'}（{file.blockAdded.split('\n').length} 行）</summary>
                          <pre class="preview-code"><code>{file.blockAdded}</code></pre>
                        </details>
                        {#if file.blockRemoved}
                          <details class="preview-block">
                            <summary>被替换的旧内容（{file.blockRemoved.split('\n').length} 行）</summary>
                            <pre class="preview-code"><code>{file.blockRemoved}</code></pre>
                          </details>
                        {/if}
                      {/if}
                      {#if file.note}
                        <p class="preview-note">{file.note}</p>
                      {:else if (file.added || []).length || (file.removed || []).length}
                        <ul class="preview-lines">
                          {#each file.removed || [] as line, i (i)}<li class="is-del">- {line}</li>{/each}
                          {#each file.added || [] as line, i (i)}<li class="is-add">+ {line}</li>{/each}
                        </ul>
                        {#if file.truncated}<p class="preview-note">差异行数过多，只列了前一部分。</p>{/if}
                      {:else if file.role === 'export'}
                        <p class="preview-note">整份由本应用生成，内容见「查看导出文件」。</p>
                      {:else if file.blockAdded}
                        <p class="preview-note">这一段以外的内容不变。</p>
                      {:else if file.changed}
                        <p class="preview-note">有改动，但差异不在行级（只是顺序或空白不同）。</p>
                      {:else}
                        <p class="preview-note">这个文件不会被改动。</p>
                      {/if}
                    </div>
                  {/each}
                  {/if}
                </div>
              </div>
            {/if}
            {#if fileResult}
              <div class="export-result verify-result is-skip preview-panel" role="status">
                <Icon name="info" size={14} />
                <div class="preview-body">
                  {#if fileResult.err}
                    <strong>读取导出文件失败：</strong>
                    <p class="preview-err">{fileResult.err}</p>
                  {:else if !fileResult.exists}
                    <strong>导出文件还不存在：</strong>
                    <p class="preview-note"><code>{fileResult.path || '导出文件路径'}</code><br />点「仅导出文件」生成它。</p>
                  {:else}
                    <div class="harness-config-head">
                      <span>磁盘上的导出文件</span>
                      <button type="button" class="btn btn-small btn-ghost" onclick={() => copyText(fileResult.content, 'export-file-' + current.id)}>
                        <Icon name="copy" size={13} />{ui.copied['export-file-' + current.id] ? '已复制' : (fileResult.masked ? '复制（已遮住）' : fileResult.truncated ? '复制（前段）' : '复制')}
                      </button>
                    </div>
                    <p class="preview-note"><code>{fileResult.path}</code> · {fmtBytes(fileResult.bytes)}{fileResult.modifiedAt ? ' · 修改于 ' + fileResult.modifiedAt : ''}</p>
                    {#if fileResult.pathSource === 'applied'}
                      <p class="preview-note">这是「已应用」记录里的路径。</p>
                    {:else if fileResult.pathSource === 'default'}
                      <p class="preview-note">这是该 Harness 的默认路径。</p>
                    {/if}
                    {#if fileResult.expectedBytes}
                      {#if fileResult.stale}
                        <p class="preview-note preview-stale"><strong>这份导出文件与当前设置不一致：</strong>模型或设置变了，或文件被别处改过。重新导出或重新应用即可更新。</p>
                      {:else}
                        <p class="preview-note">这份导出文件与当前设置一致。</p>
                      {/if}
                    {/if}
                    <pre class="preview-code export-file-content"><code>{fileResult.content}</code></pre>
                    {#if fileResult.masked}<p class="preview-note">磁盘上写的是真实网关密钥，界面与复制出来的内容里已遮成 ***。</p>{/if}
                    {#if fileResult.truncated}<p class="preview-note">文件太长，只显示了前一段，复制出去的也只是前一段。</p>{/if}
                  {/if}
                </div>
              </div>
            {/if}
            {#if verifyResult}
              <div class={"export-result verify-result " + (verifyResult.status === 'ok' ? "is-ok" : verifyResult.status === 'mismatch' ? "is-error" : "is-skip")} role={verifyResult.status === 'mismatch' ? 'alert' : 'status'}>
                <Icon name={verifyResult.status === 'ok' ? 'checkCircle' : verifyResult.status === 'mismatch' ? 'alert' : 'info'} size={14} />
                <div>
                  <strong>校验结果：</strong>{verifyResult.msg}
                  {#if (verifyResult.profiles || []).length}
                    {#each verifyResult.profiles as p (p.profile || p.label)}
                      <div class="verify-profile">
                        <p class="preview-note"><strong title={p.profile ? 'DSH 里的名字：' + p.profile : p.label}>{shortPath(p.label)}</strong>：{p.summary}</p>
                        {#if (p.issues || []).length}
                          <ul class="verify-issues">
                            {#each p.issues as issue (issue)}<li>{issue}</li>{/each}
                          </ul>
                        {/if}
                        {#if (p.wiring || []).length}
                          <p class="preview-note">还有 {p.wiring.length} 处没接上（{p.label} 可能根本没用上导出的模型）：</p>
                          <ul class="verify-issues is-wiring">
                            {#each p.wiring as issue (issue)}<li>{issue}</li>{/each}
                          </ul>
                        {/if}
                      </div>
                    {/each}
                  {:else}
                    {#if (verifyResult.issues || []).length}
                      <ul class="verify-issues">
                        {#each verifyResult.issues as issue (issue)}<li>{issue}</li>{/each}
                      </ul>
                    {/if}
                    {#if (verifyResult.wiring || []).length}
                      <p class="preview-note">还有 {verifyResult.wiring.length} 处没接上（{current.name || current.id} 可能根本没用上导出的模型）：</p>
                      <ul class="verify-issues is-wiring">
                        {#each verifyResult.wiring as issue (issue)}<li>{issue}</li>{/each}
                      </ul>
                    {/if}
                  {/if}
                </div>
              </div>
            {/if}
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
              <p>每次应用、覆盖导出或还原前自动创建备份，文件保存在 {shortPath(current.backupDir || '~/.provider-gateway/backups')} 下，最多保留 20 份；每份备份一个文件夹，里面是改动前的原文件。</p>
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
        <div class="card empty"><div class="empty-title">暂无可导出的客户端</div><div class="empty-sub">配置好客户端后会显示在这里。</div></div>
      {/if}
    </div>
  {:else}
    <div class="card empty"><div class="empty-title">暂无可导出的客户端</div><div class="empty-sub">配置好客户端后会显示在这里。</div></div>
  {/if}
</section>
