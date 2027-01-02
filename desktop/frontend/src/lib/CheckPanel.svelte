<script>
  import { tick } from 'svelte';
  import { ui, closeCheck, runCheck, checkAction } from './store.svelte.js';
  import Icon from './Icon.svelte';

  let panelEl = $state(null);
  let report = $derived(ui.checkReport);

  $effect(() => {
    if (!panelEl) return;
    if (ui.checkOpen && !panelEl.open) {
      panelEl.showModal();
      tick().then(() => {
        // <dialog> 自带 tabindex="-1" 才能接收焦点：焦点放在面板自身，
        // 读屏会先念标题，Tab 再进入内容。
        panelEl?.focus();
      });
    }
  });

  function statusIcon(status) {
    if (status === 'fail') return 'alert';
    if (status === 'warn') return 'info';
    return 'checkCircle';
  }

  function actionLabel(action) {
    if (action === 'start_gateway') return '启动网关';
    if (action === 'open_settings') return '去设置';
    if (action === 'open_providers') return '去渠道页';
    if (action === 'open_exports') return '去 Harness 导出页';
    return '';
  }

  function summaryText(items) {
    const bad = items.filter((i) => i.status === 'fail').length;
    const warn = items.filter((i) => i.status === 'warn').length;
    if (bad) return bad + ' 项需要处理' + (warn ? '，' + warn + ' 项需要注意' : '');
    if (warn) return warn + ' 项需要注意';
    return '一切正常';
  }
</script>

{#if ui.checkOpen}
  <dialog id="checkPanel" class="check-panel" bind:this={panelEl} tabindex="-1"
    aria-labelledby="checkPanelTitle"
    onclose={() => closeCheck()}
    oncancel={(ev) => { ev.preventDefault(); closeCheck(); }}
    onclick={(ev) => { if (ev.target === ev.currentTarget) closeCheck(); }}>
    <div class="check-panel-head">
      <div class="check-panel-heading">
        <h2 id="checkPanelTitle">检查一下</h2>
        <p>看一遍网关、模型和各处配置有没有对不上的地方。检查本身不会改任何东西。</p>
      </div>
      <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭检查结果" onclick={() => closeCheck()}>
        <Icon name="x" size={16} />
      </button>
    </div>
    <div class="check-panel-scroll">
      <div class="check-panel-body">
        {#if ui.checkBusy}
          <p class="check-empty">正在检查…</p>
        {:else if ui.checkError}
          <p class="check-empty">检查没跑成：{ui.checkError}</p>
        {:else if !report || !(report.items || []).length}
          <p class="check-empty">没有可检查的项目</p>
        {:else}
          <p class="check-summary">{summaryText(report.items)}</p>
          <ul class="check-list">
            {#each report.items as item (item.id)}
              <li class={"check-item is-" + item.status}>
                <span class="check-icon" aria-hidden="true"><Icon name={statusIcon(item.status)} size={15} /></span>
                <div class="check-text">
                  <span class="check-title">{item.title}</span>
                  {#if item.detail}<span class="check-detail">{item.detail}</span>{/if}
                </div>
                {#if item.action}
                  <button type="button" class="btn btn-small" onclick={() => checkAction(item.action)}>{actionLabel(item.action)}</button>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    </div>
    <div class="dialog-actions">
      <button type="button" class="btn" onclick={() => closeCheck()}>关闭</button>
      <button type="button" class="btn btn-primary" disabled={ui.checkBusy} onclick={() => runCheck()}>再检查一次</button>
    </div>
  </dialog>
{/if}
