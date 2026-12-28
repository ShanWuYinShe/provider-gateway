<script>
  import { ui, addBuiltinPreset, closePresetDialog, openCustomEndpointDialog } from './store.svelte.js';
  import Icon from './Icon.svelte';

  let dialogEl = $state(null);
  let available = $derived((ui.state?.presets || []).filter((p) => !p.added));
  let defaults = $derived(available.filter((p) => p.isDefault));
  let others = $derived(available.filter((p) => !p.isDefault));

  $effect(() => {
    if (!dialogEl) return;
    if (ui.presetDialogOpen && !dialogEl.open) dialogEl.showModal();
    else if (!ui.presetDialogOpen && dialogEl.open) dialogEl.close();
  });

  function onCancel(ev) {
    ev.preventDefault();
    closePresetDialog();
  }
</script>

{#if ui.presetDialogOpen}
  <dialog id="presetDialog" class="endpoint-dialog preset-dialog" bind:this={dialogEl}
    aria-labelledby="presetDialogTitle" onclose={closePresetDialog} oncancel={onCancel}
    onclick={(ev) => { if (ev.target === ev.currentTarget) closePresetDialog(); }} tabindex="-1">
    <div class="preset-form-body">
      <div class="dialog-head">
        <div>
          <h2 id="presetDialogTitle">添加渠道</h2>
          <p class="dialog-hint">选择内置预设可自动填好协议、模型目录与额度接口；其它服务商使用自定义端点。</p>
        </div>
        <button type="button" class="btn btn-small btn-ghost btn-icon" aria-label="关闭对话框" onclick={closePresetDialog}>
          <Icon name="x" size={16} />
        </button>
      </div>
      <div class="dialog-body">
        {#if defaults.length}
          <div class="section-head" style="padding:0"><span class="section-title">默认渠道（未添加）</span></div>
          <div class="preset-list">
            {#each defaults as p (p.name)}
              <button type="button" class="preset-option" disabled={Boolean(ui.presetAddingName)} onclick={() => addBuiltinPreset(p.name)}>
                <span class="preset-option-main">
                  <span class="preset-option-name">{p.label || p.name}</span>
                  <span class="preset-option-desc">{p.description || p.baseUrl || p.name}</span>
                </span>
                <span class="chip chip-accent">{ui.presetAddingName === p.name ? '添加中…' : '添加'}</span>
              </button>
            {/each}
          </div>
        {/if}
        {#if others.length}
          <div class="section-head" style="padding:0"><span class="section-title">内置预设（未添加）</span></div>
          <div class="preset-list">
            {#each others as p (p.name)}
              <button type="button" class="preset-option" disabled={Boolean(ui.presetAddingName)} onclick={() => addBuiltinPreset(p.name)}>
                <span class="preset-option-main">
                  <span class="preset-option-name">{p.label || p.name}</span>
                  <span class="preset-option-desc">{p.description || p.baseUrl || p.name}</span>
                </span>
                <span class="chip chip-accent">{ui.presetAddingName === p.name ? '添加中…' : '添加'}</span>
              </button>
            {/each}
          </div>
        {/if}
        {#if !available.length}
          <div class="notice notice-info" style="margin:0"><Icon name="check" size={15} /><div>所有预设渠道都已添加到渠道列表。</div></div>
        {/if}
        <div class="endpoint-custom-entry">
          <div class="preset-option-main">
            <span class="preset-option-name">自定义 API 端点</span>
            <span class="preset-option-desc">手动填写 Base URL、协议与可选的额度解析格式。</span>
          </div>
          <button id="btnCustomFromPreset" type="button" class="btn btn-primary" onclick={openCustomEndpointDialog}>填写自定义端点</button>
        </div>
      </div>
    </div>
  </dialog>
{/if}
