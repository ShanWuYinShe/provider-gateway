<script>
  import { tick } from 'svelte';
  import { ui, closeDialog } from './store.svelte.js';
  import Icon from './Icon.svelte';

  let dialogEl = $state(null);
  let cancelBtnEl = $state(null);
  let confirmBtnEl = $state(null);
  let didFocus = false;
  let dialog = $derived(ui.dialog);

  $effect(() => {
    if (!dialogEl) return;
    if (dialog && dialogEl && !dialogEl.open) {
      dialogEl.showModal();
      if (!didFocus) {
        didFocus = true;
        tick().then(() => (cancelBtnEl || confirmBtnEl)?.focus());
      }
    }
    if (!dialog) didFocus = false;
  });

  function respond(value) {
    closeDialog(value);
  }
  function onClose() {
    if (ui.dialog) closeDialog(false);
  }
  function onCancel(ev) {
    ev.preventDefault();
    respond(false);
  }
  function onBackdrop(ev) {
    if (ev.target === ev.currentTarget) respond(false);
  }
  function iconBoxClass(d) {
    return d.kind === 'error' || d.danger ? 'is-error' : 'is-info';
  }
  function iconName(d) {
    if (d.danger) return 'trash';
    if (d.kind === 'error') return 'alert';
    return 'info';
  }
</script>

{#if dialog}
  <dialog id="messageDialog" class="message-dialog" bind:this={dialogEl}
    aria-labelledby="messageDialogTitle" aria-describedby="messageDialogBody"
    onclose={onClose} oncancel={onCancel} onclick={onBackdrop}>
    <div class="message-dialog-head">
      <div class={"message-dialog-icon " + iconBoxClass(dialog)} aria-hidden="true">
        <Icon name={iconName(dialog)} size={18} />
      </div>
      <div class="message-dialog-heading">
        <h2 id="messageDialogTitle">{dialog.title}</h2>
        {#if dialog.hint}<p>{dialog.hint}</p>{/if}
      </div>
      <button type="button" class="btn btn-ghost btn-icon dialog-close-btn" aria-label="关闭对话框" onclick={() => respond(false)}>
        <Icon name="x" size={16} />
      </button>
    </div>
    <div class="message-dialog-scroll">
      <div id="messageDialogBody" class="message-dialog-body">
        <p>{dialog.message}</p>
        {#if dialog.detail}<pre>{dialog.detail}</pre>{/if}
      </div>
      <div class="dialog-actions">
        {#if dialog.kind === 'confirm'}
          <button type="button" class="btn" bind:this={cancelBtnEl} onclick={() => respond(false)}>{dialog.cancelLabel}</button>
        {/if}
        <button type="button" class={"btn " + (dialog.kind === 'error' || dialog.danger ? 'btn-danger-solid' : 'btn-primary')} bind:this={confirmBtnEl} onclick={() => respond(true)}>{dialog.confirmLabel}</button>
      </div>
    </div>
  </dialog>
{/if}
