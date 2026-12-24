<script>
  import { ui, closeDialog } from './store.svelte.js';
  import Icon from './Icon.svelte';

  let dialogEl = $state(null);
  let dialog = $derived(ui.dialog);

  $effect(() => {
    if (!dialogEl) return;
    if (dialog && !dialogEl.open) dialogEl.showModal();
    else if (!dialog && dialogEl.open) dialogEl.close();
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
</script>

<dialog id="messageDialog" class="message-dialog" bind:this={dialogEl}
  aria-labelledby="messageDialogTitle" aria-describedby="messageDialogBody"
  onclose={onClose} oncancel={onCancel}
  onclick={(ev) => { if (ev.target === ev.currentTarget) respond(false); }} tabindex="-1">
  {#if dialog}
    <div class="message-dialog-head">
      <div class={"message-dialog-icon " + (dialog.kind === 'error' ? 'is-error' : dialog.kind === 'confirm' ? 'is-confirm' : 'is-info')} aria-hidden="true">
        <Icon name={dialog.kind === 'error' ? 'alert' : 'info'} size={18} />
      </div>
      <div class="message-dialog-heading">
        <h2 id="messageDialogTitle">{dialog.title}</h2>
        {#if dialog.hint}<p>{dialog.hint}</p>{/if}
      </div>
    </div>
    <div id="messageDialogBody" class="message-dialog-body">
      <p>{dialog.message}</p>
      {#if dialog.detail}<pre>{dialog.detail}</pre>{/if}
    </div>
    <div class="dialog-actions">
      {#if dialog.kind === 'confirm'}
        <button type="button" class="btn" onclick={() => respond(false)}>{dialog.cancelLabel}</button>
      {/if}
      <button type="button" class="btn btn-primary" onclick={() => respond(true)}>{dialog.confirmLabel}</button>
    </div>
  {/if}
</dialog>
