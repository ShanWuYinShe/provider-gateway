<script>
  import { ui, setView, selectProvider, enabledCountOf, openPresetDialog } from './store.svelte.js';
  import { providerTypeLabel } from './utils.js';
  import { onTitleBarDoubleClick } from './window.js';
  import Icon from './Icon.svelte';
  import WindowControls from './WindowControls.svelte';

  function quotaOkCount() {
    return (ui.state?.providers || []).filter((p) => p.quota && p.quota.status === 'ok').length;
  }
  function requestCount() {
    const n = ui.state?.monitoring?.totalRequests || 0;
    return n >= 1000 ? (n / 1000).toFixed(n >= 10000 ? 0 : 1) + 'k' : String(n);
  }
  function dotClass(p) {
    if (!p.enabled) return 'is-off';
    if (p.catalogErr) return 'is-warn';
    return 'is-on';
  }
  function onNavKeydown(ev) {
    if (ev.altKey || ev.ctrlKey || ev.metaKey) return;
    const nav = ev.currentTarget.closest('.providers-scroll');
    if (!nav) return;
    const items = Array.from(nav.querySelectorAll('button[data-provider]'));
    const i = items.indexOf(document.activeElement);
    if (i < 0) return;
    let j = i;
    if (ev.key === 'ArrowDown' || ev.key === 'ArrowRight') j = (i + 1) % items.length;
    else if (ev.key === 'ArrowUp' || ev.key === 'ArrowLeft') j = (i - 1 + items.length) % items.length;
    else if (ev.key === 'Home') j = 0;
    else if (ev.key === 'End') j = items.length - 1;
    else return;
    ev.preventDefault();
    items[j].focus();
  }
</script>

<aside class="sidebar" aria-label="渠道与工作区导航">
  <!-- 同顶栏：双击标题区是缩放窗口，不是交互控件。 -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="brand" ondblclick={onTitleBarDoubleClick}>
    <WindowControls />
    <div class="title">Provider Gateway</div>
  </div>

  <div class="sidebar-channels">
    <div class="section-head"><span class="section-title">渠道</span><span class="section-hint">{ui.state ? String((ui.state.providers || []).length) : '—'}</span></div>
    <nav class="providers-scroll" aria-label="渠道列表">
      {#each ui.state?.providers || [] as p (p.name)}
        <button type="button" data-provider={p.name}
          class={"provider-tab" + (p.name === ui.activeProvider && ui.activeView === 'providers' ? " is-active" : "")}
          aria-current={p.name === ui.activeProvider && ui.activeView === 'providers' ? 'page' : undefined}
          title={p.name + ' · ' + (p.enabled ? '已启用' : '已停用') + ' · 已启用 ' + enabledCountOf(p) + ' / ' + (p.models || []).length + ' 个模型'}
          onkeydown={onNavKeydown}
          onclick={() => selectProvider(p.name)}>
          <span class={"tab-dot " + dotClass(p)} aria-hidden="true"></span>
          <span class="tab-info">
            <span class="tab-name">{p.name}</span>
            <span class="tab-type">{providerTypeLabel(p)}</span>
          </span>
          <span class="tab-count">{enabledCountOf(p)}/{(p.models || []).length}</span>
        </button>
      {:else}
        {#if !ui.state}
          <div class="sidebar-skeleton" aria-hidden="true"><span></span><span></span><span></span></div>
        {:else}
          <div class="sidebar-empty">尚未添加渠道</div>
        {/if}
      {/each}
    </nav>
    <button id="btnAddEndpoint" type="button" class="btn-add-endpoint" onclick={() => openPresetDialog()}>
      <Icon name="plus" size={15} /><span>添加渠道</span>
    </button>
  </div>

  <div class="sidebar-fixed">
    <div class="section-head workspace-label"><span class="section-title">工作区</span></div>
    <div class="workspace-nav">
      <button id="btnOpenQuotas" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'quotas' ? " is-active" : "")} aria-current={ui.activeView === 'quotas' ? 'page' : undefined} onclick={() => setView('quotas')}>
        <Icon name="card" size={16} />
        <span class="nav-label">额度总览</span>
        <span class="nav-count" title="当前额度正常的渠道数">{ui.state ? quotaOkCount() : '—'}</span>
      </button>
      <button id="btnOpenMonitor" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'monitor' ? " is-active" : "")} aria-current={ui.activeView === 'monitor' ? 'page' : undefined} onclick={() => setView('monitor')}>
        <Icon name="activity" size={16} />
        <span class="nav-label">调用监控</span>
        <span class="nav-count" title="累计已观测请求数">{ui.state ? requestCount() : '—'}</span>
      </button>
      <button id="btnOpenExports" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'exports' ? " is-active" : "")} aria-current={ui.activeView === 'exports' ? 'page' : undefined} onclick={() => setView('exports')}>
        <Icon name="download" size={16} />
        <span class="nav-label">Harness 导出</span>
      </button>
      <button id="btnOpenSettings" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'settings' ? " is-active" : "")} aria-current={ui.activeView === 'settings' ? 'page' : undefined} onclick={() => setView('settings')}>
        <Icon name="settings" size={16} />
        <span class="nav-label">设置</span>
        {#if ui.state?.proxy}
          <span class="nav-proxy" title="已启用自定义上游代理">代理</span>
        {/if}
      </button>
    </div>
    <div class="sidebar-foot">
      <div class="foot-stats">启用 {ui.state ? ui.state.enabledCount : 0} / {ui.state ? ui.state.totalCount : 0} 个模型</div>
    </div>
  </div>
</aside>
