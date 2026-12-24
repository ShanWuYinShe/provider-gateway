<script>
  import { ui, refresh } from './store.svelte.js';
  import Icon from './Icon.svelte';

  let dialogEl = $state(null);

  $effect(() => {
    if (!dialogEl) return;
    if (ui.aliasDialogOpen && ui.aliasEditing && !dialogEl.open) dialogEl.showModal();
    else if ((!ui.aliasDialogOpen || !ui.aliasEditing) && dialogEl.open) dialogEl.close();
  });

  function onClose() {
    if (ui.aliasDialogOpen) {
      ui.aliasDialogOpen = false;
      ui.aliasEditing = null;
      ui.aliasError = '';
    }
  }
  async function saveAlias() {
    const target = ui.aliasEditing;
    if (!target) return;
    const alias = ui.aliasValue.trim();
    if (alias.length > 80) {
      ui.aliasError = '别名不能超过 80 个字符';
      return;
    }
    ui.aliasError = '';
    try {
      await window.go.main.App.SetModelDisplayName(target.publicId, alias);
      const label = alias ? '已将别名设为 “' + alias + '”' : '已恢复默认模型名';
      ui.credText[target.provider] = label + '，模型 ID 与费率保持不变';
      onClose();
    } catch (e) {
      ui.aliasError = '保存失败: ' + (e?.message || e);
      return;
    }
    await refresh();
  }
  function onCancel(ev) {
    ev.preventDefault();
    onClose();
  }
  function onBackdropClick(ev) {
    if (ev.target === ev.currentTarget) onClose();
  }
</script>

{#if ui.aliasDialogOpen && ui.aliasEditing}
  <dialog id="aliasDialog" class="message-dialog" bind:this={dialogEl}
    aria-labelledby="aliasDialogTitle" aria-describedby="aliasDialogBody"
    onclose={onClose} oncancel={onCancel} onclick={onBackdropClick} tabindex="-1">
    <div class="message-dialog-head">
      <div class="message-dialog-icon is-info" aria-hidden="true"><Icon name="tag" size={18} /></div>
      <div class="message-dialog-heading">
        <h2 id="aliasDialogTitle">设置模型展示别名</h2>
        <p>只更改显示名称，模型 ID、路由与费率均保持不变。</p>
      </div>
    </div>
    <form onsubmit={(ev) => { ev.preventDefault(); saveAlias(); }}>
      <div id="aliasDialogBody" class="dialog-body">
        <label class="form-field" for="aliasInput">
          <span>展示别名</span>
          <input id="aliasInput" type="text" maxlength="80" spellcheck="false" autocomplete="off"
            bind:value={ui.aliasValue} placeholder={'留空恢复默认：' + ui.aliasEditing.publicId} />
          <small>留空并保存可恢复默认模型名；费率后缀（如 x0.69 / 免费）会自动附加在别名后。</small>
        </label>
        <div class="alias-meta">
          <span>实际模型 ID</span>
          <code>{ui.aliasEditing.publicId}</code>
        </div>
        {#if ui.aliasEditing.price}
          <div class="alias-meta">
            <span>费率标签</span>
            <code>{ui.aliasEditing.price}</code>
          </div>
        {/if}
        {#if ui.aliasError}<div class="form-error" role="alert">{ui.aliasError}</div>{/if}
      </div>
      <div class="dialog-actions">
        <button type="button" class="btn" onclick={onClose}>取消</button>
        <button type="submit" class="btn btn-primary">保存</button>
      </div>
    </form>
  </dialog>
{/if}
