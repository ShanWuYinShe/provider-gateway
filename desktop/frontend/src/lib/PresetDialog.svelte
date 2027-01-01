<script>
  import { ui, addBuiltinPreset, closePresetDialog, openCustomEndpointDialog } from './store.svelte.js';
  import Icon from './Icon.svelte';

  let dialogEl = $state(null);
  let searchEl = $state(null);
  let presetQuery = $state('');

  $effect(() => {
    if (!dialogEl) return;
    if (ui.presetDialogOpen && !dialogEl.open) {
      presetQuery = '';
      dialogEl.showModal();
      setTimeout(() => searchEl?.focus(), 0);
    } else if (!ui.presetDialogOpen && dialogEl.open) {
      dialogEl.close();
    }
  });

  // 预设按来源分组展示：国内厂商 / 海外厂商 / 本机服务。
  const REGION_GROUPS = [
    { key: 'cn', label: '国内厂商' },
    { key: 'global', label: '海外厂商' },
    { key: 'local', label: '本机服务' }
  ];

  let unadded = $derived((ui.state?.presets || []).filter((p) => !p.added));
  let available = $derived.by(() => {
    const q = presetQuery.trim().toLowerCase();
    if (!q) return unadded;
    return unadded.filter((p) => `${p.name || ''} ${p.label || ''} ${p.description || ''} ${p.baseUrl || ''}`.toLowerCase().includes(q));
  });
  let groups = $derived.by(() =>
    REGION_GROUPS
      .map((g) => ({ ...g, items: available.filter((p) => (p.region || 'global') === g.key) }))
      .filter((g) => g.items.length)
  );
  let allBusy = $derived(Boolean(ui.presetAddingName));

  function onCancel(ev) {
    ev.preventDefault();
    closePresetDialog();
  }
</script>

{#if ui.presetDialogOpen}
  <dialog id="presetDialog" class="endpoint-dialog preset-dialog" bind:this={dialogEl}
    aria-labelledby="presetDialogTitle" onclose={closePresetDialog} oncancel={onCancel}
    onclick={(ev) => { if (ev.target === ev.currentTarget) closePresetDialog(); }}>
    <div class="dialog-head">
      <div>
        <h2 id="presetDialogTitle">添加渠道</h2>
        <p class="dialog-hint">选择内置预设可自动填好协议、模型目录与额度接口；其它服务商使用自定义端点。</p>
      </div>
      <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭对话框" onclick={closePresetDialog}>
        <Icon name="x" size={16} />
      </button>
    </div>
    <div class="preset-search-bar">
      <label class="search-field preset-search-field">
        <span class="search-icon" aria-hidden="true"><Icon name="search" size={15} /></span>
        <input bind:this={searchEl} type="text" placeholder="搜索内置预设名称、说明或地址…" aria-label="搜索内置预设"
          bind:value={presetQuery} spellcheck="false" autocomplete="off" />
        {#if presetQuery}
          <button type="button" class="search-clear" aria-label="清除预设搜索" onclick={() => presetQuery = ''}>
            <Icon name="x" size={13} />
          </button>
        {/if}
      </label>
    </div>
    <div class="dialog-body preset-scroll-body">
      {#if unadded.length}
        {#if groups.length}
          {#each groups as g (g.key)}
            <div class="preset-group">
              <div class="preset-section-label">{g.label}（{g.items.length}）</div>
              <div class="preset-grid">
                {#each g.items as p (p.name)}
                  <button type="button" class="preset-option" disabled={allBusy} title={p.description || p.baseUrl || p.name} onclick={() => addBuiltinPreset(p.name)}>
                    <span class="preset-badge" aria-hidden="true">{(p.label || p.name).slice(0, 1).toUpperCase()}</span>
                    <span class="preset-option-main">
                      <span class="preset-option-name">{p.label || p.name}</span>
                      <span class="preset-option-desc">{p.description || p.baseUrl || p.name}</span>
                    </span>
                    <span class="preset-add-affordance" aria-hidden="true">
                      {#if ui.presetAddingName === p.name}<span class="adding-text">添加中…</span>{:else}<Icon name="plus" size={15} />{/if}
                    </span>
                  </button>
                {/each}
              </div>
            </div>
          {/each}
        {:else}
          <p class="preset-no-match">没有匹配的内置预设，可以使用下方自定义端点。</p>
        {/if}
      {:else}
        <div class="notice notice-info preset-all-added"><Icon name="checkCircle" size={15} /><div>所有内置预设都已添加到渠道列表。</div></div>
      {/if}

    </div>
    <div class="preset-footer">
      <div class="preset-footer-text">
        <strong>找不到对应的服务商？</strong>
        <span>可手动填写任意 OpenAI / Anthropic / Responses 兼容端点</span>
      </div>
      <button id="btnCustomFromPreset" type="button" class="btn" onclick={openCustomEndpointDialog}>使用自定义 API 端点</button>
    </div>
  </dialog>
{/if}
