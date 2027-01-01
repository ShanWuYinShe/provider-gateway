<script>
  import { tick } from 'svelte';
  import { ui, refresh } from './store.svelte.js';
  import { fmtCtx } from './utils.js';
  import Icon from './Icon.svelte';

  let dialogEl = $state(null);
  let focusedOpen = false;

  $effect(() => {
    if (ui.contextDialogOpen && ui.contextEditing) {
      if (!focusedOpen) {
        focusedOpen = true;
        tick().then(() => dialogEl?.focus());
      }
    } else {
      focusedOpen = false;
    }
    if (!dialogEl) return;
    if (ui.contextDialogOpen && ui.contextEditing && !dialogEl.open) dialogEl.showModal();
  });

  function onClose() {
    if (ui.contextDialogOpen) {
      ui.contextDialogOpen = false;
      ui.contextEditing = null;
      ui.contextError = '';
    }
  }
  function onCancel(ev) {
    ev.preventDefault();
    onClose();
  }
  async function save() {
    const target = ui.contextEditing;
    if (!target) return;
    const value = Number(ui.contextChoice || 0);
    ui.contextError = '';
    try {
      await window.go.main.App.SetModelContextWindow(target.publicId, value);
    } catch (e) {
      ui.contextError = '保存失败: ' + (e?.message || e);
      return;
    }
    onClose();
    await refresh();
    // 导出文件重写失败时设置其实已经生效，如实说明而不是笼统报「保存失败」。
    const rewriteErr = ui.state?.exportRewriteErr;
    ui.credText[target.provider] = rewriteErr
      ? ('已保存上下文大小，但导出文件重写失败：' + rewriteErr)
      : (value
        ? ('已将 ' + target.publicId + ' 的上下文大小设为 ' + fmtCtx(value))
        : ('已将 ' + target.publicId + ' 的上下文大小恢复为模型上限'));
  }

  let options = $derived(ui.contextEditing ? (ui.contextEditing.options || []) : []);
  let limit = $derived(ui.contextEditing ? (ui.contextEditing.limit || 0) : 0);
  let single = $derived(options.length <= 1);
</script>

{#if ui.contextDialogOpen && ui.contextEditing}
  <dialog id="contextWindowDialog" class="message-dialog context-dialog" bind:this={dialogEl}
    aria-labelledby="contextWindowDialogTitle" aria-describedby="contextWindowDialogBody"
    onclose={onClose} oncancel={onCancel}
    onclick={(ev) => { if (ev.target === ev.currentTarget) onClose(); }}>
    <div class="dialog-head message-head-plain">
      <div>
        <h2 id="contextWindowDialogTitle">设置上下文大小</h2>
        <p class="dialog-hint">
          {single
            ? '该模型只支持一个上下文大小，无需单独设置；导出时会写入模型自身上限。'
            : '该模型支持以下上下文大小。导出时按你选定的默认值写入 Harness 配置：Codex 写 context_window 与 max_context_window（模型上限），DSH 写 contextWindow。'}
        </p>
      </div>
      <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭对话框" onclick={onClose}>
        <Icon name="x" size={16} />
      </button>
    </div>
    <form onsubmit={(ev) => { ev.preventDefault(); save(); }} class="dialog-form">
      <div id="contextWindowDialogBody" class="dialog-body">
        <div class="ctx-options" role="radiogroup" aria-label="上下文大小">
          <label class={"ctx-option" + (Number(ui.contextChoice) === 0 ? " is-active" : "")}>
            <input type="radio" name="ctxWindow" value={0} bind:group={ui.contextChoice} />
            <span class="ctx-option-main">
              <span class="ctx-option-title">跟随模型上限（默认）</span>
              <span class="ctx-option-hint">{limit ? fmtCtx(limit) + ' · ' + limit.toLocaleString() + ' tokens' : '模型未声明上限'}</span>
            </span>
          </label>
          {#each options as opt (opt)}
            <label class={"ctx-option" + (Number(ui.contextChoice) === opt ? " is-active" : "")}>
              <input type="radio" name="ctxWindow" value={opt} bind:group={ui.contextChoice} />
              <span class="ctx-option-main">
                <span class="ctx-option-title">{fmtCtx(opt)}{opt === limit ? '（模型上限）' : ''}</span>
                <span class="ctx-option-hint">{opt.toLocaleString()} tokens</span>
              </span>
            </label>
          {/each}
        </div>
        <div class="alias-meta">
          <span>模型 ID</span>
          <code>{ui.contextEditing.publicId}</code>
        </div>
        {#if ui.contextError}<div class="form-error" role="alert">{ui.contextError}</div>{/if}
      </div>
      <div class="dialog-actions">
        <button type="button" class="btn" onclick={onClose}>取消</button>
        <button type="submit" class="btn btn-primary">保存</button>
      </div>
    </form>
  </dialog>
{/if}
