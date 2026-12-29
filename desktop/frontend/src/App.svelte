<script>
  import { onMount } from 'svelte';
  import { ui, refresh, call, setView, copyText } from './lib/store.svelte.js';
  import { waitBinding } from './lib/utils.js';
  import Sidebar from './lib/Sidebar.svelte';
  import ProvidersView from './lib/ProvidersView.svelte';
  import QuotaView from './lib/QuotaView.svelte';
  import MonitoringView from './lib/MonitoringView.svelte';
  import HarnessView from './lib/HarnessView.svelte';
  import SettingsView from './lib/SettingsView.svelte';
  import EndpointDialog from './lib/EndpointDialog.svelte';
  import PresetDialog from './lib/PresetDialog.svelte';
  import MessageDialog from './lib/MessageDialog.svelte';
  import AliasDialog from './lib/AliasDialog.svelte';
  import Icon from './lib/Icon.svelte';

  onMount(async () => {
    if (!(await waitBinding())) {
      ui.bindingError = '等待桌面运行时绑定…请通过 Wails 应用启动本页面。';
      return;
    }
    await refresh();
    setInterval(() => {
      if (ui.appFocus || ui.endpointDialogOpen || ui.presetDialogOpen || ui.aliasDialogOpen || ui.dialog) return;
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
    <header class="topbar">
      <div class="topbar-left">
        <div class={"status-pill " + (!ui.state?.running ? "is-stopped" : "is-running")} id="gatewayStatusBadge">
          <span class="status-dot" aria-hidden="true"></span>
          <span id="gatewayStatus" role="status">{ui.state?.running ? '网关运行中' : '网关未启动'}</span>
        </div>
        <div class="api-chip">
          <span class="api-label">统一 API</span>
          <code id="apiBaseText" title={ui.state?.apiBase || ''}>{ui.state?.apiBase || '—'}</code>
          <button id="btnCopyApi" type="button" class="btn btn-small btn-ghost btn-icon" aria-label="复制统一 API 地址" title="复制统一 API 地址"
            onclick={() => ui.state?.apiBase && copyText(ui.state.apiBase, 'api-base')}>
            {#if ui.copied['api-base']}<Icon name="check" size={14} />{:else}<Icon name="copy" size={14} />{/if}
          </button>
        </div>
      </div>
      <div class="topbar-right">
        <button id="btnToggleGateway" type="button" class={"btn " + (ui.state?.running ? "btn-danger" : "btn-primary")}
          aria-label={ui.state?.running ? '停止网关（网关运行中）' : '启动网关（网关未启动）'}
          title={ui.state?.running ? '网关运行中，点击停止' : '网关未启动，点击启动'}
          onclick={() => call(() => ui.state?.running ? window.go.main.App.StopGateway() : window.go.main.App.StartGateway())}>
          {ui.state?.running ? '停止网关' : '启动网关'}
        </button>
      </div>
    </header>
    {#if ui.bindingError}
      <div class="banner" role="alert">{ui.bindingError}</div>
    {/if}
    {#if ui.state?.serveErr}
      <div id="serveErr" class="banner" role="alert">网关错误: {ui.state.serveErr}</div>
    {/if}
    <main id="providersEl" class={"providers" + (ui.activeView !== 'providers' ? " hidden" : "")}>
      <ProvidersView />
    </main>
    {#if ui.activeView === 'quotas'}
      <QuotaView />
    {/if}
    {#if ui.activeView === 'monitor'}
      <MonitoringView />
    {/if}
    {#if ui.activeView === 'exports'}
      <HarnessView />
    {/if}
    {#if ui.activeView === 'settings'}
      <SettingsView />
    {/if}
  </div>
</div>
<PresetDialog />
<EndpointDialog />
<AliasDialog />
<MessageDialog />
