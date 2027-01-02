<script>
  import { onMount } from 'svelte';
  import { ui, refresh, call, setView, copyText, openCheck } from './lib/store.svelte.js';
  import { waitBinding } from './lib/utils.js';
  import { onTitleBarDoubleClick } from './lib/window.js';
  import Sidebar from './lib/Sidebar.svelte';
  import ProvidersView from './lib/ProvidersView.svelte';
  import QuotaView from './lib/QuotaView.svelte';
  import MonitoringView from './lib/MonitoringView.svelte';
  import HarnessView from './lib/HarnessView.svelte';
  import SettingsView from './lib/SettingsView.svelte';
  import EndpointDialog from './lib/EndpointDialog.svelte';
  import PresetDialog from './lib/PresetDialog.svelte';
  import MessageDialog from './lib/MessageDialog.svelte';
  import CheckPanel from './lib/CheckPanel.svelte';
  import AliasDialog from './lib/AliasDialog.svelte';
  import ContextWindowDialog from './lib/ContextWindowDialog.svelte';
  import BrandMark from './lib/BrandMark.svelte';
  import Icon from './lib/Icon.svelte';

  onMount(async () => {
    if (!(await waitBinding())) {
      ui.bindingError = '未检测到桌面运行时连接，请通过桌面应用启动本页面。';
      return;
    }
    await refresh();
    setInterval(() => {
      if (ui.appFocus || ui.endpointDialogOpen || ui.presetDialogOpen || ui.aliasDialogOpen || ui.contextDialogOpen || ui.dialog) return;
      refresh();
    }, 4000);
  });
</script>

<div class="app-shell"
  onfocusin={(ev) => {
    const t = ev.target;
    ui.appFocus = (t?.tagName === 'INPUT' && (t.type === 'text' || t.type === 'password')) || t?.tagName === 'TEXTAREA' || t?.tagName === 'SELECT';
  }}
  onfocusout={() => ui.appFocus = false}>
  <Sidebar />
  <div class="main">
    <!-- 标题栏双击是系统惯例（缩放窗口），不是交互控件，所以不给它加 ARIA 角色。 -->
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <header class="topbar" ondblclick={onTitleBarDoubleClick}>
      <div class="topbar-left">
        {#if !ui.state}
          <div class="status-pill is-loading" aria-live="polite">
            <span class="status-dot pulse-dot" aria-hidden="true"></span>
            <span>正在连接…</span>
          </div>
        {:else}
          <div class={"status-pill " + (ui.state.running ? "is-running" : "is-stopped")} id="gatewayStatusBadge">
            <span class="status-dot" aria-hidden="true"></span>
            <span id="gatewayStatus" role="status">{ui.state.running ? '网关运行中' : '网关未启动'}</span>
          </div>
        {/if}
        <!-- 地址可以选中复制，但它不是拖拽区，双击它也不该缩放窗口。 -->
        <div class="api-chip" data-no-zoom title={ui.state?.apiBase || ''}>
          <span class="api-label">统一 API</span>
          <code id="apiBaseText" title={ui.state?.apiBase || ''}>{ui.state?.apiBase || '—'}</code>
          <button id="btnCopyApi" type="button" class="btn btn-ghost btn-small"
            aria-label={ui.copied['api-base'] ? '已复制统一 API 地址' : '复制统一 API 地址'}
            title={ui.copied['api-base'] ? '已复制' : '复制统一 API 地址'}
            disabled={!ui.state?.apiBase}
            onclick={() => ui.state?.apiBase && copyText(ui.state.apiBase, 'api-base')}>
            <Icon name={ui.copied['api-base'] ? 'check' : 'copy'} size={13} />
            <span>{ui.copied['api-base'] ? '已复制' : '复制'}</span>
          </button>
        </div>
      </div>
      <div class="topbar-right">
        {#if ui.state}
          <button id="btnRunCheck" type="button" class="btn" aria-label="检查一下：看一遍网关与各处配置有没有对不上的地方" title="检查一下：看一遍网关与各处配置有没有对不上的地方" onclick={() => openCheck()}>
            <Icon name="zap" size={15} /><span>检查一下</span>
          </button>
          <button id="btnToggleGateway" type="button" class={"btn " + (ui.state.running ? "btn-ghost text-danger" : "btn-primary")}
            aria-label={ui.state.running ? '停止网关（网关运行中）' : '启动网关（网关未启动）'}
            onclick={() => call(() => ui.state?.running ? window.go.main.App.StopGateway() : window.go.main.App.StartGateway())}>
            {ui.state.running ? '停止网关' : '启动网关'}
          </button>
        {/if}
      </div>
    </header>

    {#if ui.bindingError}
      <div class="global-banners">
        <div class="banner banner-danger" role="alert"><Icon name="alert" size={15} /><span>{ui.bindingError}</span></div>
      </div>
    {/if}
    {#if ui.state?.serveErr || ui.state?.codexCatalogErr}
      <div class="global-banners">
        {#if ui.state.serveErr}
          <div id="serveErr" class="banner banner-danger" role="alert"><Icon name="alert" size={15} /><div><strong>网关服务异常</strong><span class="banner-detail">{ui.state.serveErr}</span></div></div>
        {/if}
        {#if ui.state.codexCatalogErr}
          <div class="banner banner-warn" role="alert"><Icon name="alert" size={15} /><div><strong>模型目录同步失败</strong><span class="banner-detail">{ui.state.codexCatalogErr}</span></div></div>
        {/if}
      </div>
    {/if}

    {#if !ui.state && !ui.bindingError}
      <div class="initial-loading" aria-live="polite" aria-busy="true">
        <div class="initial-logo"><BrandMark size={28} /></div>
        <p>正在加载网关配置…</p>
        <div class="skeleton-lines" aria-hidden="true">
          <span></span>
          <span></span>
        </div>
      </div>
    {:else}
      <main id="providersEl" class={"view-scroll" + (ui.activeView !== 'providers' ? " hidden" : "")}>
        <ProvidersView />
      </main>
      {#if ui.activeView === 'quotas'}
        <div class="view-scroll"><QuotaView /></div>
      {/if}
      {#if ui.activeView === 'monitor'}
        <div class="view-scroll"><MonitoringView /></div>
      {/if}
      {#if ui.activeView === 'exports'}
        <div class="view-scroll"><HarnessView /></div>
      {/if}
      {#if ui.activeView === 'settings'}
        <div class="view-scroll"><SettingsView /></div>
      {/if}
    {/if}
  </div>
</div>
<PresetDialog />
<EndpointDialog />
<AliasDialog />
<ContextWindowDialog />
<MessageDialog />
<CheckPanel />
